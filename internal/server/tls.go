package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// LoadOrGenerateCert loads an unexpired miniblue self-signed certificate pair
// from dir, or generates and atomically writes cert.pem and key.pem via
// sibling .tmp files and os.Rename.
func LoadOrGenerateCert(dir string) (tls.Certificate, []byte, error) {
	if strings.TrimSpace(dir) == "" {
		return tls.Certificate{}, nil, errors.New("tls: certificate directory is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("tls %s: create cert directory: %w", dir, err)
	}

	certPath := filepath.Join(dir, "cert.pem")
	keyPath := filepath.Join(dir, "key.pem")

	if err := removeIfExists(certPath + ".tmp"); err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("tls %s: remove stale cert temp: %w", dir, err)
	}
	if err := removeIfExists(keyPath + ".tmp"); err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("tls %s: remove stale key temp: %w", dir, err)
	}

	if tlsCert, certPEM, ok := tryLoadExistingCert(certPath, keyPath); ok {
		return tlsCert, certPEM, nil
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("tls: generate ECDSA key: %w", err)
	}

	serialNumber, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("tls: generate serial number: %w", err)
	}

	now := time.Now()
	template := x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			Organization: []string{"miniblue"},
			CommonName:   "localhost",
		},
		NotBefore:             now,
		NotAfter:              now.Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		DNSNames:              []string{"localhost", "*.azconfig.io", "*.vault.azure.net"},
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
	}

	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("tls: create certificate: %w", err)
	}

	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("tls: marshal ECDSA key: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	if err := writeFileAtomic(keyPath, keyPEM, 0o600); err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("tls %s: write key: %w", keyPath, err)
	}
	if err := writeFileAtomic(certPath, certPEM, 0o644); err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("tls %s: write cert: %w", certPath, err)
	}

	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("tls: parse generated key pair: %w", err)
	}
	return tlsCert, certPEM, nil
}

func tryLoadExistingCert(certPath, keyPath string) (tls.Certificate, []byte, bool) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return tls.Certificate{}, nil, false
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return tls.Certificate{}, nil, false
	}
	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil || len(tlsCert.Certificate) == 0 {
		return tls.Certificate{}, nil, false
	}
	leaf, err := x509.ParseCertificate(tlsCert.Certificate[0])
	if err != nil {
		return tls.Certificate{}, nil, false
	}
	if !time.Now().Before(leaf.NotAfter.Add(-24*time.Hour)) || !certCoversMiniblueHosts(leaf) {
		return tls.Certificate{}, nil, false
	}
	log.Printf("reusing existing TLS certificate (expires %s)", leaf.NotAfter.Format("2006-01-02"))
	return tlsCert, certPEM, true
}

func certCoversMiniblueHosts(cert *x509.Certificate) bool {
	hasLocalhost := false
	hasAppConfigWildcard := false
	hasKeyVaultWildcard := false
	for _, name := range cert.DNSNames {
		switch strings.ToLower(name) {
		case "localhost":
			hasLocalhost = true
		case "*.azconfig.io":
			hasAppConfigWildcard = true
		case "*.vault.azure.net":
			hasKeyVaultWildcard = true
		}
	}
	return hasLocalhost && hasAppConfigWildcard && hasKeyVaultWildcard
}

func writeFileAtomic(path string, data []byte, perm fs.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
