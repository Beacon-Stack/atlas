// Command atlas runs Atlas, the Beacon library browser and maintenance app.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	beaconlog "github.com/beacon-stack/pulse/pkg/log"
	"github.com/beacon-stack/pulse/pkg/log/plugins/file"
	"github.com/beacon-stack/pulse/pkg/log/plugins/loki"
	"github.com/beacon-stack/pulse/pkg/metrics"

	"github.com/beacon-stack/atlas/internal/api"
	"github.com/beacon-stack/atlas/internal/api/middleware"
	v1 "github.com/beacon-stack/atlas/internal/api/v1"
	"github.com/beacon-stack/atlas/internal/api/ws"
	"github.com/beacon-stack/atlas/internal/appmetrics"
	"github.com/beacon-stack/atlas/internal/config"
	"github.com/beacon-stack/atlas/internal/core/cleanup"
	"github.com/beacon-stack/atlas/internal/core/duplicates"
	"github.com/beacon-stack/atlas/internal/core/mediaprobe"
	"github.com/beacon-stack/atlas/internal/core/naming"
	"github.com/beacon-stack/atlas/internal/core/ownership"
	"github.com/beacon-stack/atlas/internal/core/removal"
	"github.com/beacon-stack/atlas/internal/core/scan"
	"github.com/beacon-stack/atlas/internal/core/sources"
	"github.com/beacon-stack/atlas/internal/db"
	"github.com/beacon-stack/atlas/internal/events"
	"github.com/beacon-stack/atlas/internal/pulse"
	"github.com/beacon-stack/atlas/internal/version"
	"github.com/beacon-stack/atlas/web"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfgFile := flag.String("config", "", "path to config file")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("%s %s (built %s, %s)\n", version.AppName, version.Version, version.BuildTime, version.GoVersion())
		return nil
	}

	startTime := time.Now()

	// ── Config ────────────────────────────────────────────────────────────
	cfg, err := config.Load(*cfgFile)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	// ── Logger ────────────────────────────────────────────────────────────
	// Shared module from pulse/pkg/log: stdout JSON, a ring buffer behind
	// /api/v1/system/logs, and opt-in sinks (Loki, file) via env vars.
	logger, logSystem := beaconlog.New(beaconlog.Config{
		Service: version.AppName,
		Level:   cfg.Log.Level,
		Format:  cfg.Log.Format,
	})
	// What /metrics serves. The logger is wrapped first, so every line
	// written from here on is counted by level.
	appMetrics := metrics.New(metrics.Options{App: version.AppName, Version: version.Version, BuildTime: version.BuildTime})
	logger = appMetrics.WrapLogger(logger)
	slog.SetDefault(logger)
	defer logSystem.Close(context.Background())
	addLogSinks(logger, logSystem)

	// ── API key ───────────────────────────────────────────────────────────
	generated, err := config.EnsureAPIKey(cfg)
	if err != nil {
		return fmt.Errorf("ensuring API key: %w", err)
	}
	if generated {
		if path, persistErr := config.WriteConfigKey(cfg.ConfigFile, "auth.api_key", cfg.Auth.APIKey.Value()); persistErr != nil {
			// Printed to stderr, not the structured log, so the key
			// does not end up in the log ring buffer or a log sink.
			fmt.Fprintf(os.Stderr, "\n  !! API key generated but could not be saved to disk.\n"+
				"  !! It will change on the next restart.\n"+
				"  !!\n"+
				"  !!   API key: %s\n"+
				"  !!\n"+
				"  !! Mount a writable volume at /config (Docker) or make\n"+
				"  !! ~/.config/%s/ writable.\n\n",
				cfg.Auth.APIKey.Value(), version.AppName)
			logger.Warn("API key generated but could not be saved; it will change on the next restart", "error", persistErr)
		} else {
			cfg.ConfigFile = path
			logger.Info("API key generated and saved to the config file", "path", path)
		}
	}

	// ── Auth settings ─────────────────────────────────────────────────────
	authRequired, err := middleware.ParseAuthRequired(cfg.Auth.Required)
	if err != nil {
		return fmt.Errorf("invalid auth setting (config.yaml or ATLAS_AUTH_REQUIRED): %w", err)
	}
	cfg.Auth.Required = authRequired
	authNetwork, err := middleware.ParseNetworkTrust(cfg.Server.TrustedProxies, cfg.Server.AllowedHosts)
	if err != nil {
		return fmt.Errorf("invalid server setting (config.yaml or ATLAS_SERVER_*): %w", err)
	}
	switch {
	case cfg.Auth.Required == middleware.AuthEnabled && (cfg.Auth.Username == "" || cfg.Auth.PasswordHash.IsEmpty()):
		logger.Warn("auth.required is \"enabled\" but no username/password is set; local addresses are allowed in without a login so you are not locked out",
			"hint", "set a login in Settings")
	case cfg.Auth.Required == middleware.AuthEnabled:
		logger.Info("authentication required for every address")
	default:
		logger.Info("authentication disabled for local addresses: browsers on your network open the UI without logging in")
	}

	// ── ffprobe ───────────────────────────────────────────────────────────
	ffprobePath := resolveFFprobe(cfg.Media.FFprobePath)
	if ffprobePath == "" {
		logger.Warn("ffprobe not found; files will be listed but not probed for streams",
			"hint", "install ffmpeg or set ATLAS_MEDIA_FFPROBE_PATH")
	}

	logger.Info(version.DisplayName+" starting",
		"version", version.Version,
		"build_time", version.BuildTime,
		"go", version.GoVersion(),
		"port", cfg.Server.Port,
		"db_path", cfg.Database.Path,
		"config_file", cfg.ConfigFile,
		"media_roots", cfg.Media.Roots,
		"media_exclude", cfg.Media.Exclude,
		"ffprobe", ffprobePath,
	)
	if len(cfg.Media.Roots) == 0 {
		logger.Warn("no media roots configured; Atlas has no folder it may scan",
			"hint", "set ATLAS_MEDIA_ROOTS to your library folder, e.g. /data")
	}

	// ── Database ──────────────────────────────────────────────────────────
	if err := os.MkdirAll(filepath.Dir(cfg.Database.Path), 0o700); err != nil {
		return fmt.Errorf("creating database directory: %w", err)
	}
	database, err := db.Open(cfg.Database)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer database.Close()
	if err := db.Migrate(database.SQL); err != nil {
		return fmt.Errorf("running migrations: %w", err)
	}
	logger.Info("database ready", "path", cfg.Database.Path)

	// ── Event bus + WebSocket hub ─────────────────────────────────────────
	// Nothing publishes yet; the scanner will.
	bus := events.New(logger)
	wsHub := ws.NewHub(logger)
	bus.Subscribe(wsHub.HandleEvent)

	// ── Pulse ─────────────────────────────────────────────────────────────
	// Registration runs in the background (it retries for about two
	// minutes when Pulse is down) so the HTTP server below is already
	// answering /health when Pulse probes it.
	pulseMgr := pulse.Start(cfg.Pulse, cfg.Server.Host, cfg.Server.Port, cfg.Auth.APIKey.Value(), logger)
	defer pulseMgr.Close()
	// Finds the apps through Pulse, and counts what they are asked.
	apps := appmetrics.NewCalls(appMetrics.Registerer(), pulseMgr)

	// ── Libraries ─────────────────────────────────────────────────────────
	// Finds Pilot and Prism through Pulse and reads their libraries, once
	// registration has finished and then every 15 minutes.
	checker := sources.Checker{Roots: cfg.Media.Roots, Exclude: cfg.Media.Exclude, Timeout: 30 * time.Second}
	libraryClient := sources.NewOwnerClient(nil)
	libraryClient.SetTransport(apps.Transport(appmetrics.PurposeLibraries))
	sourceSvc := sources.New(database.SQL, apps, libraryClient, checker, logger)
	syncCtx, stopSync := context.WithCancel(context.Background())
	// The heartbeats to Pulse are counted once there is a connection.
	go func() {
		select {
		case <-pulseMgr.Connected():
			if integ := pulseMgr.Integration(); integ != nil {
				integ.Client.Instrument(appMetrics.Registerer())
			}
		case <-syncCtx.Done():
		}
	}()
	syncDone := make(chan struct{})
	go func() {
		defer close(syncDone)
		sourceSvc.Run(syncCtx, pulseMgr.Done(), 15*time.Minute)
	}()
	// Stop the loop before the database closes (defers run in reverse).
	defer func() {
		stopSync()
		<-syncDone
	}()

	// ── File scan ─────────────────────────────────────────────────────────
	// Reads every library folder once the libraries are known, then on a
	// schedule. It only reads the disk.
	scanner := scan.New(database.SQL, checker, cfg.Scan.StallTimeout, logger)
	scanner.Instrument(appMetrics.Registerer())
	scanner.SetProber(mediaprobe.New(ffprobePath, time.Minute), cfg.Scan.ProbeWorkers)
	// After each listing, ask Pilot and Prism which of the files they track.
	// Then work out which files are the same title.
	fileClient := ownership.NewClient(nil)
	fileClient.SetTransport(apps.Transport(appmetrics.PurposeFiles))
	owners := ownership.New(database.SQL, apps, fileClient, logger)
	// And what each would rename: a dry run of the app's own rename,
	// which changes no file.
	nameClient := naming.NewClient(nil)
	nameClient.SetTransport(apps.Transport(appmetrics.PurposeNames))
	names := naming.New(database.SQL, apps, nameClient, logger)
	names.Instrument(appMetrics.Registerer())
	// An app that was asked to rename has changed the disk: look again.
	names.SetAfterRename(scanner.Wake)
	// The clutter beside a title, which its app removes on request.
	cleanupClient := cleanup.NewClient(nil)
	cleanupClient.SetTransport(apps.Transport(appmetrics.PurposeCleanup))
	clutter := cleanup.New(database.SQL, apps, cleanupClient, logger)
	clutter.Instrument(appMetrics.Registerer())
	clutter.SetAfterRemove(scanner.Wake)
	scanner.SetAfterWalk(func(ctx context.Context) {
		owners.Sync(ctx)
		names.Refresh(ctx)
		if _, err := duplicates.RefreshKeys(ctx, database.SQL); err != nil && ctx.Err() == nil {
			logger.Warn("could not work out title keys", "error", err)
		}
	})
	scanCtx, stopScan := context.WithCancel(context.Background())
	scanDone := make(chan struct{})
	go func() {
		defer close(scanDone)
		scanner.Run(scanCtx, sourceSvc.FirstSync(), cfg.Scan.Interval)
	}()
	defer func() {
		stopScan()
		<-scanDone
	}()

	// ── Pulse answering late ──────────────────────────────────────────────
	// When the first registration fails, the first sync and scan find no
	// libraries. Once Pulse does answer, read them and scan at once
	// instead of waiting for the next scheduled runs.
	lateDone := make(chan struct{})
	go func() {
		defer close(lateDone)
		select {
		case <-pulseMgr.Done():
		case <-syncCtx.Done():
			return
		}
		if pulseMgr.Status().State != pulse.StateFailed {
			return
		}
		select {
		case <-pulseMgr.Connected():
			logger.Info("pulse is reachable now; reading the libraries")
			if _, err := sourceSvc.Sync(syncCtx); err == nil {
				scanner.Wake()
			}
		case <-syncCtx.Done():
		}
	}()
	// At shutdown this runs before the defers above it: end the sync it
	// may be in and wait for it, so the database is still open.
	defer func() {
		stopSync()
		<-lateDone
	}()

	// Asks Prism or Pilot to review a file; removes nothing itself.
	removals := removal.New(database.SQL, apps, nil, logger)
	removals.SetTransport(apps.Transport(appmetrics.PurposeRemoval))
	removals.Instrument(appMetrics.Registerer())

	// ── Metrics ───────────────────────────────────────────────────────────
	appMetrics.DB(database.SQL, "main")
	appmetrics.Register(appMetrics, appmetrics.Deps{
		DB:           database.SQL,
		Scanner:      scanner,
		ScanInterval: cfg.Scan.Interval,
		FFprobe:      ffprobePath != "",
		LastSync:     sourceSvc.Last,
		PulseStatus:  pulseMgr.Status,
		WSClients:    wsHub.Clients,
	})

	// ── HTTP server ───────────────────────────────────────────────────────
	router := api.NewRouter(api.RouterConfig{
		Auth: cfg.Auth.APIKey,
		AuthSettings: middleware.AuthSettings{
			Required:     cfg.Auth.Required,
			Username:     cfg.Auth.Username,
			PasswordHash: cfg.Auth.PasswordHash.Value(),
		},
		AuthNetwork: authNetwork,
		Logger:      logger,
		StartTime:   startTime,
		DBPath:      cfg.Database.Path,
		ConfigFile:  cfg.ConfigFile,
		MediaRoots:  cfg.Media.Roots,
		FFprobePath: ffprobePath,
		WSHub:       wsHub,
		PulseStatus: pulseMgr.Status,
		Sources:     &v1.SourcesDeps{Sources: sourceSvc, PulseEnabled: func() bool { return cfg.Pulse.URL != "" }, Scanner: scanner, DB: database.SQL},
		Files:       &v1.FilesDeps{DB: database.SQL, Scanner: scanner},
		Metrics:     appMetrics,
		Removal:     removals,
		Names:       names,
		Cleanup:     clutter,
		LogSystem:   logSystem,
		DockerLogs:  beaconlog.NewDockerLogsReader(),
		Static:      web.ServeStatic(),
	})

	addr := net.JoinHostPort(cfg.Server.Host, strconv.Itoa(cfg.Server.Port))
	srv := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		logger.Info("HTTP server listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	// ── Wait for shutdown ─────────────────────────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-serveErr:
		return fmt.Errorf("HTTP server: %w", err)
	case sig := <-quit:
		logger.Info("shutting down", "signal", sig.String())
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		logger.Error("server shutdown error", "error", err)
	}

	logger.Info(version.DisplayName + " stopped")
	return nil
}

// addLogSinks attaches the optional Loki and file log sinks shared by all
// Beacon apps (BEACON_LOG_* environment variables).
func addLogSinks(logger *slog.Logger, logSystem *beaconlog.System) {
	if url := os.Getenv("BEACON_LOG_LOKI_URL"); url != "" {
		p, err := loki.New(loki.Config{
			Service:   version.AppName,
			URL:       url,
			TenantID:  os.Getenv("BEACON_LOG_LOKI_TENANT"),
			BasicUser: os.Getenv("BEACON_LOG_LOKI_USER"),
			BasicPass: os.Getenv("BEACON_LOG_LOKI_PASS"),
		})
		if err != nil {
			logger.Warn("loki log sink disabled", "error", err)
		} else {
			logSystem.Add(p)
			logger.Info("log sink: loki", "url", url)
		}
	}
	if path := os.Getenv("BEACON_LOG_FILE_PATH"); path != "" {
		p, err := file.New(file.Config{Path: path})
		if err != nil {
			logger.Warn("file log sink disabled", "error", err)
		} else {
			logSystem.Add(p)
			logger.Info("log sink: file", "path", path)
		}
	}
}

// resolveFFprobe returns the ffprobe binary to use, or "" when none is
// found. An empty configured path searches $PATH.
func resolveFFprobe(configured string) string {
	name := configured
	if name == "" {
		name = "ffprobe"
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}
