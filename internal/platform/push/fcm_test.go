package push_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/khanadnan10/orbit-hr-api/internal/platform/push"
)

func TestFCMSenderOAuthAndSend(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("marshal pkcs8: %v", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})

	credJSON, _ := json.Marshal(map[string]string{
		"project_id":   "orbit-hr-test",
		"client_email": "fcm@orbit-hr-test.iam.gserviceaccount.com",
		"private_key":  string(pemBytes),
	})

	var sentCount int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"ya29.test-token","expires_in":3600}`))
		case "/fcm/send":
			if r.Header.Get("Authorization") != "Bearer ya29.test-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			var body struct {
				Message struct {
					Token string `json:"token"`
				} `json:"message"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Message.Token == "stale-token" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":{"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`))
				return
			}
			sentCount++
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"name":"projects/orbit-hr-test/messages/1"}`))
		}
	}))
	defer srv.Close()

	sender, err := push.NewFCMSenderFromJSON(credJSON)
	if err != nil {
		t.Fatalf("new fcm sender: %v", err)
	}
	sender.SetEndpoints(srv.URL+"/oauth/token", srv.URL+"/fcm/send")

	ctx := context.Background()
	if err := sender.Send(ctx, "valid-fcm-token", "Leave Approved", "Your leave was approved", map[string]string{"type": "leave.approved"}); err != nil {
		t.Fatalf("send valid: %v", err)
	}
	if sentCount != 1 {
		t.Fatalf("expected 1 sent message, got %d", sentCount)
	}

	err = sender.Send(ctx, "stale-token", "Title", "Body", nil)
	if !errors.Is(err, push.ErrUnregisteredToken) {
		t.Fatalf("expected ErrUnregisteredToken, got %v", err)
	}
}
