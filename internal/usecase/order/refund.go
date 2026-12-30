package order

import (
	"context"
	"errors"
	"slices"
	"strings"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/usecase"
)

// Refunds (RFC 0019). Whoever cancels a paid order says where the money goes;
// when the store is the cause, the customer's default bank account is used, or
// the order page asks. The store then sends the money and books it.

func errRefundAccountRequired() error {
	return apperror.New(apperror.RefundAccountRequired, "a bank account for the refund is needed")
}

// refundAccount turns the shopper's choice into the order's copy. One typed by
// a signed-in customer is saved to their account too.
func (u *Usecase) refundAccount(ctx context.Context, customerID *string, in usecase.RefundAccountInput) (*entity.RefundBankAccount, error) {
	var a entity.BankAccount
	switch {
	case in.BankAccountID != "":
		if customerID == nil {
			return nil, apperror.New(apperror.BankAccountNotFound, "bank account not found")
		}
		saved, err := u.Accounts.FindBankAccount(ctx, *customerID, in.BankAccountID)
		if err != nil {
			return nil, err
		}
		a = *saved
	default:
		var err error
		if a, err = u.Accounts.CheckBankAccount(entity.BankAccount{BankCode: in.BankCode,
			AccountNumber: in.AccountNumber, AccountHolder: in.AccountHolder}); err != nil {
			return nil, err
		}
		if customerID != nil && in.Save {
			_, err := u.Accounts.SaveBankAccount(ctx, *customerID, a)
			var ae *apperror.AppError
			full := errors.As(err, &ae) && (ae.BizCode == apperror.BankAccountExists || ae.BizCode == apperror.BankAccountLimitReached)
			if err != nil && !full {
				return nil, err
			}
		}
	}
	return copyAccount(&a), nil
}

func copyAccount(a *entity.BankAccount) *entity.RefundBankAccount {
	return &entity.RefundBankAccount{BankCode: a.BankCode, BankName: a.BankName, AccountNumber: a.AccountNumber, AccountHolder: a.AccountHolder}
}

// ownerOf is the customer whose saved accounts the caller may use: the order's
// own, when they are signed in as them.
func ownerOf(o *entity.Order, access usecase.OrderAccess) *string {
	if o.CustomerID != nil && *o.CustomerID == access.CustomerID {
		return o.CustomerID
	}
	return nil
}

func (u *Usecase) saveRefundAccount(ctx context.Context, tx *gorm.DB, o *entity.Order, a *entity.RefundBankAccount) error {
	a.OrderID = o.ID
	if err := u.Orders.SaveRefundAccount(ctx, tx, a); err != nil {
		return err
	}
	o.RefundAccount = a
	return nil
}

// needRefund flags a locked order's money to go back, to the customer's default
// bank account unless another was named.
func (u *Usecase) needRefund(ctx context.Context, tx *gorm.DB, o *entity.Order) error {
	if err := u.Orders.MarkNeedsRefund(ctx, tx, o.ID); err != nil {
		return err
	}
	if o.RefundAccount != nil || o.CustomerID == nil {
		return nil
	}
	a, err := u.Accounts.DefaultBankAccount(ctx, tx, *o.CustomerID)
	if err != nil || a == nil {
		return err
	}
	return u.saveRefundAccount(ctx, tx, o, copyAccount(a))
}

func (u *Usecase) SetRefundAccount(ctx context.Context, orderNo string, access usecase.OrderAccess, in usecase.RefundAccountInput) (*entity.Order, error) {
	o, err := u.find(ctx, orderNo, access)
	if err != nil {
		return nil, err
	}
	var actorID *string
	if access.CustomerID != "" {
		actorID = &access.CustomerID
	}
	if err := u.setRefundAccount(ctx, o, ownerOf(o, access), entity.ActorCustomer, actorID, in); err != nil {
		return nil, err
	}
	return u.Get(ctx, o.OrderNo, access)
}

// AdminSetRefundAccount is for a shopper who tells the store by phone.
func (u *Usecase) AdminSetRefundAccount(ctx context.Context, orderNo, adminID string, in usecase.RefundAccountInput) (*entity.Order, error) {
	o, err := u.AdminGet(ctx, orderNo)
	if err != nil {
		return nil, err
	}
	in.BankAccountID, in.Save = "", false
	if err := u.setRefundAccount(ctx, o, nil, entity.ActorAdmin, &adminID, in); err != nil {
		return nil, err
	}
	return u.AdminGet(ctx, o.OrderNo)
}

func (u *Usecase) setRefundAccount(ctx context.Context, o *entity.Order, owner *string, actor string, actorID *string, in usecase.RefundAccountInput) error {
	open := func(o *entity.Order) error {
		if !o.NeedsRefund && !o.CancelWaiting() {
			return apperror.New(apperror.OrderInvalidTransition, "this order has no refund pending")
		}
		return nil
	}
	if err := open(o); err != nil {
		return err
	}
	a, err := u.refundAccount(ctx, owner, in)
	if err != nil {
		return err
	}
	err = u.inTx(ctx, func(tx *gorm.DB) error {
		cur, err := u.Orders.Lock(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if err := open(cur); err != nil {
			return err
		}
		if err := u.saveRefundAccount(ctx, tx, cur, a); err != nil {
			return err
		}
		return u.history(ctx, tx, cur.ID, cur.Status, cur.Status, actor, actorID, "refund account: "+describe(a))
	})
	return wrap(ctx, "failed to save refund account", err)
}

func describe(a *entity.RefundBankAccount) string {
	return a.BankName + " " + entity.MaskAccount(a.AccountNumber) + " (" + a.AccountHolder + ")"
}

func (u *Usecase) RejectRefundAccount(ctx context.Context, orderNo, adminID, reason string) (*entity.Order, error) {
	reason, err := cleanReason(reason)
	if err != nil {
		return nil, err
	}
	return u.adminChange(ctx, orderNo, "failed to reject refund account", func(tx *gorm.DB, cur *entity.Order) error {
		if !cur.NeedsRefund || cur.RefundAccount == nil || cur.RefundAccount.RejectReason != "" {
			return apperror.New(apperror.OrderInvalidTransition, "this order has no refund account to reject")
		}
		a := *cur.RefundAccount
		a.RejectReason = reason
		if err := u.saveRefundAccount(ctx, tx, cur, &a); err != nil {
			return err
		}
		if err := u.history(ctx, tx, cur.ID, cur.Status, cur.Status, entity.ActorAdmin, &adminID, "refund account refused: "+reason); err != nil {
			return err
		}
		return u.Mail.Order(ctx, tx, entity.EmailRefundDue, cur, "")
	})
}

func (u *Usecase) Refunds(ctx context.Context, f entity.RefundFilter) ([]entity.RefundRow, bool, error) {
	for _, s := range f.Statuses {
		if !s.Valid() {
			return nil, false, invalid("status", "waiting_account, ready or done")
		}
	}
	if len(f.Statuses) == 0 {
		f.Statuses = []entity.RefundStatus{entity.RefundWaitingAccount, entity.RefundReady, entity.RefundDone}
	}
	slices.Sort(f.Statuses)
	f.Page = max(f.Page, 1)
	if f.Limit < 1 || f.Limit > 100 {
		f.Limit = 20
	}
	f.Query = strings.TrimSpace(f.Query)
	if r := []rune(f.Query); len(r) > 100 {
		f.Query = string(r[:100])
	}
	rows, more, err := u.Orders.ListRefunds(ctx, f)
	if err != nil {
		return nil, false, internal(ctx, "failed to list refunds", err)
	}
	return rows, more, nil
}

// withMoney adds what was paid and refunded to an order that has, or had, money
// to give back, for the shopper's page.
func (u *Usecase) withMoney(ctx context.Context, o *entity.Order) (*entity.Order, error) {
	if !o.NeedsRefund && o.RefundAccount == nil && o.Status != entity.OrderCancelled && o.Status != entity.OrderExpired {
		return o, nil
	}
	m, err := u.Money.Of(ctx, nil, o)
	if err != nil {
		return nil, err
	}
	o.Money = m
	return o, nil
}

func (u *Usecase) WatchAll() (<-chan string, func()) { return u.Events.WatchAll() }

func (u *Usecase) Peek(ctx context.Context, orderID string) (*entity.Order, error) {
	o, err := u.Orders.Head(ctx, orderID)
	if err != nil {
		return nil, internal(ctx, "failed to load order", err)
	}
	return o, nil
}
