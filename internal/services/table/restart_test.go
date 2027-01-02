package table

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/kewalaka/miniblue/internal/store"
)

func openRestartStore(t *testing.T) (*store.Store, func() *store.Store) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *store.Store {
		t.Helper()
		st, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	return open(), open
}

func doReq(s *store.Store, method, path, body string, hdr map[string]string) *httptest.ResponseRecorder {
	r := chi.NewRouter()
	NewHandler(s).Register(r)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestHandlersAfterRestart(t *testing.T) {
	s, restart := openRestartStore(t)
	const acct = "/table/devstoreaccount1"

	w := doReq(s, http.MethodPost, acct+"/Tables", `{"TableName":"Orders"}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create table: %d %s", w.Code, w.Body)
	}

	w = doReq(s, http.MethodPost, acct+"/Orders", `{
		"PartitionKey": "p1",
		"RowKey": "r1",
		"Amount": 42,
		"BigId": "9007199254740993",
		"BigId@odata.type": "Edm.Int64",
		"Active": true
	}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("insert entity: %d %s", w.Code, w.Body)
	}
	etag1 := w.Header().Get("ETag")
	if etag1 == "" {
		t.Fatal("expected ETag header on insert")
	}

	// Restart before listing tables.
	s = restart()
	w = doReq(s, http.MethodGet, acct+"/Tables", "", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"TableName":"Orders"`) {
		t.Fatalf("list tables after restart: %d %s", w.Code, w.Body)
	}

	// Restart before reading single entity.
	s = restart()
	w = doReq(s, http.MethodGet, acct+"/Orders(PartitionKey='p1',RowKey='r1')", "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("get entity after restart: %d %s", w.Code, w.Body)
	}
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["BigId"] != "9007199254740993" || got["BigId@odata.type"] != "Edm.Int64" {
		t.Fatalf("typed property lost across restart: %+v", got)
	}
	if got["odata.etag"] != etag1 {
		t.Fatalf("expected etag %q, got %v", etag1, got["odata.etag"])
	}

	// Restart before querying with $filter.
	s = restart()
	w = doReq(s, http.MethodGet, acct+"/Orders()?$filter=Active%20eq%20true%20and%20Amount%20gt%2010", "", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"RowKey":"r1"`) {
		t.Fatalf("query after restart: %d %s", w.Code, w.Body)
	}

	// Restart before MERGE with If-Match.
	s = restart()
	w = doReq(s, "MERGE", acct+"/Orders(PartitionKey='p1',RowKey='r1')", `{"Note":"merged"}`, map[string]string{
		"If-Match": etag1,
	})
	if w.Code != http.StatusNoContent {
		t.Fatalf("merge after restart: %d %s", w.Code, w.Body)
	}
	etag2 := w.Header().Get("ETag")
	if etag2 == "" || etag2 == etag1 {
		t.Fatalf("expected new ETag after merge, old=%q new=%q", etag1, etag2)
	}

	// Restart and verify merged + original properties both persisted.
	s = restart()
	w = doReq(s, http.MethodGet, acct+"/Orders(PartitionKey='p1',RowKey='r1')", "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("get after merge restart: %d %s", w.Code, w.Body)
	}
	got = nil
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["Note"] != "merged" || got["Amount"] != float64(42) {
		t.Fatalf("expected merged properties, got %+v", got)
	}
}

func TestTableUnannotatedInt64Precision(t *testing.T) {
	s, restart := openRestartStore(t)
	const acct = "/table/acct1"

	if w := doReq(s, http.MethodPost, acct+"/Tables", `{"TableName":"Precision"}`, nil); w.Code != http.StatusCreated {
		t.Fatalf("create table: %d %s", w.Code, w.Body)
	}

	w := doReq(s, http.MethodPost, acct+"/Precision", `{"PartitionKey":"p1","RowKey":"r1","Seq":9007199254740993}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("insert entity: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(w.Body.String(), "9007199254740993") {
		t.Fatalf("insert response lost 64-bit integer precision: %s", w.Body)
	}

	// Restart to ensure persistence round-trip preserves 64-bit integer precision.
	s = restart()
	w = doReq(s, http.MethodGet, acct+"/Precision(PartitionKey='p1',RowKey='r1')", "", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "9007199254740993") {
		t.Fatalf("get after restart lost 64-bit integer precision: %d %s", w.Code, w.Body)
	}

	// $filter must distinguish 2^53+1 from 2^53.
	w = doReq(s, http.MethodGet, acct+"/Precision()?$filter=Seq%20eq%209007199254740993L", "", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"RowKey":"r1"`) {
		t.Fatalf("expected filter match for 9007199254740993L, got %d %s", w.Code, w.Body)
	}
	w = doReq(s, http.MethodGet, acct+"/Precision()?$filter=Seq%20eq%209007199254740992L", "", nil)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), `"RowKey":"r1"`) {
		t.Fatalf("unexpected filter match for rounded 9007199254740992L: %d %s", w.Code, w.Body)
	}

	// MERGE must keep existing 64-bit integer properties intact.
	w = doReq(s, "MERGE", acct+"/Precision(PartitionKey='p1',RowKey='r1')", `{"Note":"kept"}`, nil)
	if w.Code != http.StatusNoContent {
		t.Fatalf("merge entity: %d %s", w.Code, w.Body)
	}
	w = doReq(s, http.MethodGet, acct+"/Precision(PartitionKey='p1',RowKey='r1')", "", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "9007199254740993") {
		t.Fatalf("get after merge lost 64-bit integer precision: %d %s", w.Code, w.Body)
	}
}
