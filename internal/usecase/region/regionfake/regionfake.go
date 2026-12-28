// Package regionfake is a small in-memory region list for tests.
package regionfake

import (
	"context"
	"sort"

	"sa-ecommerce/server/internal/entity"
)

func f(v float64) *float64 { return &v }

// Regions holds central Jakarta down to two villages of Gambir.
var Regions = []entity.Region{
	{Code: "31", Level: 1, Name: "Daerah Khusus Ibukota Jakarta", Latitude: f(-6.177802), Longitude: f(106.828444)},
	{Code: "32", Level: 1, Name: "Jawa Barat", Latitude: f(-6.914744), Longitude: f(107.609810)},
	{Code: "31.71", ParentCode: "31", Level: 2, Name: "Kota Administrasi Jakarta Pusat", Latitude: f(-6.172913), Longitude: f(106.818696)},
	{Code: "31.71.01", ParentCode: "31.71", Level: 3, Name: "Gambir"},
	{Code: "31.71.01.1001", ParentCode: "31.71.01", Level: 4, Name: "Gambir", PostalCode: "10110"},
	{Code: "31.71.01.1002", ParentCode: "31.71.01", Level: 4, Name: "Cideng", PostalCode: "10150"},
}

// Village is a valid village code from Regions.
const Village = "31.71.01.1002"

type Repo struct{}

func (Repo) Children(_ context.Context, parentCode string) ([]entity.Region, error) {
	var out []entity.Region
	for _, r := range Regions {
		if r.ParentCode == parentCode {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (Repo) FindMany(_ context.Context, codes []string) ([]entity.Region, error) {
	var out []entity.Region
	for _, c := range codes {
		for _, r := range Regions {
			if r.Code == c {
				out = append(out, r)
			}
		}
	}
	return out, nil
}
