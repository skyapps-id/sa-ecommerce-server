// Package maintenance backs the store up and empties it (RFC 0025).
package maintenance

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/backup"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/storage"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/usecase/cashengine"
	"sa-ecommerce/server/internal/utils"
)

var _ usecase.MaintenanceUsecase = (*Usecase)(nil)

// dailyHour is when a day's backup is due, in WIB: few people shop then.
const dailyHour = 2

// Stock brings back what was in stock as opening stock.
type Stock interface {
	OpenStock(ctx context.Context, tx *gorm.DB, actor, note string, cells []entity.StockCell) error
}

type Deps struct {
	Repo  repository.MaintenanceRepository
	Store backup.Store
	Auth  usecase.AuthUsecase
	Audit usecase.AuditUsecase
	Shop  usecase.StoreUsecase
	Stock Stock
	Cash  *cashengine.Engine
	// Reload has the providers read their settings again.
	Reload func(ctx context.Context) error
	// Files says where copies of backups go, Images moves the store's.
	Files     storage.Places
	Images    usecase.MediaUsecase
	TM        usecase.TransactionManager
	KeepDaily int
}

type Usecase struct {
	Deps
	mu     sync.Mutex
	job    *entity.DataJob
	copies entity.BackupCopies
	// copying is held by the one that copies or deletes backups elsewhere.
	copying sync.Mutex
}

func NewUsecase(d Deps) *Usecase { return &Usecase{Deps: d} }

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

func (u *Usecase) KeepDaily() int { return u.Deps.KeepDaily }

func (u *Usecase) Backups(ctx context.Context) ([]entity.Backup, error) {
	list, err := u.Store.List()
	if err != nil {
		return nil, internal(ctx, "failed to list backups", err)
	}
	return list, nil
}

func fileErr(ctx context.Context, err error) error {
	if errors.Is(err, backup.ErrNotFound) {
		return apperror.New(apperror.BackupNotFound, "backup not found")
	}
	return internal(ctx, "failed to read backup", err)
}

func (u *Usecase) OpenBackup(ctx context.Context, by usecase.DataActor, name string) (io.ReadSeekCloser, *entity.Backup, error) {
	f, b, err := u.Store.Open(name)
	if err != nil {
		return nil, nil, fileErr(ctx, err)
	}
	// It holds every customer: who took one is worth a line.
	u.record(ctx, by, "data.download_backup", name, nil)
	return f, b, nil
}

func (u *Usecase) DeleteBackup(ctx context.Context, name string) error {
	if !u.copying.TryLock() {
		return busy()
	}
	defer u.copying.Unlock()
	f, _, err := u.Store.Open(name)
	if err != nil {
		return fileErr(ctx, err)
	}
	_ = f.Close()
	if err := u.deleteCopy(ctx, name); err != nil {
		return err
	}
	if err := u.Store.Delete(name); err != nil {
		return fileErr(ctx, err)
	}
	return nil
}

// --- Jobs -------------------------------------------------------------------

func (u *Usecase) Job() *entity.DataJob {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.job == nil {
		return nil
	}
	j := *u.job
	return &j
}

// begin takes the one place there is for a job.
func (u *Usecase) begin(kind entity.DataJobKind, scope entity.PurgeScope) (*entity.DataJob, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.job != nil && u.job.Status == entity.DataJobRunning {
		return nil, busy()
	}
	u.job = &entity.DataJob{ID: utils.NewID(), Kind: kind, Scope: scope, Status: entity.DataJobRunning,
		Step: entity.DataStepBackup, StartedAt: clock.Now()}
	if kind == entity.DataJobImages {
		u.job.Step = entity.DataStepCopy
	}
	j := *u.job
	return &j, nil
}

func busy() error {
	return apperror.New(apperror.DataBusy, "another backup or purge is running, or the store is too busy")
}

func (u *Usecase) update(fn func(j *entity.DataJob)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	fn(u.job)
}

func (u *Usecase) end(err error) {
	now := clock.Now()
	u.update(func(j *entity.DataJob) {
		j.FinishedAt, j.Status = &now, entity.DataJobDone
		if err != nil {
			j.Status, j.Error = entity.DataJobFailed, apperror.InternalError
			if ae := (*apperror.AppError)(nil); errors.As(err, &ae) {
				j.Error = ae.BizCode
			}
		}
	})
}

// work runs a job that goes on after its request; a panic only ends the job.
func (u *Usecase) work(ctx context.Context, fn func(ctx context.Context) error) {
	ctx = context.WithoutCancel(ctx)
	go func() {
		err := errors.New("stopped")
		defer func() {
			if r := recover(); r != nil {
				logger.ErrorCtx(ctx, "data job panicked", "panic", r)
			}
			u.end(err)
		}()
		err = fn(ctx)
	}()
}

func (u *Usecase) create(ctx context.Context, kind entity.BackupKind) (*entity.Backup, error) {
	name := ""
	if p, err := u.Shop.Profile(ctx); err == nil {
		name = p.Name
	}
	b, err := u.Store.Create(ctx, kind, name)
	if errors.Is(err, backup.ErrBusy) {
		return nil, busy()
	}
	if err != nil {
		logger.ErrorCtx(ctx, "backup failed", "kind", kind, "error", err)
		return nil, apperror.New(apperror.BackupFailed, "the backup failed").WithCause(err)
	}
	u.update(func(j *entity.DataJob) { j.Backup = b.Name })
	logger.InfoCtx(ctx, "backup made", "name", b.Name, "bytes", b.Bytes)
	return b, nil
}

func (u *Usecase) StartBackup(ctx context.Context, by usecase.DataActor) (*entity.DataJob, error) {
	j, err := u.begin(entity.DataJobBackup, "")
	if err != nil {
		return nil, err
	}
	u.work(ctx, func(ctx context.Context) error {
		b, err := u.create(ctx, entity.BackupManual)
		if err == nil {
			u.record(ctx, by, "data.backup", b.Name, nil)
			go u.CopyBackups(ctx)
		}
		return err
	})
	return j, nil
}

// RunDaily also catches up after the server was off at the hour itself.
func (u *Usecase) RunDaily(ctx context.Context) {
	u.daily(ctx)
	u.CopyBackups(ctx)
}

func (u *Usecase) daily(ctx context.Context) {
	if u.Deps.KeepDaily < 1 {
		return
	}
	list, err := u.Store.List()
	if err != nil {
		logger.ErrorCtx(ctx, "failed to list backups", "error", err)
		return
	}
	for _, b := range list {
		if b.Kind == entity.BackupDaily && !b.CreatedAt.Before(lastDue(clock.Now())) {
			return
		}
	}
	if _, err := u.begin(entity.DataJobBackup, ""); err != nil {
		return // The next round tries again.
	}
	_, err = u.create(ctx, entity.BackupDaily)
	u.end(err)
}

// lastDue is the latest moment, up to now, that a daily backup was due.
func lastDue(now time.Time) time.Time {
	now = now.In(clock.Jakarta)
	due := time.Date(now.Year(), now.Month(), now.Day(), dailyHour, 0, 0, 0, clock.Jakarta)
	if now.Before(due) {
		due = due.AddDate(0, 0, -1)
	}
	return due
}

func (u *Usecase) record(ctx context.Context, by usecase.DataActor, action, label string, changes []entity.AuditChange) {
	u.Audit.Record(ctx, entity.AuditLog{AdminID: by.ID, Actor: by.Name, Action: action, Entity: "data", Label: label,
		Changes: changes, IP: by.IP, UserAgent: by.UserAgent})
}
