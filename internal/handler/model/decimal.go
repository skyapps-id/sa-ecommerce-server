package model

import (
	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/pkg/apperror"
)

// Money travels as decimal strings so clients never round it through float.

// DecimalFields collects parse errors for several request fields at once.
type DecimalFields struct {
	details map[string]string
}

// Parse reads a decimal string; "" is an error (use Optional for nullable fields).
func (p *DecimalFields) Parse(field, s string) decimal.Decimal {
	d, err := decimal.NewFromString(s)
	if err != nil {
		p.fail(field, "must be a decimal string")
		return decimal.Zero
	}
	return d
}

// Optional reads a nullable decimal string; nil and "" stay nil.
func (p *DecimalFields) Optional(field string, s *string) *decimal.Decimal {
	if s == nil || *s == "" {
		return nil
	}
	d := p.Parse(field, *s)
	return &d
}

func (p *DecimalFields) fail(field, msg string) {
	if p.details == nil {
		p.details = map[string]string{}
	}
	if _, ok := p.details[field]; !ok {
		p.details[field] = msg
	}
}

// Err returns VALIDATION_FAILED with every field error, or nil.
func (p *DecimalFields) Err() error {
	if len(p.details) == 0 {
		return nil
	}
	return apperror.New(apperror.ValidationFailed, "invalid decimal value").WithDetails(p.details)
}
