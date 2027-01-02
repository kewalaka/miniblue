package main

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/kewalaka/miniblue/internal/server"
)

// holdPort listens on a free port; closing the returned listener frees it again.
func holdPort(t *testing.T) (string, net.Listener) {
	t.Helper()
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port), ln
}

func TestListenPorts(t *testing.T) {
	busy, _ := holdPort(t)
	free1, l1 := holdPort(t)
	free2, l2 := holdPort(t)
	_ = l1.Close()
	_ = l2.Close()

	if _, _, err := listenPorts(busy, free2); err == nil || !strings.Contains(err.Error(), "HTTP port "+busy) {
		t.Fatalf("busy HTTP port: got %v", err)
	}
	if _, _, err := listenPorts(free1, busy); err == nil || !strings.Contains(err.Error(), "HTTPS port "+busy) {
		t.Fatalf("busy HTTPS port: got %v", err)
	}

	// The failed call above must have released the HTTP listener it bound first.
	httpLn, tlsLn, err := listenPorts(free1, free2)
	if err != nil {
		t.Fatalf("free ports: %v", err)
	}
	_ = httpLn.Close()
	_ = tlsLn.Close()
}

func TestGeneratedCertificateCoversDataPlaneHosts(t *testing.T) {
	_, certPEM, err := server.LoadOrGenerateCert(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("expected certificate PEM block")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if err := cert.VerifyHostname("myappconfig.azconfig.io"); err != nil {
		t.Fatal(err)
	}
	if err := cert.VerifyHostname("myvault.vault.azure.net"); err != nil {
		t.Fatal(err)
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	cfg, err := loadConfig(func(string) string { return "" }, func() (string, error) {
		return "/Users/alice", nil
	})
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.Port != "4566" || cfg.TLSPort != "4567" {
		t.Fatalf("ports = (%q, %q), want (4566, 4567)", cfg.Port, cfg.TLSPort)
	}
	wantState := filepath.Join("/Users/alice", ".miniblue", "state.json")
	if cfg.StatePath != wantState {
		t.Fatalf("StatePath = %q, want %q", cfg.StatePath, wantState)
	}
	wantCert := filepath.Join("/Users/alice", ".miniblue")
	if cfg.CertDir != wantCert {
		t.Fatalf("CertDir = %q, want %q", cfg.CertDir, wantCert)
	}
	if cfg.LogLevel != "info" || cfg.DisableSharedKeyAuth {
		t.Fatalf("LogLevel=%q DisableSharedKeyAuth=%v", cfg.LogLevel, cfg.DisableSharedKeyAuth)
	}
}

func TestLoadConfigExplicitOverridesDoNotRequireHome(t *testing.T) {
	env := map[string]string{
		"PORT":                            "8080",
		"TLS_PORT":                        "8443",
		"MINIBLUE_STATE_FILE":             "/data/state.json",
		"LOCAL_AZURE_CERT_DIR":            "/data/certs",
		"LOG_LEVEL":                       "debug",
		"MINIBLUE_DISABLE_SHAREDKEY_AUTH": "true",
	}
	cfg, err := loadConfig(
		func(k string) string { return env[k] },
		func() (string, error) { return "", errors.New("no HOME") },
	)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.Port != "8080" || cfg.TLSPort != "8443" || cfg.StatePath != "/data/state.json" || cfg.CertDir != "/data/certs" || cfg.LogLevel != "debug" || !cfg.DisableSharedKeyAuth {
		t.Fatalf("unexpected cfg: %+v", cfg)
	}
}

func TestLoadConfigHomeErrorWhenDefaultsNeeded(t *testing.T) {
	_, err := loadConfig(
		func(string) string { return "" },
		func() (string, error) { return "", errors.New("no HOME") },
	)
	if err == nil {
		t.Fatal("expected error when HOME fails and paths are unset")
	}
}

func TestDockerRunPublishesDefaultHTTPSPort(t *testing.T) {
	makefile, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(makefile), "-p 443:4567") {
		t.Fatal("make docker-run must publish host port 443 to the TLS listener for portless Key Vault vaultUri clients")
	}

	compose, err := os.ReadFile("../../docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(compose), `"443:4567"`) {
		t.Fatal("docker-compose.yml must publish host port 443 to the TLS listener for portless Key Vault vaultUri clients")
	}
}
