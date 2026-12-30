// Package media accepts image uploads for the catalog.
package media

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"

	"golang.org/x/image/webp"

	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/storage"
	"sa-ecommerce/server/internal/utils"
)

// MaxImageBytes is the largest image accepted (RFC 0004 §1).
const MaxImageBytes = 5 << 20

// maxPixels bounds the memory one decode takes: a few KB can claim a huge
// canvas. A 24 MP photo still fits.
const maxPixels = 25_000_000

type format struct {
	ext    string
	config func(io.Reader) (image.Config, error)
	decode func(io.Reader) (image.Image, error)
}

// formats lists the accepted types, detected from the bytes, never from the
// file name or the client's Content-Type.
var formats = map[string]format{
	"image/jpeg": {"jpg", jpeg.DecodeConfig, jpeg.Decode},
	"image/png":  {"png", png.DecodeConfig, png.Decode},
	"image/webp": {"webp", webp.DecodeConfig, webp.Decode},
}

// check decodes the whole image: the first bytes alone are easy to forge.
func (f format) check(data []byte) error {
	cfg, err := f.config(bytes.NewReader(data))
	if err != nil {
		return apperror.New(apperror.ImageInvalid, "the file is not a readable image")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return apperror.New(apperror.ImageInvalid, "image must be at most 25 megapixels")
	}
	if _, err := f.decode(bytes.NewReader(data)); err != nil {
		return apperror.New(apperror.ImageInvalid, "the file is not a readable image")
	}
	return nil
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
	f, ok := formats[contentType]
	if !ok {
		return "", apperror.New(apperror.ImageInvalid, "image must be JPEG, PNG or WebP")
	}
	if err := f.check(data); err != nil {
		return "", err
	}
	now := clock.Now()
	key := fmt.Sprintf("products/%04d/%02d/%s.%s", now.Year(), now.Month(), utils.NewID(), f.ext)
	url, err := u.storage.Put(ctx, key, contentType, data)
	if err != nil {
		logger.ErrorCtx(ctx, "failed to store image", "error", err)
		return "", apperror.New(apperror.InternalError, "failed to store image")
	}
	return url, nil
}
