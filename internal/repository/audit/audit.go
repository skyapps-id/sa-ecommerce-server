// Package audit stores the log of changes made from the dashboard (RFC 0021).
package audit

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/utils"
)

var _ repository.AuditRepository = (*Repository)(nil)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) Create(ctx context.Context, l *entity.AuditLog) error {
	l.ID = utils.NewID()
	changes := []byte("[]")
	if len(l.Changes) > 0 {
		var err error
		if changes, err = json.Marshal(l.Changes); err != nil {
			return err
		}
	}
	return r.db.WithContext(ctx).Exec(`
INSERT INTO audit_logs (id, occurred_at, admin_id, actor, action, entity, entity_id, label, changes, ip, user_agent)
VALUES (?, ?, CAST(NULLIF(?, '') AS uuid), ?, ?, ?, ?, ?, CAST(? AS jsonb), ?, ?)`,
		l.ID, l.OccurredAt, l.AdminID, l.Actor, l.Action, l.Entity, l.EntityID, l.Label, string(changes), l.IP, l.UserAgent).Error
}

type row struct {
	ID         string
	OccurredAt time.Time
	AdminID    *string
	Actor      string
	Action     string
	Entity     string
	EntityID   string
	Label      string
	Changes    string
	IP         string
	UserAgent  string
}

func (r *Repository) List(ctx context.Context, f entity.AuditFilter) ([]entity.AuditLog, bool, error) {
	q := r.db.WithContext(ctx).Table("audit_logs")
	if len(f.Users) > 0 {
		q = q.Where("admin_id IN ?", f.Users)
	}
	if len(f.Entities) > 0 {
		q = q.Where("entity IN ?", f.Entities)
	}
	if f.From != nil {
		q = q.Where("occurred_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("occurred_at < ?", *f.To)
	}
	if f.Query != "" {
		q = q.Where("lower(label) LIKE ?",
			strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.ToLower(f.Query))+"%")
	}
	var rows []row
	if err := q.Order("id DESC").Limit(f.Limit + 1).Offset((f.Page - 1) * f.Limit).Scan(&rows).Error; err != nil {
		return nil, false, err
	}
	more := len(rows) > f.Limit
	if more {
		rows = rows[:f.Limit]
	}
	out := make([]entity.AuditLog, len(rows))
	for i, m := range rows {
		out[i] = entity.AuditLog{ID: m.ID, OccurredAt: m.OccurredAt, Actor: m.Actor, Action: m.Action, Entity: m.Entity,
			EntityID: m.EntityID, Label: m.Label, IP: m.IP, UserAgent: m.UserAgent}
		if m.AdminID != nil {
			out[i].AdminID = *m.AdminID
		}
		if err := json.Unmarshal([]byte(m.Changes), &out[i].Changes); err != nil {
			return nil, false, err
		}
	}
	return out, more, nil
}
