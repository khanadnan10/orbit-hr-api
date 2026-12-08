package push

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var ErrUnregisteredToken = errors.New("fcm token is unregistered")

// Sender sends mobile/web push notifications.
type Sender interface {
	Send(ctx context.Context, token, title, body string, data map[string]string) error
}

type serviceAccount struct {
	ProjectID   string `json:"project_id"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

// FCMSender sends push notifications via Firebase Cloud Messaging HTTP v1 API using stdlib-only OAuth2 JWT.
type FCMSender struct {
	sa          serviceAccount
	privKey     *rsa.PrivateKey
	client      *http.Client
	fcmEndpoint string // overrideable for testing
	mu          sync.Mutex
	accessToken string
	expiresAt   time.Time
}

func NewFCMSenderFromJSON(credJSON []byte) (*FCMSender, error) {
	var sa serviceAccount
	if err := json.Unmarshal(credJSON, &sa); err != nil {
		return nil, fmt.Errorf("parse fcm credentials: %w", err)
	}
	if sa.ProjectID == "" || sa.ClientEmail == "" || sa.PrivateKey == "" {
		return nil, fmt.Errorf("fcm credentials missing project_id, client_email, or private_key")
	}
	if sa.TokenURI == "" {
		sa.TokenURI = "https://oauth2.googleapis.com/token"
	}

	block, _ := pem.Decode([]byte(sa.PrivateKey))
	if block == nil {
		return nil, fmt.Errorf("invalid PEM private_key in fcm credentials")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse private_key: %w", err)
	}
	rsaKey, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("fcm private_key is not RSA")
	}

	return &FCMSender{
		sa:          sa,
		privKey:     rsaKey,
		client:      &http.Client{Timeout: 10 * time.Second},
		fcmEndpoint: fmt.Sprintf("https://fcm.googleapis.com/v1/projects/%s/messages:send", sa.ProjectID),
	}, nil
}

// SetEndpoints overrides OAuth2 and FCM endpoints (for testing).
func (s *FCMSender) SetEndpoints(tokenURI, fcmEndpoint string) {
	s.sa.TokenURI = tokenURI
	s.fcmEndpoint = fcmEndpoint
}

func (s *FCMSender) Send(ctx context.Context, token, title, body string, data map[string]string) error {
	accessTok, err := s.getAccessToken(ctx)
	if err != nil {
		return err
	}

	payload := map[string]any{
		"message": map[string]any{
			"token": token,
			"notification": map[string]string{
				"title": title,
				"body":  body,
			},
			"data": data,
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.fcmEndpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessTok)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("fcm send: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusNotFound || strings.Contains(string(respBody), "UNREGISTERED") {
		return ErrUnregisteredToken
	}
	return fmt.Errorf("fcm send failed with status %d", resp.StatusCode)
}

func (s *FCMSender) getAccessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.accessToken != "" && time.Now().UTC().Add(30*time.Second).Before(s.expiresAt) {
		return s.accessToken, nil
	}

	assertion, err := s.signJWTAssertion()
	if err != nil {
		return "", err
	}

	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
	form.Set("assertion", assertion)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.sa.TokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fcm oauth token: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("fcm oauth token failed with status %d", resp.StatusCode)
	}

	var tokResp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tokResp); err != nil {
		return "", fmt.Errorf("decode fcm oauth token: %w", err)
	}
	if tokResp.ExpiresIn <= 0 {
		tokResp.ExpiresIn = 3600
	}
	s.accessToken = tokResp.AccessToken
	s.expiresAt = time.Now().UTC().Add(time.Duration(tokResp.ExpiresIn) * time.Second)
	return s.accessToken, nil
}

func (s *FCMSender) signJWTAssertion() (string, error) {
	now := time.Now().UTC()
	hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	claims, _ := json.Marshal(map[string]any{
		"iss":   s.sa.ClientEmail,
		"scope": "https://www.googleapis.com/auth/firebase.messaging",
		"aud":   s.sa.TokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(1 * time.Hour).Unix(),
	})

	input := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(claims)
	h := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.privKey, crypto.SHA256, h[:])
	if err != nil {
		return "", fmt.Errorf("sign fcm jwt: %w", err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}
