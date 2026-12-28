// Package media accepts image uploads for the catalog.
package media

import (
	"context"
	"fmt"
	"net/http"

	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/storage"
	"sa-ecommerce/server/internal/utils"
)

// MaxImageBytes is the largest image accepted (RFC 0004 §1).
const MaxImageBytes = 5 << 20

// extensions lists the accepted types, detected from the bytes, never from the
// file name or the client's Content-Type.
var extensions = map[string]string{
	"image/jpeg": "jpg",
	"image/png":  "png",
	"image/webp": "webp",
}

type Usecase struct {
	storage storage.ObjectStorage
}

func NewUsecase(s storage.ObjectStorage) *Usecase {
	return &Usecase{storage: s}
}

// UploadImage stores a product image under products/YYYY/MM/<uuid>.<ext>.
func (u *Usecase) UploadImage(ctx context.Context, data []byte) (string, error) {
	if len(data) == 0 || len(data) > MaxImageBytes {
		return "", apperror.New(apperror.ImageInvalid, "image must be 1 byte to 5 MB")
	}
	contentType := http.DetectContentType(data)
	ext, ok := extensions[contentType]
	if !ok {
		return "", apperror.New(apperror.ImageInvalid, "image must be JPEG, PNG or WebP")
	}
	now := clock.Now()
	key := fmt.Sprintf("products/%04d/%02d/%s.%s", now.Year(), now.Month(), utils.NewID(), ext)
	url, err := u.storage.Put(ctx, key, contentType, data)
	if err != nil {
		logger.ErrorCtx(ctx, "failed to store image", "error", err)
		return "", apperror.New(apperror.InternalError, "failed to store image")
	}
	return url, nil
}
