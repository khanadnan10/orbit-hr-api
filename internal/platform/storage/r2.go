package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// R2Config configures a private Cloudflare R2 (S3-compatible) bucket.
type R2Config struct {
	AccountID       string
	AccessKeyID     string
	SecretAccessKey string
	Bucket          string
	Endpoint        string // optional override (defaults to https://<AccountID>.r2.cloudflarestorage.com)
}

// R2Store implements Store against a private Cloudflare R2 bucket using AWS SigV4 (stdlib-only).
type R2Store struct {
	cfg    R2Config
	client *http.Client
	host   string
	base   string
}

func NewR2Store(cfg R2Config) (*R2Store, error) {
	if cfg.AccessKeyID == "" || cfg.SecretAccessKey == "" || cfg.Bucket == "" || (cfg.AccountID == "" && cfg.Endpoint == "") {
		return nil, fmt.Errorf("incomplete R2 configuration")
	}
	ep := strings.TrimRight(cfg.Endpoint, "/")
	if ep == "" {
		ep = fmt.Sprintf("https://%s.r2.cloudflarestorage.com", cfg.AccountID)
	}
	u, err := url.Parse(ep)
	if err != nil {
		return nil, fmt.Errorf("parse R2 endpoint: %w", err)
	}
	return &R2Store{
		cfg:    cfg,
		client: &http.Client{Timeout: 30 * time.Second},
		host:   u.Host,
		base:   ep,
	}, nil
}

func (s *R2Store) Backend() string { return "r2" }

func (s *R2Store) Put(ctx context.Context, objectKey string, data []byte) error {
	req, err := s.newSignedRequest(ctx, http.MethodPut, objectKey, data)
	if err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("r2 put: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("r2 put failed with status %d", resp.StatusCode)
	}
	return nil
}

func (s *R2Store) Get(ctx context.Context, objectKey string) ([]byte, error) {
	req, err := s.newSignedRequest(ctx, http.MethodGet, objectKey, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("r2 get: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("r2 get failed with status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 10<<20))
}

func (s *R2Store) Delete(ctx context.Context, objectKey string) error {
	req, err := s.newSignedRequest(ctx, http.MethodDelete, objectKey, nil)
	if err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("r2 delete: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("r2 delete failed with status %d", resp.StatusCode)
	}
	return nil
}

func (s *R2Store) newSignedRequest(ctx context.Context, method, objectKey string, payload []byte) (*http.Request, error) {
	cleanKey := strings.TrimLeft(objectKey, "/")
	canonicalURI := "/" + s.cfg.Bucket + "/" + cleanKey
	fullURL := s.base + canonicalURI

	var bodyReader io.Reader
	if payload != nil {
		bodyReader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sha256Hex(payload)

	req.Header.Set("Host", s.host)
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n", s.host, payloadHash, amzDate)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		method,
		canonicalURI,
		"",
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := dateStamp + "/auto/s3/aws4_request"
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+s.cfg.SecretAccessKey), dateStamp)
	kRegion := hmacSHA256(kDate, "auto")
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s.cfg.AccessKeyID, scope, signedHeaders, sig)
	req.Header.Set("Authorization", authHeader)
	return req, nil
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}
