package storageauth

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"testing"
	"time"
)

func TestSignAndVerifySharedKeyFull(t *testing.T) {
	key, err := base64.StdEncoding.DecodeString(DeterministicAccountKey("sub1", "rg1", "acct1", "1"))
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse("http://localhost:4566/blob/acct1?comp=properties&restype=service")
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("x-ms-date", time.Date(2026, 4, 11, 12, 0, 0, 0, time.UTC).Format(http.TimeFormat))
	req.Header.Set("x-ms-version", "2020-10-02")

	if err := SignBlobSharedKey(req, "acct1", key, false); err != nil {
		t.Fatal(err)
	}
	if !VerifyBlobSharedKey(req, "acct1", key, key) {
		t.Fatal("expected signature to verify")
	}
}

func TestVerifyWrongAccountName(t *testing.T) {
	key, err := base64.StdEncoding.DecodeString(DeterministicAccountKey("sub1", "rg1", "acct1", "1"))
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse("http://localhost:4566/blob/acct1?comp=list")
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("x-ms-date", time.Now().UTC().Format(http.TimeFormat))
	req.Header.Set("x-ms-version", "2020-10-02")
	if err := SignBlobSharedKey(req, "acct1", key, false); err != nil {
		t.Fatal(err)
	}
	if VerifyBlobSharedKey(req, "otheracct", key, key) {
		t.Fatal("expected verify to fail for wrong account")
	}
}

func TestSignAndVerifyTableSharedKey(t *testing.T) {
	key, err := base64.StdEncoding.DecodeString(DeterministicAccountKey("sub1", "rg1", "acct1", "1"))
	if err != nil {
		t.Fatal(err)
	}
	for _, lite := range []bool{false, true} {
		u, err := url.Parse("http://localhost:4566/table/acct1/Users()?$filter=PartitionKey%20eq%20'p1'")
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodGet, u.String(), nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("x-ms-date", time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC).Format(http.TimeFormat))
		req.Header.Set("x-ms-version", "2019-02-02")

		if err := SignTableSharedKey(req, "acct1", key, lite); err != nil {
			t.Fatal(err)
		}
		if !VerifyTableSharedKey(req, "acct1", key) {
			t.Fatalf("expected Table signature (lite=%v) to verify", lite)
		}
		if VerifyTableSharedKey(req, "wrongacct", key) {
			t.Fatalf("expected Table signature (lite=%v) to reject wrong account", lite)
		}
	}
}
