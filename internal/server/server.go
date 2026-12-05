// Package server wires configuration, sources, the API and the web UI into
// one http.Server with graceful shutdown.
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"path/filepath"

	"github.com/daprior/foldstow/internal/api"
	"github.com/daprior/foldstow/internal/auth"
	"github.com/daprior/foldstow/internal/config"
	"github.com/daprior/foldstow/internal/preview"
	"github.com/daprior/foldstow/internal/source"
	"github.com/daprior/foldstow/internal/trash"
	"github.com/daprior/foldstow/internal/webui"
)

// Options configure Run.
type Options struct {
	Config  *config.Config
	Version string
	Logger  *slog.Logger
	// Out receives the human-friendly startup banner (default os.Stdout).
	Out io.Writer
}

// BuildSources turns config sources into validated *source.Source values.
func BuildSources(cfgs []config.Source) ([]*source.Source, error) {
	config.AssignIDs(cfgs)
	out := make([]*source.Source, 0, len(cfgs))
	for _, c := range cfgs {
		s, err := source.New(c.ID, c.Name, c.Path, c.ReadOnly)
		if err != nil {
			return nil, err
		}
		s.HasPreview = preview.Supported
		out = append(out, s)
	}
	return out, nil
}

// App is the assembled HTTP handler plus the resources behind it.
type App struct {
	Handler http.Handler
	Auth    *auth.Authenticator
	API     *api.Handler
	store   *auth.Store
}

// Close releases the user database.
func (a *App) Close() error {
	if a.store != nil {
		return a.store.Close()
	}
	return nil
}

// DBPath returns where the user database lives for a data dir.
func DBPath(dataDir string) string { return filepath.Join(dataDir, "foldstow.db") }

// tightenDataDir makes the data directory private (0700) and the database
// files owner-only (0600), on every start so upgraded installs are fixed too.
func tightenDataDir(dataDir string, log *slog.Logger) {
	if err := os.Chmod(dataDir, 0o700); err != nil {
		log.Warn("data dir permissions", "err", err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		p := DBPath(dataDir) + suffix
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if err := os.Chmod(p, 0o600); err != nil {
			log.Warn("database file permissions", "file", filepath.Base(p), "err", err)
		}
	}
}

// NewApp builds the full HTTP handler (API + UI) for cfg, opening the user
// database unless auth.mode is none, and bootstrapping the configured admin
// when the database has no users.
func NewApp(ctx context.Context, cfg *config.Config, sources []*source.Source, version string, log *slog.Logger) (*App, error) {
	gen, err := preview.New(cfg.Server.DataDir)
	if err != nil {
		return nil, err
	}
	app := &App{}
	// The database is always opened: share links live there even when
	// authentication is off.
	store, err := auth.Open(DBPath(cfg.Server.DataDir))
	if err != nil {
		return nil, fmt.Errorf("open user database: %w", err)
	}
	app.store = store
	tightenDataDir(cfg.Server.DataDir, log)
	secret, err := auth.LoadOrCreateSecret(filepath.Join(cfg.Server.DataDir, "secret"))
	if err != nil {
		store.Close()
		return nil, fmt.Errorf("server secret: %w", err)
	}
	authn := auth.None()
	if cfg.Auth.Mode != config.AuthNone {
		authn = &auth.Authenticator{
			Store:      store,
			Mode:       config.AuthLocal,
			SessionTTL: time.Duration(cfg.Auth.SessionDays) * 24 * time.Hour,
			Logger:     log,
		}
		if err := authn.Bootstrap(ctx, cfg.Auth.Admin.Username, cfg.Auth.Admin.Password); err != nil {
			store.Close()
			return nil, fmt.Errorf("bootstrap admin: %w", err)
		}
		if err := store.PurgeExpired(ctx); err != nil {
			log.Warn("purge expired sessions", "err", err)
		}
	}
	app.Auth = authn
	apiHandler := api.New(api.Deps{
		Sources:          sources,
		Preview:          gen,
		Version:          version,
		Logger:           log,
		Auth:             authn,
		Store:            store,
		Secret:           secret,
		TrashEnabled:     cfg.Trash.TrashEnabled(),
		TrashDays:        cfg.Trash.TrashRetentionDays(),
		TrustedProxies:   cfg.Server.TrustedProxies,
		AllowPublicSetup: cfg.Auth.AllowPublicSetup,
	})
	ui := webui.Handler()

	mux := http.NewServeMux()
	mux.Handle("/api/", apiHandler)
	mux.Handle("/", ui)

	var h http.Handler = securityHeaders(mux, webui.ContentSecurityPolicy())
	if base := cfg.Server.BaseURL; base != "" {
		inner := h
		h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == base {
				http.Redirect(w, r, base+"/", http.StatusMovedPermanently)
				return
			}
			if !strings.HasPrefix(r.URL.Path, base+"/") {
				http.NotFound(w, r)
				return
			}
			http.StripPrefix(base, inner).ServeHTTP(w, r)
		})
	}
	app.Handler = h
	app.API = apiHandler
	return app, nil
}

// RunMaintenance runs the hourly housekeeping (trash purge and upload
// cleanup) once now and then every interval until ctx ends.
func (a *App) RunMaintenance(ctx context.Context, cfg *config.Config, sources []*source.Source, interval time.Duration, log *slog.Logger) {
	retention := time.Duration(cfg.Trash.TrashRetentionDays()) * 24 * time.Hour
	run := func(orphanAge time.Duration) {
		if cfg.Trash.TrashEnabled() && retention > 0 {
			trash.PurgeAll(sources, time.Now().Add(-retention), log)
		}
		a.API.CleanupUploads(time.Now(), orphanAge)
	}
	run(0) // start-up: orphaned parts of any age
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run(time.Hour)
		}
	}
}

// Run starts the server and blocks until ctx is cancelled or the listener
// fails. On cancellation it shuts down gracefully (10 s grace period).
func Run(ctx context.Context, opts Options) error {
	cfg := opts.Config
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.Server.DataDir, 0o700); err != nil {
		return fmt.Errorf("create data dir %s: %w", cfg.Server.DataDir, err)
	}
	sources, err := BuildSources(cfg.Sources)
	if err != nil {
		return err
	}
	app, err := NewApp(ctx, cfg, sources, opts.Version, log)
	if err != nil {
		return err
	}
	defer app.Close()
	handler := app.Handler

	addr := net.JoinHostPort(cfg.Server.Address, strconv.Itoa(cfg.Server.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	printBanner(out, cfg, sources, opts.Version, ln.Addr())

	// Hourly housekeeping (trash purge, upload cleanup); runs once now too.
	go app.RunMaintenance(ctx, cfg, sources, time.Hour, log)
	if app.Auth.Enabled() {
		if setup, _ := app.Auth.Store.SetupRequired(ctx); setup {
			fmt.Fprintln(out, "  No users yet: open the URL above to create the first admin (or set FOLDSTOW_ADMIN_USER / FOLDSTOW_ADMIN_PASSWORD).")
			if cfg.Auth.AllowPublicSetup {
				fmt.Fprintln(out, "  WARNING: auth.allowPublicSetup is on: anyone who reaches this port can claim the instance.")
			} else {
				fmt.Fprintln(out, "  Setup is only accepted from localhost and private networks (10/8, 172.16/12, 192.168/16, 100.64/10, fc00::/7).")
			}
		}
	} else {
		fmt.Fprintln(out, "  Authentication is OFF (auth.mode: none): everyone has full access.")
	}

	errCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		srv.Close()
		return fmt.Errorf("shutdown: %w", err)
	}
	fmt.Fprintln(out, "Foldstow stopped. Bye!")
	return nil
}

func printBanner(out io.Writer, cfg *config.Config, sources []*source.Source, version string, addr net.Addr) {
	port := cfg.Server.Port
	if tcp, ok := addr.(*net.TCPAddr); ok {
		port = tcp.Port
	}
	base := cfg.Server.BaseURL
	fmt.Fprintf(out, "Foldstow %s\n", version)
	for _, u := range urls(cfg.Server.Address, port, base) {
		fmt.Fprintf(out, "  → %s\n", u)
	}
	fmt.Fprintf(out, "  data dir: %s\n", cfg.Server.DataDir)
	fmt.Fprintf(out, "  auth:     %s\n", cfg.Auth.Mode)
	if cfg.Trash.TrashEnabled() {
		fmt.Fprintf(out, "  trash:    on, %d days retention\n", cfg.Trash.TrashRetentionDays())
	} else {
		fmt.Fprintln(out, "  trash:    off (deletes are permanent)")
	}
	fmt.Fprintln(out, "  sources:")
	for _, s := range sources {
		ro := ""
		if s.ReadOnly {
			ro = " (read-only)"
		}
		fmt.Fprintf(out, "    %-12s %s%s  [id=%s]\n", s.Name, s.Root, ro, s.ID)
	}
	fmt.Fprintln(out, "Press Ctrl+C to stop.")
}

// urls lists human-friendly URLs for the bind address.
func urls(address string, port int, base string) []string {
	ip := net.ParseIP(address)
	unspecified := address == "" || (ip != nil && ip.IsUnspecified())
	if !unspecified {
		host := address
		if ip != nil && ip.To4() == nil {
			host = "[" + address + "]"
		}
		return []string{fmt.Sprintf("http://%s:%d%s", host, port, base)}
	}
	out := []string{fmt.Sprintf("http://localhost:%d%s", port, base)}
	ifaces, err := net.InterfaceAddrs()
	if err != nil {
		return out
	}
	for _, a := range ifaces {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.IsLoopback() || ipn.IP.To4() == nil {
			continue
		}
		out = append(out, fmt.Sprintf("http://%s:%d%s", ipn.IP, port, base))
		if len(out) >= 3 {
			break
		}
	}
	return out
}
