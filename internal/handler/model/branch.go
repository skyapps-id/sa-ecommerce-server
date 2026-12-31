package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
)

type BranchRequest struct {
	Code string `json:"code" validate:"required,max=16" example:"BDG"`
	Name string `json:"name" validate:"required,max=60" example:"Cabang Bandung"`
	// City is what shoppers read under a product; empty takes the city of its address.
	City  string `json:"city" validate:"max=40" example:"Bandung"`
	Phone string `json:"phone" validate:"max=20"`
}

func (r BranchRequest) ToEntity() entity.Branch {
	return entity.Branch{Code: r.Code, Name: r.Name, City: r.City, Phone: r.Phone}
}

type BranchActiveRequest struct {
	IsActive bool `json:"is_active"`
}

type BranchResponse struct {
	ID    string `json:"id"`
	Code  string `json:"code" example:"BDG"`
	Name  string `json:"name" example:"Cabang Bandung"`
	City  string `json:"city" example:"Bandung"`
	Phone string `json:"phone"`
	// IsHQ marks the head office, which is always active.
	IsHQ     bool `json:"is_hq"`
	IsActive bool `json:"is_active"`
	// Address it ships from; empty until the shipping of the branch is set.
	Address string `json:"address"`
	HasPin  bool   `json:"has_pin"`
	// OnlineWarehouse is where its web orders ship from; empty when none is chosen.
	OnlineWarehouse string    `json:"online_warehouse"`
	CreatedAt       time.Time `json:"created_at"`
}

func ToBranchResponse(b *entity.Branch) BranchResponse {
	return BranchResponse{ID: b.ID, Code: b.Code, Name: b.Name, City: b.City, Phone: b.Phone, IsHQ: b.IsHQ, IsActive: b.IsActive,
		Address: b.Address, HasPin: b.Latitude != nil && b.Longitude != nil, OnlineWarehouse: b.OnlineWarehouse, CreatedAt: b.CreatedAt}
}

func ToBranchResponses(bs []entity.Branch) []BranchResponse {
	out := make([]BranchResponse, len(bs))
	for i := range bs {
		out[i] = ToBranchResponse(&bs[i])
	}
	return out
}
