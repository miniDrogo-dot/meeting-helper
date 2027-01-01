package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDownloadResumesAndChecks(t *testing.T) {
	t.Chdir(t.TempDir())
	body := []byte(strings.Repeat("0123456789abcdef", 60_000))
	sum := sha256.Sum256(body)
	calls, ranged := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		from := 0
		if h := r.Header.Get("Range"); h != "" {
			fmt.Sscanf(h, "bytes=%d-", &from)
			ranged++
			w.Header().Set("Content-Length", fmt.Sprint(len(body)-from))
			w.WriteHeader(206)
		} else {
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		}
		if calls == 1 { // the connection drops half way
			w.Write(body[:len(body)/2])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		w.Write(body[from:])
	}))
	defer srv.Close()
	m := &Models{st: map[string]*ModelStatus{}, notify: func() {}}
	st := &ModelStatus{}
	f := modelFile{path: "models/x/a.bin", url: srv.URL, sha: hex.EncodeToString(sum[:])}
	if err := m.fetch(context.Background(), st, f); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(f.path)
	if string(got) != string(body) || ranged != 1 || st.Done != int64(len(body)) {
		t.Fatalf("len %d ranged %d done %d", len(got), ranged, st.Done)
	}
	// a file that is not the one we expect must never be kept
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	bad := modelFile{path: "models/x/b.bin", url: srv.URL, sha: strings.Repeat("0", 64)}
	if err := m.fetch(ctx, st, bad); err == nil {
		t.Fatal("wrong file was accepted")
	}
	if _, err := os.Stat(bad.path); err == nil {
		t.Fatal("wrong file was kept")
	}
}
