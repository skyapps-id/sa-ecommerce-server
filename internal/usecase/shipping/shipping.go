// Package shipping keeps each branch's delivery settings (RFC 0027 §4) and
// merges the ways an order can travel: provider couriers the admin offers, the
// branch's own courier inside its zones, and pick-up at the branch.
package shipping

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/ports/repository"
	portshipping "sa-ecommerce/server/internal/ports/shipping"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.ShippingUsecase = (*Usecase)(nil)

// settingsKey holds what every branch shares: the couriers offered.
const settingsKey = "shipping"

type companySettings struct {
	EnabledCouriers []string `json:"enabled_couriers"`
}

// Limits on what the admin may save.
const (
	MaxZones       = 200
	maxNameLen     = 60
	maxEtdLen      = 20
	maxAddressLen  = 300
	maxTextLen     = 300
	defaultCourier = "Kurir Toko"
	defaultPickup  = "Ambil di toko"
)

// maxFee is Rp10 juta: anything higher is a typo.
var maxFee = decimal.New(1, 7)

// maxCOD is Rp1 miliar, likewise.
var maxCOD = decimal.New(1, 9)

// Branches is the part of the branch repository this needs.
type Branches interface {
	Get(ctx context.Context, tx *gorm.DB, id string) (*entity.Branch, error)
	Shipping(ctx context.Context, id string) (entity.ShippingSettings, error)
	SaveShipping(ctx context.Context, id string, s entity.ShippingSettings) error
}

type Usecase struct {
	settings repository.SettingsRepository
	branches Branches
	regions  repository.RegionRepository
	carriers portshipping.Providers
	rates    rateCache
}

func NewUsecase(settings repository.SettingsRepository, branches Branches, regions repository.RegionRepository, carriers portshipping.Providers) *Usecase {
	return &Usecase{settings: settings, branches: branches, regions: regions, carriers: carriers}
}

func (u *Usecase) ProviderCouriers() []entity.Courier {
	out := []entity.Courier{}
	for _, c := range u.carriers.All() {
		if !serving(u.carriers, c.Name()) {
			continue
		}
		for _, k := range c.Couriers() {
			k.Provider = c.Name()
			out = append(out, k)
		}
	}
	return out
}

// serving is true while any service group goes to the carrier.
func serving(p portshipping.Providers, name string) bool {
	return slices.ContainsFunc(entity.ServiceGroups, func(g string) bool { return p.Serving(g) == name })
}

// qualify turns courier codes into "provider:code" and drops the ones no
// connected carrier has. A bare code, from before there could be more than
// one carrier, counts for each that has it.
func (u *Usecase) qualify(codes []string) []string {
	out := []string{}
	for _, code := range codes {
		provider, bare := entity.CutQualified(code)
		for _, c := range u.carriers.All() {
			if provider != "" && provider != c.Name() ||
				!slices.ContainsFunc(c.Couriers(), func(k entity.Courier) bool { return k.Code == bare }) {
				continue
			}
			if q := entity.Qualified(c.Name(), bare); !slices.Contains(out, q) {
				out = append(out, q)
			}
		}
	}
	return out
}

// branch finds one the admin may reach; "" is the head office.
func (u *Usecase) branch(ctx context.Context, id string) (string, error) {
	if id != "" && uuid.Validate(id) != nil {
		return "", apperror.New(apperror.BranchNotFound, "branch not found")
	}
	b, err := u.branches.Get(ctx, nil, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", apperror.New(apperror.BranchNotFound, "branch not found")
	}
	if err != nil {
		return "", internal(ctx, "failed to read branch", err)
	}
	return b.ID, nil
}

func (u *Usecase) Settings(ctx context.Context, branchID string) (*entity.ShippingSettings, error) {
	id, err := u.branch(ctx, branchID)
	if err != nil {
		return nil, err
	}
	return u.read(ctx, id)
}

func (u *Usecase) read(ctx context.Context, id string) (*entity.ShippingSettings, error) {
	s, err := u.branches.Shipping(ctx, id)
	if err != nil {
		return nil, internal(ctx, "failed to read shipping settings", err)
	}
	if s.EnabledCouriers, err = u.Couriers(ctx); err != nil {
		return nil, err
	}
	if s.StoreCourier.Zones == nil {
		s.StoreCourier.Zones = []entity.StoreCourierZone{}
	}
	return &s, nil
}

func (u *Usecase) SaveSettings(ctx context.Context, branchID string, in entity.ShippingSettings) (*entity.ShippingSettings, error) {
	id, err := u.branch(ctx, branchID)
	if err != nil {
		return nil, err
	}
	old, err := u.branches.Shipping(ctx, id)
	if err != nil {
		return nil, internal(ctx, "failed to read shipping settings", err)
	}
	s, err := u.clean(ctx, in)
	if err != nil {
		return nil, err
	}
	// A branch that ships cannot lose the place it ships from.
	if s.Origin.Latitude == nil && old.Origin.Latitude != nil {
		return nil, invalid("origin.region_code", "a branch keeps an address once it has one")
	}
	if err := u.branches.SaveShipping(ctx, id, s); err != nil {
		return nil, internal(ctx, "failed to save shipping settings", err)
	}
	return u.read(ctx, id)
}

func (u *Usecase) Couriers(ctx context.Context) ([]string, error) {
	var all companySettings
	if _, err := u.settings.Get(ctx, settingsKey, &all); err != nil {
		return nil, internal(ctx, "failed to read shipping settings", err)
	}
	return u.qualify(all.EnabledCouriers), nil
}

func (u *Usecase) SaveCouriers(ctx context.Context, codes []string) ([]string, error) {
	// Only ones a connected carrier has, once each.
	for i, code := range codes {
		if len(u.qualify([]string{code})) == 0 {
			return nil, invalid(fmt.Sprintf("enabled_couriers[%d]", i), "unknown courier")
		}
	}
	codes = u.qualify(codes)
	if err := u.settings.Put(ctx, settingsKey, companySettings{EnabledCouriers: codes}); err != nil {
		return nil, internal(ctx, "failed to save shipping settings", err)
	}
	return codes, nil
}

func (u *Usecase) Options(ctx context.Context, branchID string, dest *portshipping.Location, weightGram int, value decimal.Decimal) ([]entity.ShippingRate, error) {
	s, err := u.Settings(ctx, branchID)
	if err != nil {
		return nil, err
	}
	var own, provider []entity.ShippingRate
	if dest != nil {
		if c := s.StoreCourier; c.Enabled && (c.MaxWeightGram == 0 || weightGram <= c.MaxWeightGram) {
			if z, ok := c.ZoneFor(dest.RegionCode); ok {
				own = append(own, entity.ShippingRate{
					CourierCode: entity.CourierStore, CourierName: c.Name,
					ServiceCode: z.RegionCode, ServiceName: z.Name, Price: z.Price, Etd: z.Etd,
				})
			}
		}
		if s.Origin.Configured() {
			provider = u.quoteAll(ctx, s.EnabledCouriers, portshipping.RateRequest{
				Origin: portshipping.Location{PostalCode: s.Origin.PostalCode, RegionCode: s.Origin.RegionCode,
					Village: s.Origin.Village, District: s.Origin.District, City: s.Origin.City, Province: s.Origin.Province,
					Latitude: s.Origin.Latitude, Longitude: s.Origin.Longitude},
				Destination: *dest,
				WeightGram:  weightGram,
				Value:       value,
			})
			sort.SliceStable(provider, func(i, j int) bool { return provider[i].Price.LessThan(provider[j].Price) })
		}
	}
	out := append(own, provider...)
	if p := s.Pickup; p.Enabled {
		out = append(out, entity.ShippingRate{
			CourierCode: entity.CourierPickup, CourierName: p.Name,
			ServiceCode: "PICKUP", ServiceName: p.Address, Price: decimal.Zero,
		})
	}
	return out, nil
}

// clean trims and checks the settings, filling region names from their codes.
func (u *Usecase) clean(ctx context.Context, in entity.ShippingSettings) (entity.ShippingSettings, error) {
	s := in

	// Origin
	o := &s.Origin
	o.ContactName = strings.TrimSpace(o.ContactName)
	o.AddressLine = strings.TrimSpace(o.AddressLine)
	o.Phone = strings.TrimSpace(o.Phone)
	o.PostalCode = strings.TrimSpace(o.PostalCode)
	o.RegionCode = strings.TrimSpace(o.RegionCode)
	if err := maxLen("origin.contact_name", o.ContactName, 100); err != nil {
		return s, err
	}
	if err := maxLen("origin.address_line", o.AddressLine, 200); err != nil {
		return s, err
	}
	if o.Phone != "" {
		p, ok := contact.NormalizePhone(o.Phone)
		if !ok {
			return s, invalid("origin.phone", "8 to 15 digits, may start with +")
		}
		o.Phone = p
	}
	o.Province, o.City, o.District, o.Village = "", "", "", ""
	if o.RegionCode != "" {
		path := entity.RegionPath(o.RegionCode)
		if len(path) != entity.RegionVillage {
			return s, invalid("origin.region_code", "choose a village")
		}
		found, err := u.regions.FindMany(ctx, path)
		if err != nil {
			return s, internal(ctx, "failed to load regions", err)
		}
		byLevel := map[int]entity.Region{}
		for _, r := range found {
			byLevel[r.Level] = r
		}
		if len(byLevel) != entity.RegionVillage {
			return s, invalid("origin.region_code", "unknown village")
		}
		o.Province, o.City = byLevel[entity.RegionProvince].Name, byLevel[entity.RegionCity].Name
		o.District, o.Village = byLevel[entity.RegionDistrict].Name, byLevel[entity.RegionVillage].Name
		if o.PostalCode == "" {
			o.PostalCode = byLevel[entity.RegionVillage].PostalCode
		}
	}
	if o.PostalCode != "" && !isPostalCode(o.PostalCode) {
		return s, invalid("origin.postal_code", "5 digits")
	}
	// Carriers collect here and distance-based fees start here: a set origin needs its pin.
	if (o.Latitude == nil) != (o.Longitude == nil) || (o.RegionCode != "" && o.Latitude == nil) {
		return s, invalid("origin.latitude", "required: pin the store on the map")
	}
	if o.Latitude == nil {
		// No origin yet: nothing more to check.
	} else if lat, lng := *o.Latitude, *o.Longitude; math.IsNaN(lat) || lat < -11.5 || lat > 6.5 || math.IsNaN(lng) || lng < 94.5 || lng > 141.5 {
		return s, invalid("origin.latitude", "outside Indonesia")
	}

	// Shared by every branch, so not the branch's to save (SaveCouriers).
	s.EnabledCouriers = nil

	if err := u.cleanStoreCourier(ctx, &s.StoreCourier); err != nil {
		return s, err
	}

	// Pick-up
	p := &s.Pickup
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		p.Name = defaultPickup
	}
	p.Address = strings.TrimSpace(p.Address)
	p.Hours = strings.TrimSpace(p.Hours)
	p.Instructions = strings.TrimSpace(p.Instructions)
	for _, f := range []struct {
		key, v string
		max    int
	}{{"pickup.name", p.Name, maxNameLen}, {"pickup.address", p.Address, maxAddressLen},
		{"pickup.hours", p.Hours, 100}, {"pickup.instructions", p.Instructions, maxTextLen}} {
		if err := maxLen(f.key, f.v, f.max); err != nil {
			return s, err
		}
	}
	if p.Enabled && p.Address == "" {
		return s, invalid("pickup.address", "required when pick-up is on")
	}
	return s, nil
}

func (u *Usecase) cleanStoreCourier(ctx context.Context, c *entity.StoreCourier) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		c.Name = defaultCourier
	}
	if err := maxLen("store_courier.name", c.Name, maxNameLen); err != nil {
		return err
	}
	if c.MaxWeightGram < 0 || c.MaxWeightGram > 1_000_000 {
		return invalid("store_courier.max_weight_gram", "0 (no cap) to 1000000")
	}
	if m := c.COD.MaxTotal; !money.Valid(m) || m.IsNegative() || m.GreaterThan(maxCOD) {
		return invalid("store_courier.cod.max_total", "whole rupiah from 0 (no cap) to 1000000000")
	}
	if len(c.Zones) > MaxZones {
		return invalid("store_courier.zones", fmt.Sprintf("at most %d zones", MaxZones))
	}
	if c.Enabled && len(c.Zones) == 0 {
		return invalid("store_courier.zones", "add at least one area")
	}
	codes := make([]string, 0, len(c.Zones))
	for i := range c.Zones {
		z := &c.Zones[i]
		key := fmt.Sprintf("store_courier.zones[%d]", i)
		z.RegionCode = strings.TrimSpace(z.RegionCode)
		z.Etd = strings.TrimSpace(z.Etd)
		if entity.RegionLevel(z.RegionCode) == 0 {
			return invalid(key+".region_code", "choose a province, city, district or village")
		}
		if slices.Contains(codes, z.RegionCode) {
			return invalid(key+".region_code", "area listed twice")
		}
		codes = append(codes, z.RegionCode)
		if !money.Valid(z.Price) || z.Price.IsNegative() || z.Price.GreaterThan(maxFee) {
			return invalid(key+".price", "whole rupiah from 0 to 10000000")
		}
		if err := maxLen(key+".etd", z.Etd, maxEtdLen); err != nil {
			return err
		}
	}
	if len(codes) == 0 {
		return nil
	}
	found, err := u.regions.FindMany(ctx, codes)
	if err != nil {
		return internal(ctx, "failed to load regions", err)
	}
	names := map[string]string{}
	for _, r := range found {
		names[r.Code] = r.Name
	}
	for i := range c.Zones {
		name, ok := names[c.Zones[i].RegionCode]
		if !ok {
			return invalid(fmt.Sprintf("store_courier.zones[%d].region_code", i), "unknown area")
		}
		c.Zones[i].Name = name
	}
	return nil
}

func maxLen(key, v string, n int) error {
	if utf8.RuneCountInString(v) > n {
		return invalid(key, fmt.Sprintf("at most %d characters", n))
	}
	return nil
}

func isPostalCode(s string) bool {
	if len(s) != 5 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}
