package model

import (
	"time"

	"sa-ecommerce/server/internal/entity"
)

type CustomerBankAccount struct {
	ID            string `gorm:"primaryKey"`
	CustomerID    string
	BankCode      string
	BankName      string
	AccountNumber string
	AccountHolder string
	IsDefault     bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (CustomerBankAccount) TableName() string { return "customer_bank_accounts" }

func (m *CustomerBankAccount) ToEntity() *entity.BankAccount {
	a := entity.BankAccount(*m)
	return &a
}

type OrderRefundAccount struct {
	OrderID       string `gorm:"primaryKey"`
	BankCode      string
	BankName      string
	AccountNumber string
	AccountHolder string
	RejectReason  string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (OrderRefundAccount) TableName() string { return "order_refund_accounts" }

func (m *OrderRefundAccount) ToEntity() *entity.RefundBankAccount {
	a := entity.RefundBankAccount(*m)
	return &a
}
