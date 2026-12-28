// Package storage defines where uploaded files go: local disk in development,
// S3-compatible object storage later (RFC 0004 open question 2).
package storage

import "context"

type ObjectStorage interface {
	// Put stores data under key and returns its public URL.
	Put(ctx context.Context, key, contentType string, data []byte) (url string, err error)
}
