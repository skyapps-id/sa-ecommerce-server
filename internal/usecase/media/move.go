package media

import (
	"context"
	"errors"
	"io"
	"path"
	"regexp"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/storage"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.MediaUsecase = (*Usecase)(nil)

// moveWorkers copy at the same time: most of the work is waiting.
const moveWorkers = 6

const imagePrefix = "products/"

// imageKey is what UploadImage makes. Nothing else is read from a bucket for a
// visitor.
var imageKey = regexp.MustCompile(`^products/\d{4}/\d{2}/[0-9a-f-]{36}\.(jpg|png|webp)$`)

func typeOf(key string) string {
	ext := strings.TrimPrefix(path.Ext(key), ".")
	for name, f := range formats {
		if f.ext == ext {
			return name
		}
	}
	return "application/octet-stream"
}

// find looks where new images go first, then wherever else they may have gone.
func (u *Usecase) find(ctx context.Context, key string, first storage.Remote, not storage.Bucket) (io.ReadCloser, int64, error) {
	var from []storage.Bucket
	if first != nil {
		from = append(from, first.Images())
	}
	for _, r := range u.places.All() {
		if b := r.Images(); b != nil && (first == nil || r.Name() != first.Name()) {
			from = append(from, b)
		}
	}
	var failed error
	for _, b := range from {
		if b == not {
			continue
		}
		body, size, err := b.Get(ctx, key)
		if err == nil {
			return body, size, nil
		}
		if !errors.Is(err, storage.ErrNotFound) {
			failed = err
		}
	}
	if failed != nil {
		return nil, 0, failed
	}
	return nil, 0, storage.ErrNotFound
}

func (u *Usecase) OpenImage(ctx context.Context, key string) (io.ReadCloser, string, int64, error) {
	if !imageKey.MatchString(key) {
		return nil, "", 0, apperror.New(apperror.NotFound, "image not found")
	}
	body, size, err := u.find(ctx, key, u.places.Active(), nil)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, "", 0, apperror.New(apperror.NotFound, "image not found")
	}
	if err != nil {
		logger.ErrorCtx(ctx, "failed to read image", "key", key, "error", err)
		return nil, "", 0, apperror.New(apperror.StorageFailed, "failed to read image").WithCause(err)
	}
	return body, typeOf(key), size, nil
}

func (u *Usecase) MoveImages(ctx context.Context, progress func(entity.ImageMove)) error {
	to, base := u.target()
	bases := []string{u.url}
	for _, r := range u.places.All() {
		if at := r.ImageURL(); at != "" && r.Images() != nil {
			bases = append(bases, at)
		}
	}
	keys := map[string]bool{}
	for _, b := range bases {
		found, err := u.links.ImageKeys(ctx, b)
		if err != nil {
			return failed(ctx, "failed to read image links", apperror.InternalError, err)
		}
		for _, k := range found {
			if imageKey.MatchString(k) {
				keys[k] = true
			}
		}
	}
	have, err := to.List(ctx, imagePrefix)
	if err != nil {
		return failed(ctx, "failed to list images", apperror.StorageFailed, err)
	}
	n := entity.ImageMove{Total: len(keys)}
	for _, o := range have {
		if keys[o.Key] {
			delete(keys, o.Key)
			n.Done++
		}
	}
	progress(n)

	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(moveWorkers)
	for key := range keys {
		g.Go(func() error {
			err := u.copy(gctx, key, to)
			if err != nil && !errors.Is(err, storage.ErrNotFound) {
				return err
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				n.Missing++
				logger.WarnCtx(ctx, "image to move not found", "key", key)
			} else {
				n.Done++
			}
			progress(n)
			return nil
		})
	}
	// The links last: until every file is there, the old ones hold.
	if err := g.Wait(); err != nil {
		return failed(ctx, "failed to copy images", apperror.StorageFailed, err)
	}
	for _, b := range bases {
		if b == base {
			continue
		}
		if err := u.links.Rebase(ctx, b, base); err != nil {
			return failed(ctx, "failed to change image links", apperror.InternalError, err)
		}
	}
	return nil
}

func (u *Usecase) copy(ctx context.Context, key string, to storage.Bucket) error {
	var body io.ReadCloser
	var size int64
	err := storage.ErrNotFound
	if to != u.disk {
		body, size, err = u.disk.Get(ctx, key)
	}
	if errors.Is(err, storage.ErrNotFound) {
		body, size, err = u.find(ctx, key, nil, to)
	}
	if err != nil {
		return err
	}
	defer body.Close()
	return to.Put(ctx, key, typeOf(key), size, body)
}

func failed(ctx context.Context, msg, code string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(code, msg).WithCause(err)
}
