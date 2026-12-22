package upload

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestUploadPartsSendsEachPartFromTheSource(t *testing.T) {
	data := []byte("aaaabbbbccccdd")
	const partSize = 4

	var mu sync.Mutex
	got := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.ContentLength != int64(len(body)) {
			t.Errorf("part %s: Content-Length %d, body %d", r.URL.Path, r.ContentLength, len(body))
		}
		mu.Lock()
		got[r.URL.Path] = body
		mu.Unlock()
		w.Header().Set("ETag", "etag"+r.URL.Path)
	}))
	defer srv.Close()

	var urls []PresignedURL
	for i := 1; i <= 4; i++ {
		urls = append(urls, PresignedURL{PartNumber: i, URL: fmt.Sprintf("%s/%d", srv.URL, i)})
	}

	var lastBytes int64
	parts, err := UploadParts(urls, bytes.NewReader(data), int64(len(data)), partSize, func(_, _ int, done, _ int64) { lastBytes = done })
	if err != nil {
		t.Fatal(err)
	}

	var joined []byte
	for i, p := range parts {
		if p.PartNumber != i+1 || p.ETag != fmt.Sprintf("etag/%d", i+1) {
			t.Errorf("part %d = %+v", i, p)
		}
		joined = append(joined, got[fmt.Sprintf("/%d", i+1)]...)
	}
	if !bytes.Equal(joined, data) {
		t.Errorf("server received %q, want %q", joined, data)
	}
	if lastBytes != int64(len(data)) {
		t.Errorf("progress ended at %d, want %d", lastBytes, len(data))
	}
}

func TestUploadPartsFollowsARedirect(t *testing.T) {
	var got []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new", http.StatusTemporaryRedirect)
			return
		}
		got, _ = io.ReadAll(r.Body)
		w.Header().Set("ETag", "ok")
	}))
	defer srv.Close()

	data := []byte("contenido")
	_, err := UploadParts([]PresignedURL{{PartNumber: 1, URL: srv.URL + "/old"}}, bytes.NewReader(data), int64(len(data)), 100, nil)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("got %q, err %v", got, err)
	}
}
