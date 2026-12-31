package provider

import (
	"context"
	"errors"

	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/storage"
	"sa-ecommerce/server/internal/ports/usecase"
)

// Object storage (RFC 0026). It gets a Usecase of its own, with no other kind
// of provider in it: only the Owner may say where backups go.

var _ usecase.StorageUsecase = (*Usecase)(nil)

const storageKey = "storage_active"

type storageRow struct {
	Provider string `json:"provider"`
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

func (u *Usecase) UseServer(ctx context.Context) error {
	u.saving.Lock()
	defer u.saving.Unlock()
	return u.put(ctx, storageKey, storageRow{})
}

func (u *Usecase) Places() storage.Places { return places{u} }

type places struct{ u *Usecase }

func (p places) Active() storage.Remote {
	st := p.u.now.Load()
	return st.remote(st.store)
}

func (p places) All() []storage.Remote { return p.u.now.Load().remotes }
