// Command librechair runs the LibreChair server.
//
//	librechair serve        HTTP API + SPA (+ background jobs unless RUN_WORKER_IN_PROCESS=false)
//	librechair worker       background jobs only
//	librechair migrate      apply database migrations
//	librechair createadmin  create or promote a site administrator
//	                        (non-interactive with ADMIN_EMAIL, ADMIN_PASSWORD, ADMIN_FIRST_NAME, ADMIN_LAST_NAME)
//	librechair healthcheck  exit 0 if the local server answers /api/health (for container health checks)
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	_ "time/tzdata" // embedded time zones: minimal container images have none

	"github.com/librechair/librechair/internal/app"
	"github.com/librechair/librechair/internal/platform/config"
	"github.com/librechair/librechair/internal/platform/db"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	if cmd == "healthcheck" {
		return healthcheck()
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	httpx.TrustProxy = cfg.TrustProxy
	warnProductionConfig(cfg)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	switch cmd {
	case "migrate":
		if err := db.Migrate(ctx, pool); err != nil {
			return err
		}
		slog.Info("migrations applied")
		return nil
	case "createadmin":
		return createAdmin(ctx, cfg, pool)
	case "serve":
		return serve(ctx, cfg, pool)
	case "worker":
		a, err := app.New(cfg, pool, true)
		if err != nil {
			return err
		}
		if err := a.StartWorker(ctx); err != nil {
			return err
		}
		slog.Info("worker started")
		<-ctx.Done()
		return a.StopWorker(context.Background())
	default:
		return fmt.Errorf("unknown command %q (serve | worker | migrate | createadmin)", cmd)
	}
}

func serve(ctx context.Context, cfg config.Config, pool db.Pool) error {
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	a, err := app.New(cfg, pool, cfg.RunWorkerInProcess)
	if err != nil {
		return err
	}
	if cfg.RunWorkerInProcess {
		if err := a.StartWorker(ctx); err != nil {
			return err
		}
		defer a.StopWorker(context.Background()) //nolint:errcheck
	}
	srv := &http.Server{Addr: cfg.HTTPAddr, Handler: a.Router(web.Dist()), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	slog.Info("listening", "addr", cfg.HTTPAddr, "site", cfg.SiteURL, "worker", cfg.RunWorkerInProcess)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func createAdmin(ctx context.Context, cfg config.Config, pool db.Pool) error {
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	a, err := app.New(cfg, pool, false)
	if err != nil {
		return err
	}
	if email := os.Getenv("ADMIN_EMAIL"); email != "" {
		if err := a.Identity.Service.CreateAdmin(ctx, email, os.Getenv("ADMIN_PASSWORD"),
			os.Getenv("ADMIN_FIRST_NAME"), os.Getenv("ADMIN_LAST_NAME")); err != nil {
			return err
		}
		fmt.Println("Site administrator ready:", email)
		return nil
	}
	in := bufio.NewReader(os.Stdin)
	ask := func(label string) string {
		fmt.Print(label)
		s, _ := in.ReadString('\n')
		return strings.TrimSpace(s)
	}
	email := ask("Email: ")
	first := ask("First name: ")
	last := ask("Last name: ")
	fmt.Print("Password (min 10 chars; ignored if the user exists): ")
	var pw string
	if term.IsTerminal(int(os.Stdin.Fd())) {
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if err != nil {
			return err
		}
		pw = string(b)
	} else {
		pw = ask("")
	}
	if err := a.Identity.Service.CreateAdmin(ctx, email, pw, first, last); err != nil {
		return err
	}
	fmt.Println("Site administrator ready:", email)
	return nil
}

// healthcheck probes the local server without depending on curl/wget in the image.
func healthcheck() error {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + addr + "/api/health")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check returned %d", resp.StatusCode)
	}
	return nil
}

// warnProductionConfig logs settings that are probably wrong for a public installation.
func warnProductionConfig(cfg config.Config) {
	if cfg.IsDev() {
		return
	}
	if cfg.MailLogOnly {
		slog.Warn("email is not configured (SMTP_HOST, or MAIL_TRANSPORT=cloudflare with its credentials): emails are only written to the log")
	}
	if !strings.HasPrefix(cfg.SiteURL, "https://") {
		slog.Warn("SITE_URL does not use https; links in emails and on certificates will be insecure", "site_url", cfg.SiteURL)
	}
	if !cfg.SecureCookies {
		slog.Warn("SECURE_COOKIES is off in production")
	}
	if cfg.GotenbergURL == "" && cfg.ChromePath == "" {
		slog.Info("GOTENBERG_URL is not set; PDFs use a local Chrome if one is installed")
	}
}
