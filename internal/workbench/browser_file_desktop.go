package workbench

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"

	"github.com/Lee-xeo/Claude-Cage/internal/desktopclient"
)

func (s *Server) savedBrowserDownloads(w http.ResponseWriter, r *http.Request) {
	serveSavedDownloads(w, s.profile)
}

func serveSavedDownloads(w http.ResponseWriter, profile string) {
	entries, err := os.ReadDir(filepath.Join(profile, "browser-downloads"))
	if err != nil && !os.IsNotExist(err) {
		http.Error(w, "无法读取已保存的位置", 500)
		return
	}
	records := []desktopclient.SavedDownload{}
	for _, entry := range entries {
		name := entry.Name()
		if len(name) != 41 {
			continue
		}
		if saved, err := desktopclient.ReadSavedDownload(profile, name[:36]); err == nil {
			records = append(records, saved)
		}
	}
	sort.Slice(records, func(i, j int) bool { return records[i].SavedAt.After(records[j].SavedAt) })
	if len(records) > 100 {
		records = records[:100]
	}
	jsonReply(w, records)
}
