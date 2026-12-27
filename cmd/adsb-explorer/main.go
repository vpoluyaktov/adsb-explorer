// Command adsb-explorer serves a web UI for locally received aircraft.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"adsb-explorer/internal/airspace"
	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/config"
	"adsb-explorer/internal/decoder"
	"adsb-explorer/internal/feed"
	"adsb-explorer/internal/health"
	"adsb-explorer/internal/history"
	"adsb-explorer/internal/lookup"
	"adsb-explorer/internal/modes"
	"adsb-explorer/internal/online"
	"adsb-explorer/internal/rawfeed"
	"adsb-explorer/internal/server"
	"adsb-explorer/internal/weather"
	"adsb-explorer/web"
)

// shutdownTimeout bounds closing connections; the history flush has no limit.
const shutdownTimeout = 5 * time.Second

// Replaced in tests, so that they never run a real decoder or download.
var (
	decoderExecutable = decoder.DefaultExecutable
	mapService        = airspace.BaseURL
	onlineService     = online.BaseURL
	weatherFile       = weather.FileURL
	// Empty means the real addresses of OpenSky.
	openSkyAuth, openSkyAPI string
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", config.DefaultPath, "path to the JSON config file")
	reset := flag.Bool("reset-password", false, "give the admin account a new password and exit")
	healthcheck := flag.Bool("healthcheck", false, "check that the running instance is up and exit")
	fetchMaps := flag.Bool("fetch-maps", false, "download the FAA airspace maps of the whole country and exit")
	repair := flag.String("repair-altitudes", "", "recalculate the altitudes of these flights (ids, comma-separated) and exit; the app must be stopped")
	flag.Parse()
	if flag.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flag.Arg(0))
	}

	explicit, repairing := false, false
	flag.Visit(func(f *flag.Flag) {
		explicit = explicit || f.Name == "config"
		repairing = repairing || f.Name == "repair-altitudes"
	})
	cfg, err := config.Load(*configPath, explicit)
	if err != nil {
		return err
	}
	if err := cfg.ApplyEnv(os.Getenv); err != nil {
		return err
	}

	if *healthcheck {
		return health.Check(context.Background(), cfg.Listen)
	}
	if err := checkDataDir(cfg); err != nil {
		return err
	}

	if *reset {
		path, err := auth.ResetPassword(cfg.DataDir, auth.Options{})
		if err != nil {
			return fmt.Errorf("reset password: %w", dataDirError(cfg, err))
		}
		slog.Info("generated new admin password; restart the service to apply it", "file", path)
		return nil
	}

	if repairing {
		return repairAltitudes(cfg, *repair)
	}

	if *fetchMaps {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := (airspace.Fetcher{BaseURL: mapService}).Fetch(ctx, cfg.DataDir); err != nil {
			return fmt.Errorf("fetch maps, keeping any earlier file: %w", dataDirError(cfg, err))
		}
		slog.Info("maps saved; a running server picks them up by itself", "file", airspace.Path(cfg.DataDir))
		return nil
	}

	authService, err := auth.New(cfg.DataDir, auth.Options{})
	if err != nil {
		return fmt.Errorf("set up auth: %w", dataDirError(cfg, err))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var controller decoder.Controller = decoder.Systemctl{}
	var child *decoder.Process
	var reason func() string
	if cfg.DecoderMode == config.DecoderProcess {
		child, err = newDecoderProcess(cfg)
		if err != nil {
			return err
		}
		defer child.Close()
		controller, reason = child, child.Reason
	}
	monitor := decoder.NewMonitor(controller, decoder.Options{})
	monitor.Refresh(ctx)
	aircraftFeed := feed.New(feed.FileSource{Path: cfg.AircraftJSON}, feed.Options{
		Location:      cfg.Location,
		DecoderState:  monitor.State,
		DecoderReason: reason,
	})
	zone := config.ZoneName(os.LookupEnv, os.Readlink)
	options := server.Options{
		Auth:           authService,
		Feed:           aircraftFeed,
		Web:            web.FS,
		Decoder:        monitor,
		ZoneName:       zone,
		AllowedOrigins: cfg.AllowedOrigins,
	}

	// The map is cut around the receiver, so it needs the location.
	if l := cfg.Location; l != nil {
		maps := airspace.NewService(cfg.DataDir, l.Lat, l.Lon, nil)
		options.Airspace = maps
		// The pressure is that of the primary airport, which the map names.
		if cfg.WeatherEnabled {
			reports := weather.New(weather.Options{
				URL:     weatherFile,
				Station: func() string { return maps.Response().Primary },
			})
			options.Weather = reports
			defer reports.Close()
		}
	}

	lookups := lookup.Options{}
	if cfg.Lookups {
		lookups.Provider = lookup.NewClient("", nil)
	}
	// A broken database must not stop live data.
	flushHistory := func() {}
	store, err := history.Open(ctx, filepath.Join(cfg.DataDir, history.FileName), history.Options{
		Location:    cfg.Location,
		HistoryDays: cfg.HistoryDays,
		StatsDays:   cfg.StatsDays,
	})
	if err != nil {
		slog.Error("history disabled", "error", err)
	} else {
		options.History = store
		options.Flights = store
		options.Replay = store
		options.TimeZone = time.Local // as the store's days
		lookups.Cache = store
		// Before serving and polling, so the first snapshot already has them.
		trails, err := store.RecentTrails(ctx, time.Now().Add(-feed.TrailMaxAge))
		if err != nil {
			slog.Error("live trails not restored", "error", err)
		}
		aircraftFeed.RestoreTrails(trails)
		updates, unsubscribe := aircraftFeed.Subscribe()
		recordCtx, stopRecording := context.WithCancel(ctx)
		recorded := make(chan struct{})
		go func() {
			defer close(recorded)
			store.Run(recordCtx, updates)
		}()
		// Stopping flushes first: the rest of a shutdown must not cost data if
		// the service manager runs out of patience.
		flushHistory = func() {
			stopRecording()
			<-recorded
			start := time.Now()
			if err := store.Flush(context.Background()); err != nil {
				slog.Error("flush history", "error", err)
				return
			}
			// While paused nothing is written; Close reports what is lost.
			if store.Recording() {
				slog.Info("history flushed", "took", time.Since(start).Round(time.Millisecond))
			}
		}
		defer func() {
			stopRecording()
			<-recorded
			unsubscribe()
			if err := store.Close(); err != nil {
				slog.Error("close history", "error", err)
			}
		}()
	}
	options.Lookup = lookup.NewService(lookups)

	// Asked around the receiver, so it needs the location.
	stopOnline := func() {}
	if l := cfg.Location; l != nil && cfg.Online {
		if service := newOnline(cfg, *l); service != nil {
			options.Online, stopOnline = service, service.Close
			defer service.Close()
		}
	}

	rawData := newRawData(cfg, aircraftFeed, monitor)
	options.Raw = rawData

	handler, err := server.New(options)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	httpServer := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	// Started only now, so that a failed start never touches the dongle.
	if child != nil {
		if err := child.Begin(); err != nil {
			slog.Error("decoder not started", "error", err)
		}
		monitor.Refresh(ctx)
	}
	go monitor.Run(ctx)
	go aircraftFeed.Run(ctx)
	go rawData.Run(ctx)
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpServer.Serve(listener) }()
	slog.Info("listening", "address", listener.Addr().String())

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	// The decoder stops while the history is saved: both count against the same
	// grace period.
	decoderStopped := make(chan struct{})
	go func() {
		defer close(decoderStopped)
		if child != nil {
			child.Close()
		}
	}()
	flushHistory()
	// Ends a running request, so that no page waits for it.
	stopOnline()
	<-decoderStopped
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	// Closing WebSockets waits for the clients, so bound it as well.
	socketsClosed := make(chan struct{})
	go func() {
		defer close(socketsClosed)
		handler.Close()
	}()
	err = httpServer.Shutdown(shutdownCtx)
	select {
	case <-socketsClosed:
	case <-shutdownCtx.Done():
	}
	if serr := <-serveErr; !errors.Is(serr, http.ErrServerClosed) {
		err = errors.Join(err, serr)
	}
	return err
}

// newOnline sets up the online aircraft from the source the configuration
// chooses, or returns nil if it cannot be asked from this location.
func newOnline(cfg config.Config, l config.Location) *online.Service {
	opts := online.Options{
		Lat: l.Lat, Lon: l.Lon, Radius: cfg.OnlineRadiusNM,
		DailyLimit: cfg.DailyLimit(), DataDir: cfg.DataDir, Name: online.SourceName,
	}
	if cfg.OpenSky() {
		box, ok := online.OpenSkyBox(l.Lat, l.Lon, cfg.OnlineRadiusNM)
		if !ok {
			slog.Warn("online aircraft off: OpenSky cannot be asked near the poles or the 180 degree meridian")
			return nil
		}
		opts.Source = online.NewOpenSky(online.OpenSkyOptions{
			AuthURL: openSkyAuth, APIURL: openSkyAPI, Box: box,
			ClientID: cfg.OpenSkyClientID, ClientSecret: cfg.OpenSkyClientSecret,
		})
		opts.Name, opts.File = online.OpenSkyName, online.OpenSkyFileName
		opts.Cost, opts.DayUnknown, opts.Allowance = box.Cost(), true, online.OpenSkyCredits
	} else {
		opts.Source = online.NewClient(onlineService, cfg.OnlineAPIKey)
	}
	slog.Info("online aircraft", "source", opts.Name)
	return online.New(opts)
}

// repairAltitudes runs -repair-altitudes and prints what it changed.
func repairAltitudes(cfg config.Config, list string) error {
	var ids []int64
	for field := range strings.SplitSeq(list, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(field), 10, 64)
		if err != nil || id <= 0 {
			return fmt.Errorf("-repair-altitudes takes flight ids such as 12,34, not %q", list)
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	repairs, backup, err := history.RepairAltitudes(context.Background(),
		filepath.Join(cfg.DataDir, history.FileName), ids, time.Now())
	if backup != "" {
		fmt.Println("Copy of the database:", backup)
	}
	if err != nil {
		return fmt.Errorf("repair altitudes: %w", dataDirError(cfg, err))
	}
	feet := func(v *float64) string {
		if v == nil {
			return "unknown"
		}
		return strconv.FormatFloat(*v, 'f', -1, 64)
	}
	for _, r := range repairs {
		fmt.Printf("flight %d (%s): lowest %s -> %s ft, highest %s -> %s ft\n",
			r.ID, r.Hex, feet(r.OldMin), feet(r.NewMin), feet(r.OldMax), feet(r.NewMax))
	}
	return nil
}

func newDecoderProcess(cfg config.Config) (*decoder.Process, error) {
	// The decoder chooses the file name; only its folder can be set.
	if filepath.Base(cfg.AircraftJSON) != "aircraft.json" {
		return nil, fmt.Errorf("aircraft_json (AIRCRAFT_JSON) must name a file called aircraft.json in process mode, not %q", cfg.AircraftJSON)
	}
	output := filepath.Dir(cfg.AircraftJSON)
	if err := os.MkdirAll(output, 0o755); err != nil {
		return nil, fmt.Errorf("create decoder output folder: %w", err)
	}
	return decoder.NewProcess(decoder.ProcessOptions{
		Executable: decoderExecutable,
		OutputDir:  output,
		DataDir:    cfg.DataDir,
		Serial:     cfg.SDRDevice,
		Gain:       cfg.SDRGain,
	}), nil
}

// checkDataDir fails early, with the fix, when the data folder or a file in it
// belongs to another user.
func checkDataDir(cfg config.Config) error {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return fmt.Errorf("create data folder: %w", dataDirError(cfg, err))
	}
	probe, err := os.CreateTemp(cfg.DataDir, ".write-test-*")
	if err != nil {
		return dataDirError(cfg, err)
	}
	if err := errors.Join(probe.Close(), os.Remove(probe.Name())); err != nil {
		return fmt.Errorf("data folder: %w", err)
	}
	for _, name := range []string{auth.CredentialsFile, auth.UsersFile, auth.SessionsFile, history.FileName, online.FileName, online.OpenSkyFileName} {
		f, err := os.OpenFile(filepath.Join(cfg.DataDir, name), os.O_RDWR, 0)
		if err == nil {
			err = f.Close()
		}
		// Anything else is reported by whoever uses the file.
		if errors.Is(err, fs.ErrPermission) {
			return dataDirError(cfg, err)
		}
	}
	return nil
}

// dataDirError adds the fixing command to a permission error.
func dataDirError(cfg config.Config, err error) error {
	if !errors.Is(err, fs.ErrPermission) {
		return err
	}
	uid, gid := os.Getuid(), os.Getgid()
	fix := fmt.Sprintf("sudo chown -R %d:%d '%s'", uid, gid, cfg.DataDir)
	if cfg.DecoderMode == config.DecoderProcess {
		fix = fmt.Sprintf("on the host, in the folder of compose.yaml: sudo chown -R %d:%d data "+
			"(or the DATA_DIR set in .env)", uid, gid)
	}
	return fmt.Errorf("data folder %s is not writable by user %d; fix it with: %s: %w", cfg.DataDir, uid, fix, err)
}

// newRawData sets up the raw data screen. It reads the decoder's port only
// while somebody watches.
func newRawData(cfg config.Config, aircraftFeed *feed.Feed, monitor *decoder.Monitor) *rawfeed.Hub {
	opts := rawfeed.Options{
		Address:  cfg.RawAddress,
		Released: func() bool { return monitor.State() == decoder.StateStopped },
		Known: func() map[string]bool {
			list := aircraftFeed.Snapshot().Aircraft
			known := make(map[string]bool, len(list))
			for _, a := range list {
				known[a.Hex] = true
			}
			return known
		},
	}
	if cfg.DecoderMode == config.DecoderProcess {
		opts.Address = decoder.BeastAddress
	}
	if l := cfg.Location; l != nil {
		opts.Receiver = &modes.Position{Lat: l.Lat, Lon: l.Lon}
	}
	return rawfeed.New(opts)
}
