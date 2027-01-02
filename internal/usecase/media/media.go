// Package media accepts image uploads, and keeps them where the Owner chose
// (RFC 0026).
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
	"strings"

	"golang.org/x/image/webp"

	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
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
	disk storage.Bucket
	// url is where this server serves disk, and what other places cannot.
	url    string
	places storage.Places
	links  repository.ImageLinkRepository
	web    *http.Client
	// local lets images come from this machine and without https (development).
	local bool
}

func NewUsecase(disk storage.Bucket, url string, places storage.Places, links repository.ImageLinkRepository, local bool) *Usecase {
	return &Usecase{disk: disk, url: strings.TrimRight(url, "/"), places: places, links: links, web: web(local), local: local}
}

// target is where new images go, and what their links start with.
func (u *Usecase) target() (storage.Bucket, string) {
	r := u.places.Active()
	if r == nil {
		return u.disk, u.url
	}
	if r.ImageURL() == "" {
		return r.Images(), u.url
	}
	return r.Images(), r.ImageURL()
}

// CheckImage tells what an uploaded image is, refusing anything else.
func CheckImage(data []byte) (contentType string, err error) {
	if len(data) == 0 || len(data) > MaxImageBytes {
		return "", apperror.New(apperror.ImageInvalid, "image must be 1 byte to 5 MB")
	}
	contentType = http.DetectContentType(data)
	f, ok := formats[contentType]
	if !ok {
		return "", apperror.New(apperror.ImageInvalid, "image must be JPEG, PNG or WebP")
	}
	return contentType, f.check(data)
}

// UploadImage stores a product image under products/YYYY/MM/<uuid>.<ext>.
func (u *Usecase) UploadImage(ctx context.Context, data []byte) (string, error) {
	contentType, err := CheckImage(data)
	if err != nil {
		return "", err
	}
	f := formats[contentType]
	now := clock.Now()
	key := fmt.Sprintf("products/%04d/%02d/%s.%s", now.Year(), now.Month(), utils.NewID(), f.ext)
	to, base := u.target()
	if err := to.Put(ctx, key, contentType, int64(len(data)), bytes.NewReader(data)); err != nil {
		logger.ErrorCtx(ctx, "failed to store image", "error", err)
		return "", apperror.New(apperror.StorageFailed, "failed to store image").WithCause(err)
	}
	return base + "/" + key, nil
}
