package tests

import (
	"path/filepath"
	"testing"

	"github.com/kewalaka/miniblue/internal/arm/armtest"
	"github.com/kewalaka/miniblue/internal/server"
)

func TestARMConformance(t *testing.T) {
	srv, err := server.New(server.Config{StatePath: filepath.Join(t.TempDir(), "state.json")})
	if err != nil {
		t.Fatal(err)
	}
	samples := append([]armtest.Sample{}, policySamples...)

	armtest.Coverage(t, srv.ARMRegistry(), samples)
	armtest.Run(t, srv.Handler(), srv.ARMRegistry(), samples)
}
