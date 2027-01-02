package tests

import (
	"testing"

	"github.com/kewalaka/miniblue/internal/token"
)

func TestSubscriptionsAndTenants(t *testing.T) {
	ts := setupServer(t)
	defer ts.Close()

	resp := doRequest(t, "GET", ts.URL+"/subscriptions?api-version=2022-12-01", "")
	defer resp.Body.Close()
	expectStatus(t, resp, 200)

	m := decodeJSON(t, resp)
	subs := m["value"].([]interface{})
	if len(subs) == 0 {
		t.Fatal("expected at least 1 subscription")
	}

	resp = doRequest(t, "GET", ts.URL+"/tenants?api-version=2022-12-01", "")
	m = decodeJSON(t, resp)
	tenants := m["value"].([]interface{})
	if len(tenants) == 0 {
		t.Fatal("expected at least 1 tenant")
	}
}

func TestKeyVaultProviderMetadataIncludesVaults(t *testing.T) {
	ts := setupServer(t)
	defer ts.Close()

	const sub = "00000000-0000-0000-0000-000000000000"
	resp := doRequest(t, "GET", ts.URL+"/subscriptions/"+sub+"/providers/Microsoft.KeyVault?api-version=2022-12-01", "")
	defer resp.Body.Close()
	expectStatus(t, resp, 200)

	provider := decodeJSON(t, resp)
	for _, resourceType := range provider["resourceTypes"].([]interface{}) {
		rt := resourceType.(map[string]interface{})
		if rt["resourceType"] != "vaults" {
			continue
		}
		for _, apiVersion := range rt["apiVersions"].([]interface{}) {
			if apiVersion == "2023-02-01" {
				return
			}
		}
		t.Fatalf("expected Key Vault vaults to include api-version 2023-02-01, got %v", rt["apiVersions"])
	}
	t.Fatalf("expected Microsoft.KeyVault provider metadata to include vaults, got %v", provider["resourceTypes"])
}

func TestDocumentDBProviderMetadataIncludesCosmosResourceTypes(t *testing.T) {
	ts := setupServer(t)
	defer ts.Close()

	const sub = "00000000-0000-0000-0000-000000000000"
	resp := doRequest(t, "GET", ts.URL+"/subscriptions/"+sub+"/providers/Microsoft.DocumentDB?api-version=2022-12-01", "")
	defer resp.Body.Close()
	expectStatus(t, resp, 200)

	provider := decodeJSON(t, resp)
	want := map[string]bool{
		"databaseAccounts":              false,
		"databaseAccounts/tables":       false,
		"databaseAccounts/sqlDatabases": false,
	}
	for _, resourceType := range provider["resourceTypes"].([]interface{}) {
		rt := resourceType.(map[string]interface{})
		name, _ := rt["resourceType"].(string)
		if _, ok := want[name]; ok {
			want[name] = true
		}
	}
	for name, found := range want {
		if !found {
			t.Fatalf("expected Microsoft.DocumentDB provider metadata to include %s, got %v", name, provider["resourceTypes"])
		}
	}
}

func TestManagedIdentityToken(t *testing.T) {
	ts := setupServer(t)
	defer ts.Close()

	resp := doRequest(t, "GET", ts.URL+"/metadata/identity/oauth2/token?resource=https://management.azure.com/", "")
	defer resp.Body.Close()
	expectStatus(t, resp, 200)

	m := decodeJSON(t, resp)
	if m["token_type"] != "Bearer" {
		t.Fatalf("expected token_type=Bearer, got %v", m["token_type"])
	}
	accessToken, _ := m["access_token"].(string)
	if accessToken == "" {
		t.Fatal("expected non-empty access_token")
	}
	claims, ok := token.Parse(accessToken)
	if !ok {
		t.Fatalf("expected parseable JWT access_token, got %q", accessToken)
	}
	if claims.OID != token.DefaultClientOID {
		t.Fatalf("expected oid=%s, got %q", token.DefaultClientOID, claims.OID)
	}
	if claims.Aud != "https://management.azure.com/" {
		t.Fatalf("expected aud=https://management.azure.com/, got %q", claims.Aud)
	}
}

func TestMetadataEndpoints(t *testing.T) {
	ts := setupServer(t)
	defer ts.Close()

	resp := doRequest(t, "GET", ts.URL+"/metadata/endpoints", "")
	defer resp.Body.Close()
	expectStatus(t, resp, 200)
}

// The storage suffix must match the host-style account endpoints ARM returns, or azurerm
// cannot parse the account ID. With MINIBLUE_STORAGE_ENDPOINT set they are path-style instead.
func TestMetadataStorageSuffix(t *testing.T) {
	suffix := func() interface{} {
		ts := setupServer(t)
		defer ts.Close()
		resp := doRequest(t, "GET", ts.URL+"/metadata/endpoints", "")
		defer resp.Body.Close()
		expectStatus(t, resp, 200)
		return decodeJSON(t, resp)["suffixes"].(map[string]interface{})["storage"]
	}

	t.Setenv("MINIBLUE_STORAGE_ENDPOINT", "")
	t.Setenv("PORT", "4566")
	if got := suffix(); got != "core.windows.net" {
		t.Fatalf("expected core.windows.net, got %v", got)
	}

	t.Setenv("MINIBLUE_STORAGE_ENDPOINT", "http://localhost:4566")
	if got := suffix(); got != "localhost:4566" {
		t.Fatalf("expected localhost:4566, got %v", got)
	}
}
