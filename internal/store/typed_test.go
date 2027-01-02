package store_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/kewalaka/miniblue/internal/store"
)

type widget struct {
	Name  string            `json:"name"`
	Count int               `json:"count"`
	Tags  map[string]string `json:"tags,omitempty"`
}

func TestGetAs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	want := widget{Name: "w", Count: 3, Tags: map[string]string{"env": "dev"}}
	if err := st.Put("w", want); err != nil {
		t.Fatalf("Put w: %v", err)
	}
	if err := st.Put("bad", []any{"x"}); err != nil {
		t.Fatalf("Put bad: %v", err)
	}

	for _, phase := range []string{"live", "after reopen"} {
		t.Run(phase, func(t *testing.T) {
			got, found, err := store.GetAs[widget](st, "w")
			if err != nil || !found || !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, found=%v, err=%v", got, found, err)
			}

			if _, found, err := store.GetAs[widget](st, "missing"); found || err != nil {
				t.Errorf("missing key: found=%v, err=%v", found, err)
			}

			if _, found, err := store.GetAs[widget](st, "bad"); !found || err == nil {
				t.Errorf("undecodable value: found=%v, err=%v", found, err)
			}
		})
		st, err = store.Open(path)
		if err != nil {
			t.Fatalf("reopen: %v", err)
		}
	}
}
