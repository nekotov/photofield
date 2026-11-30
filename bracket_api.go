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
	if globalHDR == nil {
		problem(w, r, http.StatusNotFound, "HDR service unavailable")
		return
	}
	path := globalHDR.DNGPath(group.GroupId)
	if _, err := os.Stat(path); err != nil {
		problem(w, r, http.StatusNotFound, "Merged DNG is not ready yet")
		return
	}

	leaderPath, err := imageSource.GetImagePath(group.LeaderId)
	if err != nil {
		problem(w, r, http.StatusInternalServerError, "Unable to find bracket leader")
		return
	}
	base := strings.TrimSuffix(filepath.Base(leaderPath), filepath.Ext(leaderPath))
	w.Header().Set("Content-Type", "image/x-adobe-dng")
	w.Header().Set("Content-Disposition", contentDisposition(base+"-HDR.dng"))
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeFile(w, r, path)
}
