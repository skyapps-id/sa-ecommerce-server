package account

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/usecase/auth"
	"sa-ecommerce/server/internal/usecase/auth/authfake"
	"sa-ecommerce/server/internal/usecase/region/regionfake"
)

var (
	ctx    = context.Background()
	client = entity.Client{IP: "203.0.113.7"}
)

const pw = "rahasia123"

type env struct {
	uc    *Usecase
	auth  *auth.Usecase
	store *authfake.Store
}

func newEnv(t *testing.T) *env {
	t.Helper()
	s := authfake.New()
	tm := authfake.TM{}
	return &env{
		uc: NewUsecase(authfake.CustomerRepo{Store: s}, authfake.AddressRepo{Store: s}, regionfake.Repo{},
			authfake.SessionRepo{Store: s}, nil, tm),
		auth: auth.NewUsecase(authfake.AdminRepo{Store: s}, authfake.CustomerRepo{Store: s}, authfake.SessionRepo{Store: s},
			tm, auth.TTL{Admin: time.Hour, Customer: time.Hour}, auth.DefaultLimits(),
			auth.LinkDeps{Repo: authfake.LinkRepo{Store: s}, Mail: authfake.AccountMail{Store: s}, Secret: []byte("0123456789abcdef0123456789abcdef")}),
		store: s,
	}
}

func (e *env) register(t *testing.T, email string) (*entity.Customer, *entity.SessionToken) {
	t.Helper()
	c, tok, err := e.auth.CustomerRegister(ctx, entity.Customer{Name: "Budi", Email: email}, pw, client)
	if err != nil {
		t.Fatal(err)
	}
	return c, tok
}

func wantCode(t *testing.T, err error, code string) *apperror.AppError {
	t.Helper()
	var appErr *apperror.AppError
	if !errors.As(err, &appErr) || appErr.BizCode != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
	return appErr
}

func strp(s string) *string { return &s }

func address(label string) entity.Address {
	return entity.Address{Label: label, RecipientName: "Budi", Phone: "0812 3456 7890",
		AddressLine: "Jl. Merdeka No. 1", RegionCode: regionfake.Village,
		Latitude: fp(-6.17), Longitude: fp(106.81)}
}

func fp(v float64) *float64 { return &v }

func TestUpdateProfile(t *testing.T) {
	e := newEnv(t)
	c, _ := e.register(t, "budi@mail.id")

	out, err := e.uc.UpdateProfile(ctx, c.ID, " Budi S ", strp("+62 812-3456-7890"))
	if err != nil {
		t.Fatal(err)
	}
	if out.Name != "Budi S" || *out.Phone != "+6281234567890" {
		t.Fatalf("profile = %+v", out)
	}
	out, err = e.uc.UpdateProfile(ctx, c.ID, "Budi", strp(""))
	if err != nil || out.Phone != nil {
		t.Fatalf("clearing phone = %+v, %v", out, err)
	}
	_, err = e.uc.UpdateProfile(ctx, c.ID, "", nil)
	wantCode(t, err, apperror.ValidationFailed)
}

func TestChangePasswordSignsOutOtherSessions(t *testing.T) {
	e := newEnv(t)
	c, here := e.register(t, "budi@mail.id")
	_, there, _ := e.auth.CustomerLogin(ctx, "budi@mail.id", pw, client)
	cur, _ := e.auth.CustomerAuthenticate(ctx, here.Token)

	err := e.uc.ChangePassword(ctx, c.ID, cur.Session.ID, "wrong-password", "barubaru123")
	if appErr := wantCode(t, err, apperror.ValidationFailed); appErr.Details["current_password"] != "incorrect" {
		t.Fatalf("details = %v", appErr.Details)
	}
	err = e.uc.ChangePassword(ctx, c.ID, cur.Session.ID, pw, "short")
	wantCode(t, err, apperror.ValidationFailed)

	if err := e.uc.ChangePassword(ctx, c.ID, cur.Session.ID, pw, "barubaru123"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.auth.CustomerAuthenticate(ctx, here.Token); err != nil {
		t.Fatalf("this device was signed out: %v", err)
	}
	_, err = e.auth.CustomerAuthenticate(ctx, there.Token)
	wantCode(t, err, apperror.Unauthorized)

	_, _, err = e.auth.CustomerLogin(ctx, "budi@mail.id", pw, client)
	wantCode(t, err, apperror.InvalidCredentials)
	if _, _, err := e.auth.CustomerLogin(ctx, "budi@mail.id", "barubaru123", client); err != nil {
		t.Fatalf("new password: %v", err)
	}
}

func TestProviderOnlyAccountSetsPassword(t *testing.T) {
	e := newEnv(t)
	c := &entity.Customer{Name: "G", Email: "g@gmail.com"}
	authfake.CustomerRepo{Store: e.store}.Create(ctx, nil, c)
	if err := e.uc.ChangePassword(ctx, c.ID, "", "", "barubaru123"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.auth.CustomerLogin(ctx, "g@gmail.com", "barubaru123", client); err != nil {
		t.Fatalf("login after setting a password: %v", err)
	}
}

func TestAddressDefaults(t *testing.T) {
	e := newEnv(t)
	c, _ := e.register(t, "budi@mail.id")

	home, err := e.uc.CreateAddress(ctx, c.ID, address("Rumah"))
	if err != nil {
		t.Fatal(err)
	}
	if !home.IsDefault || home.Phone != "081234567890" {
		t.Fatalf("first address = %+v", home)
	}

	office, _ := e.uc.CreateAddress(ctx, c.ID, address("Kantor"))
	if office.IsDefault {
		t.Fatal("second address became default on its own")
	}

	in := address("Kos")
	in.IsDefault = true
	kos, _ := e.uc.CreateAddress(ctx, c.ID, in)
	if !kos.IsDefault || e.store.Defaults(c.ID) != 1 {
		t.Fatalf("new default: kos=%v defaults=%d", kos.IsDefault, e.store.Defaults(c.ID))
	}

	// Making office the default moves it; unsetting the default is ignored.
	in = address("Kantor Baru")
	in.ID, in.IsDefault = office.ID, true
	office, err = e.uc.UpdateAddress(ctx, c.ID, in)
	if err != nil || !office.IsDefault || office.Label != "Kantor Baru" || e.store.Defaults(c.ID) != 1 {
		t.Fatalf("update default = %+v, %v", office, err)
	}
	in.IsDefault = false
	office, _ = e.uc.UpdateAddress(ctx, c.ID, in)
	if !office.IsDefault {
		t.Fatal("the default was unset directly")
	}

	list, _ := e.uc.ListAddresses(ctx, c.ID)
	if len(list) != 3 || list[0].ID != office.ID {
		t.Fatalf("list should start with the default: %+v", list)
	}

	// Deleting the default hands it to the newest remaining address (kos).
	if err := e.uc.DeleteAddress(ctx, c.ID, office.ID); err != nil {
		t.Fatal(err)
	}
	list, _ = e.uc.ListAddresses(ctx, c.ID)
	if len(list) != 2 || list[0].ID != kos.ID || !list[0].IsDefault {
		t.Fatalf("after deleting the default: %+v", list)
	}
}

func TestAddressesAreOwnedAndLimited(t *testing.T) {
	e := newEnv(t)
	budi, _ := e.register(t, "budi@mail.id")
	ani, _ := e.register(t, "ani@mail.id")

	a, _ := e.uc.CreateAddress(ctx, budi.ID, address("Rumah"))
	in := address("Punya Ani")
	in.ID = a.ID
	_, err := e.uc.UpdateAddress(ctx, ani.ID, in)
	wantCode(t, err, apperror.AddressNotFound)
	wantCode(t, e.uc.DeleteAddress(ctx, ani.ID, a.ID), apperror.AddressNotFound)
	wantCode(t, e.uc.DeleteAddress(ctx, ani.ID, "not-a-uuid"), apperror.AddressNotFound)

	for i := 1; i < entity.MaxAddresses; i++ {
		if _, err := e.uc.CreateAddress(ctx, budi.ID, address(fmt.Sprintf("A%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	_, err = e.uc.CreateAddress(ctx, budi.ID, address("Satu lagi"))
	wantCode(t, err, apperror.AddressLimitReached)
}

func TestAddressValidation(t *testing.T) {
	e := newEnv(t)
	c, _ := e.register(t, "budi@mail.id")
	cases := []struct {
		field  string
		mutate func(*entity.Address)
	}{
		{"label", func(a *entity.Address) { a.Label = " " }},
		{"recipient_name", func(a *entity.Address) { a.RecipientName = "" }},
		{"phone", func(a *entity.Address) { a.Phone = "" }},
		{"phone", func(a *entity.Address) { a.Phone = "12" }},
		{"postal_code", func(a *entity.Address) { a.PostalCode = "1011" }},
		{"postal_code", func(a *entity.Address) { a.PostalCode = "1011a" }},
		{"region_code", func(a *entity.Address) { a.RegionCode = "" }},
		{"region_code", func(a *entity.Address) { a.RegionCode = "31.71.01" }},
		{"region_code", func(a *entity.Address) { a.RegionCode = "31.71.01.9999" }},
		{"latitude", func(a *entity.Address) { a.Longitude = nil }},
		{"latitude", func(a *entity.Address) { a.Latitude, a.Longitude = nil, nil }},
		{"latitude", func(a *entity.Address) { a.Latitude, a.Longitude = fp(35.6), fp(139.7) }},
		{"longitude", func(a *entity.Address) { a.Latitude, a.Longitude = fp(-6.2), fp(150) }},
	}
	for _, tc := range cases {
		in := address("Rumah")
		tc.mutate(&in)
		_, err := e.uc.CreateAddress(ctx, c.ID, in)
		appErr := wantCode(t, err, apperror.ValidationFailed)
		if _, ok := appErr.Details[tc.field]; !ok {
			t.Errorf("details = %v, want %s", appErr.Details, tc.field)
		}
	}
}

func TestAddressTakesRegionNamesAndPostalCode(t *testing.T) {
	e := newEnv(t)
	c, _ := e.register(t, "budi@mail.id")

	in := address("Rumah")
	in.Province, in.City = "Ngawur", "Ngasal" // ignored: names come from the code
	in.Latitude, in.Longitude = fp(-6.16612345678), fp(106.81)
	a, err := e.uc.CreateAddress(ctx, c.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if a.Province != "Daerah Khusus Ibukota Jakarta" || a.City != "Kota Administrasi Jakarta Pusat" ||
		a.District != "Gambir" || a.Village != "Cideng" || a.PostalCode != "10150" {
		t.Fatalf("region names = %+v", a)
	}
	if *a.Latitude != -6.166123 || *a.Longitude != 106.81 {
		t.Fatalf("pin = %v, %v", *a.Latitude, *a.Longitude)
	}

	// A postal code the shopper typed wins over the village's.
	in = address("Kantor")
	in.ID, in.PostalCode = a.ID, "10151"
	a, err = e.uc.UpdateAddress(ctx, c.ID, in)
	if err != nil || a.PostalCode != "10151" || *a.Latitude != -6.17 {
		t.Fatalf("update = %+v, %v", a, err)
	}
}
