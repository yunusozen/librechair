// Command librechair runs the LibreChair server.
//
//	librechair serve        HTTP API + SPA (+ background jobs unless RUN_WORKER_IN_PROCESS=false)
//	librechair worker       background jobs only
//	librechair migrate      apply database migrations
//	librechair createadmin  create or promote a site administrator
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

	"github.com/librechair/librechair/internal/app"
	"github.com/librechair/librechair/internal/platform/config"
	"github.com/librechair/librechair/internal/platform/db"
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
	cfg, err := config.Load()
	if err != nil {
		return err
	}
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
