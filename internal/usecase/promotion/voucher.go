package promotion

import (
	"context"
	"crypto/rand"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/usecase"
)

const (
	// maxBulk is how many codes one request makes.
	maxBulk   = 1000
	maxPrefix = 20
	// randomLen characters of codeAlphabet: too many codes to guess.
	randomLen = 8
	// codeAlphabet has 32 letters and digits, none that look alike.
	codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

var (
	codeFormat   = regexp.MustCompile(`^[A-Z0-9-]{3,30}$`)
	prefixFormat = regexp.MustCompile(`^[A-Z0-9-]*$`)
)

func normalCode(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

func cleanCode(field, s string) (string, error) {
	s = normalCode(s)
	if !codeFormat.MatchString(s) {
		return "", invalid(field, "3 to 30 letters, digits or -")
	}
	return s, nil
}

func (u *Usecase) Vouchers(ctx context.Context, id, query string, page, limit int) ([]entity.PromotionCode, bool, error) {
	if !validID(id) {
		return nil, false, errNotFound()
	}
	if query = strings.TrimSpace(query); utf8.RuneCountInString(query) > maxNameLen {
		return nil, false, invalid("q", "at most 100 characters")
	}
	out, more, err := u.repo.Vouchers(ctx, id, query, page, limit)
	if err != nil {
		return nil, false, internal(ctx, "failed to list vouchers", err)
	}
	return out, more, nil
}

func (u *Usecase) AddVouchers(ctx context.Context, id string, in usecase.VoucherCodesInput) (int, error) {
	if !validLimit(in.UsageLimit) {
		return 0, invalid("usage_limit", "1 or more")
	}
	single := in.Count == 0
	code, prefix := "", normalCode(in.Prefix)
	var err error
	if single {
		if code, err = cleanCode("code", in.Code); err != nil {
			return 0, err
		}
	} else {
		if in.Count < 1 || in.Count > maxBulk {
			return 0, invalid("count", "1 to 1000")
		}
		if len(prefix) > maxPrefix || !prefixFormat.MatchString(prefix) {
			return 0, invalid("prefix", "at most 20 letters, digits or -")
		}
	}
	added := 0
	err = u.change(ctx, id, func(tx *gorm.DB, cur *entity.Promotion) error {
		if cur.Kind != entity.PromotionVoucher {
			return errStatus("an automatic promotion has no codes")
		}
		if cur.Status == entity.PromotionEnded {
			return errStatus("this promotion has ended")
		}
		if single {
			added, err = u.repo.AddVouchers(ctx, tx, id, []string{code}, in.UsageLimit)
			if err == nil && added == 0 {
				err = errCodeTaken(code)
			}
			return err
		}
		// A random code may exist already: make up for those, a few times.
		for range 5 {
			n, err := u.repo.AddVouchers(ctx, tx, id, randomCodes(prefix, in.Count-added), in.UsageLimit)
			if err != nil {
				return err
			}
			if added += n; added == in.Count {
				break
			}
		}
		return nil
	})
	if err != nil {
		return 0, wrap(ctx, "failed to add vouchers", err)
	}
	return added, nil
}

func randomCodes(prefix string, n int) []string {
	out := make([]string, n)
	b := make([]byte, randomLen)
	for i := range out {
		rand.Read(b) // never fails
		for j := range b {
			b[j] = codeAlphabet[int(b[j])%len(codeAlphabet)]
		}
		out[i] = prefix + string(b)
	}
	return out
}

func (u *Usecase) UpdateVoucher(ctx context.Context, id, voucherID string, usageLimit *int, active bool) (*entity.PromotionCode, error) {
	if !validLimit(usageLimit) {
		return nil, invalid("usage_limit", "1 or more")
	}
	v, err := u.voucher(ctx, id, voucherID)
	if err != nil {
		return nil, err
	}
	v.UsageLimit, v.IsActive = usageLimit, active
	if err := u.repo.UpdateVoucher(ctx, v); err != nil {
		return nil, internal(ctx, "failed to save voucher", err)
	}
	return v, nil
}

func (u *Usecase) DeleteVoucher(ctx context.Context, id, voucherID string) error {
	v, err := u.voucher(ctx, id, voucherID)
	if err != nil {
		return err
	}
	ok, err := u.repo.DeleteVoucher(ctx, v.ID)
	if err != nil && !isForeignKey(err) {
		return internal(ctx, "failed to delete voucher", err)
	}
	if !ok {
		return apperror.New(apperror.VoucherInUse, "orders used this code; switch it off instead")
	}
	return nil
}

func (u *Usecase) voucher(ctx context.Context, id, voucherID string) (*entity.PromotionCode, error) {
	if !validID(id) || !validID(voucherID) {
		return nil, errVoucherNotFound()
	}
	v, err := u.repo.FindVoucher(ctx, nil, id, voucherID)
	return v, wrap(ctx, "failed to read voucher", notFound(err, errVoucherNotFound))
}

// shown is every automatic promotion, which has no code, then the vouchers on offer.
func shown(c *entity.PromotionCart) []entity.PromotionVoucherInput {
	all := make([]entity.PromotionVoucherInput, 0, len(c.Autos)+len(c.Offers))
	for i := range c.Autos {
		all = append(all, entity.PromotionVoucherInput{Promotion: &c.Autos[i]})
	}
	return append(all, c.Offers...)
}

func (u *Usecase) Public(ctx context.Context, customerID, productID string) ([]entity.PromotionVoucherInput, error) {
	in := usecase.PromotionCartInput{CustomerID: customerID, WithOffers: true}
	c, err := u.Cart(ctx, nil, in)
	if err != nil {
		return nil, err
	}
	all := shown(c)
	var paths []string
	if productID != "" {
		if !validID(productID) {
			return nil, apperror.New(apperror.ProductNotFound, "product not found")
		}
		m, err := u.repo.CategoryPaths(ctx, nil, []string{productID})
		if err != nil {
			return nil, internal(ctx, "failed to read categories", err)
		}
		paths = m[productID]
	}
	return slices.DeleteFunc(all, func(v entity.PromotionVoucherInput) bool {
		if productID != "" && !v.Promotion.Covers(productID, paths) {
			return true
		}
		switch c.ShopperReason(v.Promotion) {
		case "":
			return false
		case entity.ReasonLoginRequired:
			// A guest is told to sign in, unless it is for someone in particular.
			return v.Promotion.Audience == entity.AudienceCustomers
		}
		return true
	}), nil
}

func (u *Usecase) Mine(ctx context.Context, customerID string) ([]entity.PromotionVoucherInput, error) {
	c, err := u.Cart(ctx, nil, usecase.PromotionCartInput{CustomerID: customerID, WithOffers: true})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(shown(c), func(v entity.PromotionVoucherInput) bool {
		return c.ShopperReason(v.Promotion) != ""
	}), nil
}

func (u *Usecase) SaveCode(ctx context.Context, customerID, code string) error {
	code = normalCode(code)
	c, err := u.Cart(ctx, nil, usecase.PromotionCartInput{CustomerID: customerID, Codes: []string{code}})
	if err != nil {
		return err
	}
	if len(c.Vouchers) == 0 || c.Vouchers[0].Promotion == nil || !c.Vouchers[0].Voucher.IsActive {
		return errVoucherNotFound()
	}
	v := c.Vouchers[0]
	reason := c.ShopperReason(v.Promotion)
	if reason == "" && v.Voucher.UsedUp() {
		reason = entity.ReasonUsedUp
	}
	switch reason {
	case "", entity.ReasonNotStarted:
	case entity.ReasonNotFound:
		return errVoucherNotFound()
	default:
		return apperror.New(apperror.VoucherNotUsable, "this voucher cannot be used").
			WithDetails(map[string]string{"reason": string(reason)})
	}
	if err := u.repo.SaveForCustomer(ctx, customerID, v.Voucher.ID); err != nil {
		return internal(ctx, "failed to save voucher", err)
	}
	return nil
}

// maxCodes is how many codes one checkout may try.
const maxCodes = 5

// cleanCodes drops blanks, repeats and what cannot be a code; the rest is
// looked up, so a wrong code is reported by name.
func cleanCodes(codes []string) []string {
	var out []string
	for _, c := range codes {
		if c = normalCode(c); c != "" && utf8.RuneCountInString(c) <= 30 && !slices.Contains(out, c) && len(out) < maxCodes {
			out = append(out, c)
		}
	}
	return out
}

func (u *Usecase) Cart(ctx context.Context, tx *gorm.DB, in usecase.PromotionCartInput) (*entity.PromotionCart, error) {
	c, err := u.cart(ctx, tx, in)
	return c, wrap(ctx, "failed to read promotions", err)
}

func (u *Usecase) cart(ctx context.Context, tx *gorm.DB, in usecase.PromotionCartInput) (*entity.PromotionCart, error) {
	c := &entity.PromotionCart{Now: clock.Now()}
	var err error
	if c.Autos, err = u.repo.LiveAutos(ctx, tx, c.Now); err != nil {
		return nil, err
	}
	codes := cleanCodes(in.Codes)
	found, err := u.repo.ByCodes(ctx, tx, codes)
	if err != nil {
		return nil, err
	}
	for _, code := range codes {
		v := entity.PromotionVoucherInput{Code: code}
		if i := slices.IndexFunc(found, func(f entity.PromotionVoucherInput) bool { return f.Code == code }); i >= 0 {
			v = found[i]
		}
		c.Vouchers = append(c.Vouchers, v)
	}
	if in.WithOffers {
		if c.Offers, err = u.repo.Offers(ctx, in.CustomerID, c.Now); err != nil {
			return nil, err
		}
	}

	// Ask only what some promotion wants to know.
	var limited []string
	var needNew, needTier, needCategories bool
	look := func(p *entity.Promotion) {
		if p == nil {
			return
		}
		needNew = needNew || p.Audience == entity.AudienceNewCustomers
		needTier = needTier || p.Audience == entity.AudienceTiers
		needCategories = needCategories || p.Scope == entity.PromotionScopeCategories
		if p.PerCustomerLimit != nil {
			limited = append(limited, p.ID)
		}
	}
	for i := range c.Autos {
		look(&c.Autos[i])
	}
	for _, v := range append(slices.Clone(c.Vouchers), c.Offers...) {
		look(v.Promotion)
	}

	if in.CustomerID != "" {
		s := &entity.PromotionShopper{ID: in.CustomerID}
		if needNew {
			if s.IsNew, err = u.repo.IsNewCustomer(ctx, tx, in.CustomerID); err != nil {
				return nil, err
			}
		}
		switch {
		case in.Before != nil && in.Before.Shopper != nil:
			s.TierID = in.Before.Shopper.TierID
		case needTier:
			st, err := u.loyalty.Status(ctx, in.CustomerID)
			if err != nil {
				return nil, err
			}
			if st.Settings.Enabled && st.Tier != nil {
				s.TierID = st.Tier.ID
			}
		}
		if s.Used, err = u.repo.CustomerUsage(ctx, tx, in.CustomerID, unique(limited)); err != nil {
			return nil, err
		}
		c.Shopper = s
	}

	paths := map[string][]string{}
	if needCategories && len(in.Lines) > 0 {
		ids := make([]string, len(in.Lines))
		for i := range in.Lines {
			ids[i] = in.Lines[i].Product.ID
		}
		if paths, err = u.repo.CategoryPaths(ctx, tx, unique(ids)); err != nil {
			return nil, err
		}
	}
	c.Lines = make([]entity.PromotionLine, len(in.Lines))
	for i, l := range in.Lines {
		c.Lines[i] = entity.PromotionLine{VariantID: l.Variant.ID, ProductID: l.Product.ID,
			CategoryIDs: paths[l.Product.ID], Quantity: l.Item.Quantity, UnitPrice: l.UnitPrice(), IsFlash: l.Flash() != nil, BranchID: l.BranchID}
	}
	return c, nil
}

func (u *Usecase) Claim(ctx context.Context, tx *gorm.DB, orders []*entity.Order) error {
	// One use each, for the sum of what the orders got.
	var uses []entity.OrderPromotion
	for _, o := range orders {
		for _, p := range o.Promotions {
			i := slices.IndexFunc(uses, func(x entity.OrderPromotion) bool { return x.PromotionID == p.PromotionID })
			if i < 0 {
				uses = append(uses, p)
				continue
			}
			uses[i].Discount = uses[i].Discount.Add(p.Discount)
			uses[i].ShippingDiscount = uses[i].ShippingDiscount.Add(p.ShippingDiscount)
		}
	}
	// By id, as every checkout does it, so two cannot deadlock.
	slices.SortFunc(uses, func(a, b entity.OrderPromotion) int { return strings.Compare(a.PromotionID, b.PromotionID) })
	now := clock.Now()
	for _, p := range uses {
		ok, err := u.repo.Claim(ctx, tx, orders[0].CustomerID, p, now)
		if err != nil {
			return err
		}
		if !ok {
			return apperror.New(apperror.PromotionUsedUp, "a promotion ran out; review the new total").
				WithDetails(map[string]string{"promotion": p.Name, "code": p.Code})
		}
	}
	for _, o := range orders {
		if err := u.repo.SaveUses(ctx, tx, o); err != nil {
			return err
		}
	}
	return nil
}

func (u *Usecase) Release(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	return u.repo.Release(ctx, tx, o, clock.Now())
}

func (u *Usecase) Reclaim(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	return u.repo.Reclaim(ctx, tx, o)
}
