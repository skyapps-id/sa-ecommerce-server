// Package marketplace is RFC 0031: the store's shops on a marketplace. The
// marketplace runs its orders; here they take stock, earn money and reach the
// books, and the stock left goes back to the marketplace.
package marketplace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/pkg/secretbox"
	"sa-ecommerce/server/internal/ports/marketplace"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/usecase/cashengine"
	"sa-ecommerce/server/internal/usecase/stockengine"
)

var _ usecase.MarketplaceUsecase = (*Usecase)(nil)

const (
	appKey = "marketplace:" + entity.PlatformShopee

	// stateTTL is how long the owner may take to say yes.
	stateTTL = 15 * time.Minute

	maxKey    = 300
	maxBuffer = 1000
	maxLimit  = 100
	defLimit  = 20

	walletName = "Saldo Shopee"

	// CallbackPath and PushPath are where the platform comes back to.
	CallbackPath = "/v1/marketplace/shopee/callback"
	PushPath     = "/v1/webhooks/shopee"
)

type Deps struct {
	Repo      repository.MarketplaceRepository
	Settings  repository.SettingsRepository
	Cash      repository.CashRepository
	Accounts  usecase.CashUsecase
	Inventory repository.InventoryRepository
	Stock     repository.StockRepository
	Engine    *stockengine.Engine
	CashBook  *cashengine.Engine
	Books     usecase.CashBooking
	Journals  usecase.JournalPosting
	TM        usecase.TransactionManager
	Products  usecase.ProductUsecase
	Images    usecase.MediaUsecase
	Connector marketplace.Connector
}

type Config struct {
	// Secret encrypts keys and tokens; without it nothing can be connected.
	Secret    string
	PublicURL string
	// Simulator: the built-in one may be chosen (development only).
	Simulator bool
}

type Usecase struct {
	Deps
	cfg Config
	box *secretbox.Box
	// saving keeps two changes of the keys apart.
	saving sync.Mutex
	// known keeps lists of the platform that hardly change.
	known memo
	// publishing are the products on their way to a shop.
	publishing sync.Map
}

func NewUsecase(d Deps, cfg Config) (*Usecase, error) {
	u := &Usecase{Deps: d, cfg: cfg}
	u.cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	if cfg.Secret != "" {
		box, err := secretbox.New(cfg.Secret)
		if err != nil {
			return nil, fmt.Errorf("SETTINGS_SECRET: %w", err)
		}
		u.box = box
	}
	return u, nil
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func invalid(field, reason string) error {
	return apperror.New(apperror.ValidationFailed, "invalid "+field).WithDetails(map[string]string{field: reason})
}

func errNotFound() error { return apperror.New(apperror.DocumentNotFound, "document not found") }

func validID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}

func actorPtr(actor string) *string {
	if actor == "" {
		return nil
	}
	return &actor
}

// --- Keys --------------------------------------------------------------------------

// app is the document in store_settings; the keys are sealed.
type app struct {
	Mode       string `json:"mode"`
	PartnerID  string `json:"partner_id"`
	PartnerKey string `json:"partner_key"`
	PushKey    string `json:"push_key"`
}

// keys reads the app; ok is false while it cannot be used.
func (u *Usecase) keys(ctx context.Context) (k marketplace.Keys, unreadable bool, err error) {
	var a app
	if _, err := u.Settings.Get(ctx, appKey, &a); err != nil {
		return k, false, internal(ctx, "failed to read marketplace settings", err)
	}
	if a.Mode == "" || a.Mode == entity.MarketSimulator && !u.cfg.Simulator {
		a.Mode = entity.MarketProduction
	}
	k = marketplace.Keys{Mode: a.Mode, PartnerID: a.PartnerID}
	for field, x := range map[string]struct {
		sealed string
		to     *string
	}{"partner_key": {a.PartnerKey, &k.PartnerKey}, "push_key": {a.PushKey, &k.PushKey}} {
		if x.sealed == "" {
			continue
		}
		if u.box == nil {
			unreadable = true
			continue
		}
		plain, err := u.box.Open(appKey+"."+field, x.sealed)
		if err != nil {
			unreadable = true
			continue
		}
		*x.to = plain
	}
	return k, unreadable, nil
}

func ready(k marketplace.Keys) bool {
	return k.Mode == entity.MarketSimulator || k.PartnerID != "" && k.PartnerKey != ""
}

// client is nil while there are no keys.
func (u *Usecase) client(ctx context.Context) (marketplace.Client, string, error) {
	k, _, err := u.keys(ctx)
	if err != nil || !ready(k) || u.box == nil {
		return nil, k.Mode, err
	}
	c, err := u.Connector(k)
	if err != nil {
		return nil, k.Mode, internal(ctx, "marketplace settings do not work", err)
	}
	return c, k.Mode, nil
}

func hint(v string) string {
	if v == "" {
		return ""
	}
	if len(v) >= 16 {
		return "••••" + v[len(v)-4:]
	}
	return "••••"
}

func (u *Usecase) App(ctx context.Context) (*entity.MarketplaceApp, error) {
	k, unreadable, err := u.keys(ctx)
	if err != nil {
		return nil, err
	}
	return &entity.MarketplaceApp{Mode: k.Mode, PartnerID: k.PartnerID, KeyHint: hint(k.PartnerKey), PushKeyHint: hint(k.PushKey),
		Configured: ready(k) && u.box != nil, Unreadable: unreadable, CanStore: u.box != nil, Simulator: u.cfg.Simulator,
		RedirectURL: u.cfg.PublicURL + CallbackPath, PushURL: u.cfg.PublicURL + PushPath}, nil
}

func key(field, v string, required bool) (string, error) {
	v = strings.TrimSpace(v)
	switch {
	case v == "" && required:
		return "", invalid(field, "required")
	case len(v) > maxKey || strings.ContainsFunc(v, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r > unicode.MaxASCII }):
		return "", invalid(field, "no spaces or special characters")
	}
	return v, nil
}

func (u *Usecase) SaveApp(ctx context.Context, in entity.MarketplaceAppInput) (*entity.MarketplaceApp, error) {
	if u.box == nil {
		return nil, invalid("partner_key", "SETTINGS_SECRET is not set on the server")
	}
	switch in.Mode {
	case entity.MarketSandbox, entity.MarketProduction:
	case entity.MarketSimulator:
		if !u.cfg.Simulator {
			return nil, invalid("mode", "sandbox or production")
		}
	default:
		return nil, invalid("mode", "sandbox or production")
	}
	u.saving.Lock()
	defer u.saving.Unlock()
	old, _, err := u.keys(ctx)
	if err != nil {
		return nil, err
	}
	k := marketplace.Keys{Mode: in.Mode, PartnerID: strings.TrimSpace(in.PartnerID), PartnerKey: old.PartnerKey, PushKey: old.PushKey}
	real := k.Mode != entity.MarketSimulator
	if n, err := strconv.ParseInt(k.PartnerID, 10, 64); (real || k.PartnerID != "") && (err != nil || n <= 0) {
		return nil, invalid("partner_id", "only digits")
	}
	// A key belongs to one app on one side.
	rebound := real && (old.PartnerID != "" && k.PartnerID != old.PartnerID || old.PartnerKey != "" && k.Mode != old.Mode && old.Mode != entity.MarketSimulator)
	if rebound {
		k.PartnerKey, k.PushKey = "", ""
	}
	if in.PartnerKey != nil {
		k.PartnerKey = *in.PartnerKey
	}
	if in.PushKey != nil {
		k.PushKey = *in.PushKey
	}
	if k.PartnerKey, err = key("partner_key", k.PartnerKey, real); err != nil {
		return nil, err
	}
	if k.PushKey, err = key("push_key", k.PushKey, false); err != nil {
		return nil, err
	}
	if rebound || k.Mode != old.Mode {
		shops, err := u.Repo.ConnectedIDs(ctx, old.Mode)
		if err != nil {
			return nil, internal(ctx, "failed to read shops", err)
		}
		for _, id := range shops {
			if err := u.disconnect(ctx, id); err != nil {
				return nil, err
			}
		}
	}
	a := app{Mode: k.Mode, PartnerID: k.PartnerID}
	if k.PartnerKey != "" {
		a.PartnerKey = u.box.Seal(appKey+".partner_key", k.PartnerKey)
	}
	if k.PushKey != "" {
		a.PushKey = u.box.Seal(appKey+".push_key", k.PushKey)
	}
	if err := u.Settings.Put(ctx, appKey, a); err != nil {
		return nil, internal(ctx, "failed to save marketplace settings", err)
	}
	return u.App(ctx)
}

// --- Shops -------------------------------------------------------------------------

func (u *Usecase) Shops(ctx context.Context) ([]entity.MarketplaceShop, error) {
	out, err := u.Repo.Shops(ctx)
	if err != nil {
		return nil, internal(ctx, "failed to list shops", err)
	}
	return out, nil
}

func (u *Usecase) shop(ctx context.Context, tx *gorm.DB, id string, lock bool) (*entity.MarketplaceShop, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	s, err := u.Repo.Shop(ctx, tx, id, lock)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read shop", err)
	}
	return s, nil
}

// state comes back from the platform with the owner; only this server can make one.
type state struct {
	Expires     int64  `json:"e"`
	WarehouseID string `json:"w"`
	CashID      string `json:"c"`
	Actor       string `json:"a"`
}

const stateField = "marketplace.state"

func (u *Usecase) Connect(ctx context.Context, actor string, in usecase.MarketplaceConnect) (string, error) {
	c, _, err := u.client(ctx)
	if err != nil {
		return "", err
	}
	if c == nil {
		return "", invalid("partner_key", "save the keys first")
	}
	if err := u.checkPlace(ctx, in.WarehouseID, in.CashAccountID); err != nil {
		return "", err
	}
	b, err := json.Marshal(state{Expires: clock.Now().Add(stateTTL).Unix(), WarehouseID: in.WarehouseID, CashID: in.CashAccountID, Actor: actor})
	if err != nil {
		return "", internal(ctx, "failed to start connecting", err)
	}
	return c.AuthorizeURL(u.cfg.PublicURL+CallbackPath, u.box.Seal(stateField, string(b))), nil
}

// checkPlace checks where the goods come from and the money goes to; an empty
// account is allowed.
func (u *Usecase) checkPlace(ctx context.Context, warehouseID, cashID string) error {
	bad := func() error { return invalid("warehouse_id", "choose an active warehouse") }
	if !validID(warehouseID) {
		return bad()
	}
	w, err := u.Inventory.Warehouse(ctx, nil, warehouseID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return bad()
	}
	if err != nil {
		return internal(ctx, "failed to read warehouse", err)
	}
	if !w.IsActive || !branch.Allows(ctx, w.BranchID) {
		return bad()
	}
	return u.checkAccount(ctx, "cash_account_id", cashID, w.BranchID)
}

// checkAccount allows none.
func (u *Usecase) checkAccount(ctx context.Context, field, cashID, branchID string) error {
	if cashID == "" {
		return nil
	}
	wrong := func() error { return invalid(field, "choose an active bank or e-wallet account") }
	if !validID(cashID) {
		return wrong()
	}
	a, err := u.Cash.GetAccount(ctx, nil, cashID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return wrong()
	}
	if err != nil {
		return internal(ctx, "failed to read cash account", err)
	}
	// What an order costs in the end may be more than it pays, and cash never goes below 0.
	if !a.IsActive || a.Type == entity.CashTypeCash || a.BranchID != "" && a.BranchID != branchID {
		return wrong()
	}
	return nil
}

// wallet is the account called Saldo Shopee.
func (u *Usecase) wallet(ctx context.Context, actor string) (string, error) {
	list, err := u.Accounts.Accounts(ctx, false)
	if err != nil {
		return "", err
	}
	taken := map[string]bool{}
	for _, a := range list {
		if a.Name == walletName && a.IsActive && a.Type == entity.CashTypeEwallet && a.BranchID == "" {
			return a.ID, nil
		}
		taken[a.Code] = true
	}
	code := "SHOPEE"
	for n := 2; taken[code]; n++ {
		code = fmt.Sprintf("SHOPEE-%d", n)
	}
	a, err := u.Accounts.SaveAccount(ctx, actor, "", entity.CashAccountInput{Code: code, Name: walletName, Type: entity.CashTypeEwallet})
	if err != nil {
		return "", err
	}
	return a.ID, nil
}

// refused turns the platform's no into an answer for the dashboard.
func refused(ctx context.Context, msg string, err error) error {
	var no *marketplace.Error
	if errors.As(err, &no) {
		logger.WarnCtx(ctx, msg, "error", err)
		return apperror.New(apperror.MarketplaceRefused, no.Error()).WithDetails(map[string]string{"reason": no.Error()})
	}
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.MarketplaceUnreachable, msg).WithCause(err)
}

func (u *Usecase) Connected(ctx context.Context, cb usecase.MarketplaceCallback) error {
	// Nobody is signed in here: the state is what an admin asked for.
	ctx = branch.Everywhere(ctx)
	c, mode, err := u.client(ctx)
	if err != nil {
		return err
	}
	if c == nil {
		return invalid("partner_key", "save the keys first")
	}
	var s state
	plain, err := u.box.Open(stateField, cb.State)
	if err != nil || json.Unmarshal([]byte(plain), &s) != nil || s.Expires < clock.Now().Unix() {
		return apperror.New(apperror.Forbidden, "start connecting again from the dashboard")
	}
	if cb.Code == "" || cb.ShopID == "" && cb.MainAccountID == "" {
		return invalid("code", "the marketplace gave no permission")
	}
	token, shops, err := c.Exchange(ctx, marketplace.Callback{Code: cb.Code, ShopID: cb.ShopID, MainAccountID: cb.MainAccountID})
	if err != nil {
		return refused(ctx, "failed to connect the shop", err)
	}
	if len(shops) == 0 {
		return invalid("code", "the marketplace gave no shop")
	}
	if s.CashID == "" {
		if s.CashID, err = u.wallet(ctx, s.Actor); err != nil {
			return err
		}
	}
	return u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		for _, x := range shops {
			m := entity.MarketplaceShop{Platform: entity.PlatformShopee, Mode: mode, ExternalID: x.ID, Name: x.Name,
				WarehouseID: s.WarehouseID, CashAccountID: s.CashID}
			u.seal(&m, token)
			if err := u.Repo.SaveShop(ctx, tx, &m); err != nil {
				return internal(ctx, "failed to save the shop", err)
			}
			// What was let go while it was disconnected is held again.
			if err := u.Repo.EnqueueOpen(ctx, tx, m.ID, clock.Now()); err != nil {
				return internal(ctx, "failed to queue orders", err)
			}
		}
		return nil
	})
}

func tokenField(name, shop string) string { return "marketplace." + name + "." + shop }

func (u *Usecase) seal(s *entity.MarketplaceShop, t *marketplace.Token) {
	s.AccessToken = u.box.Seal(tokenField("access", s.ExternalID), t.Access)
	s.RefreshToken = u.box.Seal(tokenField("refresh", s.ExternalID), t.Refresh)
	s.AccessExpiresAt = &t.AccessExpiresAt
}

func (u *Usecase) SaveShop(ctx context.Context, id string, in entity.MarketplaceShopInput) (*entity.MarketplaceShop, error) {
	if in.StockBuffer < 0 || in.StockBuffer > maxBuffer {
		return nil, invalid("stock_buffer", fmt.Sprintf("0 to %d", maxBuffer))
	}
	if in.CashAccountID == "" {
		return nil, invalid("cash_account_id", "required")
	}
	if _, err := u.shop(ctx, nil, id, false); err != nil {
		return nil, err
	}
	if err := u.checkPlace(ctx, in.WarehouseID, in.CashAccountID); err != nil {
		return nil, err
	}
	w, err := u.Inventory.Warehouse(ctx, nil, in.WarehouseID)
	if err != nil {
		return nil, internal(ctx, "failed to read warehouse", err)
	}
	if err := u.checkAccount(ctx, "bank_account_id", in.BankAccountID, w.BranchID); err != nil {
		return nil, err
	}
	if in.BankAccountID == in.CashAccountID {
		return nil, invalid("bank_account_id", "another account than the balance")
	}
	var bank *string
	if in.BankAccountID != "" {
		bank = &in.BankAccountID
	}
	// The balance is read again soon: withdrawals may have waited for the bank.
	if err := u.Repo.UpdateShop(ctx, nil, id, map[string]any{"warehouse_id": in.WarehouseID, "cash_account_id": in.CashAccountID,
		"bank_account_id": bank, "wallet_checked_at": nil,
		"push_stock": in.PushStock, "stock_buffer": in.StockBuffer}); err != nil {
		return nil, internal(ctx, "failed to save the shop", err)
	}
	return u.shop(ctx, nil, id, false)
}

func (u *Usecase) Disconnect(ctx context.Context, id string) (*entity.MarketplaceShop, error) {
	if _, err := u.shop(ctx, nil, id, false); err != nil {
		return nil, err
	}
	if err := u.disconnect(ctx, id); err != nil {
		return nil, err
	}
	return u.shop(ctx, nil, id, false)
}

// disconnect also lets go of what its orders hold: nobody would say when they
// ship. Connecting again holds it again.
func (u *Usecase) disconnect(ctx context.Context, id string) error {
	if err := u.Repo.UpdateShop(ctx, nil, id, map[string]any{"status": string(entity.MarketDisconnected), "access_token": "",
		"refresh_token": "", "access_expires_at": nil, "last_error": "", "last_error_at": nil}); err != nil {
		return internal(ctx, "failed to disconnect the shop", err)
	}
	held, err := u.Repo.Reserved(ctx, id)
	if err != nil {
		return internal(ctx, "failed to read orders", err)
	}
	for _, order := range held {
		if err := u.withOrder(branch.Everywhere(ctx), order, func(tx *gorm.DB, o *entity.MarketplaceOrder) error {
			if err := u.release(ctx, tx, o); err != nil {
				return err
			}
			return u.save(ctx, tx, o)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (u *Usecase) SyncShop(ctx context.Context, id string) (*entity.MarketplaceShop, error) {
	s, err := u.shop(ctx, nil, id, false)
	if err != nil {
		return nil, err
	}
	if s.Status != entity.MarketConnected {
		return nil, apperror.New(apperror.MarketplaceNotConnected, "the shop is not connected")
	}
	if err := u.Repo.UpdateShop(ctx, nil, id, map[string]any{"products_wanted": true, "orders_checked_at": nil, "wallet_checked_at": nil,
		"last_error": "", "last_error_at": nil}); err != nil {
		return nil, internal(ctx, "failed to ask for a sync", err)
	}
	return u.shop(ctx, nil, id, false)
}

// --- Listings ----------------------------------------------------------------------

func page(page, limit *int) {
	*page = max(*page, 1)
	if *limit < 1 || *limit > maxLimit {
		*limit = defLimit
	}
}

func (u *Usecase) Listings(ctx context.Context, f entity.MarketplaceListingFilter) (*entity.MarketplaceListingList, error) {
	page(&f.Page, &f.Limit)
	if f.ShopID != "" && !validID(f.ShopID) {
		return nil, invalid("shop_id", "unknown shop")
	}
	f.Search = strings.TrimSpace(f.Search)
	out, err := u.Repo.Listings(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list marketplace products", err)
	}
	return out, nil
}

func (u *Usecase) listing(ctx context.Context, id string) (*entity.MarketplaceListing, error) {
	if !validID(id) {
		return nil, errNotFound()
	}
	l, err := u.Repo.Listing(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errNotFound()
	}
	if err != nil {
		return nil, internal(ctx, "failed to read marketplace product", err)
	}
	return l, nil
}

func (u *Usecase) MapListing(ctx context.Context, id string, variantID *string, automatic bool) (*entity.MarketplaceListing, error) {
	if _, err := u.listing(ctx, id); err != nil {
		return nil, err
	}
	if automatic {
		variantID = nil
	}
	if variantID != nil {
		found := validID(*variantID)
		if found {
			var err error
			if found, err = u.Repo.VariantExists(ctx, *variantID); err != nil {
				return nil, internal(ctx, "failed to read variant", err)
			}
		}
		if !found {
			return nil, invalid("variant_id", "unknown product")
		}
	}
	if err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		return u.Repo.SetListingVariant(ctx, tx, id, variantID, automatic)
	}); err != nil {
		return nil, internal(ctx, "failed to save the product", err)
	}
	// Orders that waited for it move now; the worker takes those that fail.
	_ = u.retryHeld(branch.Everywhere(ctx), id)
	return u.listing(ctx, id)
}

func (u *Usecase) FillLinks(ctx context.Context, shopID string) (int, error) {
	s, err := u.shop(ctx, nil, shopID, false)
	if err != nil {
		return 0, err
	}
	if s.Mode != entity.MarketProduction {
		return 0, invalid("shop_id", "only a real shop has pages to link to")
	}
	n, err := u.Repo.FillLinks(ctx, shopID, "")
	if err != nil {
		return 0, internal(ctx, "failed to fill links", err)
	}
	return n, nil
}
