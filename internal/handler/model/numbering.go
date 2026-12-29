package model

import "sa-ecommerce/server/internal/entity"

type NumberConfigRequest struct {
	Prefix string `json:"prefix"`
	// Format takes {PREFIX}, {YYYY}, {YY}, {MM}, {DD} and {SEQ} (exactly once).
	Format      string `json:"format"`
	Padding     int    `json:"padding"`
	StartNumber int    `json:"start_number"`
	IncrementBy int    `json:"increment_by"`
	ResetPeriod string `json:"reset_period" enums:"daily,monthly,yearly,never"`
}

func (r *NumberConfigRequest) Entity(docType string) entity.NumberConfig {
	return entity.NumberConfig{DocType: entity.DocType(docType), Prefix: r.Prefix, Format: r.Format, Padding: r.Padding,
		StartNumber: r.StartNumber, IncrementBy: r.IncrementBy, ResetPeriod: r.ResetPeriod}
}

type NumberConfigResponse struct {
	DocType     string `json:"doc_type"`
	Prefix      string `json:"prefix"`
	Format      string `json:"format"`
	Padding     int    `json:"padding"`
	StartNumber int    `json:"start_number"`
	IncrementBy int    `json:"increment_by"`
	ResetPeriod string `json:"reset_period" enums:"daily,monthly,yearly,never"`
	// LastNumber is null while the current period has no number yet.
	LastNumber *int `json:"last_number"`
	NextNumber int  `json:"next_number"`
	// NextPreview is the number the next document would get today.
	NextPreview string `json:"next_preview"`
}

func ToNumberConfigResponse(v *entity.NumberConfigView) NumberConfigResponse {
	return NumberConfigResponse{DocType: string(v.DocType), Prefix: v.Prefix, Format: v.Format, Padding: v.Padding,
		StartNumber: v.StartNumber, IncrementBy: v.IncrementBy, ResetPeriod: v.ResetPeriod,
		LastNumber: v.LastNumber, NextNumber: v.NextNumber, NextPreview: v.NextPreview}
}

func ToNumberConfigResponses(list []entity.NumberConfigView) []NumberConfigResponse {
	out := make([]NumberConfigResponse, len(list))
	for i := range list {
		out[i] = ToNumberConfigResponse(&list[i])
	}
	return out
}

// OrderNumberFormat is both the request and the response.
type OrderNumberFormat struct {
	Prefix string `json:"prefix" example:"SA"`
	// Format takes {PREFIX}, {YYYY}, {YY}, {MM}, {DD} and {RAND} (exactly once).
	Format       string `json:"format" example:"{PREFIX}-{YY}{MM}{DD}-{RAND}"`
	RandomLength int    `json:"random_length" minimum:"5" maximum:"10"`
}
