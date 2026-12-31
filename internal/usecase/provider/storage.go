package provider

import (
	"context"
	"errors"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/storage"
	"sa-ecommerce/server/internal/ports/usecase"
)

// Object storage (RFC 0026). It gets a Usecase of its own, with no other kind
// of provider in it: only the Owner may say where backups go.

var _ usecase.StorageUsecase = (*Usecase)(nil)

const storageKey = "storage_routes"

func routeOf(r entity.StorageRoutes, use string) string {
	if use == entity.StorageBackups {
		return r.Backups
	}
	return r.Images
}

func bucketFor(r storage.Remote, use string) storage.Bucket {
	if use == entity.StorageBackups {
		return r.Backups()
	}
	return r.Images()
}

func (s *state) remote(id string) storage.Remote {
	for _, r := range s.remotes {
		if r.Name() == id {
			return r
		}
	}
	return nil
}

// ping asks the provider; the reason is its own when it said no.
func ping(ctx context.Context, id string, adapter any) (ok bool, reason string, tested bool) {
	p, can := adapter.(Pinger)
	if !can {
		return false, "", false
	}
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	err := p.Ping(ctx)
	if err == nil {
		return true, "", true
	}
	logger.WarnCtx(ctx, "provider test failed", "provider", id, "error", err)
	var no interface{ KeysRefused() string }
	if errors.As(err, &no) {
		reason = no.KeysRefused()
	}
	return false, reason, true
}

// mustWork keeps a storage account that does not work from being used: images
// would fail to upload, and backups quietly have no copy.
func mustWork(ctx context.Context, id string, adapter any) error {
	if ok, reason, tested := ping(ctx, id, adapter); tested && !ok {
		return apperror.New(apperror.StorageRefused, "the storage account did not pass its check").
			WithDetails(map[string]string{"connection": reason})
	}
	return nil
}

func (u *Usecase) StorageRoutes() entity.StorageRoutes { return u.now.Load().store }

func (u *Usecase) SaveStorageRoutes(ctx context.Context, in entity.StorageRoutes) error {
	u.saving.Lock()
	defer u.saving.Unlock()
	if err := u.load(ctx); err != nil {
		return err
	}
	st := u.now.Load()
	for _, use := range entity.StorageUses {
		id := routeOf(in, use)
		if id == "" {
			continue
		}
		r := st.remote(id)
		if r == nil || bucketFor(r, use) == nil {
			return invalid(use, "connect this provider first")
		}
		if id == routeOf(st.store, use) {
			continue
		}
		if err := mustWork(ctx, id, r); err != nil {
			return err
		}
	}
	return u.put(ctx, storageKey, in)
}

func (u *Usecase) Places() storage.Places { return places{u} }

type places struct{ u *Usecase }

func (p places) at(use string) storage.Remote {
	st := p.u.now.Load()
	if r := st.remote(routeOf(st.store, use)); r != nil && bucketFor(r, use) != nil {
		return r
	}
	return nil
}

func (p places) Images() storage.Remote  { return p.at(entity.StorageImages) }
func (p places) Backups() storage.Remote { return p.at(entity.StorageBackups) }
func (p places) All() []storage.Remote   { return p.u.now.Load().remotes }
