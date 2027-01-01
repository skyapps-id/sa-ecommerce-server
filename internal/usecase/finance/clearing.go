package finance

import (
	"context"
	"errors"
	"strings"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/usecase/cashengine"
	"sa-ecommerce/server/internal/utils"
)

const (
	// maxPayoutItems is also how many waiting items the payout form loads.
	maxPayoutItems = 2000
)

// --- Orders (usecase.OrderMoney) --------------------------------------------------

// Received never refuses a shopper's payment for a bookkeeping reason: when
// the channel's account cannot take it, the money waits for a payout instead.
func (u *Usecase) Received(ctx context.Context, tx *gorm.DB, o *entity.Order, p *entity.Payment) error {
	method := ""
	if p.Method != nil {
		method = *p.Method
	}
	label := entity.ChannelLabel(p.Provider, method)
	if p.Transfer != nil {
		label = entity.TransferLabel(p.Transfer)
	}
	c, err := u.Repo.EnsureChannel(ctx, tx, p.Provider, method, label)
	if err != nil {
		return internal(ctx, "failed to read payment channel", err)
	}
	if t := p.Transfer; t != nil {
		if err := u.transferChannel(ctx, tx, c, t); err != nil {
			return err
		}
		if err := u.surplus(ctx, tx, o, p); err != nil {
			return err
		}
	}
	direct := !c.RequiresClearing && c.CashAccountID != nil && p.Amount.IsPositive()
	if direct {
		a, err := u.Cash.GetAccount(ctx, tx, *c.CashAccountID)
		if err != nil {
			return internal(ctx, "failed to read cash account", err)
		}
		direct = a.IsActive
	}
	today := clock.Today()
	if err := u.Repo.SetPaymentChannel(ctx, tx, p.ID, c.ID, !direct, today); err != nil {
		return internal(ctx, "failed to record payment channel", err)
	}
	if err := u.Journals.Post(ctx, tx, entity.LedgerOrderPayment, p.ID); err != nil {
		return err
	}
	if !direct {
		return nil
	}
	_, err = u.CashBook.Post(ctx, tx, cashengine.Ref{Type: entity.RefOrderPayment, ID: p.ID, Number: o.OrderNo,
		BusinessDate: today, Notes: c.Label}, []cashengine.Posting{{AccountID: *c.CashAccountID,
		Type: entity.CashSalesSettlement, Amount: p.Amount}})
	return err
}

// transferChannel: a transfer is in the store's account already, never in a payout.
func (u *Usecase) transferChannel(ctx context.Context, tx *gorm.DB, c *entity.PaymentChannel, t *entity.BankTransfer) error {
	if !c.RequiresClearing && c.CashAccountID != nil && *c.CashAccountID == t.CashAccountID {
		return nil
	}
	c.RequiresClearing, c.CashAccountID = false, &t.CashAccountID
	if err := u.Repo.UpdateChannel(ctx, tx, c); err != nil {
		return internal(ctx, "failed to save payment channel", err)
	}
	return nil
}

// surplus books what the shopper sent beyond the bill, so the account agrees
// with the bank. Its number comes before the account, as everywhere.
func (u *Usecase) surplus(ctx context.Context, tx *gorm.DB, o *entity.Order, p *entity.Payment) error {
	more := p.Surplus()
	if !more.IsPositive() {
		return nil
	}
	actor := ""
	if p.Transfer.DecidedBy != nil {
		actor = *p.Transfer.DecidedBy
	}
	_, err := u.post(ctx, tx, actor, entity.CashTransactionInput{ClientID: p.ID, Type: entity.CashTxOtherIncome,
		CashAccountID: p.Transfer.CashAccountID, BranchID: o.BranchID, Amount: more, Payee: o.ContactName,
		Description: "Kelebihan transfer pesanan " + o.OrderNo})
	return err
}

func (u *Usecase) Of(ctx context.Context, tx *gorm.DB, o *entity.Order) (*entity.OrderMoney, error) {
	m := &entity.OrderMoney{}
	var err error
	if m.Paid, err = u.Repo.OrderPaid(ctx, tx, o.ID); err != nil {
		return nil, internal(ctx, "failed to read payments", err)
	}
	if m.Refunds, err = u.Repo.OrderRefunds(ctx, tx, o.ID); err != nil {
		return nil, internal(ctx, "failed to read refunds", err)
	}
	for _, r := range m.Refunds {
		m.Refunded = m.Refunded.Add(r.Amount)
	}
	m.Suggested = entity.SuggestedRefund(o.Status, o.Total, m.Paid, m.Refunded)
	if m.Paid.IsPositive() {
		_, channel, clears, err := u.Repo.LastPaid(ctx, tx, o.ID)
		if err != nil {
			return nil, internal(ctx, "failed to read payments", err)
		}
		m.GatewayRefund = clears && channel != nil
	}
	return m, nil
}

func (u *Usecase) Refund(ctx context.Context, tx *gorm.DB, actor string, o *entity.Order, in entity.OrderRefundInput) (*entity.OrderRefund, error) {
	m, err := u.Of(ctx, tx, o)
	if err != nil {
		return nil, err
	}
	amount := m.Suggested
	if in.Amount != nil {
		amount = *in.Amount
	}
	if !amount.IsPositive() || !money.Valid(amount) {
		return nil, invalid("amount", "whole rupiah above 0")
	}
	if left := m.Paid.Sub(m.Refunded); amount.GreaterThan(left) {
		return nil, apperror.New(apperror.RefundExceedsPaid, "more than the order still holds").
			WithDetails(map[string]string{"amount": money.String(left)})
	}
	paymentID, channel, clears, err := u.Repo.LastPaid(ctx, tx, o.ID)
	if err != nil {
		return nil, internal(ctx, "failed to read payments", err)
	}
	r := &entity.OrderRefund{ID: utils.NewID(), OrderID: o.ID, PaymentID: paymentID, ChannelID: channel, Via: in.Via,
		Amount: amount, RefundDate: clock.Today(), Note: in.Note, CreatedBy: actorPtr(actor)}
	switch in.Via {
	case entity.RefundAccount:
		a, err := u.account(ctx, tx, "cash_account_id", in.CashAccountID)
		if err != nil {
			return nil, err
		}
		r.CashAccountID, r.CashAccount = &a.ID, a.Name
	case entity.RefundGateway:
		if !clears || channel == nil {
			return nil, invalid("via", "this payment went straight to an account; refund it from there")
		}
	default:
		return nil, invalid("via", "account or gateway")
	}
	if err := u.Repo.CreateRefund(ctx, tx, r); err != nil {
		return nil, internal(ctx, "failed to save refund", err)
	}
	if err := u.Journals.Post(ctx, tx, entity.LedgerOrderRefund, r.ID); err != nil {
		return nil, err
	}
	if r.CashAccountID != nil {
		if _, err := u.CashBook.Post(ctx, tx, cashengine.Ref{Type: entity.RefOrderRefund, ID: r.ID, Number: o.OrderNo,
			BusinessDate: r.RefundDate, UserID: r.CreatedBy, Notes: in.Note}, []cashengine.Posting{{
			AccountID: *r.CashAccountID, Type: entity.CashCustomerRefund, Amount: amount.Neg()}}); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// --- Payouts ---------------------------------------------------------------------------

func (u *Usecase) Outstanding(ctx context.Context) ([]entity.ClearingOutstanding, error) {
	out, err := u.Repo.Outstanding(ctx, clock.Today().AddDate(0, 0, -entity.ClearingAgedDays))
	if err != nil {
		return nil, internal(ctx, "failed to sum waiting payments", err)
	}
	return out, nil
}

func (u *Usecase) PendingItems(ctx context.Context, provider, channelID string) ([]entity.ClearingItem, bool, error) {
	if provider == "" {
		return nil, false, invalid("provider", "required")
	}
	if channelID != "" && !validID(channelID) {
		return nil, false, invalid("channel_id", "unknown channel")
	}
	items, more, err := u.Repo.PendingItems(ctx, provider, channelID, maxPayoutItems)
	if err != nil {
		return nil, false, internal(ctx, "failed to list waiting payments", err)
	}
	return items, more, nil
}

func (u *Usecase) ListSettlements(ctx context.Context, f entity.ClearingFilter) (*entity.ClearingSettlementList, error) {
	pageOf(&f.Page, &f.Limit, 20)
	for _, s := range f.Statuses {
		if !s.Valid() {
			return nil, invalid("status", "posted or cancelled")
		}
	}
	out, err := u.Repo.ListSettlements(ctx, f)
	if err != nil {
		return nil, internal(ctx, "failed to list payouts", err)
	}
	return out, nil
}

func (u *Usecase) settlement(ctx context.Context, tx *gorm.DB, id string) (*entity.ClearingSettlement, error) {
	if !validID(id) {
		return nil, docNotFound()
	}
	s, err := u.Repo.GetSettlement(ctx, tx, id)
	if err := found(ctx, err, docNotFound(), "failed to read payout"); err != nil {
		return nil, err
	}
	return s, nil
}

func (u *Usecase) GetSettlement(ctx context.Context, id string) (*entity.ClearingSettlement, error) {
	return u.settlement(ctx, nil, id)
}

func (u *Usecase) CreateSettlement(ctx context.Context, actor string, in entity.ClearingSettlementInput) (*entity.ClearingSettlement, error) {
	s := &entity.ClearingSettlement{ID: utils.NewID(), CashAccountID: in.CashAccountID, Fee: in.Fee,
		Status: entity.ClearingPosted, CreatedBy: actorPtr(actor)}
	var err error
	if s.ClientID, err = clientID(in.ClientID); err != nil {
		return nil, err
	}
	prev, err := u.Repo.SettlementByClientID(ctx, s.ClientID)
	if err == nil {
		return prev, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, internal(ctx, "failed to read payout", err)
	}
	if s.ReceivedDate, err = dateOr("received_date", in.ReceivedDate); err != nil {
		return nil, err
	}
	if s.ReferenceNo, err = text("reference_no", in.ReferenceNo, 100); err != nil {
		return nil, err
	}
	if s.Notes, err = text("notes", in.Notes, 500); err != nil {
		return nil, err
	}
	if in.Fee.IsNegative() || !money.Valid(in.Fee) {
		return nil, invalid("fee", "whole rupiah, not below 0")
	}
	seen := map[string]bool{}
	for _, id := range append(append([]string{}, in.PaymentIDs...), in.RefundIDs...) {
		if !validID(id) || seen[id] {
			return nil, invalid("payment_ids", "each item once")
		}
		seen[id] = true
	}
	if len(seen) == 0 || len(seen) > maxPayoutItems {
		return nil, invalid("payment_ids", "1 to 2000 items")
	}

	err = u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.settle(ctx, tx, s, in.PaymentIDs, in.RefundIDs); err != nil {
			return err
		}
		return u.payOut(ctx, tx, s, strings.TrimSpace("Pencairan "+s.Provider+" "+s.ReferenceNo))
	})
	if isUnique(err) {
		if prev, err := u.Repo.SettlementByClientID(ctx, s.ClientID); err == nil {
			return prev, nil
		}
	}
	if err != nil {
		return nil, err
	}
	return u.settlement(ctx, nil, s.ID)
}

// settle numbers and saves a payout of the given items; payOut books it. The
// account comes last: every other number a document needs goes in between.
func (u *Usecase) settle(ctx context.Context, tx *gorm.DB, s *entity.ClearingSettlement, paymentIDs, refundIDs []string) error {
	if _, err := u.account(ctx, tx, "cash_account_id", s.CashAccountID); err != nil {
		return err
	}
	var err error
	if s.Lines, err = u.Repo.LockItems(ctx, tx, paymentIDs, refundIDs); err != nil {
		return internal(ctx, "failed to lock waiting payments", err)
	}
	if len(s.Lines) == 0 || len(s.Lines) != len(paymentIDs)+len(refundIDs) {
		return apperror.New(apperror.ClearingItemTaken, "an item is already in another payout")
	}
	s.Provider, s.Gross, s.FeeExpected = s.Lines[0].Provider, decimal.Zero, decimal.Zero
	for _, it := range s.Lines {
		if it.Provider != s.Provider {
			return invalid("payment_ids", "one gateway per payout")
		}
		s.Gross, s.FeeExpected = s.Gross.Add(it.Amount), s.FeeExpected.Add(it.Fee)
	}
	if !s.Gross.IsPositive() || s.Fee.GreaterThan(s.Gross) {
		return apperror.New(apperror.ClearingInvalidAmount, "the payout must be above 0 and cover its fee").
			WithDetails(map[string]string{"gross": money.String(s.Gross)})
	}
	s.Net = s.Gross.Sub(s.Fee)
	if s.Number, err = u.Numbers.Next(ctx, tx, entity.DocClearingSettlement, s.ReceivedDate); err != nil {
		return internal(ctx, "failed to take document number", err)
	}
	if err := u.Repo.CreateSettlement(ctx, tx, s); err != nil {
		if isUnique(err) {
			return err
		}
		return internal(ctx, "failed to save payout", err)
	}
	return u.Journals.Post(ctx, tx, entity.LedgerSettlement, s.ID)
}

func (u *Usecase) payOut(ctx context.Context, tx *gorm.DB, s *entity.ClearingSettlement, notes string) error {
	if s.Net.IsZero() {
		return nil
	}
	_, err := u.CashBook.Post(ctx, tx, cashengine.Ref{Type: entity.RefClearingSettlement, ID: s.ID, Number: s.Number,
		BusinessDate: s.ReceivedDate, UserID: s.CreatedBy, Notes: notes},
		[]cashengine.Posting{{AccountID: s.CashAccountID, Type: entity.CashSalesSettlement, Amount: s.Net}})
	return err
}

// DepositCOD pays out the full amount the driver collected, then corrects the
// account by what was missing or too much, so both stay visible in the books.
func (u *Usecase) DepositCOD(ctx context.Context, tx *gorm.DB, actor string, in entity.CODDeposit) error {
	client, err := clientID(in.ClientID)
	if err != nil {
		return err
	}
	if _, err := u.Repo.SettlementByClientID(ctx, client); err == nil {
		return nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return internal(ctx, "failed to read payout", err)
	}
	if len(in.PaymentIDs) == 0 {
		return apperror.New(apperror.TripInvalidState, "this driver holds no cash")
	}
	if in.Amount.IsNegative() || !money.Valid(in.Amount) {
		return invalid("amount", "whole rupiah, not below 0")
	}
	s := &entity.ClearingSettlement{ID: utils.NewID(), ClientID: client, CashAccountID: in.CashAccountID,
		ReceivedDate: clock.Today(), ReferenceNo: in.Reference, Fee: decimal.Zero, Status: entity.ClearingPosted, CreatedBy: actorPtr(actor)}
	if s.Notes, err = text("note", in.Notes, 500); err != nil {
		return err
	}
	a, err := u.account(ctx, tx, "cash_account_id", in.CashAccountID)
	if err != nil {
		return err
	}
	if a.BranchID != "" && a.BranchID != in.BranchID {
		return apperror.New(apperror.BranchMismatch, "this account belongs to another branch than the trip").
			WithDetails(map[string]string{"cash_account_id": "another branch"})
	}
	if err := u.settle(ctx, tx, s, in.PaymentIDs, nil); err != nil {
		return err
	}
	diff := in.Amount.Sub(s.Gross)
	t := &entity.CashTransaction{ID: utils.NewID(), ClientID: s.ID, Type: entity.CashTxAdjustment, BusinessDate: s.ReceivedDate,
		CashAccountID: s.CashAccountID, Amount: diff, Status: entity.CashTxPosted, CreatedBy: s.CreatedBy,
		Description: "Selisih setoran COD " + in.Reference}
	if !diff.IsZero() {
		if t.Number, err = u.Numbers.Next(ctx, tx, entity.DocCashTx, t.BusinessDate); err != nil {
			return internal(ctx, "failed to take document number", err)
		}
	}
	if err := u.payOut(ctx, tx, s, "Setoran COD "+in.Reference); err != nil || diff.IsZero() {
		return err
	}
	locked, err := u.Cash.LockAccounts(ctx, tx, []string{s.CashAccountID})
	if err != nil || locked[s.CashAccountID] == nil {
		return internal(ctx, "failed to lock cash account", err)
	}
	t.CountedBalance = new(locked[s.CashAccountID].Balance.Add(diff))
	if err := u.Repo.CreateTransaction(ctx, tx, t); err != nil {
		return internal(ctx, "failed to save cash transaction", err)
	}
	if err := u.Journals.Post(ctx, tx, entity.LedgerCashTransaction, t.ID); err != nil {
		return err
	}
	_, err = u.CashBook.Post(ctx, tx, cashengine.Ref{Type: entity.RefCashTransaction, ID: t.ID, Number: t.Number,
		BusinessDate: t.BusinessDate, UserID: t.CreatedBy, Notes: t.Description}, t.Postings())
	return err
}

func (u *Usecase) CancelSettlement(ctx context.Context, actor, id, reason string) (*entity.ClearingSettlement, error) {
	reason, err := reasonText(reason)
	if err != nil {
		return nil, err
	}
	err = u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		s, err := u.settlement(ctx, tx, id)
		if err != nil {
			return err
		}
		if s.Status != entity.ClearingPosted {
			return apperror.New(apperror.DocumentNotPosted, "already cancelled")
		}
		if err := u.Repo.CancelSettlement(ctx, tx, s.ID, actor, reason, clock.Now()); err != nil {
			return internal(ctx, "failed to cancel payout", err)
		}
		if err := u.Journals.Reverse(ctx, tx, entity.LedgerSettlement, s.ID); err != nil {
			return err
		}
		return u.CashBook.Reverse(ctx, tx, cashengine.Ref{Type: entity.RefClearingSettlement, ID: s.ID, Number: s.Number,
			BusinessDate: clock.Today(), UserID: actorPtr(actor), Notes: "Batal: " + reason},
			entity.RefClearingSettlement, s.ID)
	})
	if err != nil {
		return nil, err
	}
	return u.settlement(ctx, nil, id)
}
