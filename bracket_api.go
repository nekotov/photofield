package main

import (
	"archive/zip"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"photofield/internal/image"

	"github.com/go-chi/chi/v5"
)

// GetFileBracketDownload streams all files belonging to an HDR bracket set as
// a single zip archive.
func (*Api) GetFileBracketDownload(w http.ResponseWriter, r *http.Request) {
	idValue := chi.URLParam(r, "id")
	id, err := strconv.ParseUint(idValue, 10, 32)
	if err != nil {
		problem(w, r, http.StatusBadRequest, "Invalid file id")
		return
	}

	group, ok := imageSource.GetBracketGroup(image.ImageId(id))
	if !ok || group.MemberCount < 2 {
		problem(w, r, http.StatusNotFound, "No HDR bracket set for this file")
		return
	}
	members := imageSource.GetBracketMembers(group.GroupId)
	if len(members) < 2 {
		problem(w, r, http.StatusNotFound, "No HDR bracket set for this file")
		return
	}

	leaderPath, err := imageSource.GetImagePath(group.LeaderId)
	if err != nil {
		problem(w, r, http.StatusInternalServerError, "Unable to find bracket leader")
		return
	}
	base := strings.TrimSuffix(filepath.Base(leaderPath), filepath.Ext(leaderPath))
	archiveName := base + "-HDR.zip"

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", contentDisposition(archiveName))
	w.Header().Set("Cache-Control", "private, no-store")

	zw := zip.NewWriter(w)
	defer zw.Close()

	names := make(map[string]struct{}, len(members))
	added := 0
	for _, member := range members {
		path, err := imageSource.GetImagePath(member.Id)
		if err != nil {
			log.Printf("bracket download: missing path for %d: %v", member.Id, err)
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			log.Printf("bracket download: unable to open %s: %v", path, err)
			continue
		}

		name := filepath.Base(path)
		ext := filepath.Ext(name)
		stem := strings.TrimSuffix(name, ext)
		for suffix := 2; ; suffix++ {
			if _, exists := names[name]; !exists {
				break
			}
			name = fmt.Sprintf("%s-%d%s", stem, suffix, ext)
		}
		names[name] = struct{}{}

		entry, err := zw.Create(name)
		if err != nil {
			f.Close()
			log.Printf("bracket download: unable to create zip entry %s: %v", name, err)
			continue
		}
		if _, err := io.Copy(entry, f); err != nil {
			log.Printf("bracket download: unable to copy %s: %v", path, err)
		}
		f.Close()
		added++
	}

	if added == 0 {
		log.Printf("bracket download: no files added for group %s", group.GroupId)
	}
}

// GetFileMergedDNG streams the cached merged HDR DNG for a bracket group.
func (*Api) GetFileMergedDNG(w http.ResponseWriter, r *http.Request) {
	group, base, ok := hdrDownloadTarget(w, r)
	if !ok {
		return
	}
	if globalHDR == nil {
		problem(w, r, http.StatusNotFound, "HDR service unavailable")
		return
	}
	path := globalHDR.DNGPath(group.GroupId)
	if _, err := os.Stat(path); err != nil {
		problem(w, r, http.StatusNotFound, "Merged DNG is not ready yet")
		return
	}

	w.Header().Set("Content-Type", "image/x-adobe-dng")
	w.Header().Set("Content-Disposition", contentDisposition(base+"-HDR.dng"))
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeFile(w, r, path)
}

// GetFileHDRTIFF streams a 16-bit integer TIFF rendered from the merged HDR
// DNG. The merged DNG itself is a floating-point Linear Raw DNG which mobile
// raw pipelines do not import.
func (*Api) GetFileHDRTIFF(w http.ResponseWriter, r *http.Request) {
	serveHDRMobile(w, r, true)
}

// GetFileHDRJPEG streams a JPEG rendered from the merged HDR DNG for phone
// galleries that cannot import floating-point DNGs.
func (*Api) GetFileHDRJPEG(w http.ResponseWriter, r *http.Request) {
	serveHDRMobile(w, r, false)
}

func serveHDRMobile(w http.ResponseWriter, r *http.Request, wantTIFF bool) {
	group, base, ok := hdrDownloadTarget(w, r)
	if !ok {
		return
	}
	if globalHDR == nil {
		problem(w, r, http.StatusNotFound, "HDR service unavailable")
		return
	}
	if _, err := os.Stat(globalHDR.DNGPath(group.GroupId)); err != nil {
		problem(w, r, http.StatusNotFound, "Merged DNG is not ready yet")
		return
	}

	tiffPath, jpegPath, err := globalHDR.EnsureMobileExport(r.Context(), group.GroupId)
	if err != nil {
		log.Printf("hdr mobile export: %v", err)
		problem(w, r, http.StatusInternalServerError, "Unable to generate mobile HDR export")
		return
	}

	path := jpegPath
	contentType := "image/jpeg"
	name := base + "-HDR.jpg"
	if wantTIFF {
		path = tiffPath
		contentType = "image/tiff"
		name = base + "-HDR-16bit.tif"
	}
	if _, err := os.Stat(path); err != nil {
		problem(w, r, http.StatusNotFound, "Mobile HDR export is not ready")
		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", contentDisposition(name))
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeFile(w, r, path)
}

// GetFileSequence lists every frame in an HDR or continuous group so the UI
// can show and download individual frames without unstacking the gallery.
func (*Api) GetFileSequence(w http.ResponseWriter, r *http.Request) {
	group, _, ok := hdrDownloadTarget(w, r)
	if !ok {
		return
	}
	members := imageSource.GetBracketMembers(group.GroupId)
	items := make([]sequenceFrame, 0, len(members))
	for _, member := range members {
		info := imageSource.GetInfo(member.Id)
		items = append(items, sequenceFrame{
			Id:       int(member.Id),
			FileName: filepath.Base(member.Path),
			Width:    info.Width,
			Height:   info.Height,
			Index:    member.MemberIndex,
			EV:       member.EV,
		})
	}
	respond(w, r, http.StatusOK, struct {
		Items []sequenceFrame `json:"items"`
	}{
		Items: items,
	})
}

type sequenceFrame struct {
	Id       int     `json:"id"`
	FileName string  `json:"file_name"`
	Width    int     `json:"width,omitempty"`
	Height   int     `json:"height,omitempty"`
	Index    int     `json:"index"`
	EV       float64 `json:"ev"`
}

func hdrDownloadTarget(w http.ResponseWriter, r *http.Request) (image.BracketGroup, string, bool) {
	idValue := chi.URLParam(r, "id")
	id, err := strconv.ParseUint(idValue, 10, 32)
	if err != nil {
		problem(w, r, http.StatusBadRequest, "Invalid file id")
		return image.BracketGroup{}, "", false
	}

	group, ok := imageSource.GetBracketGroup(image.ImageId(id))
	if !ok || group.MemberCount < 2 {
		problem(w, r, http.StatusNotFound, "No HDR bracket set for this file")
		return image.BracketGroup{}, "", false
	}
	leaderPath, err := imageSource.GetImagePath(group.LeaderId)
	if err != nil {
		problem(w, r, http.StatusInternalServerError, "Unable to find bracket leader")
		return image.BracketGroup{}, "", false
	}
	base := strings.TrimSuffix(filepath.Base(leaderPath), filepath.Ext(leaderPath))
	return group, base, true
}
