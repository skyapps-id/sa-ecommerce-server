package usecase

import "context"

type MediaUsecase interface {
	// UploadImage checks the bytes are a JPEG, PNG or WebP of at most 5 MB and
	// returns the stored image's public URL.
	UploadImage(ctx context.Context, data []byte) (string, error)
}
