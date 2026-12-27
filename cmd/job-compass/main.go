package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"job-compass/internal/auth"
	"job-compass/internal/ingest"
	"job-compass/internal/server"
	"job-compass/internal/store"
	"job-compass/web"
)

var version = "0.1.0-dev"

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(key string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	return v == "1" || v == "true" || v == "yes"
}

func resolveAddr() string {
	if v := strings.TrimSpace(os.Getenv("JC_ADDR")); v != "" {
		return v
	}
	if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
		if strings.HasPrefix(port, ":") {
			return port
		}
		return ":" + port
	}
	return ":4280"
}

func resolveDBPath() string {
	if v := strings.TrimSpace(os.Getenv("JC_SQLITE_FILE")); v != "" {
		return v
	}
	return envOrDefault("JC_DB_PATH", "./data/job_compass.db")
}

func parseHealthInterval(raw string) time.Duration {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "0" {
		return 0
	}
	d, err := time.ParseDuration(trimmed)
	if err != nil || d <= 0 {
		log.Printf("ignoring invalid JC_HEALTHCHECK_INTERVAL=%q", raw)
		return 0
	}
	return d
}

func main() {
	addr := flag.String("addr", resolveAddr(), "HTTP listen address")
	dbPath := flag.String("db", resolveDBPath(), "SQLite database path")
	disableAuthFlag := flag.Bool("disable-auth", envBool("JC_DISABLE_AUTH"), "Disable authentication for local dev/QA")
	flag.Parse()

	st, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	authMgr, err := auth.NewManager(auth.Config{
		Store:         st,
		SessionSecret: os.Getenv("JC_SESSION_SECRET"),
		APIToken:      os.Getenv("JC_API_TOKEN"),
		DisableAuth:   *disableAuthFlag,
	})
	if err != nil {
		log.Fatalf("init auth: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if adminEmail, adminPass := os.Getenv("JC_ADMIN_EMAIL"), os.Getenv("JC_ADMIN_PASSWORD"); adminEmail != "" && adminPass != "" {
		created, err := authMgr.BootstrapAdmin(ctx, adminEmail, adminPass)
		if err != nil {
			log.Fatalf("bootstrap admin: %v", err)
		}
		if created {
			log.Printf("bootstrapped admin user %s", strings.ToLower(strings.TrimSpace(adminEmail)))
		}
	}

	checker := ingest.NewChecker(ingest.CheckerOptions{})
	scraper := ingest.NewScraper(ingest.CheckerOptions{})
	ingestSvc := newIngestAdapter(st, checker, scraper)

	srvHandler, err := server.New(server.Options{
		Store:        st,
		Auth:         authMgr,
		Ingest:       ingestSvc,
		WebFS:        web.Assets,
		Version:      version,
		DisableAuth:  *disableAuthFlag,
		PublicOrigin: os.Getenv("JC_PUBLIC_ORIGIN"),
	})
	if err != nil {
		log.Fatalf("init server: %v", err)
	}

	if interval := parseHealthInterval(os.Getenv("JC_HEALTHCHECK_INTERVAL")); interval > 0 {
		go runHealthTicker(ctx, interval, ingestSvc)
	}

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           srvHandler,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("job-compass %s listening on %s (authRequired=%v)", version, *addr, authMgr.AuthRequired())
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatalf("http server error: %v", err)
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			_ = httpServer.Close()
		}
	}
}

func runHealthTicker(ctx context.Context, interval time.Duration, ingestSvc server.IngestService) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	log.Printf("background link health ticker enabled (interval=%s)", interval)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			res, err := ingestSvc.CheckAllJobs(ctx)
			if err != nil && ctx.Err() == nil {
				log.Printf("background health check error: %v", err)
				continue
			}
			log.Printf("background health check done: checked=%d open=%d closed=%d unknown=%d",
				res.Checked, res.Open, res.Closed, res.Unknown)
		}
	}
}
