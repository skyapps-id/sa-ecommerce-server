// Package local stores uploads on disk; the router serves the directory.
package local

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"sa-ecommerce/server/internal/ports/storage"
)

var _ storage.ObjectStorage = (*Storage)(nil)

type Storage struct {
	dir     string
	baseURL string
}

func New(dir, baseURL string) *Storage {
	return &Storage{dir: dir, baseURL: strings.TrimRight(baseURL, "/")}
}

func (s *Storage) Put(_ context.Context, key, _ string, data []byte) (string, error) {
	clean := filepath.Clean("/" + key)
	path := filepath.Join(s.dir, clean)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("create upload dir: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("write upload: %w", err)
	}
	return s.baseURL + filepath.ToSlash(clean), nil
}
