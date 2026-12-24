package main

import (
	"context"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"example.com/notes-core/backend/internal/database"
	"example.com/notes-core/backend/internal/httpapi"
	"example.com/notes-core/backend/internal/web"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	dbPath := flag.String("db", defaultDBPath(), "SQLite database file")
	blobDir := flag.String("blobs", "", "directory for content-addressed attachment files")
	authPassword := os.Getenv("NOTES_AUTH_PASSWORD")
	flag.Parse()
	if strings.TrimSpace(*blobDir) == "" {
		*blobDir = filepath.Join(filepath.Dir(*dbPath), "blobs")
	}

	if err := os.MkdirAll(filepath.Dir(*dbPath), 0o755); err != nil {
		slog.Error("create database directory", "error", err)
		os.Exit(1)
	}

	db, err := database.Open(*dbPath)
	if err != nil {
		slog.Error("open database", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := os.MkdirAll(*blobDir, 0o700); err != nil {
		slog.Error("create blob storage directory", "error", err)
		os.Exit(1)
	}
	if !isLoopbackListenAddress(*addr) && authPassword == "" {
		slog.Error("refusing to listen on a non-loopback address without NOTES_AUTH_PASSWORD")
		os.Exit(1)
	}
	handler, err := httpapi.NewWithBlobDirAndAuth(db, web.FS(), *blobDir, authPassword)
	if err != nil {
		slog.Error("configure authentication", "error", err)
		os.Exit(1)
	}
	server := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		slog.Info("Notes Core listening", "address", "http://"+*addr, "database", *dbPath, "blob_directory", *blobDir)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("HTTP server failed", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		slog.Error("HTTP server shutdown", "error", err)
	}
}

func defaultDBPath() string {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		return filepath.Join("data", "notes.db")
	}
	return filepath.Join(base, "notes-core", "notes.db")
}


// isLoopbackListenAddress treats wildcard and unparseable listen hosts as
// network-exposed. Only localhost and explicit loopback IPs are local-only.
func isLoopbackListenAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
