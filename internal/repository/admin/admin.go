package admin

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/branch"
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

func (r *Repository) conn(ctx context.Context, tx ...*gorm.DB) *gorm.DB {
	if len(tx) > 0 && tx[0] != nil {
		return tx[0].WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

func (r *Repository) withRole(ctx context.Context, tx ...*gorm.DB) *gorm.DB {
	return r.conn(ctx, tx...).Table("admins a").
		Select(`a.*, r.id AS role_id, r.code AS role_code, r.name AS role_name, r.permissions AS role_permissions,
			COALESCE(r.code = 'owner', false) OR EXISTS (SELECT 1 FROM admin_branches b WHERE b.admin_id = a.id AND b.branch_id IS NULL) AS all_branches,
			(SELECT jsonb_agg(b.branch_id) FROM admin_branches b WHERE b.admin_id = a.id AND b.branch_id IS NOT NULL) AS branch_ids`).
		Joins("LEFT JOIN admin_roles ar ON ar.admin_id = a.id LEFT JOIN roles r ON r.id = ar.role_id")
}

func (r *Repository) FindByID(ctx context.Context, id string, tx ...*gorm.DB) (*entity.Admin, error) {
	var m model.AdminWithRole
	if err := r.withRole(ctx, tx...).Where("a.id = ?", id).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) FindByEmail(ctx context.Context, email string) (*entity.Admin, error) {
	var m model.AdminWithRole
	if err := r.withRole(ctx).Where("a.email = ?", email).Take(&m).Error; err != nil {
		return nil, err
	}
	return m.ToEntity(), nil
}

func (r *Repository) List(ctx context.Context, f entity.AdminFilter) ([]entity.Admin, bool, error) {
	q := r.withRole(ctx)
	if f.Query != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(f.Query) + "%"
		q = q.Where("a.name ILIKE ? OR a.email ILIKE ?", like, like)
	}
	if len(f.Roles) > 0 {
		q = q.Where("ar.role_id IN ?", f.Roles)
	}
	if f.Active != nil {
		q = q.Where("a.is_active = ?", *f.Active)
	}
	// Whoever works in the branch, also those who work in all of them.
	if cond := branch.Cond(ctx, "ab.branch_id"); cond != "TRUE" {
		q = q.Where("(r.code = 'owner' OR EXISTS (SELECT 1 FROM admin_branches ab WHERE ab.admin_id = a.id AND " + branch.OrCompany(cond, "ab.branch_id") + "))")
	}
	var ms []model.AdminWithRole
	if err := q.Order("a.is_active DESC, lower(a.name), a.id").Limit(f.Limit + 1).Offset((f.Page - 1) * f.Limit).
		Scan(&ms).Error; err != nil {
		return nil, false, err
	}
	more := len(ms) > f.Limit
	if more {
		ms = ms[:f.Limit]
	}
	out := make([]entity.Admin, len(ms))
	for i := range ms {
		out[i] = *ms[i].ToEntity()
	}
	return out, more, nil
}

func (r *Repository) Create(ctx context.Context, tx *gorm.DB, a *entity.Admin) error {
	a.ID = utils.NewID()
	db := r.conn(ctx, tx)
	if err := db.Create(model.ToAdminModel(a)).Error; err != nil {
		return err
	}
	if a.Role.Code == entity.RoleDemo {
		if err := db.Exec("INSERT INTO roles (id, code, name) VALUES (?, ?, 'Demo') ON CONFLICT (code) DO NOTHING", utils.NewID(), entity.RoleDemo).Error; err != nil {
			return err
		}
	}
	if a.Role.ID == "" {
		if err := db.Raw("SELECT id FROM roles WHERE code = ?", a.Role.Code).Row().Scan(&a.Role.ID); err != nil {
			return err
		}
	}
	return r.setRole(db, a)
}

func (r *Repository) setRole(db *gorm.DB, a *entity.Admin) error {
	if err := db.Exec("DELETE FROM admin_branches WHERE admin_id = ?", a.ID).Error; err != nil {
		return err
	}
	branches := make([]*string, 0, len(a.BranchIDs))
	if a.AllBranches {
		branches = append(branches, nil)
	} else {
		for i := range a.BranchIDs {
			branches = append(branches, &a.BranchIDs[i])
		}
	}
	for _, id := range branches {
		if err := db.Exec("INSERT INTO admin_branches (admin_id, branch_id) VALUES (?, ?)", a.ID, id).Error; err != nil {
			return err
		}
	}
	return db.Exec(`INSERT INTO admin_roles (admin_id, role_id) VALUES (?, ?)
ON CONFLICT (admin_id) DO UPDATE SET role_id = excluded.role_id`, a.ID, a.Role.ID).Error
}

func (r *Repository) Update(ctx context.Context, tx *gorm.DB, a *entity.Admin) error {
	db := r.conn(ctx, tx)
	if err := db.Model(&model.Admin{}).Where("id = ?", a.ID).
		Updates(map[string]any{"name": a.Name, "email": a.Email, "is_active": a.IsActive}).Error; err != nil {
		return err
	}
	return r.setRole(db, a)
}

func (r *Repository) UpdatePassword(ctx context.Context, tx *gorm.DB, id, hash string) error {
	return r.conn(ctx, tx).Model(&model.Admin{}).Where("id = ?", id).Update("password_hash", hash).Error
}

func (r *Repository) TouchLogin(ctx context.Context, id string, at time.Time) error {
	return r.db.WithContext(ctx).Model(&model.Admin{}).
		Where("id = ?", id).
		UpdateColumn("last_login_at", at).Error
}
