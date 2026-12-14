package adapters

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPSourceLimit(t *testing.T) {
	src := NewHTTPSource("/in")
	srv := httptest.NewServer(src.Handler())
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/in", "application/octet-stream", bytes.NewReader([]byte("valid")))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("valid request: expected 202, got %d", resp.StatusCode)
	}
	if len(src.ch) != 1 {
		t.Fatalf("valid request not enqueued: queue len = %d", len(src.ch))
	}

	resp, err = http.Post(srv.URL+"/in", "application/octet-stream", bytes.NewReader(bytes.Repeat([]byte("x"), 11<<20))) // 11 MiB > 10 MiB
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized: expected 413, got %d", resp.StatusCode)
	}
	if len(src.ch) != 1 {
		t.Fatalf("oversized request enqueued: queue len = %d", len(src.ch))
	}
}

func TestHTTPSourceExactLimit(t *testing.T) {
	src := NewHTTPSourceWith("/in", HTTPSourceOptions{MaxBodyBytes: 5})
	srv := httptest.NewServer(src.Handler())
	defer srv.Close()

	for _, tc := range []struct {
		body string
		want int
	}{
		{"12345", http.StatusAccepted},
		{"123456", http.StatusRequestEntityTooLarge},
	} {
		resp, err := http.Post(srv.URL+"/in", "application/octet-stream", bytes.NewReader([]byte(tc.body)))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Fatalf("body %q: expected %d, got %d", tc.body, tc.want, resp.StatusCode)
		}
	}
	if len(src.ch) != 1 {
		t.Fatalf("expected only the at-limit body enqueued, queue len = %d", len(src.ch))
	}
}
