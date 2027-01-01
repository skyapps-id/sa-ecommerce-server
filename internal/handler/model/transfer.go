package model

import (
	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
)

// TransferAccountResponse is a bank account of the store.
type TransferAccountResponse struct {
	ID            string `json:"id"`
	Name          string `json:"name" example:"Rekening BCA"`
	BankName      string `json:"bank_name" example:"BCA"`
	AccountNumber string `json:"account_number" example:"1234567890"`
	AccountHolder string `json:"account_holder" example:"TOKO SA"`
	IsActive      bool   `json:"is_active"`
	// Usable: it is active and its bank, number and holder are filled in.
	Usable bool `json:"usable"`
}

// TransferSettingsResponse is how the store takes bank transfers (RFC 0030).
type TransferSettingsResponse struct {
	Enabled bool `json:"enabled"`
	// AccountIDs are offered to shoppers in this order.
	AccountIDs []string `json:"account_ids"`
	// Accounts are all the store's bank accounts to choose from.
	Accounts []TransferAccountResponse `json:"accounts"`
}

func ToTransferSettingsResponse(s *entity.TransferSettings, banks []entity.CashAccount) TransferSettingsResponse {
	out := TransferSettingsResponse{Enabled: s.Enabled, AccountIDs: append([]string{}, s.AccountIDs...),
		Accounts: make([]TransferAccountResponse, len(banks))}
	for i := range banks {
		a := &banks[i]
		out.Accounts[i] = TransferAccountResponse{ID: a.ID, Name: a.Name, BankName: a.BankName, AccountNumber: a.AccountNumber,
			AccountHolder: a.AccountHolder, IsActive: a.IsActive, Usable: a.TakesTransfers()}
	}
	return out
}

type TransferSettingsRequest struct {
	Enabled    bool     `json:"enabled"`
	AccountIDs []string `json:"account_ids" validate:"max=10,dive,uuid"`
}

type ReceiveTransferRequest struct {
	// Amount is what arrived; empty for exactly what was asked.
	Amount string `json:"amount" example:"149877"`
}

func (r ReceiveTransferRequest) Value() (*decimal.Decimal, error) {
	if r.Amount == "" {
		return nil, nil
	}
	var dec DecimalFields
	d := dec.Parse("amount", r.Amount)
	return &d, dec.Err()
}

type RejectTransferRequest struct {
	// Reason is shown to the shopper.
	Reason string `json:"reason" validate:"required,max=300" example:"Transfer belum masuk"`
}
