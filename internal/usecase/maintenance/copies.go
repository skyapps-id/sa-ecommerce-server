package maintenance

import (
	"context"
	"maps"
	"slices"
	"strings"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/storage"
	"sa-ecommerce/server/internal/ports/usecase"
)

// Copies of backups in object storage (RFC 0026 §4). What is there is asked
// each time, so nothing about it is kept in the database a restore replaces.

const copyPrefix = "backups/"

func (u *Usecase) Copies() entity.BackupCopies {
	u.mu.Lock()
	defer u.mu.Unlock()
	c := u.copies
	c.Names = maps.Clone(c.Names)
	return c
}

func (u *Usecase) setCopies(fn func(c *entity.BackupCopies)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	fn(&u.copies)
}

func (u *Usecase) CopyBackups(ctx context.Context) {
	if !u.copying.TryLock() {
		return // The round that runs, or the next one, does it.
	}
	defer u.copying.Unlock()
	u.copyBackups(ctx, u.Files.Backups())
}

// copyBackups is for who holds copying.
func (u *Usecase) copyBackups(ctx context.Context, r storage.Remote) {
	if r == nil {
		u.setCopies(func(c *entity.BackupCopies) { *c = entity.BackupCopies{} })
		return
	}
	u.setCopies(func(c *entity.BackupCopies) {
		if c.Provider != r.Name() {
			*c = entity.BackupCopies{Provider: r.Name(), Names: map[string]bool{}}
		}
		c.Running = true
	})
	err := u.copyTo(ctx, r.Backups())
	if err != nil {
		logger.ErrorCtx(ctx, "failed to copy backups", "provider", r.Name(), "error", err)
	}
	now := clock.Now()
	u.setCopies(func(c *entity.BackupCopies) { c.Running, c.Failed, c.At = false, err != nil, &now })
}

func (u *Usecase) copyTo(ctx context.Context, b storage.Bucket) error {
	there, err := b.List(ctx, copyPrefix)
	if err != nil {
		return err
	}
	size := map[string]int64{}
	for _, o := range there {
		size[strings.TrimPrefix(o.Key, copyPrefix)] = o.Bytes
	}
	list, err := u.Store.List()
	if err != nil {
		return err
	}
	done := map[string]bool{}
	for _, x := range list {
		if n, ok := size[x.Name]; ok && n == x.Bytes {
			done[x.Name] = true
		}
	}
	u.setCopies(func(c *entity.BackupCopies) { c.Names = maps.Clone(done) })
	// The newest first: it matters most.
	for _, x := range list {
		if done[x.Name] {
			continue
		}
		if err := u.copyOne(ctx, b, x.Name); err != nil {
			return err
		}
		size[x.Name], done[x.Name] = x.Bytes, true
		u.setCopies(func(c *entity.BackupCopies) { c.Names[x.Name] = true })
		logger.InfoCtx(ctx, "backup copied", "name", x.Name)
	}
	// What is still on this server would only be copied again.
	for _, name := range u.Store.Expired(slices.Collect(maps.Keys(size))) {
		if !done[name] {
			if err := b.Delete(ctx, copyPrefix+name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (u *Usecase) copyOne(ctx context.Context, b storage.Bucket, name string) error {
	f, x, err := u.Store.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	return b.Put(ctx, copyPrefix+name, "application/octet-stream", x.Bytes, f)
}

// deleteCopy goes before the backup itself: one deleted for good must not live
// on elsewhere.
func (u *Usecase) deleteCopy(ctx context.Context, name string) error {
	r := u.Files.Backups()
	if r == nil {
		return nil
	}
	if err := r.Backups().Delete(ctx, copyPrefix+name); err != nil {
		logger.ErrorCtx(ctx, "failed to delete the copy of a backup", "name", name, "error", err)
		return apperror.New(apperror.StorageFailed, "the copy was not deleted, so the backup was not either").WithCause(err)
	}
	return nil
}

func (u *Usecase) StartMoveImages(ctx context.Context, by usecase.DataActor) (*entity.DataJob, error) {
	j, err := u.begin(entity.DataJobImages, "")
	if err != nil {
		return nil, err
	}
	u.work(ctx, func(ctx context.Context) error {
		err := u.Images.MoveImages(ctx, func(n entity.ImageMove) { u.update(func(j *entity.DataJob) { j.Images = n }) })
		if err == nil {
			u.record(ctx, by, "data.move_images", "", nil)
		}
		return err
	})
	return j, nil
}
