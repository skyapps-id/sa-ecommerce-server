// Package storage defines where files go: this server's disk, or object
// storage the Owner connects (RFC 0026).
package storage

import (
	"context"
	"errors"
	"io"
)

var ErrNotFound = errors.New("file not found")

type Object struct {
	Key   string
	Bytes int64
}

// Bucket holds files by key. A file is there whole or not at all.
type Bucket interface {
	Put(ctx context.Context, key, contentType string, size int64, r io.Reader) error
	// Get answers ErrNotFound for a key that is not there.
	Get(ctx context.Context, key string) (body io.ReadCloser, size int64, err error)
	List(ctx context.Context, prefix string) ([]Object, error)
	// Delete is fine with a key that is not there.
	Delete(ctx context.Context, key string) error
}

// Remote is an object storage account and the buckets given for it.
type Remote interface {
	Name() string
	// Images is nil without a bucket for them.
	Images() Bucket
	// ImageURL is where browsers read Images, without a slash at the end; empty
	// when they cannot, and this server passes them on.
	ImageURL() string
	// Backups is nil without a bucket for them. Nobody else may read it.
	Backups() Bucket
}

// Places are where files go now.
type Places interface {
	// Images is nil when they stay on this server.
	Images() Remote
	// Backups is nil when no copy is kept elsewhere.
	Backups() Remote
	// All are the accounts connected, in use or not.
	All() []Remote
}
