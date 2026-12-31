// Package backup defines where backups are made and kept (RFC 0025 §2).
package backup

import (
	"context"
	"errors"
	"io"

	"sa-ecommerce/server/internal/entity"
)

var (
	ErrNotFound = errors.New("backup not found")
	// ErrBusy: another backup is being made.
	ErrBusy = errors.New("another backup is running")
)

type Store interface {
	// Create backs up the database and the uploads. The file is checked before
	// it gets its name, so a listed backup is a whole one.
	Create(ctx context.Context, kind entity.BackupKind, storeName string) (*entity.Backup, error)
	// List has the newest first.
	List() ([]entity.Backup, error)
	Open(name string) (io.ReadSeekCloser, *entity.Backup, error)
	Delete(name string) error
	// Expired are the daily backups among names that need not be kept, by the
	// rule List follows.
	Expired(names []string) []string
	// RemoveUploads deletes the uploads that the backup holds, and no others.
	RemoveUploads(ctx context.Context, name string) error
}
