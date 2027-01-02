package server

import (
	"bytes"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOrGenerateCertAtomicWriteAndReuse(t *testing.T) {
	if _, _, err := LoadOrGenerateCert(""); err == nil {
		t.Fatal("LoadOrGenerateCert(\"\") succeeded, want error")
	}

	dir := filepath.Join(t.TempDir(), "certs")
	cert1, pem1, err := LoadOrGenerateCert(dir)
	if err != nil {
		t.Fatalf("LoadOrGenerateCert initial: %v", err)
	}
	if len(cert1.Certificate) == 0 || len(pem1) == 0 {
		t.Fatal("expected non-empty generated certificate")
	}

	for _, name := range []string{"cert.pem.tmp", "key.pem.tmp"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("leftover %s after atomic write: %v", name, err)
		}
	}

	leaf, err := x509.ParseCertificate(cert1.Certificate[0])
	if err != nil {
		t.Fatalf("parse leaf: %v", err)
	}
	if !certCoversMiniblueHosts(leaf) {
		t.Fatalf("generated cert missing required SANs: %v", leaf.DNSNames)
	}

	// Simulate leftover .tmp artifacts from an interrupted run; second call
	// must clean them up and reuse the valid persisted key pair.
	if err := os.WriteFile(filepath.Join(dir, "cert.pem.tmp"), []byte("partial"), 0o600); err != nil {
		t.Fatalf("seed cert.pem.tmp: %v", err)
	}
	_, pem2, err := LoadOrGenerateCert(dir)
	if err != nil {
		t.Fatalf("LoadOrGenerateCert reuse: %v", err)
	}
	if !bytes.Equal(pem1, pem2) {
		t.Fatal("expected existing valid certificate to be reused")
	}
	if _, err := os.Stat(filepath.Join(dir, "cert.pem.tmp")); !os.IsNotExist(err) {
		t.Fatalf("stale cert.pem.tmp was not cleaned up: %v", err)
	}
}

func TestLoadOrGenerateCertReturnsWriteError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("chmod 0500 does not block root")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("chmod 0500: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	if _, _, err := LoadOrGenerateCert(dir); err == nil {
		t.Fatal("LoadOrGenerateCert on read-only dir succeeded, want error")
	}
}
