// Package media provides media object storage backends (local disk and
// S3-compatible object storage) and image metadata probing.
package media

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Storage is the media object backend used by the API.
type Storage interface {
	Name() string
	Put(ctx context.Context, key string, data []byte, contentType string) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

var objectExtensions = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/gif":  ".gif",
	"image/webp": ".webp",
	"video/mp4":  ".mp4",
	"video/webm": ".webm",
	"audio/mpeg": ".mp3",
}

// ObjectKey returns the storage object key for an uploaded media ID and
// content type.
func ObjectKey(id, contentType string) string {
	ext := objectExtensions[contentType]
	if ext == "" {
		ext = ".bin"
	}
	return id + ext
}

// Local stores media objects as files under a directory.
type Local struct {
	Dir string
}

// NewLocal creates a local-disk media storage backend.
func NewLocal(dir string) *Local { return &Local{Dir: dir} }

func (l *Local) Name() string { return "local" }

func safeKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" || strings.ContainsAny(key, `/\`) || key == "." || key == ".." || strings.Contains(key, "..") {
		return "", fmt.Errorf("media: invalid object key %q", key)
	}
	return key, nil
}

func (l *Local) path(key string) (string, error) {
	key, err := safeKey(key)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(l.Dir) == "" {
		return "", errors.New("media: local media directory is not configured")
	}
	return filepath.Join(l.Dir, key), nil
}

// Put writes data atomically to the local media directory.
func (l *Local) Put(_ context.Context, key string, data []byte, _ string) error {
	target, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return fmt.Errorf("create media directory: %w", err)
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("store media file: %w", err)
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("store media file: %w", err)
	}
	return nil
}

// Get reads a media object from disk.
func (l *Local) Get(_ context.Context, key string) ([]byte, error) {
	target, err := l.path(key)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(target)
}

// Delete removes a media object from disk. Missing files are ignored.
func (l *Local) Delete(_ context.Context, key string) error {
	target, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
