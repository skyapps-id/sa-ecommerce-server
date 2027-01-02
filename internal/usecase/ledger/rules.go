package ledger

import (
	"fmt"
	"slices"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

// parts is RFC 0017 §4: what each document does to the ledger. Amounts above
// 0 are debits; zero ones are left out. No parts means there is nothing to book.
func parts(source string, f *entity.LedgerFacts) ([]entity.LedgerPart, error) {
	var b builder
	switch source {
	case entity.LedgerOrderPayment:
		// The money is that of the branches whose orders it pays for; to the
		// shoppers it is their debt until the order is delivered.
		for _, p := range byBranch(f.Orders) {
			if f.CashAccountID != nil {
				b.cash(f.CashAccountID, p.Amount)
			} else {
				b.key(entity.LedgerKeyClearing, p.Amount)
			}
			b.of(p.BranchID)
		}
		for _, o := range f.Orders {
			b.add(entity.LedgerPart{Key: entity.LedgerKeyDeposits, Amount: o.Amount.Neg(), BranchID: o.BranchID, Memo: orderMemo(f, o.Memo)})
		}

	case entity.LedgerOrderRefund:
		b.key(entity.LedgerKeyDeposits, f.Amount.Sub(f.Returned))
		b.key(entity.LedgerKeySales, f.Returned.Sub(f.Tax))
		b.key(entity.LedgerKeyOutputVAT, f.Tax)
		if entity.RefundVia(f.Kind) == entity.RefundAccount {
			b.cash(f.CashAccountID, f.Amount.Neg())
		} else {
			b.key(entity.LedgerKeyClearing, f.Amount.Neg())
		}

	case entity.LedgerOrderStock:
		// Goods leave the shelf when the order is paid (Cost below 0), and come
		// back when it is cancelled with restock.
		b.key(entity.LedgerKeyGoodsInProgress, f.Cost.Neg())
		b.key(entity.LedgerKeyInventory, f.Cost)

	case entity.LedgerOrderDelivered:
		// The goods are the shopper's now, so this is the sale (RFC 0017, A2).
		b.key(entity.LedgerKeyDeposits, f.Amount)
		b.key(entity.LedgerKeyDiscount, f.Discount)
		b.key(entity.LedgerKeySales, f.Goods.Sub(f.Tax).Neg())
		b.key(entity.LedgerKeyShipping, f.Shipping.Neg())
		b.key(entity.LedgerKeyOutputVAT, f.Tax.Neg())
		b.key(entity.LedgerKeyCOGS, f.Cost.Neg())
		b.key(entity.LedgerKeyGoodsInProgress, f.Cost)
		// The courier's bill comes later, but it is this sale's cost.
		b.category(f.CategoryID, f.CourierCost)
		b.key(entity.LedgerKeyCourierPayable, f.CourierCost.Neg())

	case entity.LedgerOrderCancelled:
		b.key(entity.LedgerKeyWriteOff, f.Cost.Neg())
		b.key(entity.LedgerKeyGoodsInProgress, f.Cost)

	case entity.LedgerStockAdjustment, entity.LedgerStockOpname:
		b.key(entity.LedgerKeyInventory, f.Cost)
		b.key(entity.LedgerKeyOpening, f.OpeningCost.Neg())
		b.key(entity.LedgerKeyInventoryGain, f.Found.Neg())
		b.key(entity.LedgerKeyInventoryLoss, f.Loss.Neg())
		b.key(entity.LedgerKeyWriteOff, f.WriteOff.Neg())

	case entity.LedgerStockTransfer:
		// The goods keep their cost; only the branch that holds them changes.
		for _, p := range byBranch(f.Shares) {
			b.key(entity.LedgerKeyInventory, p.Amount)
			b.of(p.BranchID)
		}
		// FIFO layers are rounded one by one, so what comes in may be off by a little.
		b.key(entity.LedgerKeyPurchaseDifference, b.sum.Neg())

	case entity.LedgerPurchase:
		b.key(entity.LedgerKeyInventory, f.Cost)
		b.key(entity.LedgerKeyInputVAT, f.Tax)
		b.key(entity.LedgerKeyPayable, f.Amount.Neg())
		// Unit costs are rounded, so the stock's value may be off by a little.
		b.key(entity.LedgerKeyPurchaseDifference, f.Amount.Sub(f.Cost).Sub(f.Tax))

	case entity.LedgerPurchaseReturn:
		value := f.Amount
		switch f.Kind {
		case string(entity.SettleReduceDebt):
			b.key(entity.LedgerKeyPayable, value)
		case string(entity.SettleCashRefund):
			b.cash(f.CashAccountID, value)
		default:
			// A replacement comes in later at no cost.
			value = decimal.Zero
		}
		b.key(entity.LedgerKeyInventory, f.Cost)
		b.key(entity.LedgerKeyPurchaseDifference, value.Add(f.Cost).Neg())

	case entity.LedgerSupplierPayment:
		b.key(entity.LedgerKeyPayable, f.Amount)
		b.cash(f.CashAccountID, f.Amount.Neg())

	case entity.LedgerStoreSale:
		// Handed over at once: no deposit, no goods in progress.
		b.cash(f.CashAccountID, f.Amount.Sub(f.Debt))
		b.key(entity.LedgerKeyReceivable, f.Debt)
		b.key(entity.LedgerKeyDiscount, f.Discount)
		b.key(entity.LedgerKeySales, f.Goods.Sub(f.Tax).Neg())
		b.key(entity.LedgerKeyOutputVAT, f.Tax.Neg())
		b.key(entity.LedgerKeyCOGS, f.Cost.Neg())
		b.key(entity.LedgerKeyInventory, f.Cost)

	case entity.LedgerStoreReturn:
		b.key(entity.LedgerKeySales, f.Amount.Sub(f.Tax))
		b.key(entity.LedgerKeyOutputVAT, f.Tax)
		b.cash(f.CashAccountID, f.Debt.Sub(f.Amount))
		b.key(entity.LedgerKeyReceivable, f.Debt.Neg())
		b.key(entity.LedgerKeyInventory, f.Cost)
		b.key(entity.LedgerKeyWriteOff, f.WriteOff)
		b.key(entity.LedgerKeyCOGS, f.Cost.Add(f.WriteOff).Neg())

	case entity.LedgerReceivablePayment:
		b.cash(f.CashAccountID, f.Amount)
		b.key(entity.LedgerKeyReceivable, f.Amount.Neg())

	case entity.LedgerMarketplaceSale:
		// Sold when it leaves; the marketplace pays when the buyer has it.
		b.key(entity.LedgerKeyMarketplace, f.Amount)
		b.key(entity.LedgerKeyDiscount, f.Discount)
		b.key(entity.LedgerKeySales, f.Goods.Sub(f.Tax).Neg())
		b.key(entity.LedgerKeyOutputVAT, f.Tax.Neg())
		b.key(entity.LedgerKeyCOGS, f.Cost.Neg())
		b.key(entity.LedgerKeyInventory, f.Cost)

	case entity.LedgerMarketplaceSettlement:
		b.cash(f.CashAccountID, f.Payout)
		b.category(f.CategoryID, f.Fee.Sub(f.AffiliateFee).Sub(f.ShippingFee).Sub(f.AdsFee))
		b.category(f.AffiliateCategoryID, f.AffiliateFee)
		b.category(f.ShippingCategoryID, f.ShippingFee)
		b.category(f.AdsCategoryID, f.AdsFee)
		b.key(entity.LedgerKeyPrepaidTax, f.Withheld)
		b.key(entity.LedgerKeyDiscount, f.Voucher)
		b.key(entity.LedgerKeySales, f.Returned.Sub(f.Tax))
		b.key(entity.LedgerKeyOutputVAT, f.Tax)
		b.key(entity.LedgerKeyMarketplace, f.Amount.Neg())

	case entity.LedgerMarketplaceReturn:
		b.key(entity.LedgerKeyInventory, f.Cost)
		b.key(entity.LedgerKeyWriteOff, f.WriteOff)
		b.key(entity.LedgerKeyCOGS, f.Cost.Add(f.WriteOff).Neg())

	case entity.LedgerCashOpening:
		b.cash(f.CashAccountID, f.Amount)
		b.key(entity.LedgerKeyOpening, f.Amount.Neg())

	case entity.LedgerSettlement:
		net := f.Shares
		for _, p := range f.Fees {
			net = append(net, entity.LedgerPart{Amount: p.Amount.Neg(), BranchID: p.BranchID})
		}
		for _, p := range byBranch(net) {
			b.cash(f.CashAccountID, p.Amount)
			b.of(p.BranchID)
		}
		for _, p := range f.Fees {
			b.category(f.CategoryID, p.Amount)
			b.of(p.BranchID)
		}
		for _, p := range byBranch(f.Shares) {
			b.key(entity.LedgerKeyClearing, p.Amount.Neg())
			b.of(p.BranchID)
		}

	case entity.LedgerCashTransaction:
		switch entity.CashTxType(f.Kind) {
		case entity.CashTxExpense:
			if f.CategoryKey == entity.ExpenseCourier {
				b.key(entity.LedgerKeyCourierPayable, f.Amount)
			} else {
				b.category(f.CategoryID, f.Amount)
			}
			b.cash(f.CashAccountID, f.Amount.Neg())
		case entity.CashTxOtherIncome:
			b.cash(f.CashAccountID, f.Amount)
			b.key(entity.LedgerKeyOtherIncome, f.Amount.Neg())
		case entity.CashTxCapitalIn:
			b.cash(f.CashAccountID, f.Amount)
			b.key(entity.LedgerKeyCapital, f.Amount.Neg())
		case entity.CashTxOwnerDraw:
			b.key(entity.LedgerKeyDraw, f.Amount)
			b.cash(f.CashAccountID, f.Amount.Neg())
		case entity.CashTxAccountOut:
			b.account(f.LedgerAccountID, f.Amount)
			b.cash(f.CashAccountID, f.Amount.Neg())
		case entity.CashTxAccountIn:
			b.cash(f.CashAccountID, f.Amount)
			b.account(f.LedgerAccountID, f.Amount.Neg())
		case entity.CashTxAdjustment:
			b.cash(f.CashAccountID, f.Amount)
			b.key(entity.LedgerKeyCashDifference, f.Amount.Neg())
		case entity.CashTxTransfer:
			b.cash(f.ToCashAccountID, f.Amount)
			b.cash(f.CashAccountID, f.Amount.Neg())
		default:
			return nil, fmt.Errorf("unknown cash transaction type %q", f.Kind)
		}

	default:
		return nil, fmt.Errorf("unknown source %q", source)
	}
	ps, err := b.done()
	for i := range ps {
		if ps[i].BranchID == nil {
			ps[i].BranchID = f.BranchID
		}
	}
	return ps, err
}

// byBranch adds up ps to one part per branch, without those that come to 0.
func byBranch(ps []entity.LedgerPart) []entity.LedgerPart {
	var out []entity.LedgerPart
	for _, p := range ps {
		i := slices.IndexFunc(out, func(o entity.LedgerPart) bool { return deref(o.BranchID) == deref(p.BranchID) })
		if i < 0 {
			i = len(out)
			out = append(out, entity.LedgerPart{BranchID: p.BranchID})
		}
		out[i].Amount = out[i].Amount.Add(p.Amount)
	}
	return slices.DeleteFunc(out, func(p entity.LedgerPart) bool { return p.Amount.IsZero() })
}

// orderMemo tells the orders of one payment apart.
func orderMemo(f *entity.LedgerFacts, no string) string {
	if len(f.Orders) < 2 {
		return ""
	}
	return no
}

// openingParts is the opening balance: every other book's state, with the
// difference as opening equity.
func openingParts(o *entity.LedgerOpening) ([]entity.LedgerPart, error) {
	var b builder
	for _, c := range o.Cash {
		id := c.CashAccountID
		b.cash(&id, c.Amount)
	}
	b.key(entity.LedgerKeyClearing, o.Clearing)
	b.key(entity.LedgerKeyInventory, o.Inventory)
	b.key(entity.LedgerKeyGoodsInProgress, o.GoodsInProgress)
	b.key(entity.LedgerKeyReceivable, o.Receivable)
	b.key(entity.LedgerKeyMarketplace, o.Marketplace)
	b.key(entity.LedgerKeyPayable, o.Payable.Neg())
	b.key(entity.LedgerKeyCourierPayable, o.CourierPayable.Neg())
	b.key(entity.LedgerKeyDeposits, o.Deposits.Neg())
	b.key(entity.LedgerKeyOpening, b.sum.Neg())
	return b.done()
}

type builder struct {
	parts []entity.LedgerPart
	sum   decimal.Decimal
	err   error
}

func (b *builder) add(p entity.LedgerPart) {
	if p.Amount.IsZero() {
		return
	}
	b.parts = append(b.parts, p)
	b.sum = b.sum.Add(p.Amount)
}

// of says whose the last part is; only for one that was not 0.
func (b *builder) of(branch *string) {
	if b.err == nil {
		b.parts[len(b.parts)-1].BranchID = branch
	}
}

func (b *builder) key(key string, amount decimal.Decimal) {
	b.add(entity.LedgerPart{Key: key, Amount: amount})
}

func (b *builder) account(id *string, amount decimal.Decimal) {
	if id == nil {
		b.err = fmt.Errorf("the document has no ledger account")
		return
	}
	b.add(entity.LedgerPart{AccountID: *id, Amount: amount})
}

func (b *builder) cash(id *string, amount decimal.Decimal) {
	if id == nil {
		if !amount.IsZero() {
			b.err = fmt.Errorf("the document has no cash account")
		}
		return
	}
	b.add(entity.LedgerPart{CashAccountID: *id, Amount: amount})
}

func (b *builder) category(id *string, amount decimal.Decimal) {
	if id == nil {
		if !amount.IsZero() {
			b.err = fmt.Errorf("the document has no expense category")
		}
		return
	}
	b.add(entity.LedgerPart{CategoryID: *id, Amount: amount})
}

func (b *builder) done() ([]entity.LedgerPart, error) {
	if b.err != nil {
		return nil, b.err
	}
	if !b.sum.IsZero() {
		return nil, fmt.Errorf("debits and credits differ by %s", b.sum)
	}
	return b.parts, nil
}

// taxInside is the VAT in a price that includes it (as in reports, RFC 0014).
func taxInside(amount, rate decimal.Decimal) decimal.Decimal {
	return amount.Mul(rate).Div(rate.Add(decimal.NewFromInt(100))).Round(0)
}
