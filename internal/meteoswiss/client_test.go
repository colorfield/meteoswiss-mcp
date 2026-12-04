package meteoswiss

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// newSTACServer serves testdata/stac/items.json as the items listing, with
// its {{BASE}} placeholders pointing back at the test server.
func newSTACServer(t *testing.T) *httptest.Server {
	t.Helper()
	items, err := os.ReadFile("testdata/stac/items.json")
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	mux.HandleFunc("GET /api/stac/v1/collections/ch.meteoschweiz.ogd-local-forecasting/items",
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/geo+json")
			io.WriteString(w, strings.ReplaceAll(string(items), "{{BASE}}", srv.URL))
		})
	return srv
}

func newTestClient(srv *httptest.Server) *Client {
	c := NewClient("test")
	c.BaseURL = srv.URL
	return c
}

func TestLatestRunPicksNewestCompleteRun(t *testing.T) {
	srv := newSTACServer(t)

	run, err := newTestClient(srv).LatestRun(context.Background(), []string{"tre200px", "jp2000d0"})
	if err != nil {
		t.Fatalf("LatestRun: %v", err)
	}

	// 20261205-ch has no assets yet, and the 15:00 run lacks jp2000d0.
	if want := time.Date(2026, 12, 4, 14, 0, 0, 0, time.UTC); !run.RefTime.Equal(want) {
		t.Errorf("RefTime = %v, want %v", run.RefTime, want)
	}
	wantFiles := map[string]string{
		"tre200px": srv.URL + "/ch.meteoschweiz.ogd-local-forecasting/20261204-ch/vnut12.lssw.202612041400.tre200px.csv",
		"jp2000d0": srv.URL + "/ch.meteoschweiz.ogd-local-forecasting/20261204-ch/vnut12.lssw.202612041400.jp2000d0.csv",
	}
	for param, want := range wantFiles {
		if got := run.Files[param]; got != want {
			t.Errorf("Files[%s] = %q, want %q", param, got, want)
		}
	}
}

func TestLatestRunNoCompleteRun(t *testing.T) {
	srv := newSTACServer(t)

	if _, err := newTestClient(srv).LatestRun(context.Background(), []string{"zzz"}); err == nil {
		t.Error("want an error when no run has every parameter")
	}
}

func TestOpenSendsUserAgent(t *testing.T) {
	var userAgent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userAgent = r.Header.Get("User-Agent")
		io.WriteString(w, "ok")
	}))
	defer srv.Close()

	body, err := newTestClient(srv).Open(context.Background(), srv.URL+"/file.csv")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	body.Close()

	if !strings.HasPrefix(userAgent, "meteoswiss-mcp/") {
		t.Errorf("User-Agent = %q, want meteoswiss-mcp/...", userAgent)
	}
}

func TestOpenNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer srv.Close()

	_, err := newTestClient(srv).Open(context.Background(), srv.URL+"/file.csv")
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("err = %v, want an error mentioning 403", err)
	}
}
