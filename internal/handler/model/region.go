package model

import "sa-ecommerce/server/internal/entity"

type RegionResponse struct {
	Code  string `json:"code" example:"31.71.01.1001"`
	Name  string `json:"name" example:"Gambir"`
	Level int    `json:"level" example:"4" enums:"1,2,3,4"`
	// PostalCode is set on villages (level 4).
	PostalCode string `json:"postal_code,omitempty" example:"10110"`
	// Latitude and Longitude are the centre of a province or city (levels 1, 2).
	Latitude  *float64 `json:"latitude,omitempty"`
	Longitude *float64 `json:"longitude,omitempty"`
}

type RegionListResponse struct {
	List []RegionResponse `json:"list"`
}

func ToRegionListResponse(items []entity.Region) RegionListResponse {
	out := RegionListResponse{List: make([]RegionResponse, len(items))}
	for i, r := range items {
		out.List[i] = RegionResponse{Code: r.Code, Name: r.Name, Level: r.Level, PostalCode: r.PostalCode,
			Latitude: r.Latitude, Longitude: r.Longitude}
	}
	return out
}
