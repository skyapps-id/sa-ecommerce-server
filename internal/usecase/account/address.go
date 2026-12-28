package account

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/usecase/auth"
)

func errAddressNotFound() error {
	return apperror.New(apperror.AddressNotFound, "address not found")
}

func (u *Usecase) ListAddresses(ctx context.Context, customerID string) ([]entity.Address, error) {
	out, err := u.addresses.List(ctx, customerID)
	if err != nil {
		return nil, internal(ctx, "failed to list addresses", err)
	}
	return out, nil
}

// CreateAddress makes the first address the default; a new default replaces
// the old one.
func (u *Usecase) CreateAddress(ctx context.Context, customerID string, in entity.Address) (*entity.Address, error) {
	a, err := u.cleanAddress(ctx, in, true)
	if err != nil {
		return nil, err
	}
	a.ID, a.CustomerID = "", customerID

	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.customers.LockForUpdate(ctx, tx, customerID); err != nil {
			return err
		}
		n, err := u.addresses.Count(ctx, tx, customerID)
		if err != nil {
			return err
		}
		if n >= entity.MaxAddresses {
			return apperror.New(apperror.AddressLimitReached,
				fmt.Sprintf("at most %d addresses", entity.MaxAddresses))
		}
		if n == 0 {
			a.IsDefault = true
		} else if a.IsDefault {
			if err := u.addresses.ClearDefault(ctx, tx, customerID); err != nil {
				return err
			}
		}
		return u.addresses.Create(ctx, tx, &a)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to create address", err)
	}
	return u.find(ctx, customerID, a.ID)
}

// UpdateAddress cannot unset the default: choose another address as default.
func (u *Usecase) UpdateAddress(ctx context.Context, customerID string, in entity.Address) (*entity.Address, error) {
	if !validID(in.ID) {
		return nil, errAddressNotFound()
	}
	a, err := u.cleanAddress(ctx, in, true)
	if err != nil {
		return nil, err
	}
	a.CustomerID = customerID

	err = u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.customers.LockForUpdate(ctx, tx, customerID); err != nil {
			return err
		}
		cur, err := u.addresses.Find(ctx, tx, customerID, a.ID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errAddressNotFound()
		}
		if err != nil {
			return err
		}
		a.AreaID = cur.AreaID
		if cur.IsDefault {
			a.IsDefault = true
		} else if a.IsDefault {
			if err := u.addresses.ClearDefault(ctx, tx, customerID); err != nil {
				return err
			}
		}
		return u.addresses.Update(ctx, tx, &a)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to update address", err)
	}
	return u.find(ctx, customerID, a.ID)
}

// DeleteAddress hands the default to the newest remaining address.
func (u *Usecase) DeleteAddress(ctx context.Context, customerID, id string) error {
	if !validID(id) {
		return errAddressNotFound()
	}
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.customers.LockForUpdate(ctx, tx, customerID); err != nil {
			return err
		}
		cur, err := u.addresses.Find(ctx, tx, customerID, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errAddressNotFound()
		}
		if err != nil {
			return err
		}
		if err := u.addresses.Delete(ctx, tx, customerID, id); err != nil {
			return err
		}
		if !cur.IsDefault {
			return nil
		}
		next, err := u.addresses.Newest(ctx, tx, customerID, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return u.addresses.SetDefault(ctx, tx, customerID, next.ID)
	})
	return wrap(ctx, "failed to delete address", err)
}

func (u *Usecase) CheckAddress(ctx context.Context, in entity.Address, needPin bool) (entity.Address, error) {
	if strings.TrimSpace(in.Label) == "" {
		in.Label = "Checkout"
	}
	a, err := u.cleanAddress(ctx, in, needPin)
	a.ID, a.CustomerID, a.IsDefault = "", "", false
	return a, err
}

func (u *Usecase) FindAddress(ctx context.Context, customerID, id string) (*entity.Address, error) {
	if !validID(id) {
		return nil, errAddressNotFound()
	}
	var a *entity.Address
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		var err error
		a, err = u.addresses.Find(ctx, tx, customerID, id)
		return err
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errAddressNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to load address", err)
	}
	return a, nil
}

func (u *Usecase) find(ctx context.Context, customerID, id string) (*entity.Address, error) {
	var out *entity.Address
	err := u.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		var err error
		out, err = u.addresses.Find(ctx, tx, customerID, id)
		return err
	})
	if err != nil {
		return nil, internal(ctx, "failed to load address", err)
	}
	return out, nil
}

// wrap passes business errors through and hides the rest.
func wrap(ctx context.Context, msg string, err error) error {
	if err == nil {
		return nil
	}
	var appErr *apperror.AppError
	if errors.As(err, &appErr) {
		return err
	}
	return internal(ctx, msg, err)
}

func validID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}

type textField struct {
	key   string
	value *string
	max   int
	req   bool
}

// cleanAddress trims and checks the input, and takes the region names and,
// when none was given, the postal code from the village (RFC 0007).
// cleanAddress checks an address; needPin makes the map pin required.
func (u *Usecase) cleanAddress(ctx context.Context, in entity.Address, needPin bool) (entity.Address, error) {
	a := in
	fields := []textField{
		{"label", &a.Label, 30, true},
		{"recipient_name", &a.RecipientName, auth.MaxNameLen, true},
		{"address_line", &a.AddressLine, 200, true},
		{"note", &a.Note, 200, false},
	}
	for _, f := range fields {
		*f.value = strings.TrimSpace(*f.value)
		n := utf8.RuneCountInString(*f.value)
		if (f.req && n == 0) || n > f.max {
			reason := fmt.Sprintf("at most %d characters", f.max)
			if f.req {
				reason = "required, " + reason
			}
			return a, invalid(f.key, reason)
		}
	}
	phone, err := auth.CleanPhone("phone", &a.Phone)
	if err != nil {
		return a, err
	}
	if phone == nil {
		return a, invalid("phone", "required")
	}
	a.Phone = *phone

	villagePostal, err := u.fillRegion(ctx, &a)
	if err != nil {
		return a, err
	}
	a.PostalCode = strings.TrimSpace(a.PostalCode)
	if a.PostalCode == "" {
		a.PostalCode = villagePostal
	}
	if !isPostalCode(a.PostalCode) {
		return a, invalid("postal_code", "5 digits")
	}
	return a, cleanPin(&a, needPin)
}

// fillRegion copies the names of the village and its ancestors onto a and
// returns the village's postal code.
func (u *Usecase) fillRegion(ctx context.Context, a *entity.Address) (string, error) {
	a.RegionCode = strings.TrimSpace(a.RegionCode)
	path := entity.RegionPath(a.RegionCode)
	if len(path) != entity.RegionVillage {
		return "", invalid("region_code", "choose a village")
	}
	found, err := u.regions.FindMany(ctx, path)
	if err != nil {
		return "", internal(ctx, "failed to load regions", err)
	}
	byLevel := map[int]entity.Region{}
	for _, r := range found {
		byLevel[r.Level] = r
	}
	if len(byLevel) != entity.RegionVillage {
		return "", invalid("region_code", "unknown village")
	}
	a.Province = byLevel[entity.RegionProvince].Name
	a.City = byLevel[entity.RegionCity].Name
	a.District = byLevel[entity.RegionDistrict].Name
	a.Village = byLevel[entity.RegionVillage].Name
	return byLevel[entity.RegionVillage].PostalCode, nil
}

// Indonesia's bounding box, roughly; a pin outside it is a mistake.
const (
	minLat, maxLat = -11.5, 6.5
	minLng, maxLng = 94.5, 141.5
)

// cleanPin needs both coordinates or neither (both when needPin), inside
// Indonesia, kept to six decimals (about 10 cm).
func cleanPin(a *entity.Address, needPin bool) error {
	if (a.Latitude == nil) != (a.Longitude == nil) {
		return invalid("latitude", "set both latitude and longitude, or neither")
	}
	if a.Latitude == nil {
		if needPin {
			return invalid("latitude", "required: pin the address on the map")
		}
		return nil
	}
	lat, lng := *a.Latitude, *a.Longitude
	if math.IsNaN(lat) || lat < minLat || lat > maxLat {
		return invalid("latitude", "outside Indonesia")
	}
	if math.IsNaN(lng) || lng < minLng || lng > maxLng {
		return invalid("longitude", "outside Indonesia")
	}
	lat, lng = math.Round(lat*1e6)/1e6, math.Round(lng*1e6)/1e6
	a.Latitude, a.Longitude = &lat, &lng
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
