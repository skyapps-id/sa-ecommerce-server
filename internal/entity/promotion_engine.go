package entity

import (
	"cmp"
	"slices"
	"time"

	"github.com/shopspring/decimal"
)

// The promotion engine (RFC 0018 §3). It is pure: the cart, the checkout and
// the order all price through it, so what is shown is what is charged.

// Why a promotion or a voucher does not apply.
type PromotionReason string

const (
	ReasonNotFound      PromotionReason = "not_found"
	ReasonNotStarted    PromotionReason = "not_started"
	ReasonEnded         PromotionReason = "ended"
	ReasonUsedUp        PromotionReason = "used_up"
	ReasonCustomerLimit PromotionReason = "customer_limit"
	ReasonLoginRequired PromotionReason = "login_required"
	ReasonNotForYou     PromotionReason = "not_for_you"
	ReasonNoItems       PromotionReason = "no_items"
	ReasonMinSpend      PromotionReason = "min_spend"
	ReasonMinQuantity   PromotionReason = "min_quantity"
	// ReasonNeedsDelivery: a shipping voucher, and no delivery is chosen yet.
	ReasonNeedsDelivery PromotionReason = "needs_delivery"
	ReasonNoShippingFee PromotionReason = "no_shipping_fee"
	// ReasonOnePerKind: one goods voucher and one shipping voucher per order.
	ReasonOnePerKind    PromotionReason = "one_per_kind"
	ReasonNotCombinable PromotionReason = "not_combinable"
	// ReasonBetterPromo: the shopper pays less without this voucher.
	ReasonBetterPromo PromotionReason = "better_promo"
)

// PromotionCheck is the outcome of a promotion's conditions.
type PromotionCheck struct {
	// Reason is empty when every condition holds.
	Reason PromotionReason
	// MissingAmount and MissingQuantity say how far off a minimum is.
	MissingAmount   decimal.Decimal
	MissingQuantity int
}

func (c PromotionCheck) OK() bool { return c.Reason == "" }

// AppliedPromotion is one promotion's part of a priced cart.
type AppliedPromotion struct {
	Promotion *Promotion
	Voucher   *PromotionCode
	Discount  decimal.Decimal
	Shipping  decimal.Decimal
	// Items is each variant's share of Discount.
	Items map[string]decimal.Decimal
}

func (a *AppliedPromotion) total() decimal.Decimal { return a.Discount.Add(a.Shipping) }

// RejectedVoucher is a code the shopper gave that does not apply.
type RejectedVoucher struct {
	Code      string
	Promotion *Promotion
	PromotionCheck
}

// PromotionPricing is what promotions do to a cart.
type PromotionPricing struct {
	// Discount is off the goods, ShippingDiscount off the shipping cost.
	Discount         decimal.Decimal
	ShippingDiscount decimal.Decimal
	Applied          []AppliedPromotion
	Rejected         []RejectedVoucher
}

func (p *PromotionPricing) total() decimal.Decimal { return p.Discount.Add(p.ShippingDiscount) }

// SamePrice: both take the same off the goods and the shipping.
func (p *PromotionPricing) SamePrice(o *PromotionPricing) bool {
	return p.Discount.Equal(o.Discount) && p.ShippingDiscount.Equal(o.ShippingDiscount)
}

// PromotionPart is one order of a cart that becomes several.
type PromotionPart struct {
	VariantIDs []string
	Shipping   decimal.Decimal
}

// Split shares the pricing over the orders: goods by the items in each,
// shipping by what is left of each fee, in whole rupiah that add up again.
func (p *PromotionPricing) Split(parts []PromotionPart) []PromotionPricing {
	out := make([]PromotionPricing, len(parts))
	left := make([]decimal.Decimal, len(parts))
	for i := range parts {
		left[i] = parts[i].Shipping
	}
	for _, a := range p.Applied {
		fees := prorate(a.Shipping, left)
		for i := range parts {
			own := AppliedPromotion{Promotion: a.Promotion, Voucher: a.Voucher, Shipping: fees[i], Items: map[string]decimal.Decimal{}}
			left[i] = left[i].Sub(fees[i])
			for _, id := range parts[i].VariantIDs {
				if v, ok := a.Items[id]; ok {
					own.Items[id], own.Discount = v, own.Discount.Add(v)
				}
			}
			if !own.total().IsPositive() {
				continue
			}
			out[i].Discount = out[i].Discount.Add(own.Discount)
			out[i].ShippingDiscount = out[i].ShippingDiscount.Add(own.Shipping)
			out[i].Applied = append(out[i].Applied, own)
		}
	}
	return out
}

// prorate shares amount by room, never more than fits; what rounding leaves
// goes where there is still room.
func prorate(amount decimal.Decimal, room []decimal.Decimal) []decimal.Decimal {
	all := decimal.Zero
	for _, r := range room {
		all = all.Add(r)
	}
	out := make([]decimal.Decimal, len(room))
	amount = decimal.Min(amount, all)
	if !amount.IsPositive() {
		return out
	}
	rest := amount
	for i, r := range room {
		out[i] = amount.Mul(r).Div(all).Floor()
		rest = rest.Sub(out[i])
	}
	for i, r := range room {
		if a := decimal.Min(rest, r.Sub(out[i])); a.IsPositive() {
			out[i], rest = out[i].Add(a), rest.Sub(a)
		}
	}
	return out
}

// VoucherChoice is one voucher offered to the shopper for this cart.
type VoucherChoice struct {
	Promotion *Promotion
	Voucher   *PromotionCode
	PromotionCheck
	// Saving is what it takes off on its own.
	Saving decimal.Decimal
}

// PromotionHint is the automatic promotion the cart is closest to.
type PromotionHint struct {
	Promotion *Promotion
	PromotionCheck
}

// PromotionVoucherInput is a code with the promotion it opens; Promotion is
// nil for a code that does not exist.
type PromotionVoucherInput struct {
	Code      string
	Voucher   *PromotionCode
	Promotion *Promotion
}

// PromotionCart is everything needed to price one cart. Build it once, then
// Price it for each delivery option.
type PromotionCart struct {
	Now     time.Time
	Shopper *PromotionShopper
	Lines   []PromotionLine
	// Autos are the automatic promotions running now.
	Autos []Promotion
	// Vouchers are the codes the shopper gave, in order, without repeats.
	Vouchers []PromotionVoucherInput
	// Offers are the vouchers the shopper could pick.
	Offers []PromotionVoucherInput
}

// Check runs a promotion's conditions against the cart.
func (c *PromotionCart) Check(p *Promotion) PromotionCheck {
	if r := c.shopperReason(p); r != "" {
		return PromotionCheck{Reason: r}
	}
	spend, qty := decimal.Zero, 0
	for i := range c.Lines {
		if l := &c.Lines[i]; p.covers(l) {
			spend, qty = spend.Add(l.total()), qty+l.Quantity
		}
	}
	switch {
	case qty == 0:
		return PromotionCheck{Reason: ReasonNoItems}
	case spend.LessThan(p.MinSpend):
		return PromotionCheck{Reason: ReasonMinSpend, MissingAmount: p.MinSpend.Sub(spend)}
	case qty < p.MinQuantity:
		return PromotionCheck{Reason: ReasonMinQuantity, MissingQuantity: p.MinQuantity - qty}
	}
	if p.Reward == RewardBuyXGetY && !c.discounts(p).positive() {
		return PromotionCheck{Reason: ReasonMinQuantity, MissingQuantity: c.missingForFree(p)}
	}
	return PromotionCheck{}
}

// ShopperReason is what stops this shopper whatever they buy; empty when
// nothing does.
func (c *PromotionCart) ShopperReason(p *Promotion) PromotionReason { return c.shopperReason(p) }

// FreeShipping is the best automatic cut on shipping the cart qualifies for,
// to announce before a delivery is chosen. Nil when there is none, or when it
// cannot run together with what applied already.
func (c *PromotionCart) FreeShipping(applied *PromotionPricing) *Promotion {
	for i := range applied.Applied {
		if !applied.Applied[i].Promotion.IsCombinable {
			return nil
		}
	}
	var out *Promotion
	for i := range c.Autos {
		p := &c.Autos[i]
		if !p.IsShipping() || !c.Check(p).OK() || !p.IsCombinable && len(applied.Applied) > 0 {
			continue
		}
		if out == nil || out.MaxDiscount != nil && (p.MaxDiscount == nil || p.MaxDiscount.GreaterThan(*out.MaxDiscount)) {
			out = p
		}
	}
	return out
}

// shopperReason is what stops this shopper whatever is in the cart.
func (c *PromotionCart) shopperReason(p *Promotion) PromotionReason {
	switch p.State(c.Now) {
	case PromotionStateLive:
	case PromotionStateScheduled:
		return ReasonNotStarted
	case PromotionStateDraft:
		return ReasonNotFound
	default:
		return ReasonEnded
	}
	if p.UsageLimit != nil && p.Used >= *p.UsageLimit {
		return ReasonUsedUp
	}
	s := c.Shopper
	if s == nil {
		if p.NeedsCustomer() {
			return ReasonLoginRequired
		}
		return ""
	}
	switch p.Audience {
	case AudienceNewCustomers:
		if !s.IsNew {
			return ReasonNotForYou
		}
	case AudienceTiers:
		if s.TierID == "" || !slices.Contains(p.TierIDs, s.TierID) {
			return ReasonNotForYou
		}
	case AudienceCustomers:
		if !slices.Contains(p.CustomerIDs, s.ID) {
			return ReasonNotForYou
		}
	}
	if p.PerCustomerLimit != nil && s.Used[p.ID] >= *p.PerCustomerLimit {
		return ReasonCustomerLimit
	}
	return ""
}

// checkVoucher is Check plus the code's own state.
func (c *PromotionCart) checkVoucher(in PromotionVoucherInput) PromotionCheck {
	switch {
	case in.Promotion == nil || in.Voucher == nil || !in.Voucher.IsActive:
		return PromotionCheck{Reason: ReasonNotFound}
	case in.Voucher.UsedUp():
		return PromotionCheck{Reason: ReasonUsedUp}
	}
	return c.Check(in.Promotion)
}

// candidate is a promotion that may be applied.
type candidate struct {
	promo   *Promotion
	voucher *PromotionCode
}

// Price picks the promotions that take the most off. shipping is the delivery
// price; nil while none is chosen.
func (c *PromotionCart) Price(shipping *decimal.Decimal) PromotionPricing {
	var usable []candidate
	var rejected []RejectedVoucher
	reject := func(v PromotionVoucherInput, chk PromotionCheck) {
		rejected = append(rejected, RejectedVoucher{Code: v.Code, Promotion: v.Promotion, PromotionCheck: chk})
	}
	taken := map[bool]bool{}
	seen := map[string]bool{}
	for _, v := range c.Vouchers {
		chk := c.checkVoucher(v)
		if chk.OK() && v.Promotion.IsShipping() {
			switch {
			case shipping == nil:
				chk.Reason = ReasonNeedsDelivery
			case !shipping.IsPositive():
				chk.Reason = ReasonNoShippingFee
			}
		}
		if chk.OK() && taken[v.Promotion.IsShipping()] {
			chk.Reason = ReasonOnePerKind
		}
		if !chk.OK() {
			reject(v, chk)
			continue
		}
		taken[v.Promotion.IsShipping()] = true
		seen[v.Promotion.ID] = true
		usable = append(usable, candidate{promo: v.Promotion, voucher: v.Voucher})
	}
	vouchers := len(usable)
	for i := range c.Autos {
		if p := &c.Autos[i]; !seen[p.ID] && c.Check(p).OK() {
			usable = append(usable, candidate{promo: p})
		}
	}

	best := c.best(usable, shipping)
	used := map[string]bool{}
	withVoucher := false
	for i := range best.Applied {
		used[best.Applied[i].Promotion.ID] = true
		withVoucher = withVoucher || best.Applied[i].Voucher != nil
	}
	for _, u := range usable[:vouchers] {
		if used[u.promo.ID] {
			continue
		}
		reason := ReasonBetterPromo
		if withVoucher {
			reason = ReasonNotCombinable
		}
		reject(PromotionVoucherInput{Code: u.voucher.Code, Promotion: u.promo}, PromotionCheck{Reason: reason})
	}
	best.Rejected = rejected
	return best
}

// best prices every allowed combination: all combinable promotions together,
// or one of the others alone. On equal value the one with the shopper's
// voucher wins, then the higher priority.
func (c *PromotionCart) best(usable []candidate, shipping *decimal.Decimal) PromotionPricing {
	usable = slices.Clone(usable)
	slices.SortStableFunc(usable, func(a, b candidate) int { return cmp.Compare(b.promo.Priority, a.promo.Priority) })
	var together []candidate
	var sets [][]candidate
	for _, u := range usable {
		if u.promo.IsCombinable {
			together = append(together, u)
		} else {
			sets = append(sets, []candidate{u})
		}
	}
	if len(together) > 0 {
		sets = append([][]candidate{together}, sets...)
	}
	vouchersIn := func(set []candidate) int {
		n := 0
		for _, u := range set {
			if u.voucher != nil {
				n++
			}
		}
		return n
	}
	var out PromotionPricing
	bestVouchers := -1
	for _, set := range sets {
		p := c.priceSet(set, shipping)
		if n := vouchersIn(set); p.total().GreaterThan(out.total()) ||
			p.total().IsPositive() && p.total().Equal(out.total()) && n > bestVouchers {
			out, bestVouchers = p, n
		}
	}
	return out
}

// amounts is a discount per line index.
type amounts map[int]decimal.Decimal

func (a amounts) sum() decimal.Decimal {
	s := decimal.Zero
	for _, v := range a {
		s = s.Add(v)
	}
	return s
}

func (a amounts) positive() bool { return a.sum().IsPositive() }

// priceSet prices promotions that run together, highest priority first:
// percentages (one per line, the largest), then the rest from what is left.
func (c *PromotionCart) priceSet(set []candidate, shipping *decimal.Decimal) PromotionPricing {
	left := make([]decimal.Decimal, len(c.Lines))
	for i := range c.Lines {
		left[i] = c.Lines[i].total()
	}
	got := make([]amounts, len(set))
	winner := make(map[int]int)
	for k, u := range set {
		got[k] = amounts{}
		if u.promo.Reward != RewardPercentage {
			continue
		}
		for i, a := range c.percentage(u.promo, left) {
			if w, ok := winner[i]; !ok || a.GreaterThan(got[w][i]) {
				if ok {
					delete(got[w], i)
				}
				winner[i], got[k][i] = k, a
			}
		}
	}
	for i, k := range winner {
		left[i] = left[i].Sub(got[k][i])
	}
	for k, u := range set {
		switch u.promo.Reward {
		case RewardFixedAmount:
			got[k] = c.spread(u.promo, u.promo.Amount, left)
		case RewardBuyXGetY:
			got[k] = c.buyXGetY(u.promo, left)
		default:
			continue
		}
		for i, a := range got[k] {
			left[i] = left[i].Sub(a)
		}
	}

	var out PromotionPricing
	fee := decimal.Zero
	if shipping != nil {
		fee = *shipping
	}
	for k, u := range set {
		a := AppliedPromotion{Promotion: u.promo, Voucher: u.voucher, Discount: got[k].sum()}
		if u.promo.IsShipping() {
			a.Shipping = fee
			if m := u.promo.MaxDiscount; m != nil {
				a.Shipping = decimal.Min(fee, *m)
			}
			fee = fee.Sub(a.Shipping)
		}
		// A promotion that gives nothing is not used, so it costs no quota.
		if !a.total().IsPositive() {
			continue
		}
		a.Items = make(map[string]decimal.Decimal, len(got[k]))
		for i, v := range got[k] {
			a.Items[c.Lines[i].VariantID] = a.Items[c.Lines[i].VariantID].Add(v)
		}
		out.Discount = out.Discount.Add(a.Discount)
		out.ShippingDiscount = out.ShippingDiscount.Add(a.Shipping)
		out.Applied = append(out.Applied, a)
	}
	return out
}

// discounts is what p alone takes off each line.
func (c *PromotionCart) discounts(p *Promotion) amounts {
	left := make([]decimal.Decimal, len(c.Lines))
	for i := range c.Lines {
		left[i] = c.Lines[i].total()
	}
	switch p.Reward {
	case RewardPercentage:
		return c.percentage(p, left)
	case RewardFixedAmount:
		return c.spread(p, p.Amount, left)
	case RewardBuyXGetY:
		return c.buyXGetY(p, left)
	}
	return nil
}

func (c *PromotionCart) percentage(p *Promotion, left []decimal.Decimal) amounts {
	base := decimal.Zero
	for i := range c.Lines {
		if p.covers(&c.Lines[i]) {
			base = base.Add(left[i])
		}
	}
	off := base.Mul(p.Percent).Div(decimal.NewFromInt(100)).Floor()
	if p.MaxDiscount != nil {
		off = decimal.Min(off, *p.MaxDiscount)
	}
	return c.spread(p, off, left)
}

// spread shares amount over the covered lines by what is left of each, in
// whole rupiah, never more than a line has left.
func (c *PromotionCart) spread(p *Promotion, amount decimal.Decimal, left []decimal.Decimal) amounts {
	room := decimal.Zero
	var lines []int
	for i := range c.Lines {
		if p.covers(&c.Lines[i]) && left[i].IsPositive() {
			room = room.Add(left[i])
			lines = append(lines, i)
		}
	}
	fits := make([]decimal.Decimal, len(lines))
	for k, i := range lines {
		fits[k] = left[i]
	}
	out := amounts{}
	for k, a := range prorate(decimal.Min(amount, room).Floor(), fits) {
		if a.IsPositive() {
			out[lines[k]] = a
		}
	}
	return out
}

// buyXGetY frees the cheapest pieces of each product, its variants mixed; the
// quantity in the cart includes the free ones.
func (c *PromotionCart) buyXGetY(p *Promotion, left []decimal.Decimal) amounts {
	out := amounts{}
	set := p.BuyQuantity + p.GetQuantity
	if p.BuyQuantity < 1 || p.GetQuantity < 1 {
		return out
	}
	for _, lines := range c.byProduct(p) {
		qty := 0
		for _, i := range lines {
			qty += c.Lines[i].Quantity
		}
		free := qty / set * p.GetQuantity
		slices.SortStableFunc(lines, func(a, b int) int { return c.Lines[a].UnitPrice.Cmp(c.Lines[b].UnitPrice) })
		for _, i := range lines {
			n := min(free, c.Lines[i].Quantity)
			if a := decimal.Min(c.Lines[i].UnitPrice.Mul(decimal.NewFromInt(int64(n))), left[i]).Floor(); a.IsPositive() {
				out[i] = a
			}
			free -= n
		}
	}
	return out
}

// missingForFree is how many more pieces of one product give the first free one.
func (c *PromotionCart) missingForFree(p *Promotion) int {
	most := 0
	for _, lines := range c.byProduct(p) {
		qty := 0
		for _, i := range lines {
			qty += c.Lines[i].Quantity
		}
		most = max(most, qty)
	}
	return max(p.BuyQuantity+p.GetQuantity-most, 1)
}

// byProduct groups the lines that may count together: one product, one order.
func (c *PromotionCart) byProduct(p *Promotion) map[string][]int {
	out := map[string][]int{}
	for i := range c.Lines {
		if l := &c.Lines[i]; p.covers(l) {
			key := l.BranchID + l.ProductID
			out[key] = append(out[key], i)
		}
	}
	return out
}

// Choices are the vouchers the shopper could pick, the usable ones with the
// biggest saving first.
func (c *PromotionCart) Choices(shipping *decimal.Decimal) []VoucherChoice {
	out := make([]VoucherChoice, 0, len(c.Offers))
	for _, o := range c.Offers {
		ch := VoucherChoice{Promotion: o.Promotion, Voucher: o.Voucher, PromotionCheck: c.checkVoucher(o)}
		if ch.OK() {
			p := c.priceSet([]candidate{{promo: o.Promotion, voucher: o.Voucher}}, shipping)
			ch.Saving = p.total()
			if o.Promotion.IsShipping() && !ch.Saving.IsPositive() {
				ch.Reason = ReasonNoShippingFee
				if shipping == nil {
					ch.Reason = ReasonNeedsDelivery
				}
			}
		}
		out = append(out, ch)
	}
	rank := func(v VoucherChoice) int {
		switch {
		case v.OK():
			return 0
		case v.Reason == ReasonNeedsDelivery:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b VoucherChoice) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), b.Saving.Cmp(a.Saving), a.MissingAmount.Cmp(b.MissingAmount))
	})
	return out
}

// Hint is the automatic promotion that only misses its minimum, by the least:
// "spend Rp 20.000 more". Nil when there is none.
func (c *PromotionCart) Hint() *PromotionHint {
	var out *PromotionHint
	for i := range c.Autos {
		p := &c.Autos[i]
		chk := c.Check(p)
		if chk.Reason != ReasonMinSpend && chk.Reason != ReasonMinQuantity {
			continue
		}
		h := &PromotionHint{Promotion: p, PromotionCheck: chk}
		if out == nil || h.closer(out) {
			out = h
		}
	}
	return out
}

// closer: pieces first, since one more piece is the smaller step.
func (h *PromotionHint) closer(o *PromotionHint) bool {
	if (h.Reason == ReasonMinQuantity) != (o.Reason == ReasonMinQuantity) {
		return h.Reason == ReasonMinQuantity
	}
	if h.Reason == ReasonMinQuantity {
		return h.MissingQuantity < o.MissingQuantity
	}
	return h.MissingAmount.LessThan(o.MissingAmount)
}
