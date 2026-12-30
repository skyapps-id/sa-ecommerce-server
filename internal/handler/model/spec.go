package model

import "sa-ecommerce/server/internal/entity"

type SpecTextRequest struct {
	Name  string `json:"name" example:"Battery"`
	Value string `json:"value"`
}

type ProductSpecRequest struct {
	Name  string `json:"name" example:"Baterai"`
	Value string `json:"value" example:"5000 mAh"`
	// IsHighlight shows the row as a tile above the others; at most 4.
	IsHighlight bool `json:"is_highlight"`
	// Translations by language other than id; an empty text shows the id one.
	Translations map[string]SpecTextRequest `json:"translations"`
}

type CategorySpecRequest struct {
	Name string `json:"name" example:"Baterai"`
	// IsHighlight is what the row starts with in the product form; at most 4.
	IsHighlight  bool                       `json:"is_highlight"`
	Translations map[string]SpecNameRequest `json:"translations"`
}

type SpecNameRequest struct {
	Name string `json:"name" example:"Battery"`
}

type SpecTextResponse struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type SpecNameResponse struct {
	Name string `json:"name"`
}

type ProductSpecResponse struct {
	Name         string                      `json:"name"`
	Value        string                      `json:"value"`
	IsHighlight  bool                        `json:"is_highlight"`
	Translations map[string]SpecTextResponse `json:"translations"`
}

type CategorySpecResponse struct {
	Name         string                      `json:"name"`
	IsHighlight  bool                        `json:"is_highlight"`
	Translations map[string]SpecNameResponse `json:"translations"`
}

// SpecResponse is a specification in the requested language.
type SpecResponse struct {
	Name  string `json:"name" example:"Baterai"`
	Value string `json:"value" example:"5000 mAh"`
	// IsHighlight rows show as tiles above the others.
	IsHighlight bool `json:"is_highlight"`
}

func productSpecs(in []ProductSpecRequest) []entity.Spec {
	out := make([]entity.Spec, len(in))
	for i, s := range in {
		out[i] = entity.Spec{Name: s.Name, Value: s.Value, IsHighlight: s.IsHighlight, Translations: make(map[string]entity.SpecText, len(s.Translations))}
		for loc, t := range s.Translations {
			out[i].Translations[loc] = entity.SpecText{Name: t.Name, Value: t.Value}
		}
	}
	return out
}

func categorySpecs(in []CategorySpecRequest) []entity.Spec {
	out := make([]entity.Spec, len(in))
	for i, s := range in {
		out[i] = entity.Spec{Name: s.Name, IsHighlight: s.IsHighlight, Translations: make(map[string]entity.SpecText, len(s.Translations))}
		for loc, t := range s.Translations {
			out[i].Translations[loc] = entity.SpecText{Name: t.Name}
		}
	}
	return out
}

func toProductSpecs(in []entity.Spec) []ProductSpecResponse {
	out := make([]ProductSpecResponse, len(in))
	for i, s := range in {
		out[i] = ProductSpecResponse{Name: s.Name, Value: s.Value, IsHighlight: s.IsHighlight, Translations: make(map[string]SpecTextResponse, len(s.Translations))}
		for loc, t := range s.Translations {
			out[i].Translations[loc] = SpecTextResponse{Name: t.Name, Value: t.Value}
		}
	}
	return out
}

func toCategorySpecs(in []entity.Spec) []CategorySpecResponse {
	out := make([]CategorySpecResponse, len(in))
	for i, s := range in {
		out[i] = CategorySpecResponse{Name: s.Name, IsHighlight: s.IsHighlight, Translations: make(map[string]SpecNameResponse, len(s.Translations))}
		for loc, t := range s.Translations {
			out[i].Translations[loc] = SpecNameResponse{Name: t.Name}
		}
	}
	return out
}

// toSpecs takes specs that are already in the reader's language.
func toSpecs(in []entity.Spec) []SpecResponse {
	out := make([]SpecResponse, len(in))
	for i, s := range in {
		out[i] = SpecResponse{Name: s.Name, Value: s.Value, IsHighlight: s.IsHighlight}
	}
	return out
}
