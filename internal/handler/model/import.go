package model

import "sa-ecommerce/server/internal/entity"

type ImportColumnResponse struct {
	Name     string `json:"name" example:"sku"`
	Required bool   `json:"required"`
}

type ImportTemplateResponse struct {
	Columns []ImportColumnResponse `json:"columns"`
	// Rows are examples, or the items of a count sheet, in the order of the columns.
	Rows [][]string `json:"rows"`
}

func ToImportTemplateResponse(t entity.ImportTemplate) ImportTemplateResponse {
	out := ImportTemplateResponse{Columns: make([]ImportColumnResponse, len(t.Columns)), Rows: t.Rows}
	for i, c := range t.Columns {
		out.Columns[i] = ImportColumnResponse(c)
	}
	if out.Rows == nil {
		out.Rows = [][]string{}
	}
	return out
}

type ImportRowResponse struct {
	// Line in the file; the header is line 1.
	Line   int    `json:"line"`
	Status string `json:"status" enums:"new,update,error"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	// Values as they were understood, by column.
	Values map[string]string `json:"values"`
	// Column and Reason say what is wrong with an error; column is empty when
	// it is not about one cell.
	Column string `json:"column"`
	Reason string `json:"reason"`
	Note   string `json:"note"`
}

type ImportResponse struct {
	Rows    []ImportRowResponse `json:"rows"`
	Created int                 `json:"created"`
	Updated int                 `json:"updated"`
	Failed  int                 `json:"failed"`
	// Blank lines of a count sheet were not counted.
	Blank int `json:"blank"`
	// Ignored columns are not in the template.
	Ignored []string `json:"ignored"`
	// Saved is false for a preview, and for a stock document with a bad line.
	Saved bool `json:"saved"`
	// DocumentID is the draft a stock import made or filled.
	DocumentID string `json:"document_id"`
}

func ToImportResponse(r *entity.ImportResult) ImportResponse {
	out := ImportResponse{Rows: make([]ImportRowResponse, len(r.Rows)), Created: r.Created, Updated: r.Updated, Failed: r.Failed,
		Blank: r.Blank, Ignored: r.Ignored, Saved: r.Saved, DocumentID: r.DocumentID}
	for i, x := range r.Rows {
		out.Rows[i] = ImportRowResponse{Line: x.Line, Status: string(x.Status), Code: x.Code, Name: x.Name, Values: x.Values,
			Column: x.Column, Reason: x.Reason, Note: x.Note}
		if x.Values == nil {
			out.Rows[i].Values = map[string]string{}
		}
	}
	if out.Ignored == nil {
		out.Ignored = []string{}
	}
	return out
}
