package storage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Store abstracts private object storage (local filesystem for dev, R2/S3 for prod).
type Store interface {
	Backend() string
	Put(ctx context.Context, objectKey string, data []byte) error
	Get(ctx context.Context, objectKey string) ([]byte, error)
	Delete(ctx context.Context, objectKey string) error
}

// LocalStore stores private objects under a dedicated root directory (never served statically).
type LocalStore struct {
	rootDir string
}

func NewLocalStore(rootDir string) (*LocalStore, error) {
	abs, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("resolve storage root: %w", err)
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("create storage root: %w", err)
	}
	return &LocalStore{rootDir: abs}, nil
}

func (s *LocalStore) Backend() string { return "local" }

func (s *LocalStore) safePath(objectKey string) (string, error) {
	clean := filepath.Clean(objectKey)
	if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		return "", fmt.Errorf("invalid object key")
	}
	full := filepath.Join(s.rootDir, clean)
	if !strings.HasPrefix(full, s.rootDir+string(filepath.Separator)) {
		return "", fmt.Errorf("object key escapes storage root")
	}
	return full, nil
}

func (s *LocalStore) Put(_ context.Context, objectKey string, data []byte) error {
	p, err := s.safePath(objectKey)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return fmt.Errorf("mkdir object parent: %w", err)
	}
	return os.WriteFile(p, data, 0o640)
}

func (s *LocalStore) Get(_ context.Context, objectKey string) ([]byte, error) {
	p, err := s.safePath(objectKey)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

func (s *LocalStore) Delete(_ context.Context, objectKey string) error {
	p, err := s.safePath(objectKey)
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
