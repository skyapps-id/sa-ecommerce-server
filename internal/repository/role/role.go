// Package role stores the dashboard's roles (RFC 0021).
package role

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/repository/model"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.RoleRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) conn(ctx context.Context, tx *gorm.DB) *gorm.DB {
	if tx != nil {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *Repository) Lock(ctx context.Context, tx *gorm.DB) error {
	var id string
	return tx.WithContext(ctx).Raw("SELECT id FROM roles WHERE code = ? FOR UPDATE", entity.RoleOwner).Row().Scan(&id)
}

// withUsers counts each role's users; there are only as many as staff.
const withUsers = "roles.*, (SELECT count(*) FROM admin_roles ar WHERE ar.role_id = roles.id) AS users"

type row struct {
	model.Role
	Users int
}

func (m *row) toEntity() *entity.Role {
	r := m.Role.ToEntity()
	r.Users = m.Users
	return r
}

func (r *Repository) List(ctx context.Context) ([]entity.Role, error) {
	var ms []row
	if err := r.db.WithContext(ctx).Table("roles").Select(withUsers).
		Order(`array_position(ARRAY['owner','manager','orders','warehouse','finance','marketing'], code) NULLS LAST, lower(name)`).
		Scan(&ms).Error; err != nil {
		return nil, err
	}
	out := make([]entity.Role, len(ms))
	for i := range ms {
		out[i] = *ms[i].toEntity()
	}
	return out, nil
}

func (r *Repository) Find(ctx context.Context, tx *gorm.DB, id string) (*entity.Role, error) {
	var m row
	if err := r.conn(ctx, tx).Table("roles").Select(withUsers).Where("id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.toEntity(), nil
}

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, x *entity.Role) error {
	x.ID = utils.NewID()
	return r.conn(ctx, tx).Create(&model.Role{ID: x.ID, Name: x.Name, Permissions: x.Permissions}).Error
}

func (r *Repository) Update(ctx context.Context, tx *gorm.DB, x *entity.Role) error {
	return r.conn(ctx, tx).Model(&model.Role{}).Where("id = ?", x.ID).
		Updates(map[string]any{"name": x.Name, "permissions": model.JSONStrings(x.Permissions)}).Error
}

func (r *Repository) Delete(ctx context.Context, tx *gorm.DB, id string) error {
	return r.conn(ctx, tx).Where("id = ?", id).Delete(&model.Role{}).Error
}
