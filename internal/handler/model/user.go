package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/response"
)

type AdminPasswordRequest struct {
	CurrentPassword string `json:"current_password" validate:"required,max=200"`
	NewPassword     string `json:"new_password" validate:"required,min=8,max=72"`
}

type UserRoleResponse struct {
	ID string `json:"id"`
	// Code is set for the built-in roles only; translate their name by it.
	Code string `json:"code" enums:",owner,demo,manager,orders,warehouse,finance,marketing,courier"`
	Name string `json:"name"`
}

func toUserRole(r *entity.Role) *UserRoleResponse {
	if r == nil {
		return nil
	}
	return &UserRoleResponse{ID: r.ID, Code: r.Code, Name: r.Name}
}

type UserResponse struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
	// Role is null for a user who was never given one: they may do nothing.
	Role *UserRoleResponse `json:"role"`
	// AllBranches reaches every branch; without it only BranchIDs.
	AllBranches bool       `json:"all_branches"`
	BranchIDs   []string   `json:"branch_ids"`
	IsActive    bool       `json:"is_active"`
	LastLoginAt *time.Time `json:"last_login_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

func ToUserResponse(a *entity.Admin) UserResponse {
	return UserResponse{ID: a.ID, Email: a.Email, Name: a.Name, Role: toUserRole(a.Role), IsActive: a.IsActive,
		AllBranches: a.AllBranches, BranchIDs: append([]string{}, a.BranchIDs...),
		LastLoginAt: a.LastLoginAt, CreatedAt: a.CreatedAt}
}

type UserListResponse struct {
	List       []UserResponse                 `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToUserListResponse(rows []entity.Admin, page, limit int, more bool) UserListResponse {
	out := UserListResponse{List: make([]UserResponse, len(rows)), Pagination: response.NewHasMorePaginationMeta(page, limit, more)}
	for i := range rows {
		out.List[i] = ToUserResponse(&rows[i])
	}
	return out
}

type UserRequest struct {
	Name     string `json:"name" validate:"required,max=100"`
	Email    string `json:"email" validate:"required,email,max=254"`
	RoleID   string `json:"role_id" validate:"required,uuid"`
	IsActive bool   `json:"is_active"`
	// AllBranches, or only BranchIDs; neither is no access to any document.
	AllBranches bool     `json:"all_branches"`
	BranchIDs   []string `json:"branch_ids" validate:"max=100,dive,uuid"`
}

type CreateUserRequest struct {
	UserRequest
	Password string `json:"password" validate:"required,min=8,max=72"`
}

type SetPasswordRequest struct {
	Password string `json:"password" validate:"required,min=8,max=72"`
}

type RoleRequest struct {
	Name string `json:"name" validate:"required,max=40"`
	// Permissions: what they need is added, e.g. order.view for order.process.
	Permissions []string `json:"permissions" validate:"required,min=1,max=100"`
}

type RoleResponse struct {
	ID string `json:"id"`
	// Code is set for the built-in roles only; translate their name by it.
	Code        string    `json:"code" enums:",owner,demo,manager,orders,warehouse,finance,marketing,courier"`
	Name        string    `json:"name"`
	Permissions []string  `json:"permissions"`
	Users       int       `json:"users"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func ToRoleResponse(r *entity.Role) RoleResponse {
	return RoleResponse{ID: r.ID, Code: r.Code, Name: r.Name, Permissions: r.Allowed(), Users: r.Users, UpdatedAt: r.UpdatedAt}
}

func ToRoleResponses(rows []entity.Role) []RoleResponse {
	out := make([]RoleResponse, len(rows))
	for i := range rows {
		out[i] = ToRoleResponse(&rows[i])
	}
	return out
}

type PermissionResponse struct {
	Code  string   `json:"code"`
	Group string   `json:"group"`
	Needs []string `json:"needs"`
}

func ToPermissionResponses(ps []entity.Permission) []PermissionResponse {
	out := make([]PermissionResponse, len(ps))
	for i, p := range ps {
		out[i] = PermissionResponse{Code: p.Code, Group: p.Group, Needs: append([]string{}, p.Needs...)}
	}
	return out
}

type AuditChangeResponse struct {
	// Field is a path: "variants.SKU-1.price".
	Field string `json:"field"`
	Old   any    `json:"old" swaggertype:"string"`
	New   any    `json:"new" swaggertype:"string"`
}

type AuditLogResponse struct {
	ID         string    `json:"id"`
	OccurredAt time.Time `json:"occurred_at"`
	// UserID is empty for a failed sign-in and the command line.
	UserID string `json:"user_id"`
	User   string `json:"user"`
	Action string `json:"action" example:"product.update"`
	Entity string `json:"entity" example:"product"`
	// EntityID opens the document: an order number, else its id.
	EntityID  string                `json:"entity_id"`
	Label     string                `json:"label"`
	Changes   []AuditChangeResponse `json:"changes"`
	IP        string                `json:"ip"`
	UserAgent string                `json:"user_agent"`
}

type AuditLogListResponse struct {
	List       []AuditLogResponse             `json:"list"`
	Pagination response.HasMorePaginationMeta `json:"pagination"`
}

func ToAuditLogListResponse(rows []entity.AuditLog, page, limit int, more bool) AuditLogListResponse {
	out := AuditLogListResponse{List: make([]AuditLogResponse, len(rows)), Pagination: response.NewHasMorePaginationMeta(page, limit, more)}
	for i, l := range rows {
		changes := make([]AuditChangeResponse, len(l.Changes))
		for j, c := range l.Changes {
			changes[j] = AuditChangeResponse(c)
		}
		out.List[i] = AuditLogResponse{ID: l.ID, OccurredAt: l.OccurredAt, UserID: l.AdminID, User: l.Actor, Action: l.Action,
			Entity: l.Entity, EntityID: l.EntityID, Label: l.Label, Changes: changes, IP: l.IP, UserAgent: l.UserAgent}
	}
	return out
}
