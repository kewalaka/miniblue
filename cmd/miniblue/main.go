package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/kewalaka/miniblue/internal/server"
)

const usageText = `miniblue - Local Azure development. One binary. No account needed.

Usage:
  miniblue              Start the server
  miniblue --help       Show this help
  miniblue --version    Show version

Environment variables:
  PORT                            HTTP port (default: 4566)
  TLS_PORT                        HTTPS port (default: 4567)
  MINIBLUE_STATE_FILE             Snapshot file path (default: ~/.miniblue/state.json)
  LOCAL_AZURE_CERT_DIR            TLS certificate directory (default: ~/.miniblue)
  LOG_LEVEL                       Log level: debug, info, warn, error (default: info)
  MINIBLUE_DISABLE_SHAREDKEY_AUTH Skip storage SharedKey signature checks when truthy
  POSTGRES_URL                    Real PostgreSQL for DB for PostgreSQL service
  REDIS_URL                       Real Redis for Azure Cache for Redis service

Endpoints:
  http://localhost:4566   HTTP API (all services)
  https://localhost:4567  HTTPS API (Terraform metadata)
  /health                 Health check
  /metrics                Request metrics
  /_miniblue/reset        Wipe all state

Documentation: https://miniblue.kewalaka.nz`

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--help", "-h", "help":
			fmt.Println(usageText)
			return
		case "--version", "-v", "version":
			fmt.Printf("miniblue %s\n", server.Version)
			return
		}
	}

	log.SetFlags(log.LstdFlags | log.Lshortfile)

	cfg, err := loadConfig(os.Getenv, os.UserHomeDir)
	if err != nil {
		log.Fatalf("Failed to resolve configuration: %v", err)
	}

	// Open and validate the persisted state snapshot before binding ports so
	// corrupt or schema-mismatched state fails fast without holding listeners.
	srv, err := server.New(cfg)
	if err != nil {
		log.Fatalf("Failed to open state: %v", err)
	}
	handler := srv.Handler()

	cert, _, err := server.LoadOrGenerateCert(cfg.CertDir)
	if err != nil {
		log.Fatalf("Failed to load / generate cert: %v", err)
	}

	certPath := filepath.Join(cfg.CertDir, "cert.pem")
	log.Printf("miniblue certificate saved to %s", certPath)
	log.Printf("  Trust it:  export SSL_CERT_FILE=%s", certPath)
	log.Printf("  Or on Mac: sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain %s", certPath)
	log.Printf("  Or on Linux: sudo cp %s /usr/local/share/ca-certificates/miniblue.crt && sudo update-ca-certificates", certPath)

	httpLn, tlsLn, err := listenPorts(cfg.Port, cfg.TLSPort)
	if err != nil {
		log.Fatalf("Failed to listen: %v", err)
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	httpServer := &http.Server{Handler: handler}
	go func() {
		log.Printf("miniblue HTTP  on http://localhost:%s", cfg.Port)
		if err := httpServer.Serve(httpLn); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP server error: %v", err)
		}
	}()

	log.Printf("miniblue HTTPS on https://localhost:%s", cfg.TLSPort)
	tlsServer := &http.Server{
		Handler: handler,
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{cert},
		},
	}
	go func() {
		if err := tlsServer.ServeTLS(tlsLn, "", ""); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTPS server error: %v", err)
		}
	}()

	<-stop
	log.Println("miniblue shutting down gracefully...")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	srv.Shutdown(ctx)
	if err := httpServer.Shutdown(ctx); err != nil {
		log.Printf("HTTP shutdown error: %v", err)
	}
	if err := tlsServer.Shutdown(ctx); err != nil {
		log.Printf("HTTPS shutdown error: %v", err)
	}
	log.Println("miniblue stopped")
}

// loadConfig parses environment variables once into an explicit server.Config.
func loadConfig(getenv func(string) string, homeDir func() (string, error)) (server.Config, error) {
	port := strings.TrimSpace(getenv("PORT"))
	if port == "" {
		port = "4566"
	}
	tlsPort := strings.TrimSpace(getenv("TLS_PORT"))
	if tlsPort == "" {
		tlsPort = "4567"
	}
	logLevel := strings.TrimSpace(getenv("LOG_LEVEL"))
	if logLevel == "" {
		logLevel = "info"
	}

	statePath := strings.TrimSpace(getenv("MINIBLUE_STATE_FILE"))
	certDir := strings.TrimSpace(getenv("LOCAL_AZURE_CERT_DIR"))
	if statePath == "" || certDir == "" {
		home, err := homeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return server.Config{}, fmt.Errorf("resolve home directory: %w", err)
		}
		base := filepath.Join(home, ".miniblue")
		if statePath == "" {
			statePath = filepath.Join(base, "state.json")
		}
		if certDir == "" {
			certDir = base
		}
	}

	return server.Config{
		Port:                 port,
		TLSPort:              tlsPort,
		StatePath:            statePath,
		CertDir:              certDir,
		LogLevel:             logLevel,
		DisableSharedKeyAuth: parseTruthy(getenv("MINIBLUE_DISABLE_SHAREDKEY_AUTH")),
	}, nil
}

func parseTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// listenPorts binds both listeners up front; a port that is already in use is an error.
func listenPorts(port, tlsPort string) (httpLn, tlsLn net.Listener, err error) {
	httpLn, err = net.Listen("tcp", ":"+port)
	if err != nil {
		return nil, nil, fmt.Errorf("HTTP port %s: %w", port, err)
	}
	tlsLn, err = net.Listen("tcp", ":"+tlsPort)
	if err != nil {
		_ = httpLn.Close()
		return nil, nil, fmt.Errorf("HTTPS port %s: %w", tlsPort, err)
	}
	return httpLn, tlsLn, nil
}
