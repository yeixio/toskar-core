package api

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// maxFolders is the most subfolders one listing shows.
const maxFolders = 500

func (s *Server) folderRoutes(api *mux.Router) {
	api.HandleFunc("/folders", s.handleListFolders).Methods(http.MethodGet, http.MethodOptions)
}

// handleListFolders lists the folders in a folder on this computer, for
// choosing one without typing its path, such as where backups go (#1581).
// Admin only: it shows the computer's folders, never their files. Hidden
// folders are left out; with no path, the home folder.
func (s *Server) handleListFolders(w http.ResponseWriter, r *http.Request) {
	dir := strings.TrimSpace(r.URL.Query().Get("path"))
	home, _ := os.UserHomeDir()
	if dir == "" {
		dir = home
	}
	if strings.HasPrefix(dir, "~") && home != "" {
		dir = filepath.Join(home, strings.TrimPrefix(dir, "~"))
	}
	if !filepath.IsAbs(dir) {
		writeErr(w, http.StatusBadRequest, "NOT_A_FOLDER", "There's no folder at that path on this computer. Use its full path.", nil)
		return
	}
	dir = filepath.Clean(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "NOT_A_FOLDER", "There's no folder at that path on this computer. Use its full path.", nil)
		return
	}
	out := contracts.FolderList{Path: dir, Home: home, Folders: []contracts.Folder{}}
	if parent := filepath.Dir(dir); parent != dir {
		out.Parent = parent
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(dir, name)
		isDir := e.IsDir()
		if !isDir && e.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(full); err == nil && info.IsDir() {
				isDir = true
			}
		}
		if !isDir {
			continue
		}
		out.Folders = append(out.Folders, contracts.Folder{Name: name, Path: full})
	}
	sort.Slice(out.Folders, func(i, j int) bool {
		return strings.ToLower(out.Folders[i].Name) < strings.ToLower(out.Folders[j].Name)
	})
	if len(out.Folders) > maxFolders {
		out.Folders, out.More = out.Folders[:maxFolders], true
	}
	writeJSON(w, http.StatusOK, out)
}
