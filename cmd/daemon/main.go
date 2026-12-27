package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/yeixio/toskar-core/internal/app"
	"github.com/yeixio/toskar-core/internal/config"
	"github.com/yeixio/toskar-core/internal/crashes"
	"github.com/yeixio/toskar-core/internal/instances"
	"github.com/yeixio/toskar-core/internal/ocr"
	"github.com/yeixio/toskar-core/internal/plugbox"
	"github.com/yeixio/toskar-core/internal/pyenv"
	"github.com/yeixio/toskar-core/internal/runtimes/mlx"
	"github.com/yeixio/toskar-core/internal/training"
	"github.com/yeixio/toskar-core/internal/version"
)

func main() {
	plugbox.Bridge()
	if code, forwarded := forwardToCtl(os.Args[1:]); forwarded {
		os.Exit(code)
	}
	dataDir := flag.String("data-dir", "", "application data directory")
	showVersion := flag.Bool("version", false, "print version, license, and corresponding source")
	pythonEnvs := flag.Bool("python-envs", false, "print the Python environments to bundle with a sandboxed app, as JSON")
	flag.Parse()

	if *showVersion {
		fmt.Print(version.CurrentOffer().Text())
		os.Exit(0)
	}
	if *pythonEnvs {
		printPythonEnvs()
		os.Exit(0)
	}

	if *dataDir == "" {
		*dataDir = config.DefaultDataDir()
	}
	// Tools run in their own working directories (speech runs Python from a
	// job folder), so a relative --data-dir would point somewhere else there.
	if abs, err := filepath.Abs(*dataDir); err == nil {
		*dataDir = abs
	}

	logger, logCloser, err := setupLogger(*dataDir)
	if err != nil {
		slog.Error("failed to open log file", "error", err)
		logger = slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	}
	if logCloser != nil {
		defer logCloser.Close()
	}

	// Notice a crash of the run before, and leave a trace of one here (#1661).
	watch, err := crashes.Start(filepath.Join(*dataDir, "logs"), version.CurrentOffer().Version)
	if err != nil {
		logger.Warn("can't watch for crashes", "error", err)
	}

	application, err := app.New(app.Options{DataDir: *dataDir, Logger: logger, Instances: instances.Default(), Crashes: watch})
	if err != nil {
		watch.End() // the log says why
		logger.Error("failed to initialize", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err = application.Start(ctx)
	watch.End()
	if err != nil {
		if errors.Is(err, app.ErrRestart) {
			// Such as to finish restoring a backup (#1581).
			logger.Info("starting again")
			if logCloser != nil {
				logCloser.Close()
			}
			if err := startAgain(); err != nil {
				slog.Error("could not start again", "error", err)
				os.Exit(1)
			}
			os.Exit(0)
		}
		logger.Error("daemon exited with error", "error", err)
		os.Exit(1)
	}
}

func setupLogger(dataDir string) (*slog.Logger, io.Closer, error) {
	logsDir := filepath.Join(dataDir, "logs")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		return nil, nil, err
	}
	logPath := filepath.Join(logsDir, "daemon.log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, nil, err
	}
	w := io.MultiWriter(os.Stdout, f)
	logger := slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo}))
	return logger, f, nil
}

// printPythonEnvs describes each managed Python environment for packagers.
// A sandboxed app (the Mac App Store build) cannot install them, so it ships
// them signed in a "python" folder beside the daemon: python/<name>/ with
// the interpreter, the packages, and a ".toskar-requirements" file whose
// content is "marker" exactly (see docs/runtimes.md).
func printPythonEnvs() {
	type env struct {
		Name         string   `json:"name"`
		Use          string   `json:"use"`
		Python       string   `json:"python"`
		Requirements []string `json:"requirements"`
		InstallArgs  []string `json:"install_args,omitempty"`
		NoDeps       bool     `json:"no_deps,omitempty"`
		Marker       string   `json:"marker"`
	}
	var out []env
	for _, e := range []struct {
		use  string
		spec pyenv.Spec
	}{
		{"Training on Apple Silicon (MLX)", training.MLX{}.Environment()},
		{"Training on NVIDIA GPUs (PyTorch)", training.PEFT{}.Environment()},
		{"Text recognition for scanned PDFs", ocr.Spec()},
		{"Models in the MLX format on Apple Silicon", mlx.Spec()},
	} {
		out = append(out, env{Name: e.spec.Name, Use: e.use, Python: pyenv.PythonVersion, Requirements: e.spec.Requirements,
			InstallArgs: e.spec.InstallArgs, NoDeps: e.spec.Pinned, Marker: pyenv.RequirementsKey(e.spec)})
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}
