package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheHealthcheckAsksTheLocalServersPort(t *testing.T) {
	healthy := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !healthy || r.URL.Path != "/healthz" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	t.Setenv("BACKEND_HTTP_ADDR", "0.0.0.0:"+port)
	if err := commands["healthcheck"](nil); err != nil {
		t.Fatal(err)
	}
	healthy = false
	if err := commands["healthcheck"](nil); err == nil || !strings.Contains(err.Error(), "unhealthy: 503") {
		t.Fatalf("an unhealthy server: err = %v", err)
	}
	t.Setenv("BACKEND_HTTP_ADDR", "8080")
	if err := commands["healthcheck"](nil); err == nil || !strings.Contains(err.Error(), "parse address") {
		t.Fatalf("an address without a port: err = %v", err)
	}
}

func TestBackupAndRestoreNeedTheirDirectoriesAndADatabase(t *testing.T) {
	t.Setenv("BACKEND_DATABASE_URL", "")
	dir := t.TempDir()
	for _, tc := range []struct {
		command string
		args    []string
		want    string
	}{
		{"backup", []string{"--blobs", dir}, "usage: backend backup --out <snapshot-dir> --blobs <blobs-dir>"},
		{"restore", []string{"--in", dir}, "usage: backend restore --in <snapshot-dir> --blobs <blobs-dir>"},
		{"backup", []string{"--unknown"}, "parse flags"},
		{"restore", []string{"--in", dir, "--blobs", dir}, "database URL is required"},
		// Nothing listens on port 1.
		{"backup", []string{"--out", filepath.Join(dir, "snap"), "--blobs", dir, "--database-url", "postgres://127.0.0.1:1/finchie"}, "check schema"},
		{"restore", []string{"--in", dir, "--blobs", dir, "--database-url", "postgres://127.0.0.1:1/finchie"}, "read manifest.json"},
	} {
		if err := commands[tc.command](tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s %v: err = %v, want %q", tc.command, tc.args, err, tc.want)
		}
	}
}
