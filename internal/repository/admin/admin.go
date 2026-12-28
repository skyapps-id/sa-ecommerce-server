package admin

import (
	"context"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.AdminRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) FindByID(ctx context.Context, id string) (*entity.Admin, error) {
	var m model.Admin
	if err := r.db.WithContext(ctx).Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) FindByEmail(ctx context.Context, email string) (*entity.Admin, error) {
	var m model.Admin
	if err := r.db.WithContext(ctx).Where("email = ?", email).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) Create(ctx context.Context, a *entity.Admin) error {
	a.ID = utils.NewID()
	return r.db.WithContext(ctx).Create(model.ToAdminModel(a)).Error
}

func (r *Repository) TouchLogin(ctx context.Context, id string, at time.Time) error {
	return r.db.WithContext(ctx).Model(&model.Admin{}).
		Where("id = ?", id).
		UpdateColumn("last_login_at", at).Error
}
