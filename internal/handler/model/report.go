package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
)

type SalesTotalsResponse struct {
	Revenue string `json:"revenue" example:"1250000"`
	Orders  int    `json:"orders" example:"12"`
	Items   int    `json:"items" example:"18"`
	// AverageOrder is revenue per order, whole rupiah.
	AverageOrder string `json:"average_order" example:"104167"`
}

type SalesDayResponse struct {
	// Date is the day in WIB.
	Date    string `json:"date" example:"2026-12-29"`
	Revenue string `json:"revenue" example:"350000"`
	Orders  int    `json:"orders" example:"3"`
	Items   int    `json:"items" example:"4"`
}

type TopProductResponse struct {
	ProductID string `json:"product_id"`
	Name      string `json:"name" example:"Bola Basket"`
	Slug      string `json:"slug" example:"bola-basket"`
	ImageURL  string `json:"image_url"`
	Quantity  int    `json:"quantity" example:"7"`
	Revenue   string `json:"revenue" example:"903000"`
}

type SalesReportResponse struct {
	Days int `json:"days" example:"7" enums:"7,30,90"`
	// From and To bound the period, [from, to), midnight WIB.
	From      time.Time           `json:"from"`
	To        time.Time           `json:"to"`
	Today     SalesTotalsResponse `json:"today"`
	Yesterday SalesTotalsResponse `json:"yesterday"`
	Period    SalesTotalsResponse `json:"period"`
	// Previous is the same number of days just before the period.
	Previous    SalesTotalsResponse  `json:"previous"`
	Daily       []SalesDayResponse   `json:"daily"`
	TopProducts []TopProductResponse `json:"top_products"`
}

func toSalesTotals(t entity.SalesTotals) SalesTotalsResponse {
	return SalesTotalsResponse{Revenue: money.String(t.Revenue), Orders: t.Orders, Items: t.Items,
		AverageOrder: money.String(t.AverageOrder())}
}

func ToSalesReportResponse(r *entity.SalesReport) SalesReportResponse {
	out := SalesReportResponse{
		Days: r.Days, From: r.From, To: r.To,
		Today: toSalesTotals(r.Today), Yesterday: toSalesTotals(r.Yesterday),
		Period: toSalesTotals(r.Period), Previous: toSalesTotals(r.Previous),
		Daily:       make([]SalesDayResponse, len(r.Daily)),
		TopProducts: make([]TopProductResponse, len(r.TopProducts)),
	}
	for i, d := range r.Daily {
		out.Daily[i] = SalesDayResponse{Date: d.Date, Revenue: money.String(d.Revenue), Orders: d.Orders, Items: d.Items}
	}
	for i, p := range r.TopProducts {
		out.TopProducts[i] = TopProductResponse{ProductID: p.ProductID, Name: p.Name, Slug: p.Slug,
			ImageURL: p.ImageURL, Quantity: p.Quantity, Revenue: money.String(p.Revenue)}
	}
	return out
}
