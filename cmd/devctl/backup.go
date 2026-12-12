package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/yeixio/toskar-core/internal/backup"
	"github.com/yeixio/toskar-core/internal/config"
)

// Backups in the terminal (#1360): toskarctl backup shows the settings and
// the backups, backup now makes one, and restore puts one back while Toskar
// is stopped.

const backupUsage = `usage: toskarctl backup [list|now] [--output json]
  Shows the backup folder, schedule and backups; now makes one and waits
  for it. Set the folder, schedule and passphrase in Settings › History.`

const restoreUsage = `usage: toskarctl restore <file> [--data-dir dir]
  Puts a backup back while Toskar is stopped. What it replaces is moved to
  a pre-restore folder in the data folder. The passphrase is asked for, or
  read from TOSKAR_BACKUP_PASSPHRASE.`

type backupStatus struct {
	Folder        string     `json:"folder"`
	Schedule      string     `json:"schedule"`
	Keep          int        `json:"keep"`
	HasPassphrase bool       `json:"has_passphrase"`
	Running       bool       `json:"running"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
	Backups       []struct {
		Name      string    `json:"name"`
		Path      string    `json:"path"`
		Size      int64     `json:"size"`
		CreatedAt time.Time `json:"created_at"`
	} `json:"backups"`
}

func backupCommand(args []string, c daemonClient, out io.Writer, wait time.Duration) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	output := outputFlag(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil || len(positional) > 1 {
		return &exitError{code: 2, msg: backupUsage}
	}
	if err := checkOutput(*output); err != nil {
		return err
	}
	action := "list"
	if len(positional) == 1 {
		action = positional[0]
	}
	var st backupStatus
	switch action {
	case "list":
		if err := c.request(http.MethodGet, "/backup", nil, &st); err != nil {
			return &exitError{code: 1, msg: err.Error()}
		}
	case "now":
		if err := c.request(http.MethodPost, "/backup/run", nil, &st); err != nil {
			return &exitError{code: 1, msg: err.Error()}
		}
		started := time.Now()
		before := st.LastSuccessAt
		for st.Running {
			if time.Since(started) > wait {
				return &exitError{code: 1, msg: "the backup is still running; toskarctl backup shows when it is done"}
			}
			time.Sleep(time.Second)
			if err := c.request(http.MethodGet, "/backup", nil, &st); err != nil {
				return &exitError{code: 1, msg: err.Error()}
			}
		}
		if st.LastSuccessAt == nil || (before != nil && !st.LastSuccessAt.After(*before)) {
			msg := "the backup failed"
			if st.LastError != "" {
				msg += ": " + st.LastError
			}
			return &exitError{code: 1, msg: msg}
		}
	default:
		return &exitError{code: 2, msg: backupUsage}
	}
	if *output == "json" {
		return writeJSON(out, st)
	}
	fmt.Fprintf(out, "Folder:   %s\n", st.Folder)
	fmt.Fprintf(out, "Schedule: %s, keeping %d\n", st.Schedule, st.Keep)
	if !st.HasPassphrase {
		fmt.Fprintln(out, "No passphrase is set yet: set one in Settings › History › Backup.")
	}
	if st.LastError != "" {
		fmt.Fprintf(out, "Last error: %s\n", st.LastError)
	}
	if len(st.Backups) == 0 {
		fmt.Fprintln(out, "No backups yet.")
		return nil
	}
	if action == "now" {
		fmt.Fprintf(out, "Backed up to %s\n", st.Backups[0].Path)
		return nil
	}
	for _, b := range st.Backups {
		fmt.Fprintf(out, "%s  %s  %s\n", b.CreatedAt.Local().Format("2006-01-02 15:04"), humanBytes(b.Size), b.Path)
	}
	return nil
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

type restoreIO struct {
	in       io.Reader
	out      io.Writer
	prompt   io.Writer
	terminal bool
	readPass func() (string, error)
}

func restoreCommand(args []string, c daemonClient, rio restoreIO, now time.Time) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dataDir := fs.String("data-dir", "", "")
	positional, err := parseInterleaved(fs, args)
	if err != nil || len(positional) != 1 {
		return &exitError{code: 2, msg: restoreUsage}
	}
	file := positional[0]
	dir := *dataDir
	if dir == "" {
		dir = config.DefaultConfig().DataDir
	}
	// Restoring under a running Toskar would be overwritten by it.
	var nr *notRunningError
	if err := c.request(http.MethodGet, "/backup", nil, nil); !errors.As(err, &nr) {
		return &exitError{code: 1, msg: "Toskar is running on this computer. Quit it first, then run toskarctl restore again"}
	}
	pass := os.Getenv("TOSKAR_BACKUP_PASSPHRASE")
	if pass == "" {
		if !rio.terminal || rio.readPass == nil {
			return &exitError{code: 2, msg: "set TOSKAR_BACKUP_PASSPHRASE, or run restore in a terminal to be asked for it"}
		}
		fmt.Fprint(rio.prompt, "Backup passphrase: ")
		pass, err = rio.readPass()
		fmt.Fprintln(rio.prompt)
		if err != nil {
			return err
		}
	}
	m, aside, err := backup.Restore(file, strings.TrimRight(pass, "\r\n"), dir, now)
	if err != nil {
		return &exitError{code: 1, msg: err.Error()}
	}
	fmt.Fprintf(rio.out, "Restored the backup from %s (%d files) into %s.\n", m.CreatedAt.Local().Format("2006-01-02 15:04"), m.Files, dir)
	if aside != "" {
		fmt.Fprintf(rio.out, "What it replaced is in %s.\n", aside)
	}
	fmt.Fprintln(rio.out, "Start Toskar. Models weren't in the backup: download them again from Models.")
	return nil
}

func readBackupPassphrase() (string, error) {
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	return string(b), err
}
