package entity

import (
	"strings"

	"github.com/shopspring/decimal"
)

// Courier codes that do not come from the shipping provider.
const (
	// CourierStore is the store's own delivery, inside the areas it serves.
	CourierStore = "store"
	// CourierPickup is collecting the order at the store: no address, no fee.
	CourierPickup = "pickup"
)

// Courier is one courier the shipping provider can quote, for the admin to offer or not.
type Courier struct {
	// Provider is the carrier that has it; adapters leave it to the caller.
	Provider string
	Code     string
	Name     string
}

// ShippingSettings is what the admin sets up for delivery from one branch.
type ShippingSettings struct {
	Origin ShippingOrigin `json:"origin"`
	// EnabledCouriers are the couriers offered to shoppers, "provider:code"; a
	// provider with none here offers every courier it quotes. Every branch has
	// the same.
	EnabledCouriers []string     `json:"enabled_couriers"`
	StoreCourier    StoreCourier `json:"store_courier"`
	Pickup          StorePickup  `json:"pickup"`
}

// ShippingOrigin is where parcels leave from: the provider quotes from here.
type ShippingOrigin struct {
	ContactName string `json:"contact_name"`
	Phone       string `json:"phone"`
	AddressLine string `json:"address_line"`
	// RegionCode is a village code (RFC 0007); the names are filled from it.
	RegionCode string   `json:"region_code"`
	Village    string   `json:"village"`
	District   string   `json:"district"`
	City       string   `json:"city"`
	Province   string   `json:"province"`
	PostalCode string   `json:"postal_code"`
	Latitude   *float64 `json:"latitude,omitempty"`
	Longitude  *float64 `json:"longitude,omitempty"`
}

// Configured is true once the origin names a village and a postal code.
func (o ShippingOrigin) Configured() bool { return o.RegionCode != "" && o.PostalCode != "" }

// StoreCourier is the store's own delivery.
type StoreCourier struct {
	Enabled bool   `json:"enabled"`
	Name    string `json:"name"`
	// MaxWeightGram caps a shipment; 0 means no cap.
	MaxWeightGram int                `json:"max_weight_gram"`
	Zones         []StoreCourierZone `json:"zones"`
	COD           CODSettings        `json:"cod"`
}

// StoreCourierZone is an area the store delivers to: a province, city,
// district or village code. The most specific zone that contains an address wins.
type StoreCourierZone struct {
	RegionCode string          `json:"region_code"`
	Name       string          `json:"name"`
	Price      decimal.Decimal `json:"price"`
	Etd        string          `json:"etd"`
}

// StorePickup lets shoppers collect their order at the store.
type StorePickup struct {
	Enabled      bool   `json:"enabled"`
	Name         string `json:"name"`
	Address      string `json:"address"`
	Hours        string `json:"hours"`
	Instructions string `json:"instructions"`
}

// ZoneFor returns the most specific zone containing the village regionCode.
func (c StoreCourier) ZoneFor(regionCode string) (StoreCourierZone, bool) {
	var best StoreCourierZone
	found := false
	for _, z := range c.Zones {
		if z.RegionCode == "" || !InRegion(regionCode, z.RegionCode) {
			continue
		}
		if !found || len(z.RegionCode) > len(best.RegionCode) {
			best, found = z, true
		}
	}
	return best, found
}

// InRegion reports whether the region code lies inside (or is) area: codes
// nest as "32", "32.73", "32.73.01", "32.73.01.1001".
func InRegion(code, area string) bool {
	return code == area || strings.HasPrefix(code, area+".")
}
