package tests

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/kewalaka/miniblue/internal/server"
	"github.com/kewalaka/miniblue/internal/storageauth"
)

func doTableRequest(t *testing.T, method, reqURL, body string, headers map[string]string) *http.Response {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = bytes.NewBufferString(body)
	}
	req, err := http.NewRequest(method, reqURL, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json;odata=minimalmetadata")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func decodeODataErrorCode(t *testing.T, resp *http.Response) string {
	t.Helper()
	var body struct {
		ODataError struct {
			Code    string `json:"code"`
			Message struct {
				Lang  string `json:"lang"`
				Value string `json:"value"`
			} `json:"message"`
		} `json:"odata.error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode odata.error: %v", err)
	}
	if body.ODataError.Message.Lang != "en-US" || body.ODataError.Message.Value == "" {
		t.Fatalf("expected en-US error message, got %+v", body.ODataError)
	}
	return body.ODataError.Code
}

func TestTableLegacyRoutesRejected(t *testing.T) {
	ts := setupServer(t)
	defer ts.Close()
	base := ts.URL + "/table/myaccount"

	// Create table via OData v3 first so legacy entity/table routes are tested
	// against an existing table as well as missing ones.
	_ = doTableRequest(t, "POST", base+"/Tables", `{"TableName":"users"}`, nil).Body.Close()

	// Empty-body POST /table/{account}/{table} is rejected (not a legacy CreateTable).
	resp := doTableRequest(t, "POST", base+"/users", "", nil)
	expectStatus(t, resp, 400)
	_ = resp.Body.Close()

	// Legacy DELETE /table/{account}/{table} is rejected with 405.
	resp = doTableRequest(t, "DELETE", base+"/users", "", nil)
	expectStatus(t, resp, 405)
	_ = resp.Body.Close()

	// Legacy 3-segment /table/{account}/{table}/{pk}/{rk} routes return 404.
	for _, method := range []string{"PUT", "GET", "DELETE"} {
		body := ""
		if method == "PUT" {
			body = `{"properties":{"name":"Mo"}}`
		}
		r := doTableRequest(t, method, base+"/users/partition1/row1", body, nil)
		expectStatus(t, r, 404)
		_ = r.Body.Close()
	}
}

func TestTableODataTableManagement(t *testing.T) {
	ts := setupServer(t)
	defer ts.Close()
	base := ts.URL + "/table/devstoreaccount1"

	// Create table -> 201
	resp := doTableRequest(t, "POST", base+"/Tables", `{"TableName":"Projects"}`, nil)
	expectStatus(t, resp, 201)
	if got := resp.Header.Get("DataServiceVersion"); got != "3.0;" {
		t.Fatalf("expected DataServiceVersion=3.0;, got %q", got)
	}
	m := decodeJSON(t, resp)
	_ = resp.Body.Close()
	if m["TableName"] != "Projects" {
		t.Fatalf("expected TableName=Projects, got %v", m["TableName"])
	}

	// Duplicate table (case-insensitive) -> 409 TableAlreadyExists
	resp = doTableRequest(t, "POST", base+"/Tables", `{"TableName":"projects"}`, nil)
	expectStatus(t, resp, 409)
	if code := decodeODataErrorCode(t, resp); code != "TableAlreadyExists" {
		t.Fatalf("expected TableAlreadyExists, got %q", code)
	}
	_ = resp.Body.Close()

	// Create table with Prefer: return-no-content -> 204
	resp = doTableRequest(t, "POST", base+"/Tables", `{"TableName":"AuditLogs"}`, map[string]string{
		"Prefer": "return-no-content",
	})
	_ = resp.Body.Close()
	expectStatus(t, resp, 204)

	// List tables -> 200 with both tables sorted
	resp = doTableRequest(t, "GET", base+"/Tables", "", nil)
	expectStatus(t, resp, 200)
	listBody := decodeJSON(t, resp)
	_ = resp.Body.Close()
	vals := listBody["value"].([]interface{})
	if len(vals) != 2 {
		t.Fatalf("expected 2 tables, got %d: %v", len(vals), vals)
	}
	if vals[0].(map[string]interface{})["TableName"] != "AuditLogs" {
		t.Fatalf("expected AuditLogs first, got %v", vals[0])
	}

	// Delete table -> 204
	resp = doTableRequest(t, "DELETE", base+"/Tables('AuditLogs')", "", nil)
	_ = resp.Body.Close()
	expectStatus(t, resp, 204)

	// Delete missing table -> 404 ResourceNotFound
	resp = doTableRequest(t, "DELETE", base+"/Tables('AuditLogs')", "", nil)
	expectStatus(t, resp, 404)
	if code := decodeODataErrorCode(t, resp); code != "ResourceNotFound" {
		t.Fatalf("expected ResourceNotFound, got %q", code)
	}
	_ = resp.Body.Close()
}

func TestTableODataEntityCRUDAndETags(t *testing.T) {
	ts := setupServer(t)
	defer ts.Close()
	base := ts.URL + "/table/devstoreaccount1"

	// Create table
	_ = doTableRequest(t, "POST", base+"/Tables", `{"TableName":"Items"}`, nil).Body.Close()

	// Insert entity -> 201 with flat properties, ETag, Timestamp, @odata.type
	resp := doTableRequest(t, "POST", base+"/Items", `{
		"PartitionKey": "org/1",
		"RowKey": "it's-a-key",
		"Title": "Widget",
		"Count": 5,
		"Active": true,
		"BigNum": "9007199254740993",
		"BigNum@odata.type": "Edm.Int64"
	}`, nil)
	expectStatus(t, resp, 201)
	etag1 := resp.Header.Get("ETag")
	if etag1 == "" {
		t.Fatal("expected ETag header")
	}
	created := decodeJSON(t, resp)
	_ = resp.Body.Close()
	if created["Title"] != "Widget" || created["Timestamp"] == "" || created["odata.etag"] != etag1 {
		t.Fatalf("unexpected created entity: %+v", created)
	}
	if created["BigNum@odata.type"] != "Edm.Int64" {
		t.Fatalf("expected BigNum@odata.type preserved, got %+v", created)
	}

	// Duplicate insert -> 409 EntityAlreadyExists
	resp = doTableRequest(t, "POST", base+"/Items", `{"PartitionKey":"org/1","RowKey":"it's-a-key","Title":"Dup"}`, nil)
	expectStatus(t, resp, 409)
	if code := decodeODataErrorCode(t, resp); code != "EntityAlreadyExists" {
		t.Fatalf("expected EntityAlreadyExists, got %q", code)
	}
	_ = resp.Body.Close()

	// GET with URL-encoded slash (%2F) and OData doubled single quote ('')
	entityURL := base + "/Items(PartitionKey='org%2F1',RowKey='it''s-a-key')"
	resp = doTableRequest(t, "GET", entityURL, "", nil)
	expectStatus(t, resp, 200)
	got := decodeJSON(t, resp)
	_ = resp.Body.Close()
	if got["PartitionKey"] != "org/1" || got["RowKey"] != "it's-a-key" || got["Title"] != "Widget" {
		t.Fatalf("unexpected get entity: %+v", got)
	}

	// MERGE with wrong ETag -> 412 UpdateConditionNotSatisfied
	resp = doTableRequest(t, "MERGE", entityURL, `{"Extra":"v1"}`, map[string]string{
		"If-Match": `W/"datetime'2000-01-01T00%3A00%3A00.0000000Z'"`,
	})
	expectStatus(t, resp, 412)
	if code := decodeODataErrorCode(t, resp); code != "UpdateConditionNotSatisfied" {
		t.Fatalf("expected UpdateConditionNotSatisfied, got %q", code)
	}
	_ = resp.Body.Close()

	// MERGE with matching ETag -> 204 + new ETag, preserves existing properties
	resp = doTableRequest(t, "MERGE", entityURL, `{"Extra":"v1"}`, map[string]string{
		"If-Match": etag1,
	})
	expectStatus(t, resp, 204)
	etag2 := resp.Header.Get("ETag")
	_ = resp.Body.Close()
	if etag2 == "" || etag2 == etag1 {
		t.Fatalf("expected ETag to change after merge: %q -> %q", etag1, etag2)
	}

	resp = doTableRequest(t, "GET", entityURL, "", nil)
	got = decodeJSON(t, resp)
	_ = resp.Body.Close()
	if got["Title"] != "Widget" || got["Extra"] != "v1" {
		t.Fatalf("merge should keep Title and add Extra, got %+v", got)
	}

	// PATCH upsert (no If-Match) creates a new entity
	upsertURL := base + "/Items(PartitionKey='p2',RowKey='r2')"
	resp = doTableRequest(t, "PATCH", upsertURL, `{"Title":"Upserted"}`, nil)
	expectStatus(t, resp, 204)
	_ = resp.Body.Close()

	resp = doTableRequest(t, "GET", upsertURL, "", nil)
	expectStatus(t, resp, 200)
	got = decodeJSON(t, resp)
	_ = resp.Body.Close()
	if got["Title"] != "Upserted" {
		t.Fatalf("expected Upserted, got %+v", got)
	}

	// PUT replace removes unspecified properties
	resp = doTableRequest(t, "PUT", entityURL, `{"Title":"Replaced"}`, map[string]string{
		"If-Match": etag2,
	})
	expectStatus(t, resp, 204)
	etag3 := resp.Header.Get("ETag")
	_ = resp.Body.Close()

	resp = doTableRequest(t, "GET", entityURL, "", nil)
	got = decodeJSON(t, resp)
	_ = resp.Body.Close()
	if got["Title"] != "Replaced" || got["Extra"] != nil || got["Count"] != nil {
		t.Fatalf("PUT replace should drop unspecified properties, got %+v", got)
	}

	// DELETE with wrong ETag -> 412, then with matching ETag -> 204, then GET -> 404
	resp = doTableRequest(t, "DELETE", entityURL, "", map[string]string{"If-Match": etag1})
	expectStatus(t, resp, 412)
	_ = resp.Body.Close()

	resp = doTableRequest(t, "DELETE", entityURL, "", map[string]string{"If-Match": etag3})
	expectStatus(t, resp, 204)
	_ = resp.Body.Close()

	resp = doTableRequest(t, "GET", entityURL, "", nil)
	expectStatus(t, resp, 404)
	if code := decodeODataErrorCode(t, resp); code != "ResourceNotFound" {
		t.Fatalf("expected ResourceNotFound, got %q", code)
	}
	_ = resp.Body.Close()
}

func TestTableODataQueryFilterSelectTopPagination(t *testing.T) {
	ts := setupServer(t)
	defer ts.Close()
	base := ts.URL + "/table/devstoreaccount1"

	_ = doTableRequest(t, "POST", base+"/Tables", `{"TableName":"People"}`, nil).Body.Close()
	seed := []string{
		`{"PartitionKey":"eng","RowKey":"001","Name":"Alice","Age":30,"Active":true}`,
		`{"PartitionKey":"eng","RowKey":"002","Name":"Bob","Age":25,"Active":false}`,
		`{"PartitionKey":"eng","RowKey":"003","Name":"Cara","Age":40,"Active":true}`,
		`{"PartitionKey":"sales","RowKey":"001","Name":"Dan","Age":35,"Active":true}`,
	}
	for _, body := range seed {
		resp := doTableRequest(t, "POST", base+"/People", body, map[string]string{"Prefer": "return-no-content"})
		_ = resp.Body.Close()
		expectStatus(t, resp, 204)
	}

	// Complex $filter with parentheses, and/or, numeric + bool + string comparisons, plus $select
	filter := "(PartitionKey eq 'eng' and Age ge 30) or (PartitionKey eq 'sales' and Active eq true)"
	qURL := base + "/People()?$filter=" + url.QueryEscape(filter) + "&$select=RowKey,Name"
	resp := doTableRequest(t, "GET", qURL, "", nil)
	expectStatus(t, resp, 200)
	res := decodeJSON(t, resp)
	_ = resp.Body.Close()
	vals := res["value"].([]interface{})
	if len(vals) != 3 {
		t.Fatalf("expected 3 matched entities, got %d: %+v", len(vals), vals)
	}
	first := vals[0].(map[string]interface{})
	if first["Name"] != "Alice" || first["Age"] != nil {
		t.Fatalf("expected $select to include Name and omit Age, got %+v", first)
	}

	// $top + continuation headers
	resp = doTableRequest(t, "GET", base+"/People?$top=2", "", nil)
	expectStatus(t, resp, 200)
	nextPK := resp.Header.Get("x-ms-continuation-NextPartitionKey")
	nextRK := resp.Header.Get("x-ms-continuation-NextRowKey")
	page1 := decodeJSON(t, resp)["value"].([]interface{})
	_ = resp.Body.Close()
	if len(page1) != 2 || nextPK != "eng" || nextRK != "003" {
		t.Fatalf("unexpected page 1: len=%d next=(%q,%q)", len(page1), nextPK, nextRK)
	}

	resp = doTableRequest(t, "GET", base+"/People?$top=2&NextPartitionKey="+url.QueryEscape(nextPK)+"&NextRowKey="+url.QueryEscape(nextRK), "", nil)
	expectStatus(t, resp, 200)
	page2 := decodeJSON(t, resp)["value"].([]interface{})
	_ = resp.Body.Close()
	if len(page2) != 2 || resp.Header.Get("x-ms-continuation-NextPartitionKey") != "" {
		t.Fatalf("unexpected page 2: len=%d nextPK=%q", len(page2), resp.Header.Get("x-ms-continuation-NextPartitionKey"))
	}

	// Invalid $filter -> 400 InvalidInput
	resp = doTableRequest(t, "GET", base+"/People()?$filter="+url.QueryEscape("PartitionKey eq 'unterminated"), "", nil)
	expectStatus(t, resp, 400)
	if code := decodeODataErrorCode(t, resp); code != "InvalidInput" {
		t.Fatalf("expected InvalidInput, got %q", code)
	}
	_ = resp.Body.Close()
}

func TestTableSharedKeyAuthParity(t *testing.T) {
	ts := setupServer(t)
	defer ts.Close()
	acct := "tblsecureacct"
	_ = doRequest(t, "PUT", blobARMBase(ts)+"/"+acct, `{}`).Body.Close()

	// Unsigned request against ARM-registered account -> 403 AuthenticationFailed
	resp := doTableRequest(t, "GET", ts.URL+"/table/"+acct+"/Tables", "", nil)
	expectStatus(t, resp, 403)
	if code := decodeODataErrorCode(t, resp); code != "AuthenticationFailed" {
		t.Fatalf("expected AuthenticationFailed, got %q", code)
	}
	_ = resp.Body.Close()

	// Signed with Table SharedKey and SharedKeyLite -> 200 OK
	key, err := base64.StdEncoding.DecodeString(storageauth.DeterministicAccountKey(blobSub, blobRG, acct, "1"))
	if err != nil {
		t.Fatal(err)
	}
	for _, lite := range []bool{false, true} {
		req, err := http.NewRequest(http.MethodGet, ts.URL+"/table/"+acct+"/Tables", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("x-ms-date", time.Now().UTC().Format(http.TimeFormat))
		req.Header.Set("x-ms-version", "2019-02-02")
		req.Header.Set("Accept", "application/json;odata=minimalmetadata")
		if err := storageauth.SignTableSharedKey(req, acct, key, lite); err != nil {
			t.Fatal(err)
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		expectStatus(t, r, 200)
	}

	// DisableSharedKeyAuth configured at server construction bypasses verification.
	tsBypass := setupServerWithConfig(t, server.Config{DisableSharedKeyAuth: true})
	defer tsBypass.Close()
	_ = doRequest(t, "PUT", blobARMBase(tsBypass)+"/"+acct, `{}`).Body.Close()
	resp = doTableRequest(t, "GET", tsBypass.URL+"/table/"+acct+"/Tables", "", nil)
	_ = resp.Body.Close()
	expectStatus(t, resp, 200)
}
