// Package sandbox is a made-up courier provider for development and tests:
// fixed couriers, prices by zone and weight, no network.
package sandbox

import (
	"context"
	"strings"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/shipping"
)

var _ shipping.Carrier = (*Carrier)(nil)

type Carrier struct{}

func New() *Carrier { return &Carrier{} }

func (*Carrier) Name() string { return "sandbox" }

// Fictional couriers, so nobody mistakes a sandbox quote for a real one.
var couriers = []entity.Courier{
	{Code: "kilat", Name: "Kilat Express (sandbox)"},
	{Code: "sigap", Name: "Sigap Kurir (sandbox)"},
	{Code: "hemat", Name: "Hemat Kargo (sandbox)"},
}

func (*Carrier) Couriers() []entity.Courier { return append([]entity.Courier{}, couriers...) }

type service struct {
	courier, code, name string
	// perKg by zone: same province, same island, elsewhere.
	perKg [3]int64
	etd   [3]string
	// minKg is the least weight charged.
	minKg int
}

var services = []service{
	{"kilat", "REG", "Reguler", [3]int64{9000, 16000, 34000}, [3]string{"1-2", "2-3", "3-6"}, 1},
	{"kilat", "YES", "Yakin Esok Sampai", [3]int64{15000, 26000, 52000}, [3]string{"1", "1", "1-2"}, 1},
	{"sigap", "STD", "Standar", [3]int64{8000, 15000, 31000}, [3]string{"2-3", "2-4", "4-7"}, 1},
	{"hemat", "CARGO", "Kargo", [3]int64{25000, 35000, 60000}, [3]string{"2-4", "3-6", "5-10"}, 5},
}

func (c *Carrier) Rates(_ context.Context, req shipping.RateRequest) ([]entity.ShippingRate, error) {
	z := zone(req.Origin, req.Destination)
	kg := max((req.WeightGram+999)/1000, 1)
	names := map[string]string{}
	for _, c := range couriers {
		names[c.Code] = c.Name
	}
	out := make([]entity.ShippingRate, 0, len(services))
	for _, s := range services {
		out = append(out, entity.ShippingRate{
			CourierCode: s.courier,
			CourierName: names[s.courier],
			ServiceCode: s.code,
			ServiceName: s.name,
			Price:       decimal.NewFromInt(s.perKg[z] * int64(max(kg, s.minKg))),
			Etd:         s.etd[z],
		})
	}
	return out, nil
}

// zone is 0 within a province, 1 on the same island group, 2 otherwise. It
// reads the province from the village code, or else the postal code's first digit.
func zone(from, to shipping.Location) int {
	a, b := province(from), province(to)
	if a == "" || b == "" {
		return 2
	}
	if a == b {
		return 0
	}
	if a[0] == b[0] {
		return 1
	}
	return 2
}

func province(l shipping.Location) string {
	if len(l.RegionCode) >= 2 {
		return l.RegionCode[:2]
	}
	if p := strings.TrimSpace(l.PostalCode); len(p) >= 2 {
		// Postal codes group by region too; "P" keeps them apart from province codes.
		return "P" + p[:1]
	}
	return ""
}
