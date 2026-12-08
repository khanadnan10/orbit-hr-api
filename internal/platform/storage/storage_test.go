package storage_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/khanadnan10/orbit-hr-api/internal/platform/storage"
)

func TestLocalStorePathTraversalRejected(t *testing.T) {
	st, err := storage.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("new local store: %v", err)
	}
	if err := st.Put(context.Background(), "../../etc/passwd", []byte("bad")); err == nil {
		t.Fatalf("expected path traversal to be rejected")
	}
}

func TestR2StoreSigV4PutGetDelete(t *testing.T) {
	objects := make(map[string][]byte)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=ak_test/") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Header.Get("x-amz-date") == "" || r.Header.Get("x-amz-content-sha256") == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			objects[r.URL.Path] = b
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			b, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(b)
		case http.MethodDelete:
			delete(objects, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	r2, err := storage.NewR2Store(storage.R2Config{
		AccessKeyID:     "ak_test",
		SecretAccessKey: "sk_test_secret",
		Bucket:          "orbit-private",
		Endpoint:        srv.URL,
	})
	if err != nil {
		t.Fatalf("new r2 store: %v", err)
	}
	if r2.Backend() != "r2" {
		t.Fatalf("expected backend r2, got %s", r2.Backend())
	}

	ctx := context.Background()
	payload := []byte("hello-r2")
	if err := r2.Put(ctx, "org/1/doc.pdf", payload); err != nil {
		t.Fatalf("r2 put: %v", err)
	}
	got, err := r2.Get(ctx, "org/1/doc.pdf")
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("r2 get: got=%q err=%v", got, err)
	}
	if err := r2.Delete(ctx, "org/1/doc.pdf"); err != nil {
		t.Fatalf("r2 delete: %v", err)
	}
}
