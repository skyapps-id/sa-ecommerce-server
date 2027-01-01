package order

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/usecase"
)

// Paying by bank transfer (RFC 0030). The bill is lowered by a three-digit
// code, as a discount on one of its orders, so the amount alone finds the
// order in the bank statement. Staff say when the money is there.

const (
	// transferHold keeps an amount from being asked again after its transfer
	// ended, so money that comes late is not taken for another order's.
	transferHold = 7 * 24 * time.Hour
	// maxTransferReviews bounds the admin's count.
	maxTransferReviews = 100
	maxSenderLen       = 100
)

// PaymentOptions are the gateways' methods and the store's own bank accounts.
func (u *Usecase) PaymentOptions(ctx context.Context) payment.Options {
	o := u.Gateways.Options()
	accounts, err := u.Transfers.Accounts(ctx)
	if err != nil {
		// The gateways still work.
		logger.ErrorCtx(ctx, "bank transfers are not offered", "error", err)
		return o
	}
	if len(accounts) == 0 {
		return o
	}
	methods := append([]payment.Method{}, o.Methods...)
	if len(methods) == 0 {
		if _, err := u.Gateways.For(""); err == nil {
			// The gateway's own page becomes one choice beside the transfers.
			methods = append(methods, payment.Method{Code: payment.MethodOnline, Kind: payment.KindOnline, Name: "Online"})
		}
	}
	banks := map[string]int{}
	for _, a := range accounts {
		banks[a.BankName]++
	}
	for _, a := range accounts {
		name := "Transfer " + a.BankName
		if banks[a.BankName] > 1 {
			name = entity.TransferLabel(&entity.BankTransfer{BankName: a.BankName, AccountNumber: a.AccountNumber})
		}
		methods = append(methods, payment.Method{Code: entity.TransferMethod(a.ID), Kind: payment.KindTransfer,
			Name: name, MinAmount: entity.MinTransfer})
	}
	o.Methods = methods
	return o
}

// enough refuses a method for a bill too small for it.
func (u *Usecase) enough(ctx context.Context, method string, bill decimal.Decimal) error {
	if m, ok := u.PaymentOptions(ctx).Find(method); ok && bill.LessThan(m.MinAmount) {
		return invalid("payment_method", "the bill is below "+money.String(m.MinAmount))
	}
	return nil
}

func errTransferReview() error {
	return apperror.New(apperror.TransferUnderReview, "the store is checking the transfer of this order")
}

// setCode changes the code part of a locked order's discount.
func (u *Usecase) setCode(ctx context.Context, tx *gorm.DB, o *entity.Order, code decimal.Decimal) error {
	if o.UniqueCode.Equal(code) {
		return nil
	}
	if err := u.Orders.SetUniqueCode(ctx, tx, o.ID, code); err != nil {
		return err
	}
	withCode(o, code)
	return nil
}

func withCode(o *entity.Order, code decimal.Decimal) {
	more := code.Sub(o.UniqueCode)
	o.Discount, o.Total, o.UniqueCode = o.Discount.Add(more), o.Total.Sub(more), code
}

// startTransfer asks the shopper to send a checkout's bill to an account.
func (u *Usecase) startTransfer(ctx context.Context, o *entity.Order, accountID string, expires time.Time) (*entity.Payment, error) {
	accounts, err := u.Transfers.Accounts(ctx)
	if err != nil {
		return nil, err
	}
	var account *entity.CashAccount
	for i := range accounts {
		if accounts[i].ID == accountID {
			account = &accounts[i]
		}
	}
	if account == nil {
		return nil, invalid("payment_method", "unknown")
	}
	var p *entity.Payment
	err = u.inTx(ctx, func(tx *gorm.DB) error {
		_, all, err := u.lockBill(ctx, tx, o)
		if err != nil {
			return err
		}
		if err := u.dropCodes(ctx, tx, all); err != nil {
			return err
		}
		bill := payable(all)
		if len(bill) == 0 {
			return fmt.Errorf("checkout %s has nothing to pay", o.CheckoutID)
		}
		// The biggest order carries the code: it always covers it.
		carrier := bill[0]
		for _, x := range bill {
			if x.Status != entity.OrderPendingPayment {
				return apperror.New(apperror.OrderInvalidTransition, "this order is not waiting for payment")
			}
			if x.Total.GreaterThan(carrier.Total) {
				carrier = x
			}
		}
		full := billOf(bill)
		if full.LessThan(entity.MinTransfer) || !carrier.Total.GreaterThan(decimal.NewFromInt(entity.TransferCodeMax)) {
			return invalid("payment_method", "the bill is below "+money.String(entity.MinTransfer))
		}
		now := clock.Now()
		taken, err := u.Payments.TakenTransfers(ctx, tx, account.ID, full.Sub(decimal.NewFromInt(entity.TransferCodeMax)),
			full.Sub(decimal.NewFromInt(entity.TransferCodeMin)), now.Add(-transferHold))
		if err != nil {
			return err
		}
		code, ok := entity.TransferCode(full, taken, rand.IntN(entity.TransferCodeMax))
		if !ok {
			logger.ErrorCtx(ctx, "every transfer amount is in use", "account", account.Name, "bill", full.String())
			return errNoPayment()
		}
		if err := u.setCode(ctx, tx, carrier, decimal.NewFromInt(int64(code))); err != nil {
			return err
		}
		n, err := u.Payments.CountForCheckout(ctx, tx, o.CheckoutID)
		if err != nil {
			return err
		}
		method := entity.TransferMethod(account.ID)
		p = &entity.Payment{CheckoutID: o.CheckoutID, Provider: entity.PaymentTransfer, Method: &method,
			InvoiceNo: fmt.Sprintf("%s-P%d", bill[0].OrderNo, n+1), Amount: billOf(bill), Status: entity.PaymentPending,
			ExpiresAt: expires, Transfer: &entity.BankTransfer{OrderID: carrier.ID, CashAccountID: account.ID,
				BankName: account.BankName, AccountNumber: account.AccountNumber, AccountHolder: account.AccountHolder,
				UniqueCode: code, Amount: billOf(bill), Status: entity.TransferWaiting}}
		for _, x := range bill {
			p.Parts = append(p.Parts, entity.PaymentPart{OrderID: x.ID, Amount: x.Total})
			if err := u.Payments.ExpirePending(ctx, tx, x.ID, now); err != nil {
				return err
			}
		}
		return u.Payments.Create(ctx, tx, p)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to start transfer", err)
	}
	return p, nil
}

// dropCodes gives locked orders their full price back, for another payment. A
// transfer the store is checking stands.
func (u *Usecase) dropCodes(ctx context.Context, tx *gorm.DB, bill []*entity.Order) error {
	for _, o := range bill {
		if o.Payment.UnderReview() {
			return errTransferReview()
		}
		if o.Status != entity.OrderPendingPayment {
			continue
		}
		if err := u.setCode(ctx, tx, o, decimal.Zero); err != nil {
			return err
		}
	}
	return nil
}

func (u *Usecase) SubmitTransfer(ctx context.Context, orderNo string, access usecase.OrderAccess, in usecase.TransferProof) (*entity.Order, error) {
	sender := strings.Join(strings.Fields(in.SenderName), " ")
	if len([]rune(sender)) > maxSenderLen {
		return nil, invalid("sender_name", "at most 100 characters")
	}
	if len(in.Image) == 0 {
		return nil, invalid("proof", "required")
	}
	o, err := u.find(ctx, orderNo, access)
	if err != nil {
		return nil, err
	}
	var actorID *string
	if access.CustomerID != "" {
		actorID = &access.CustomerID
	}
	err = u.inTx(ctx, func(tx *gorm.DB) error {
		cur, _, err := u.lockBill(ctx, tx, o)
		if err != nil {
			return err
		}
		p, err := u.transferOf(ctx, tx, cur)
		if err != nil {
			return err
		}
		if cur.Status != entity.OrderPendingPayment || p.Status != entity.PaymentPending {
			return apperror.New(apperror.OrderInvalidTransition, "this order is not waiting for a transfer")
		}
		now := clock.Now()
		if !p.UnderReview() && !now.Before(cur.ExpiresAt) {
			return apperror.New(apperror.OrderExpired, "the time to pay this order is over")
		}
		t := p.Transfer
		t.Status, t.SenderName, t.SubmittedAt = entity.TransferSubmitted, sender, &now
		t.RejectReason, t.DecidedAt, t.DecidedBy = "", nil, nil
		if err := u.Payments.SaveTransferProof(ctx, tx, p.ID, in.ContentType, in.Image); err != nil {
			return err
		}
		if err := u.Payments.SaveTransfer(ctx, tx, p); err != nil {
			return err
		}
		return u.history(ctx, tx, cur.ID, cur.Status, cur.Status, entity.ActorCustomer, actorID, "transfer proof sent: "+p.InvoiceNo)
	})
	if err != nil {
		return nil, wrap(ctx, "failed to save transfer proof", err)
	}
	return u.Get(ctx, o.OrderNo, access)
}

// transferOf locks the transfer that is a locked order's latest payment.
func (u *Usecase) transferOf(ctx context.Context, tx *gorm.DB, o *entity.Order) (*entity.Payment, error) {
	if o.Payment == nil || o.Payment.Transfer == nil {
		return nil, apperror.New(apperror.OrderInvalidTransition, "this order is not paid by bank transfer")
	}
	return u.Payments.FindByInvoice(ctx, tx, o.Payment.Provider, o.Payment.InvoiceNo)
}

func (u *Usecase) ReceiveTransfer(ctx context.Context, orderNo, adminID string, amount *decimal.Decimal) (*entity.Order, error) {
	if amount != nil && (!amount.IsPositive() || !money.Valid(*amount)) {
		return nil, invalid("amount", "whole rupiah above 0")
	}
	return u.adminChange(ctx, orderNo, "failed to record transfer", func(tx *gorm.DB, cur *entity.Order) error {
		// The bill may ship from branches this admin does not see.
		ctx := branch.Everywhere(ctx)
		cur, bill, err := u.lockBill(ctx, tx, cur)
		if err != nil {
			return err
		}
		if !cur.TransferReceivable() {
			return apperror.New(apperror.OrderInvalidTransition, "this order is not waiting for a transfer")
		}
		p, err := u.transferOf(ctx, tx, cur)
		if err != nil {
			return err
		}
		got := p.Amount
		if amount != nil {
			got = *amount
		}
		now, t := clock.Now(), p.Transfer
		t.Status, t.ReceivedAmount, t.DecidedBy, t.DecidedAt, t.RejectReason = entity.TransferReceived, &got, &adminID, &now, ""
		if err := u.accept(ctx, tx, bill, p, got); err != nil {
			return err
		}
		if err := u.Payments.SaveTransfer(ctx, tx, p); err != nil {
			return err
		}
		p.Status, p.PaidAt = entity.PaymentPaid, &now
		if err := u.Payments.Update(ctx, tx, p); err != nil {
			return err
		}
		if err := u.history(ctx, tx, cur.ID, cur.Status, cur.Status, entity.ActorAdmin, &adminID,
			"transfer received: "+money.String(got)); err != nil {
			return err
		}
		return u.settle(ctx, tx, bill, p, now)
	})
}

// accept makes the payment what really arrived: the code's order gives up
// what is missing, or gets its code back from a rounded amount. Money beyond
// the full bill stays apart (Payment.Surplus).
func (u *Usecase) accept(ctx context.Context, tx *gorm.DB, bill []*entity.Order, p *entity.Payment, got decimal.Decimal) error {
	if got.Equal(p.Amount) {
		return nil
	}
	for _, o := range bill {
		if o.ID != p.Transfer.OrderID {
			continue
		}
		code := decimal.Max(p.Amount.Add(o.UniqueCode).Sub(got), decimal.Zero)
		total := o.Total.Add(o.UniqueCode).Sub(code)
		if !total.IsPositive() {
			return invalid("amount", "too little for this order; reject the transfer instead")
		}
		p.Amount = p.Amount.Add(total).Sub(o.Total)
		if err := u.setCode(ctx, tx, o, code); err != nil {
			return err
		}
		for i := range p.Parts {
			if p.Parts[i].OrderID == o.ID {
				p.Parts[i].Amount = total
			}
		}
		return nil
	}
	return fmt.Errorf("payment %s: its order is not on the bill", p.InvoiceNo)
}

func (u *Usecase) RejectTransfer(ctx context.Context, orderNo, adminID, reason string) (*entity.Order, error) {
	reason, err := cleanReason(reason)
	if err != nil {
		return nil, err
	}
	return u.adminChange(ctx, orderNo, "failed to reject transfer", func(tx *gorm.DB, cur *entity.Order) error {
		cur, bill, err := u.lockBill(ctx, tx, cur)
		if err != nil {
			return err
		}
		if !cur.Payment.UnderReview() {
			return apperror.New(apperror.OrderInvalidTransition, "this order has no transfer to check")
		}
		p, err := u.transferOf(ctx, tx, cur)
		if err != nil {
			return err
		}
		now, t := clock.Now(), p.Transfer
		t.Status, t.RejectReason, t.DecidedBy, t.DecidedAt = entity.TransferRejected, reason, &adminID, &now
		// As long as a new order gets.
		until := now.Add(u.cfg.PaymentTTL)
		for _, o := range bill {
			if o.HasFlashItems() {
				until = now.Add(u.cfg.FlashPaymentTTL)
			}
		}
		if until.After(cur.ExpiresAt) {
			p.ExpiresAt, cur.ExpiresAt = until, until
			if err := u.Orders.ExtendExpiry(ctx, tx, cur.CheckoutID, until); err != nil {
				return err
			}
		}
		if err := u.Payments.SaveTransfer(ctx, tx, p); err != nil {
			return err
		}
		if err := u.history(ctx, tx, cur.ID, cur.Status, cur.Status, entity.ActorAdmin, &adminID, "transfer not found: "+reason); err != nil {
			return err
		}
		return u.Mail.Order(ctx, tx, entity.EmailTransferRejected, cur, reason)
	})
}

func (u *Usecase) TransferProof(ctx context.Context, orderNo string) (string, []byte, error) {
	o, err := u.AdminGet(ctx, orderNo)
	if err != nil {
		return "", nil, err
	}
	missing := apperror.New(apperror.NotFound, "this order has no transfer proof")
	if o.Payment == nil || o.Payment.Transfer == nil {
		return "", nil, missing
	}
	kind, image, err := u.Payments.TransferProof(ctx, o.Payment.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil, missing
	}
	if err != nil {
		return "", nil, internal(ctx, "failed to load transfer proof", err)
	}
	return kind, image, nil
}
