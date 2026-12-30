package review

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/usecase"
)

type memSettings map[string][]byte

func (m memSettings) Get(_ context.Context, key string, dst any) (bool, error) {
	b, ok := m[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(b, dst)
}

func (m memSettings) Put(_ context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	m[key] = b
	return err
}

// memRepo keeps reviews by order item.
type memRepo struct {
	rows   map[string]entity.ProductReview
	filter entity.ReviewFilter
}

func (m *memRepo) Save(_ context.Context, r *entity.ProductReview) error {
	m.rows[r.OrderItemID] = *r
	return nil
}
func (m *memRepo) ByOrders(_ context.Context, ids []string) (map[string]entity.ProductReview, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return m.rows, nil
}
func (m *memRepo) FindByID(context.Context, string) (*entity.ProductReview, error) { return nil, nil }
func (m *memRepo) List(_ context.Context, f entity.ReviewFilter) ([]entity.ProductReview, bool, error) {
	m.filter = f
	return []entity.ProductReview{{}}, false, nil
}
func (m *memRepo) SetHidden(context.Context, string, bool) error             { return nil }
func (m *memRepo) SetReply(context.Context, string, string, time.Time) error { return nil }

type oneOrder struct{ o *entity.Order }

func (f oneOrder) Get(_ context.Context, _ string, a usecase.OrderAccess) (*entity.Order, error) {
	if a.CustomerID != "me" {
		return nil, apperror.New(apperror.OrderNotFound, "order not found")
	}
	return f.o, nil
}

func code(err error) string {
	var e *apperror.AppError
	if errors.As(err, &e) {
		return e.BizCode
	}
	return ""
}

func TestWrite(t *testing.T) {
	ctx := context.Background()
	order := &entity.Order{ID: "o", Status: entity.OrderCompleted, Items: []entity.OrderItem{{ID: "i", VariantID: "v", ProductID: "p"}}}
	repo := &memRepo{rows: map[string]entity.ProductReview{}}
	uc := NewUsecase(memSettings{}, repo, oneOrder{order})
	me := usecase.OrderAccess{CustomerID: "me"}
	ok := usecase.ReviewInput{VariantID: "v", Rating: 5, Comment: "  Bagus\r\nsekali "}

	r, err := uc.Write(ctx, "SA-1", me, ok)
	if err != nil || r.Rating != 5 || r.Comment != "Bagus\nsekali" || r.ProductID != "p" {
		t.Fatal(r, err)
	}
	for name, c := range map[string]struct {
		access usecase.OrderAccess
		in     usecase.ReviewInput
		want   string
	}{
		"someone else": {usecase.OrderAccess{CustomerID: "x"}, ok, apperror.OrderNotFound},
		"other item":   {me, usecase.ReviewInput{VariantID: "w", Rating: 5}, apperror.OrderNotFound},
		"six stars":    {me, usecase.ReviewInput{VariantID: "v", Rating: 6}, apperror.ValidationFailed},
		"no stars":     {me, usecase.ReviewInput{VariantID: "v"}, apperror.ValidationFailed},
		"too long":     {me, usecase.ReviewInput{VariantID: "v", Rating: 1, Comment: strings.Repeat("é", 1001)}, apperror.ValidationFailed},
	} {
		if _, err := uc.Write(ctx, "SA-1", c.access, c.in); code(err) != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
	order.Status = entity.OrderDelivered
	if _, err := uc.Write(ctx, "SA-1", me, ok); code(err) != apperror.ReviewNotAllowed {
		t.Errorf("not completed: %v", err)
	}
}

// Off: nothing is shown or taken, and what was written comes back when on again.
func TestSwitchedOff(t *testing.T) {
	ctx := context.Background()
	const product = "0190a0a0-0000-7000-8000-000000000000"
	order := entity.Order{ID: "o", Status: entity.OrderCompleted, Items: []entity.OrderItem{{ID: "i", VariantID: "v"}}}
	repo := &memRepo{rows: map[string]entity.ProductReview{"i": {Rating: 4}}}
	uc := NewUsecase(memSettings{}, repo, oneOrder{&order})
	check := func(on bool) {
		t.Helper()
		rows, _, err := uc.ListPublic(ctx, entity.ReviewFilter{ProductID: product, Query: "x"})
		if err != nil || (len(rows) > 0) != on {
			t.Fatal(rows, err)
		}
		mine, enabled, err := uc.OfOrders(ctx, order)
		if err != nil || enabled != on || (len(mine) > 0) != on {
			t.Fatal(mine, enabled, err)
		}
		_, err = uc.Write(ctx, "SA-1", usecase.OrderAccess{CustomerID: "me"}, usecase.ReviewInput{VariantID: "v", Rating: 4})
		if (code(err) == apperror.ReviewNotAllowed) == on {
			t.Fatal(err)
		}
	}
	check(true)
	if f := repo.filter; len(f.Statuses) != 1 || f.Statuses[0] != entity.ReviewVisible || f.Query != "" {
		t.Fatalf("public filter = %+v", f)
	}
	if _, err := uc.SaveSettings(ctx, entity.ReviewSettings{}); err != nil {
		t.Fatal(err)
	}
	check(false)
	if _, err := uc.SaveSettings(ctx, entity.ReviewSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	check(true)
}
