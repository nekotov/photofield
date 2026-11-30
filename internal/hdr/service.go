package hdr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	stdimage "image"
	"image/jpeg"
	goio "io"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"photofield/internal/image"
	pio "photofield/internal/io"
	"photofield/internal/io/exiftool"

	"golang.org/x/image/tiff"
)

var previewExtensions = map[string]struct{}{
	".arw": {}, ".cr2": {}, ".dng": {}, ".nef": {}, ".raf": {},
	".orf": {}, ".rw2": {}, ".pef": {}, ".srw": {},
}

type cacheMember struct {
	Id      image.ImageId `json:"id"`
	Path    string        `json:"path"`
	ModTime int64         `json:"mod_time"`
}

type cacheMeta struct {
	GroupId   string        `json:"group_id"`
	Generator string        `json:"generator"`
	Members   []cacheMember `json:"members"`
}

// Service detects bracket groups, persists them, and generates cached fused
// previews. It prefers the Lightcraft CLI when available and falls back to the
// built-in fusion.
type Service struct {
	db              *image.Database
	dataDir         string
	exifToolPath    string
	imageExtensions []string
	config          Config
	lightcraftPath  string
	generatorName   string

	ctx      context.Context
	cancel   context.CancelFunc
	jobs     chan Group
	detectMu sync.Mutex
	mobileMu sync.Mutex
	wg       sync.WaitGroup
}

func NewService(db *image.Database, dataDir, exifToolPath string, imageExtensions []string, config Config) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	lightcraftPath := strings.TrimSpace(config.LightcraftPath)
	if lightcraftPath == "" {
		if p, err := exec.LookPath("lightcraft-cli"); err == nil {
			lightcraftPath = p
		}
	}

	generator := strings.ToLower(strings.TrimSpace(config.Generator))
	switch generator {
	case "builtin":
		generator = "builtin"
	case "lightcraft":
		if lightcraftPath == "" {
			log.Printf("hdr: lightcraft-cli not found, falling back to builtin fusion")
			generator = "builtin"
		}
	default:
		if lightcraftPath != "" {
			generator = "lightcraft"
		} else {
			generator = "builtin"
		}
	}
	if config.PreviewSize <= 0 {
		config.PreviewSize = 1616
	}
	if config.MobileSize <= 0 {
		config.MobileSize = 3000
	}
	if config.Deghost == "" {
		config.Deghost = "medium"
	}
	log.Printf("hdr: preview generator %s", generator)

	service := &Service{
		db:              db,
		dataDir:         dataDir,
		exifToolPath:    exifToolPath,
		imageExtensions: imageExtensions,
		config:          config,
		lightcraftPath:  lightcraftPath,
		generatorName:   generator,
		ctx:             ctx,
		cancel:          cancel,
		jobs:            make(chan Group, 128),
	}
	_ = os.MkdirAll(service.previewDir(), 0o755)
	service.wg.Add(1)
	go service.worker()
	return service
}

func (s *Service) Close() {
	if s == nil {
		return
	}
	s.cancel()
	s.wg.Wait()
}

func (s *Service) generator() string {
	return s.generatorName
}

func (s *Service) previewDir() string {
	return filepath.Join(s.dataDir, "hdr")
}

func (s *Service) previewPath(id image.ImageId) string {
	return filepath.Join(s.previewDir(), fmt.Sprintf("%d.jpg", id))
}

func (s *Service) uprightPath(id image.ImageId) string {
	return filepath.Join(s.previewDir(), fmt.Sprintf("%d.upright", id))
}

func (s *Service) metaPath(id image.ImageId) string {
	return filepath.Join(s.previewDir(), fmt.Sprintf("%d.json", id))
}

func (s *Service) dngPath(groupId string) string {
	return filepath.Join(s.previewDir(), strings.ReplaceAll(groupId, "/", "_")+".dng")
}

func (s *Service) mobileDir() string {
	return filepath.Join(s.previewDir(), "mobile")
}

func (s *Service) mobileBase(groupId string) string {
	return strings.ReplaceAll(groupId, "/", "_")
}

func (s *Service) mobileTIFFPath(groupId string) string {
	return filepath.Join(s.mobileDir(), s.mobileBase(groupId)+".tif")
}

func (s *Service) mobileJPEGPath(groupId string) string {
	return filepath.Join(s.mobileDir(), s.mobileBase(groupId)+".jpg")
}

// DNGPath returns the cached merged DNG path for a group.
func (s *Service) DNGPath(groupId string) string {
	if s == nil {
		return ""
	}
	return s.dngPath(groupId)
}

// EnsureMobileExport returns a 16-bit TIFF and a JPEG rendered from the
// merged DNG. Lightcraft's merged DNG is a floating-point Linear Raw DNG,
// which Apple Photos and Lightroom mobile do not import; the integer TIFF
// and JPEG are the mobile-compatible versions.
func (s *Service) EnsureMobileExport(ctx context.Context, groupId string) (string, string, error) {
	if s == nil {
		return "", "", errors.New("HDR service unavailable")
	}
	groupId = strings.TrimSpace(groupId)
	if groupId == "" {
		return "", "", errors.New("missing HDR group")
	}

	s.mobileMu.Lock()
	defer s.mobileMu.Unlock()

	tiffPath := s.mobileTIFFPath(groupId)
	jpegPath := s.mobileJPEGPath(groupId)
	if fileExists(tiffPath) {
		if fileExists(jpegPath) {
			return tiffPath, jpegPath, nil
		}
		if err := writeJPEGFromTIFF(tiffPath, jpegPath); err == nil {
			return tiffPath, jpegPath, nil
		}
		// A corrupt or incomplete cached TIFF should be rebuilt.
		_ = os.Remove(tiffPath)
	}

	if s.lightcraftPath == "" {
		return "", "", errors.New("lightcraft-cli not found")
	}
	dngPath := s.dngPath(groupId)
	if !fileExists(dngPath) {
		return "", "", errors.New("merged DNG is not available; enable hdr.keep_dng")
	}
	if err := os.MkdirAll(s.mobileDir(), 0o755); err != nil {
		return "", "", err
	}

	tmpDir, err := os.MkdirTemp(s.mobileDir(), "export-")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(tmpDir)

	configDir := filepath.Join(tmpDir, "config")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return "", "", err
	}
	outputPath := filepath.Join(tmpDir, "mobile.tif")
	args := []string{
		"render", dngPath, "-o", outputPath,
		"--size", strconv.Itoa(s.config.MobileSize),
		"--opt", "bitDepth=16",
		"--opt", "tiffCompression=zip",
	}
	if s.config.Sharpen > 0 {
		args = append(args,
			"--set", fmt.Sprintf("detail.sharpenAmount=%.0f", s.config.Sharpen))
	}
	env := append(os.Environ(),
		"LIGHTCRAFT_GPU=0",
		"LIGHTCRAFT_CONFIG_DIR="+configDir,
	)
	renderCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	output, err := runLightcraft(renderCtx, s.lightcraftPath, tmpDir, env, args...)
	if err != nil {
		return "", "", fmt.Errorf("lightcraft mobile render: %w (%s)", err, truncateOutput(output))
	}
	if !fileExists(outputPath) {
		return "", "", errors.New("lightcraft mobile render did not produce a TIFF")
	}
	if err := moveOrCopy(outputPath, tiffPath); err != nil {
		return "", "", fmt.Errorf("store mobile TIFF: %w", err)
	}
	if err := writeJPEGFromTIFF(tiffPath, jpegPath); err != nil {
		return "", "", fmt.Errorf("create mobile JPEG: %w", err)
	}
	if err := s.copyMobileJPEGMetadata(tiffPath, jpegPath); err != nil {
		log.Printf("hdr: unable to copy metadata to mobile JPEG: %v", err)
	}
	return tiffPath, jpegPath, nil
}

func (s *Service) copyMobileJPEGMetadata(tiffPath, jpegPath string) error {
	if s.exifToolPath == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.exifToolPath,
		"-q", "-q",
		"-TagsFromFile", tiffPath,
		"-EXIF:all",
		"-XMP:all",
		"-IPTC:all",
		"-ICC_Profile:all",
		"-overwrite_original",
		jpegPath,
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w (%s)", err, truncateOutput(output))
	}
	return nil
}

func writeJPEGFromTIFF(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	img, err := tiff.Decode(in)
	_ = in.Close()
	if err != nil {
		return err
	}

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(out, img, &jpeg.Options{Quality: 92}); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// Detect recomputes bracket groups from indexed metadata and enqueues fused
// preview generation for multi-frame sets.
func (s *Service) Detect() error {
	if s == nil || s.db == nil {
		return nil
	}
	s.detectMu.Lock()
	defer s.detectMu.Unlock()

	rows := make([]image.BracketMetaRow, 0)
	for row := range s.db.ListBracketMeta() {
		rows = append(rows, row)
	}
	groups := DetectGroups(rows, s.imageExtensions)
	if err := s.db.ReplaceBracketGroups(Records(groups)); err != nil {
		return err
	}
	s.cleanupPreviews(groups)
	log.Printf("hdr: detected %d bracket group(s)", len(groups))

	go func(groups []Group) {
		for _, group := range groups {
			if group.Kind != image.BracketKindBracket || len(group.Members) < 2 {
				continue
			}
			select {
			case s.jobs <- group:
			case <-s.ctx.Done():
				return
			}
		}
	}(groups)
	return nil
}

func (s *Service) cleanupPreviews(groups []Group) {
	keep := make(map[image.ImageId]struct{})
	leaders := make(map[image.ImageId]struct{})
	groupIds := make(map[string]struct{})
	for _, group := range groups {
		leaders[group.Leader.Id] = struct{}{}
		groupIds[group.ID] = struct{}{}
		for _, member := range group.Members {
			keep[member.Id] = struct{}{}
		}
	}

	entries, err := os.ReadDir(s.previewDir())
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		ext := filepath.Ext(name)
		base := strings.TrimSuffix(name, ext)
		switch ext {
		case ".jpg", ".upright":
			idValue, err := strconv.ParseUint(base, 10, 32)
			if err != nil {
				continue
			}
			if _, ok := keep[image.ImageId(idValue)]; !ok {
				_ = os.Remove(filepath.Join(s.previewDir(), name))
			}
		case ".json":
			idValue, err := strconv.ParseUint(base, 10, 32)
			if err != nil {
				continue
			}
			if _, ok := leaders[image.ImageId(idValue)]; !ok {
				_ = os.Remove(filepath.Join(s.previewDir(), name))
			}
		case ".dng":
			if _, ok := groupIds[base]; !ok {
				_ = os.Remove(filepath.Join(s.previewDir(), name))
			}
		}
	}

	s.cleanupMobilePreviews(groupIds)
}

func (s *Service) cleanupMobilePreviews(groupIds map[string]struct{}) {
	entries, err := os.ReadDir(s.mobileDir())
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		base := strings.TrimSuffix(name, filepath.Ext(name))
		if _, ok := groupIds[base]; !ok {
			_ = os.Remove(filepath.Join(s.mobileDir(), name))
		}
	}
}

func (s *Service) worker() {
	defer s.wg.Done()
	for {
		select {
		case <-s.ctx.Done():
			return
		case group := <-s.jobs:
			if err := s.generatePreview(group); err != nil {
				log.Printf("hdr: unable to generate preview for %s: %v", group.ID, err)
			}
		}
	}
}

func (s *Service) generatePreview(group Group) error {
	if s.cacheValid(group) {
		return nil
	}
	if !rawMembers(group) {
		return nil
	}
	// The mobile exports are derived from the merged DNG, so they must be
	// regenerated when the group's DNG is regenerated.
	_ = os.Remove(s.mobileTIFFPath(group.ID))
	_ = os.Remove(s.mobileJPEGPath(group.ID))

	if s.generator() == "lightcraft" {
		if err := s.generateLightcraft(group); err == nil {
			return nil
		} else {
			log.Printf("hdr: lightcraft failed for %s, falling back to builtin: %v", group.ID, err)
		}
	}
	return s.generateBuiltin(group)
}

func (s *Service) generateBuiltin(group Group) error {
	if s.exifToolPath == "" {
		return errors.New("exiftool unavailable for builtin fusion")
	}

	ctx, cancel := context.WithTimeout(s.ctx, 2*time.Minute)
	defer cancel()

	useCompensation := false
	for _, member := range group.Members {
		if math.Abs(member.Meta.ExposureCompensation) >= 0.01 {
			useCompensation = true
			break
		}
	}

	loader := exiftool.New("PreviewImage", s.exifToolPath, 0, 0, pio.FitInside)
	defer loader.Close()

	images := make([]stdimage.Image, 0, len(group.Members))
	evs := make([]float64, 0, len(group.Members))
	for _, member := range group.Members {
		result := loader.Get(ctx, pio.ImageId(member.Id), member.Path)
		if result.Error != nil || result.Image == nil {
			continue
		}
		images = append(images, result.Image)
		evs = append(evs, evForRow(member, useCompensation))
	}
	if len(images) < 2 {
		return errors.New("not enough embedded previews")
	}

	fused, err := Fuse(images, evs)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, fused, &jpeg.Options{Quality: 90}); err != nil {
		return err
	}
	_ = os.Remove(s.dngPath(group.ID))
	return s.savePreview(group, buf.Bytes(), "builtin", false)
}

func (s *Service) generateLightcraft(group Group) error {
	if s.lightcraftPath == "" {
		return errors.New("lightcraft-cli not found")
	}

	tmpDir, err := os.MkdirTemp(s.previewDir(), "lc-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	configDir := filepath.Join(tmpDir, "config")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return err
	}

	inputs := make([]string, 0, len(group.Members))
	for i, member := range group.Members {
		ext := filepath.Ext(member.Path)
		dst := filepath.Join(tmpDir, fmt.Sprintf("input-%03d%s", i, ext))
		if err := linkOrCopy(member.Path, dst); err != nil {
			return fmt.Errorf("copy %s: %w", member.Path, err)
		}
		inputs = append(inputs, dst)
	}

	env := append(os.Environ(),
		"LIGHTCRAFT_GPU=0",
		"LIGHTCRAFT_CONFIG_DIR="+configDir,
	)
	deghost := strings.ToLower(strings.TrimSpace(s.config.Deghost))
	switch deghost {
	case "none", "low", "medium", "high":
	default:
		deghost = "medium"
	}

	mergeCtx, mergeCancel := context.WithTimeout(s.ctx, 5*time.Minute)
	defer mergeCancel()
	args := []string{"merge", "hdr", "--deghost", deghost}
	args = append(args, inputs...)
	output, err := runLightcraft(mergeCtx, s.lightcraftPath, tmpDir, env, args...)
	if err != nil {
		return fmt.Errorf("lightcraft merge: %w (%s)", err, truncateOutput(output))
	}

	matches, _ := filepath.Glob(filepath.Join(tmpDir, "*-HDR.dng"))
	if len(matches) == 0 {
		matches, _ = filepath.Glob(filepath.Join(tmpDir, "*.dng"))
	}
	if len(matches) == 0 {
		return errors.New("lightcraft merge did not produce a DNG")
	}
	dngPath := matches[0]

	previewPath := filepath.Join(tmpDir, "preview.jpg")
	renderArgs := []string{
		"render", dngPath, "-o", previewPath,
		"--size", strconv.Itoa(s.config.PreviewSize),
		"--quality", "92",
	}
	if s.config.Sharpen > 0 {
		renderArgs = append(renderArgs,
			"--set", fmt.Sprintf("detail.sharpenAmount=%.0f", s.config.Sharpen))
	}
	renderCtx, renderCancel := context.WithTimeout(s.ctx, 3*time.Minute)
	defer renderCancel()
	output, err = runLightcraft(renderCtx, s.lightcraftPath, tmpDir, env, renderArgs...)
	if err != nil {
		return fmt.Errorf("lightcraft render: %w (%s)", err, truncateOutput(output))
	}

	preview, err := os.ReadFile(previewPath)
	if err != nil {
		return err
	}

	if s.config.KeepDNG {
		if err := moveOrCopy(dngPath, s.dngPath(group.ID)); err != nil {
			return fmt.Errorf("store merged DNG: %w", err)
		}
	} else {
		_ = os.Remove(s.dngPath(group.ID))
	}

	// Lightcraft applies the original orientation when rendering, so the
	// cached preview is already upright.
	return s.savePreview(group, preview, "lightcraft", true)
}

func (s *Service) savePreview(group Group, data []byte, generator string, upright bool) error {
	if err := os.MkdirAll(s.previewDir(), 0o755); err != nil {
		return err
	}
	for _, member := range group.Members {
		if err := os.WriteFile(s.previewPath(member.Id), data, 0o644); err != nil {
			return err
		}
		if upright {
			if err := os.WriteFile(s.uprightPath(member.Id), []byte("1\n"), 0o644); err != nil {
				return err
			}
		} else {
			_ = os.Remove(s.uprightPath(member.Id))
		}
	}

	meta := cacheMeta{
		GroupId:   group.ID,
		Generator: generator,
		Members:   make([]cacheMember, 0, len(group.Members)),
	}
	for _, member := range group.Members {
		modTime := int64(0)
		if info, err := os.Stat(member.Path); err == nil {
			modTime = info.ModTime().UnixNano()
		}
		meta.Members = append(meta.Members, cacheMember{
			Id:      member.Id,
			Path:    member.Path,
			ModTime: modTime,
		})
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	return os.WriteFile(s.metaPath(group.Leader.Id), metaBytes, 0o644)
}

func (s *Service) cacheValid(group Group) bool {
	if len(group.Members) == 0 {
		return false
	}
	data, err := os.ReadFile(s.metaPath(group.Leader.Id))
	if err != nil {
		return false
	}
	var meta cacheMeta
	if err := json.Unmarshal(data, &meta); err != nil || meta.GroupId != group.ID {
		return false
	}
	if meta.Generator != s.generator() {
		return false
	}
	if s.generator() == "lightcraft" && s.config.KeepDNG {
		if _, err := os.Stat(s.dngPath(group.ID)); err != nil {
			return false
		}
	}
	if len(meta.Members) != len(group.Members) {
		return false
	}
	byId := make(map[image.ImageId]cacheMember, len(meta.Members))
	for _, member := range meta.Members {
		byId[member.Id] = member
	}
	for _, member := range group.Members {
		cached, ok := byId[member.Id]
		if !ok || cached.Path != member.Path {
			return false
		}
		info, err := os.Stat(member.Path)
		if err != nil || info.ModTime().UnixNano() != cached.ModTime {
			return false
		}
		if _, err := os.Stat(s.previewPath(member.Id)); err != nil {
			return false
		}
	}
	return true
}

func rawMembers(group Group) bool {
	for _, member := range group.Members {
		if _, ok := previewExtensions[strings.ToLower(filepath.Ext(member.Path))]; !ok {
			return false
		}
	}
	return true
}

func runLightcraft(ctx context.Context, path, dir string, env []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Env = env
	return cmd.CombinedOutput()
}

func truncateOutput(output []byte) string {
	text := strings.TrimSpace(string(output))
	if len(text) > 500 {
		text = text[len(text)-500:]
	}
	return text
}

func linkOrCopy(src, dst string) error {
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	return copyFile(src, dst)
}

func moveOrCopy(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	return copyFile(src, dst)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := goio.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
