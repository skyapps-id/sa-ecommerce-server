package numbering

import (
	"context"
	"crypto/rand"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

var (
	_ usecase.OrderNumberUsecase = (*Orders)(nil)
	_ usecase.OrderNumbers       = (*Orders)(nil)
)

const orderSettingsKey = "order_number"

// randomAlphabet has no 0/O or 1/I/L, so a number read aloud is not misheard.
const randomAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// Orders numbers online orders: random, so there is no counter to wait for.
type Orders struct {
	settings repository.SettingsRepository
}

func NewOrders(settings repository.SettingsRepository) *Orders { return &Orders{settings: settings} }

func (o *Orders) OrderFormat(ctx context.Context) (*entity.OrderNumberFormat, error) {
	f := entity.DefaultOrderNumberFormat()
	if _, err := o.settings.Get(ctx, orderSettingsKey, &f); err != nil {
		return nil, internal(ctx, "failed to read order number format", err)
	}
	return &f, nil
}

func (o *Orders) SaveOrderFormat(ctx context.Context, in entity.OrderNumberFormat) (*entity.OrderNumberFormat, error) {
	in.Clean()
	if field, reason := in.Validate(); field != "" {
		return nil, apperror.New(apperror.ValidationFailed, "invalid "+field).
			WithDetails(map[string]string{field: reason})
	}
	if err := o.settings.Put(ctx, orderSettingsKey, in); err != nil {
		return nil, internal(ctx, "failed to save order number format", err)
	}
	return &in, nil
}

// NextOrder makes a number for an order placed on day (WIB). It may be taken
// already: the unique index on orders decides, and the caller tries again.
func (o *Orders) NextOrder(ctx context.Context, day time.Time) (string, error) {
	f, err := o.OrderFormat(ctx)
	if err != nil {
		return "", err
	}
	b := make([]byte, f.RandomLength)
	if _, err := rand.Read(b); err != nil {
		return "", internal(ctx, "failed to number order", err)
	}
	for i := range b {
		b[i] = randomAlphabet[int(b[i])%len(randomAlphabet)]
	}
	return f.Render(string(b), day), nil
}
