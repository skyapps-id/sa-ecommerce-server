package session

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.SessionRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) conn(ctx context.Context, tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, s *entity.Session) error {
	s.ID = utils.NewID()
	return r.conn(ctx, tx).Create(model.ToSessionModel(s)).Error
}

func (r *Repository) FindByHash(ctx context.Context, hash string) (*entity.Session, error) {
	var m model.Session
	if err := r.db.WithContext(ctx).Where("token_hash = ?", hash).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) Extend(ctx context.Context, id string, expiresAt, usedAt time.Time) error {
	return r.db.WithContext(ctx).Model(&model.Session{}).
		Where("id = ?", id).
		Updates(map[string]any{"expires_at": expiresAt, "last_used_at": usedAt}).Error
}

func (r *Repository) DeleteByHash(ctx context.Context, hash string) error {
	return r.db.WithContext(ctx).Where("token_hash = ?", hash).Delete(&model.Session{}).Error
}

func (r *Repository) DeleteBySubject(ctx context.Context, tx *gorm.DB, subjectType, subjectID, exceptID string) error {
	q := r.conn(ctx, tx).Where("subject_type = ? AND subject_id = ?", subjectType, subjectID)
	if exceptID != "" {
		q = q.Where("id <> ?", exceptID)
	}
	return q.Delete(&model.Session{}).Error
}

func (r *Repository) DeleteExpired(ctx context.Context, subjectType, subjectID string, now time.Time) error {
	return r.db.WithContext(ctx).
		Where("subject_type = ? AND subject_id = ? AND expires_at < ?", subjectType, subjectID, now).
		Delete(&model.Session{}).Error
}
