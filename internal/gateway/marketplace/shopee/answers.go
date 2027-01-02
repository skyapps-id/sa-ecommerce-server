package shopee

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/ports/marketplace"
)

// Shopee sends the same field as a number here and as text there, and "" for
// nothing.

type text string

func (t *text) UnmarshalJSON(b []byte) error {
	switch b = bytes.TrimSpace(b); {
	case bytes.Equal(b, []byte("null")):
		*t = ""
	case len(b) > 0 && b[0] == '"':
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*t = text(s)
	default:
		*t = text(b)
	}
	return nil
}

func (t text) or(other string) string {
	if t == "" {
		return other
	}
	return string(t)
}

type number int64

func (n *number) UnmarshalJSON(b []byte) error {
	var t text
	if err := t.UnmarshalJSON(b); err != nil || t == "" {
		return err
	}
	v, err := strconv.ParseInt(string(t), 10, 64)
	*n = number(v)
	return err
}

func (n number) time() *time.Time {
	if n <= 0 {
		return nil
	}
	t := time.Unix(int64(n), 0).UTC()
	return &t
}

// amount is whole rupiah; it never goes through float.
type amount struct{ decimal.Decimal }

func (a *amount) UnmarshalJSON(b []byte) error {
	var t text
	if err := t.UnmarshalJSON(b); err != nil || t == "" {
		return err
	}
	d, err := decimal.NewFromString(string(t))
	a.Decimal = d.Round(0)
	return err
}

type envelope struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

func (e envelope) head() envelope { return e }

type answer interface{ head() envelope }

type tokenAnswer struct {
	envelope
	Access  string  `json:"access_token"`
	Refresh string  `json:"refresh_token"`
	Seconds int64   `json:"expire_in"`
	ShopIDs []int64 `json:"shop_id_list"`
}

func (t tokenAnswer) token() *marketplace.Token {
	return &marketplace.Token{Access: t.Access, Refresh: t.Refresh, AccessExpiresAt: clock.Now().Add(time.Duration(t.Seconds) * time.Second)}
}

type order struct {
	Number    string `json:"order_sn"`
	Status    string `json:"order_status"`
	COD       bool   `json:"cod"`
	Created   number `json:"create_time"`
	Updated   number `json:"update_time"`
	Paid      number `json:"pay_time"`
	Buyer     string `json:"buyer_username"`
	Carrier   string `json:"shipping_carrier"`
	Cancelled string `json:"cancel_reason"`
	BuyerSaid string `json:"buyer_cancel_reason"`
	Fulfilled string `json:"fulfillment_flag"`
	Address   struct {
		Name string `json:"name"`
		City string `json:"city"`
	} `json:"recipient_address"`
	Items []struct {
		ItemID     text   `json:"item_id"`
		ModelID    text   `json:"model_id"`
		Name       string `json:"item_name"`
		SKU        string `json:"item_sku"`
		Model      string `json:"model_name"`
		ModelSKU   string `json:"model_sku"`
		Qty        number `json:"model_quantity_purchased"`
		Original   amount `json:"model_original_price"`
		Discounted amount `json:"model_discounted_price"`
	} `json:"item_list"`
	Packages []struct {
		Number string `json:"package_number"`
	} `json:"package_list"`
}

var statuses = map[string]entity.MarketplaceStatus{
	"UNPAID": entity.MarketUnpaid,
	// Paid, but Shopee is still checking it.
	"PENDING": entity.MarketToShip, "READY_TO_SHIP": entity.MarketToShip,
	"PROCESSED": entity.MarketPacked, "RETRY_SHIP": entity.MarketPacked,
	"SHIPPED": entity.MarketShipped, "TO_CONFIRM_RECEIVE": entity.MarketDelivered,
	"COMPLETED": entity.MarketCompleted, "CANCELLED": entity.MarketCancelled,
	// A request of the buyer: where the order really is stays unsaid.
	"IN_CANCEL": entity.MarketToShip, "TO_RETURN": entity.MarketDelivered,
}

func (d *order) read() (*marketplace.Order, error) {
	status, ok := statuses[d.Status]
	if !ok {
		return nil, fmt.Errorf("shopee: unknown order status %q", d.Status)
	}
	o := &marketplace.Order{Number: d.Number, Status: status, CancelRequested: d.Status == "IN_CANCEL", ReturnRequested: d.Status == "TO_RETURN",
		External: d.Fulfilled == "fulfilled_by_shopee", Buyer: d.Buyer, Recipient: d.Address.Name, City: d.Address.City, COD: d.COD,
		Carrier: d.Carrier, CancelReason: d.Cancelled, PaidAt: d.Paid.time(), UpdatedAt: d.Updated.time(), OrderedAt: clock.Now()}
	if o.CancelReason == "" {
		o.CancelReason = d.BuyerSaid
	}
	if t := d.Created.time(); t != nil {
		o.OrderedAt = *t
	}
	for _, it := range d.Items {
		l := marketplace.OrderLine{ItemID: string(it.ItemID), ModelID: it.ModelID.or("0"), SKU: it.ModelSKU, Name: it.Name, Variation: it.Model,
			Qty: int(it.Qty), UnitPrice: it.Original.Decimal, Discounted: it.Discounted.Decimal}
		if l.SKU == "" {
			l.SKU = it.SKU
		}
		if l.Discounted.IsZero() || l.Discounted.GreaterThan(l.UnitPrice) {
			l.Discounted = l.UnitPrice
		}
		if l.Qty > 0 {
			o.Lines = append(o.Lines, l)
		}
	}
	if len(o.Lines) == 0 {
		return nil, fmt.Errorf("shopee: order %s has no items", d.Number)
	}
	return o, nil
}

type income struct {
	Escrow      *amount `json:"escrow_amount"`
	Tax         amount  `json:"withholding_tax"`
	Voucher     amount  `json:"voucher_from_seller"`
	Coins       amount  `json:"seller_coin_cash_back"`
	Refund      amount  `json:"seller_return_refund"`
	Commission  amount  `json:"commission_fee"`
	Service     amount  `json:"service_fee"`
	Transaction amount  `json:"seller_transaction_fee"`
	Processing  amount  `json:"seller_order_processing_fee"`
	Campaign    amount  `json:"campaign_fee"`
	Affiliate   amount  `json:"order_ams_commission_fee"`
	Ads         amount  `json:"ads_escrow_top_up_fee_or_technical_support_fee"`
	Protection  amount  `json:"delivery_seller_protection_fee_premium_amount"`
	Shipping    amount  `json:"actual_shipping_fee"`
	BuyerPaid   amount  `json:"buyer_paid_shipping_fee"`
	Rebate      amount  `json:"shopee_shipping_rebate"`
	Courier     amount  `json:"shipping_fee_discount_from_3pl"`
	Return      amount  `json:"reverse_shipping_fee"`
	SentBack    amount  `json:"final_return_to_seller_shipping_fee"`
	ReturnClaim amount  `json:"rsf_seller_protection_fee_claim_amount"`
	SentClaim   amount  `json:"fsf_seller_protection_fee_claim_amount"`
}

// read leaves out what Shopee changed after the payout: the wallet has it.
func (in *income) read() *marketplace.Income {
	shipping := in.Shipping.Sub(in.BuyerPaid.Decimal).Sub(in.Rebate.Decimal).Sub(in.Courier.Decimal)
	back := in.Return.Add(in.SentBack.Decimal).Sub(in.ReturnClaim.Decimal).Sub(in.SentClaim.Decimal)
	out := &marketplace.Income{Payout: in.Escrow.Decimal, Tax: in.Tax.Decimal, Voucher: in.Voucher.Abs().Add(in.Coins.Abs()),
		Refund: in.Refund.Decimal, Affiliate: in.Affiliate.Decimal, Shipping: shipping.Add(back), Ads: in.Ads.Decimal,
		Details: map[string]decimal.Decimal{}}
	for k, v := range map[string]decimal.Decimal{"commission": in.Commission.Decimal, "service": in.Service.Decimal,
		"transaction": in.Transaction.Decimal, "processing": in.Processing.Decimal, "campaign": in.Campaign.Decimal,
		"protection": in.Protection.Decimal, "affiliate": in.Affiliate.Decimal, "ads": in.Ads.Decimal,
		"shipping": shipping, "return_shipping": back} {
		if !v.IsZero() {
			out.Details[k] = v
		}
	}
	return out
}

// --- Wallet -------------------------------------------------------------------------

type walletTx struct {
	ID         number  `json:"transaction_id"`
	Status     string  `json:"status"`
	Type       text    `json:"transaction_type"`
	Title      string  `json:"txn_title"`
	Amount     amount  `json:"amount"`
	Balance    *amount `json:"current_balance"`
	Created    number  `json:"create_time"`
	Order      text    `json:"order_sn"`
	Withdrawal text    `json:"withdrawal_id"`
	Text       string  `json:"description"`
	Reason     string  `json:"reason"`
	Flow       string  `json:"money_flow"`
}

func (n number) after(o number) bool { return n > o }

// walletType is a type of transaction: the name, and the number that some
// answers have in its place.
type walletType struct {
	code, name, kind string
	out              bool
}

const withdrawn = "WITHDRAWAL_COMPLETED"

var walletTypes = []walletType{
	{"101", "ESCROW_VERIFIED_ADD", entity.WalletOrder, false},
	{"102", "ESCROW_VERIFIED_MINUS", entity.WalletOrder, true},
	{"201", "WITHDRAWAL_CREATED", entity.WalletWithdrawal, true},
	// The balance went down when it was created.
	{"202", withdrawn, "", true},
	{"203", "WITHDRAWAL_CANCELLED", entity.WalletWithdrawalCancelled, false},
	{"401", "ADJUSTMENT_ADD", entity.WalletAdjustment, false},
	{"402", "ADJUSTMENT_MINUS", entity.WalletAdjustment, true},
	{"404", "FBS_ADJUSTMENT_ADD", entity.WalletAdjustment, false},
	{"405", "FBS_ADJUSTMENT_MINUS", entity.WalletAdjustment, true},
	{"406", "ADJUSTMENT_CENTER_ADD", entity.WalletAdjustment, false},
	{"407", "ADJUSTMENT_CENTER_DEDUCT", entity.WalletAdjustment, true},
	{"408", "FSF_COST_PASSING_DEDUCT", entity.WalletAdjustment, true},
	{"450", "PAID_ADS_CHARGE", entity.WalletAds, true},
	{"451", "PAID_ADS_REFUND", entity.WalletAds, false},
	{"452", "FAST_ESCROW_DISBURSE", entity.WalletOrder, false},
	{"459", "FAST_ESCROW_DISBURSE_REMAIN", entity.WalletOrder, false},
	{"455", "AFFILIATE_ADS_SELLER_FEE", entity.WalletAffiliate, true},
	{"456", "AFFILIATE_ADS_SELLER_FEE_REFUND", entity.WalletAffiliate, false},
	{"460", "AFFILIATE_FEE_DEDUCT", entity.WalletAffiliate, true},
	// It may be in the order's settlement or come after it: staff can tell.
	{"458", "FAST_ESCROW_DEDUCT", entity.WalletOther, true},
}

// done is false for a transaction that did not move the balance, or not yet.
func (t *walletTx) done() bool {
	return t.Status == "" || t.Status == "COMPLETED" || t.Status == "PENDING" && strings.HasPrefix(t.kind().name, "WITHDRAWAL")
}

func (t *walletTx) kind() walletType {
	for _, x := range walletTypes {
		if string(t.Type) == x.code || string(t.Type) == x.name {
			return x
		}
	}
	return walletType{name: string(t.Type), kind: entity.WalletOther, out: t.Amount.IsNegative()}
}

// read is nil for one that changed nothing.
func (t *walletTx) read() *marketplace.WalletEntry {
	k, at := t.kind(), t.Created.time()
	if !t.done() || k.name == withdrawn || t.Amount.IsZero() || at == nil {
		return nil
	}
	out := k.out
	switch t.Flow {
	case "MONEY_IN":
		out = false
	case "MONEY_OUT":
		out = true
	}
	e := &marketplace.WalletEntry{ID: strconv.FormatInt(int64(t.ID), 10), Type: k.name, Kind: k.kind, Amount: t.Amount.Abs(), At: *at,
		OrderNumber: string(t.Order), Note: t.Title}
	if out {
		e.Amount = e.Amount.Neg()
	}
	if t.Withdrawal != "0" {
		e.WithdrawalID = string(t.Withdrawal)
	}
	if t.ID == 0 {
		e.ID = fmt.Sprintf("%d/%s/%s/%s", t.Created, t.Amount.String(), t.Order, e.WithdrawalID)
	}
	for _, s := range []string{t.Reason, t.Text} {
		if e.Note == "" {
			e.Note = s
		}
	}
	if r := []rune(e.Note); len(r) > 300 {
		e.Note = string(r[:300])
	}
	return e
}

type prices []struct {
	Current  amount `json:"current_price"`
	Original amount `json:"original_price"`
}

func (p prices) value() decimal.Decimal {
	if len(p) == 0 {
		return decimal.Zero
	}
	if p[0].Current.IsZero() {
		return p[0].Original.Decimal
	}
	return p[0].Current.Decimal
}

type stock struct {
	Summary *struct {
		Available number `json:"total_available_stock"`
	} `json:"summary_info"`
}

func (s stock) value() *int {
	if s.Summary == nil {
		return nil
	}
	return new(int(s.Summary.Available))
}

type item struct {
	ID       text   `json:"item_id"`
	Name     string `json:"item_name"`
	SKU      string `json:"item_sku"`
	Status   string `json:"item_status"`
	HasModel bool   `json:"has_model"`
	Prices   prices `json:"price_info"`
	Stock    stock  `json:"stock_info_v2"`
	Image    struct {
		URLs []string `json:"image_url_list"`
	} `json:"image"`
}

type models struct {
	envelope
	Response struct {
		Tiers []struct {
			Name    string `json:"name"`
			Options []struct {
				Name string `json:"option"`
			} `json:"option_list"`
		} `json:"tier_variation"`
		Models []struct {
			ID     text   `json:"model_id"`
			SKU    string `json:"model_sku"`
			Name   string `json:"model_name"`
			Tiers  []int  `json:"tier_index"`
			Weight kilos  `json:"weight"`
			Prices prices `json:"price_info"`
			Stock  stock  `json:"stock_info_v2"`
		} `json:"model"`
	} `json:"response"`
}

func (it *item) listings(m *models) []marketplace.Listing {
	base := marketplace.Listing{ItemID: string(it.ID), ModelID: "0", SKU: it.SKU, Name: it.Name, Status: "inactive", Price: it.Prices.value(),
		Stock: it.Stock.value()}
	if it.Status == "NORMAL" {
		base.Status = "active"
	}
	if len(it.Image.URLs) > 0 {
		base.ImageURL = it.Image.URLs[0]
	}
	if len(m.Response.Models) == 0 {
		return []marketplace.Listing{base}
	}
	out := make([]marketplace.Listing, len(m.Response.Models))
	for i, x := range m.Response.Models {
		l := base
		l.ModelID, l.SKU, l.Variation, l.Price, l.Stock = x.ID.or("0"), x.SKU, x.Name, x.Prices.value(), x.Stock.value()
		if l.Variation == "" {
			var names []string
			for tier, j := range x.Tiers {
				if tier < len(m.Response.Tiers) && j >= 0 && j < len(m.Response.Tiers[tier].Options) {
					names = append(names, m.Response.Tiers[tier].Options[j].Name)
				}
			}
			l.Variation = strings.Join(names, ", ")
		}
		out[i] = l
	}
	return out
}
