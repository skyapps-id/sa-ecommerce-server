package usecase

import (
	"context"
	"io"

	"sa-ecommerce/server/internal/entity"
)

type MediaUsecase interface {
	// UploadImage checks the bytes are a JPEG, PNG or WebP of at most 5 MB and
	// returns the stored image's public URL.
	UploadImage(ctx context.Context, data []byte) (string, error)
	// OpenImage reads an image that is not on this server's disk from where it
	// is (RFC 0026).
	OpenImage(ctx context.Context, key string) (body io.ReadCloser, contentType string, size int64, err error)
	// FetchImage reads an image by its link: one of the store's own, or of
	// another site.
	FetchImage(ctx context.Context, link string) ([]byte, error)
	// MoveImages copies every image the store links to, to where new ones go,
	// and changes the links. The old files stay.
	MoveImages(ctx context.Context, progress func(entity.ImageMove)) error
}
