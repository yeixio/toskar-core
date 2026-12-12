package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/gorilla/mux"

	"github.com/yeixio/toskar-core/internal/auth"
)

// Backups protect everything Toskar holds that can't be downloaded again
// (#1360). Every route needs the Admin role: a backup holds every person's
// chats and the secrets folder.
type Backups interface {
	Backup(ctx context.Context) (BackupStatus, error)
	SetBackup(ctx context.Context, in BackupInput) (BackupStatus, error)
	RunBackup(ctx context.Context) (BackupStatus, error)
}

// BackupStatus is the backup settings, the last result, and the backups in
// the folder.
type BackupStatus struct {
	Folder        string `json:"folder"`
	DefaultFolder string `json:"default_folder"`
	// Schedule is off, daily or weekly.
	Schedule string `json:"schedule"`
	// Keep is how many backups stay in the folder.
	Keep int `json:"keep"`
	// HasPassphrase reports a stored passphrase, never its value.
	HasPassphrase bool         `json:"has_passphrase"`
	Running       bool         `json:"running"`
	LastSuccessAt *time.Time   `json:"last_success_at,omitempty"`
	LastError     string       `json:"last_error,omitempty"`
	LastErrorAt   *time.Time   `json:"last_error_at,omitempty"`
	NextAt        *time.Time   `json:"next_at,omitempty"`
	Backups       []BackupFile `json:"backups"`
}

// BackupFile is one backup in the folder.
type BackupFile struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

// BackupInput changes the settings. An empty Passphrase keeps the stored one.
type BackupInput struct {
	Folder     string `json:"folder"`
	Schedule   string `json:"schedule"`
	Keep       int    `json:"keep"`
	Passphrase string `json:"passphrase,omitempty"`
}

// BindBackups attaches the backup routes.
func (s *Server) BindBackups(b Backups) { s.backups = b }

func (s *Server) backupRoutes(api *mux.Router) {
	h := func(f http.HandlerFunc) http.HandlerFunc {
		return s.atLeast(auth.RoleAdmin, func(w http.ResponseWriter, r *http.Request) {
			if s.backups == nil {
				writeErr(w, http.StatusNotImplemented, "NOT_IMPLEMENTED", "Backups are not available.", nil)
				return
			}
			f(w, r)
		})
	}
	api.HandleFunc("/backup", h(s.handleGetBackup)).Methods(http.MethodGet)
	api.HandleFunc("/backup", h(s.handlePutBackup)).Methods(http.MethodPut)
	api.HandleFunc("/backup/run", h(s.handleRunBackup)).Methods(http.MethodPost)
}

func (s *Server) handleGetBackup(w http.ResponseWriter, r *http.Request) {
	out, err := s.backups.Backup(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusInternalServerError, "INTERNAL_ERROR", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutBackup(w http.ResponseWriter, r *http.Request) {
	var in BackupInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "BAD_REQUEST", "The body must be {\"folder\", \"schedule\", \"keep\", \"passphrase\"}.", nil)
		return
	}
	out, err := s.backups.SetBackup(r.Context(), in)
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRunBackup(w http.ResponseWriter, r *http.Request) {
	out, err := s.backups.RunBackup(r.Context())
	if err != nil {
		writeErrFrom(w, http.StatusBadRequest, "BAD_REQUEST", err)
		return
	}
	writeJSON(w, http.StatusAccepted, out)
}
