package usecase

import (
	"context"
	"io"

	"sa-ecommerce/server/internal/entity"
)

// MaintenanceUsecase backs the store up and empties it (RFC 0025).
type MaintenanceUsecase interface {
	Backups(ctx context.Context) ([]entity.Backup, error)
	// KeepDaily is how many daily backups stay; 0 when they are off.
	KeepDaily() int
	// StartBackup answers DATA_BUSY while another job runs.
	StartBackup(ctx context.Context, by DataActor) (*entity.DataJob, error)
	OpenBackup(ctx context.Context, by DataActor, name string) (io.ReadSeekCloser, *entity.Backup, error)
	DeleteBackup(ctx context.Context, name string) error
	// RunDaily makes today's backup once it is due.
	RunDaily(ctx context.Context)

	PreviewPurge(ctx context.Context) (*entity.PurgePreview, error)
	// StartPurge wants the Owner's password and the store's name typed in. A
	// backup comes first; without one nothing is deleted.
	StartPurge(ctx context.Context, by DataActor, in PurgeInput) (*entity.DataJob, error)
	// Job is the last one of this server, nil when there was none.
	Job() *entity.DataJob
}

// DataActor is who asks, for the audit log.
type DataActor struct {
	ID        string
	Name      string
	SessionID string
	IP        string
	UserAgent string
}

type PurgeInput struct {
	entity.PurgeOptions
	Password  string
	StoreName string
}
