// Command foldstow is a self-hosted web file browser.
//
//	foldstow serve [--config foldstow.yaml] [--port 8080] [--address 0.0.0.0]
//	           [--data-dir ./data] [--source Name=/abs/path ...]
//	foldstow version
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/daprior/foldstow/internal/config"
	"github.com/daprior/foldstow/internal/server"
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "foldstow:", err)
		os.Exit(1)
	}
}

// sourceFlags collects repeatable --source values.
type sourceFlags []config.Source

func (s *sourceFlags) String() string { return fmt.Sprint(*s) }
func (s *sourceFlags) Set(v string) error {
	src, err := config.ParseSourceSpec(v)
	if err != nil {
		return err
	}
	*s = append(*s, src)
	return nil
}

func usage(w *os.File) {
	fmt.Fprintf(w, `Foldstow %s - a self-hosted web file browser

Usage:
  foldstow serve [flags]     start the server (default command)
  foldstow version           print the version
  foldstow help              show this help

Serve flags:
  --config PATH          YAML config file (env FOLDSTOW_CONFIG)
  --port N               listen port (env FOLDSTOW_PORT, default %d)
  --address ADDR         bind address (env FOLDSTOW_ADDRESS, default %s)
  --data-dir PATH        cache and state directory (env FOLDSTOW_DATA_DIR, default %s)
  --source Name=/path    directory to serve; repeatable, append ":ro" for read-only
                         (env FOLDSTOW_SOURCES="Name=/path;Other=/path2")

Authentication (config "auth:" section or environment):
  FOLDSTOW_AUTH_MODE         local (default, users in <data-dir>/foldstow.db) or none
  FOLDSTOW_ADMIN_USER        create this admin at start-up when there are no users yet
  FOLDSTOW_ADMIN_PASSWORD    its password (8-128 characters)
  FOLDSTOW_TRASH_DAYS        days to keep trashed items (default 30, 0 = forever)

Precedence: flags > environment > config file > defaults.
`, version, config.DefaultPort, config.DefaultAddress, config.DefaultDataDir)
}

func run(args []string, getenv func(string) string, stdout, stderr *os.File) error {
	cmd := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd = args[0]
		args = args[1:]
	}
	switch cmd {
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, "foldstow", version)
		return nil
	case "help", "-h", "--help":
		usage(stdout)
		return nil
	case "serve":
		return serve(args, getenv, stdout, stderr)
	default:
		usage(stderr)
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func serve(args []string, getenv func(string) string, stdout, stderr *os.File) error {
	fs := flag.NewFlagSet("foldstow serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { usage(stderr) }
	var (
		cfgPath = fs.String("config", "", "path to YAML config file")
		port    = fs.Int("port", 0, "listen port")
		address = fs.String("address", "", "bind address")
		dataDir = fs.String("data-dir", "", "data directory")
		srcs    sourceFlags
	)
	fs.Var(&srcs, "source", "Name=/abs/path (repeatable)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}

	// 1. defaults
	cfg := config.Default()

	// 2. config file (flag, then env)
	path := *cfgPath
	if path == "" {
		path = getenv("FOLDSTOW_CONFIG")
	}
	if path != "" {
		if err := config.LoadFile(path, cfg); err != nil {
			return fmt.Errorf("config %s: %w", path, err)
		}
	}

	// 3. environment
	envOv, err := config.FromEnv(getenv)
	if err != nil {
		return err
	}
	envOv.Apply(cfg)

	// 4. flags
	var flagOv config.Overrides
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "port":
			flagOv.Port = port
		case "address":
			flagOv.Address = address
		case "data-dir":
			flagOv.DataDir = dataDir
		}
	})
	if len(srcs) > 0 {
		flagOv.Sources = srcs
	}
	flagOv.Apply(cfg)

	// No sources: Docker default /files, else a friendly error.
	if len(cfg.Sources) == 0 {
		if info, err := os.Stat("/files"); err == nil && info.IsDir() {
			cfg.Sources = []config.Source{{Name: "Files", Path: "/files"}}
		} else {
			return errors.New(`no sources configured.

Tell Foldstow which folder(s) to serve, for example:

  foldstow serve --source Files=/path/to/folder
  foldstow serve --source Photos=/mnt/photos --source "Docs=/srv/docs:ro"

or set FOLDSTOW_SOURCES="Files=/path/to/folder", or list them under "sources:"
in a config file passed with --config. (In Docker, mount a volume at /files.)`)
		}
	}
	if err := cfg.Validate(); err != nil {
		return err
	}

	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	return server.Run(ctx, server.Options{Config: cfg, Version: version, Logger: logger, Out: stdout})
}
