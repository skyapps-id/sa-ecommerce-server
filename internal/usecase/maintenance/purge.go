package maintenance

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/usecase/cashengine"
)

// lockTries is how often a busy store is asked to let go of its tables.
const lockTries = 3

// openingNote goes on the documents that carry balances over.
const openingNote = "Saldo awal setelah hapus transaksi"

func (u *Usecase) PreviewPurge(ctx context.Context) (*entity.PurgePreview, error) {
	p, err := u.Repo.Preview(ctx)
	if err != nil {
		return nil, internal(ctx, "failed to preview the purge", err)
	}
	return p, nil
}

func (u *Usecase) StartPurge(ctx context.Context, by usecase.DataActor, in usecase.PurgeInput) (*entity.DataJob, error) {
	if in.Scope != entity.PurgeTransactions && in.Scope != entity.PurgeAll {
		return nil, invalid("scope", "transactions or all")
	}
	p, err := u.Shop.Profile(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.StoreName) != strings.TrimSpace(p.Name) {
		return nil, invalid("store_name", "does not match")
	}
	if err := u.Auth.CheckAdminPassword(ctx, by.ID, in.Password); err != nil {
		return nil, err
	}
	schema, err := u.Repo.Tables(ctx)
	if err != nil {
		return nil, internal(ctx, "failed to list tables", err)
	}
	if names := unknown(schema); len(names) > 0 {
		// Wrongly kept or wrongly emptied: either is worse than not running.
		return nil, internal(ctx, "tables without a purge category", errors.New(strings.Join(names, ", ")))
	}
	j, err := u.begin(entity.DataJobPurge, in.Scope)
	if err != nil {
		return nil, err
	}
	u.work(ctx, func(ctx context.Context) error {
		err := u.purge(ctx, by, in.PurgeOptions, schema)
		if err != nil {
			logger.ErrorCtx(ctx, "purge failed, nothing was deleted", "scope", in.Scope, "error", err)
			return err
		}
		logger.InfoCtx(ctx, "purge done", "scope", in.Scope)
		return nil
	})
	return j, nil
}

// purge deletes all or nothing. The backup is made while the tables are held,
// so it has exactly what is then deleted.
func (u *Usecase) purge(ctx context.Context, by usecase.DataActor, opts entity.PurgeOptions, schema []string) error {
	// A wipe deletes its keys, and this backup should have a copy too.
	elsewhere := u.Files.Backups()
	var made *entity.Backup
	var err error
	for range lockTries {
		held := false
		err = u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
			locked, err := u.Repo.Lock(ctx, tx, among(schema, frozen()))
			if err != nil {
				return internal(ctx, "failed to lock the tables", err)
			}
			if !locked {
				held = true
				return busy()
			}
			if made, err = u.create(ctx, entity.BackupPreWipe); err != nil {
				return err
			}
			u.update(func(j *entity.DataJob) { j.Step = entity.DataStepDelete })
			if opts.Scope == entity.PurgeAll {
				return u.wipe(ctx, tx, by, among(schema, emptied(opts.Scope)))
			}
			return u.clear(ctx, tx, by, opts, among(schema, emptied(opts.Scope)))
		})
		if !held {
			break
		}
	}
	if err != nil {
		return err
	}
	u.record(ctx, by, "data.purge", made.Name, changes(opts))
	if opts.Scope != entity.PurgeAll {
		go u.CopyBackups(ctx)
		return nil
	}
	u.update(func(j *entity.DataJob) { j.Step = entity.DataStepCopy })
	u.copying.Lock()
	u.copyBackups(ctx, elsewhere)
	u.copying.Unlock()
	// The files have no owner any more. A leftover only takes up space.
	if err := u.Store.RemoveUploads(ctx, made.Name); err != nil {
		logger.WarnCtx(ctx, "failed to delete uploads after a wipe", "error", err)
	}
	if err := u.Reload(ctx); err != nil {
		logger.WarnCtx(ctx, "failed to reload providers after a wipe", "error", err)
	}
	return nil
}

func changes(o entity.PurgeOptions) []entity.AuditChange {
	out := []entity.AuditChange{{Field: "scope", New: string(o.Scope)}}
	if o.Scope == entity.PurgeTransactions {
		out = append(out, entity.AuditChange{Field: "keep_stock", New: o.KeepStock},
			entity.AuditChange{Field: "keep_cash", New: o.KeepCash}, entity.AuditChange{Field: "reset_numbers", New: o.ResetNumbers})
	}
	return out
}

func (u *Usecase) wipe(ctx context.Context, tx *gorm.DB, by usecase.DataActor, empty []string) error {
	if err := u.Repo.Truncate(ctx, tx, empty); err != nil {
		return internal(ctx, "failed to empty the tables", err)
	}
	if err := u.Repo.KeepBuiltIn(ctx, tx, by.SessionID); err != nil {
		return internal(ctx, "failed to reset the built-in data", err)
	}
	return nil
}

func (u *Usecase) clear(ctx context.Context, tx *gorm.DB, by usecase.DataActor, opts entity.PurgeOptions, empty []string) error {
	var cells []entity.StockCell
	var cash map[string]decimal.Decimal
	var err error
	if opts.KeepStock {
		if cells, err = u.Repo.StockCells(ctx, tx); err != nil {
			return internal(ctx, "failed to read stock", err)
		}
	}
	if opts.KeepCash {
		if cash, err = u.Repo.CashBalances(ctx, tx); err != nil {
			return internal(ctx, "failed to read cash balances", err)
		}
	}
	if err := u.Repo.Truncate(ctx, tx, empty); err != nil {
		return internal(ctx, "failed to empty the tables", err)
	}
	if err := u.Repo.StartOver(ctx, tx, opts.ResetNumbers, clock.Today()); err != nil {
		return internal(ctx, "failed to reset the counters", err)
	}
	if err := u.Stock.OpenStock(ctx, tx, by.ID, openingNote, cells); err != nil {
		return err
	}
	if err := u.Repo.DropEmptyBatches(ctx, tx); err != nil {
		return internal(ctx, "failed to delete empty batches", err)
	}
	for _, id := range slices.Sorted(maps.Keys(cash)) {
		if _, err := u.Cash.Open(ctx, tx, cashengine.Ref{Type: entity.RefCashAccount, ID: id, Number: "SALDO-AWAL",
			BusinessDate: clock.Today(), UserID: &by.ID, Notes: openingNote}, cash[id]); err != nil {
			return err
		}
	}
	return nil
}
