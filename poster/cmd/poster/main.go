package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/donposter/internal/httpapi"
	"example.com/donposter/internal/postgres"
	"example.com/donposter/internal/tablets"
)

func main() {
	if err := run(); err != nil {
		slog.Error("Poster stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	address := flag.String("addr", "127.0.0.1:8091", "HTTP listen address")
	uploadDir := flag.String("uploads", "data/uploads", "Directory for uploaded media")
	passwordFile := flag.String("admin-password-file", "data/admin-password", "Local admin password file, created on first start")
	flag.Parse()
	connectionString := os.Getenv("DATABASE_URL")
	if connectionString == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	store, err := postgres.Open(startup, connectionString)
	if err != nil {
		return err
	}
	defer store.Close()
	password := os.Getenv("ADMIN_PASSWORD")
	if password == "" {
		password, err = httpapi.LoadAdminPassword(*passwordFile)
		if err != nil {
			return err
		}
		slog.Info("Admin password loaded from file", "path", *passwordFile)
	}
	manager, err := tablets.New(os.Getenv("RATINGDON_URL"), os.Getenv("RATINGDON_ADMIN_TOKEN"))
	if err != nil {
		return err
	}
	config := httpapi.AdminConfig{
		Password:      password,
		UploadDir:     *uploadDir,
		SecureCookies: os.Getenv("ADMIN_COOKIE_SECURE") == "true",
		Ready:         store.Ping,
	}
	if manager != nil {
		config.Tablets = manager
	}
	application, err := httpapi.NewApplication(store, config)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr:              *address,
		Handler:           application,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       60 * time.Second,
	}
	finished := make(chan error, 1)
	go func() {
		finished <- server.ListenAndServe()
	}()
	slog.Info("Poster starting", "address", *address)
	select {
	case err := <-finished:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			server.Close()
			return err
		}
		err := <-finished
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
