// Package stockengine is the stock posting engine, ported from SA-POS
// (RFC 0010 §4). Every posting runs in the caller's transaction:
//
//  1. all cells (variant × warehouse, every batch) the posting touches are
//     locked first, in (variant, warehouse) order, so concurrent postings
//     can never deadlock;
//  2. quantities and costs are computed in Go with exact decimals;
//  3. FIFO layers, consumptions and the ledger are written, and the balances
//     last, each once and in the same order: totals per variant are shared by
//     all warehouses.
//
// Stock never goes below zero: online orders cannot sell what is not there,
// and stock documents never make a cell negative.
package stockengine

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/utils"
)

// Ref identifies the source document of a posting and who made it.
type Ref struct {
	Type         string
	ID           string
	Number       string
	OccurredAt   time.Time
	BusinessDate time.Time
	UserID       *string
	Notes        string
}

// Line is one quantity to post, in the document's unit.
type Line struct {
	LineID      *string
	VariantID   string
	WarehouseID string
	// BatchID is required when receiving a lot-tracked product; when issuing
	// it picks the batch (nil = FEFO).
	BatchID *string
	UnitID  string
	Factor  decimal.Decimal
	// Qty is positive; the operation decides the direction.
	Qty decimal.Decimal
	// UnitCost per base unit for incoming stock; nil = the cell's average cost.
	UnitCost *decimal.Decimal
	// ZeroCostIfUnknown: with no cost and no average yet, enter at 0 instead
	// of COST_REQUIRED (stock count surplus).
	ZeroCostIfUnknown bool
}

func (l *Line) qtyBase() decimal.Decimal { return l.Qty.Mul(l.Factor).Round(3) }

// Posted is the result of one line: its movements (one per batch used) and cost.
type Posted struct {
	Movements []entity.Movement
	// Cost is the total cost; UnitCost per base unit.
	Cost     decimal.Decimal
	UnitCost decimal.Decimal
}

// Allocation is reserved stock of one line in one cell.
type Allocation struct {
	Line        int
	VariantID   string
	WarehouseID string
	BatchID     *string
	QtyBase     decimal.Decimal
}

type Engine struct {
	repo     repository.StockRepository
	journals usecase.JournalPosting
	// CheckOpen refuses business dates in a closed accounting period (RFC 0017
	// §6); nil accepts every date.
	CheckOpen func(ctx context.Context, tx *gorm.DB, day time.Time) error
}

func New(repo repository.StockRepository, journals usecase.JournalPosting) *Engine {
	return &Engine{repo: repo, journals: journals}
}

// costDecimals is how a movement's total cost is stored (numeric(18,2)).
const costDecimals = 2

type pair struct{ variant, warehouse string }

// session holds the locked cells of one posting.
type session struct {
	*Engine
	ctx   context.Context
	tx    *gorm.DB
	ref   Ref
	info  map[string]repository.VariantStockInfo
	cells map[pair][]*entity.Balance
	// order is how the pairs were locked; dirty are the cells flush must save.
	order []pair
	dirty map[*entity.Balance]bool
}

func (e *Engine) begin(ctx context.Context, tx *gorm.DB, ref Ref, lines []Line, extra ...pair) (*session, error) {
	if e.CheckOpen != nil {
		if err := e.CheckOpen(ctx, tx, ref.BusinessDate); err != nil {
			return nil, err
		}
	}
	s := &session{Engine: e, ctx: ctx, tx: tx, ref: ref, cells: map[pair][]*entity.Balance{},
		dirty: map[*entity.Balance]bool{}}
	ids := map[string]bool{}
	pairs := map[pair]bool{}
	ensure := map[pair][]*string{}
	for _, l := range lines {
		ids[l.VariantID] = true
		p := pair{l.VariantID, l.WarehouseID}
		pairs[p] = true
		ensure[p] = append(ensure[p], l.BatchID)
	}
	for _, p := range extra {
		ids[p.variant] = true
		pairs[p] = true
	}
	variantIDs := make([]string, 0, len(ids))
	for id := range ids {
		variantIDs = append(variantIDs, id)
	}
	var err error
	if s.info, err = e.repo.VariantInfo(ctx, tx, variantIDs); err != nil {
		return nil, internal(ctx, "failed to read products", err)
	}
	for id := range ids {
		if _, ok := s.info[id]; !ok {
			return nil, apperror.New(apperror.VariantNotFound, "variant not found").WithDetails(map[string]string{"variant_id": id})
		}
	}
	// Fixed lock order across all postings prevents deadlocks.
	sorted := make([]pair, 0, len(pairs))
	for p := range pairs {
		sorted = append(sorted, p)
	}
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].variant != sorted[j].variant {
			return sorted[i].variant < sorted[j].variant
		}
		return sorted[i].warehouse < sorted[j].warehouse
	})
	s.order = sorted
	for _, p := range sorted {
		// Cells are created before locking so they are locked with the rest.
		if s.info[p.variant].LotTracked {
			// A batch may be new here, with no cell to wait at.
			if err := e.repo.LockPair(ctx, tx, p.variant, p.warehouse); err != nil {
				return nil, internal(ctx, "failed to lock stock", err)
			}
		} else {
			if err := e.repo.EnsureCell(ctx, tx, p.variant, p.warehouse, nil); err != nil {
				return nil, internal(ctx, "failed to create stock cell", err)
			}
		}
		for _, b := range ensure[p] {
			if b != nil {
				if err := e.repo.EnsureCell(ctx, tx, p.variant, p.warehouse, b); err != nil {
					return nil, internal(ctx, "failed to create stock cell", err)
				}
			}
		}
		if err := s.lock(p); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *session) lock(p pair) error {
	cells, err := s.repo.LockCells(s.ctx, s.tx, p.variant, p.warehouse)
	if err != nil {
		return internal(s.ctx, "failed to lock stock", err)
	}
	list := make([]*entity.Balance, len(cells))
	for i := range cells {
		list[i] = &cells[i]
		// Locked again: what changed since and is not saved yet stays.
		if old := s.cell(p.variant, p.warehouse, cells[i].BatchID); old != nil {
			list[i] = old
		}
	}
	s.cells[p] = list
	return nil
}

func samePtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (s *session) cell(variant, warehouse string, batch *string) *entity.Balance {
	for _, c := range s.cells[pair{variant, warehouse}] {
		if samePtr(c.BatchID, batch) {
			return c
		}
	}
	return nil
}

func (s *session) movement(t entity.MovementType, l *Line, c *entity.Balance, qtyBase, unitCost decimal.Decimal) *entity.Movement {
	qty := qtyBase.Div(l.Factor).Round(3)
	unitID := l.UnitID
	if unitID == "" {
		unitID = s.info[l.VariantID].BaseUnitID
	}
	return &entity.Movement{
		ID: utils.NewID(), OccurredAt: s.ref.OccurredAt, BusinessDate: s.ref.BusinessDate, MovementType: t,
		ReferenceType: s.ref.Type, ReferenceID: s.ref.ID, ReferenceNumber: s.ref.Number, ReferenceLineID: l.LineID,
		VariantID: l.VariantID, WarehouseID: l.WarehouseID, BatchID: c.BatchID, Qty: qty, UnitID: unitID,
		Factor: l.Factor, QtyBase: qtyBase, UnitCost: unitCost.Round(4),
		TotalCost: qtyBase.Mul(unitCost).Round(costDecimals), BalanceAfter: c.OnHand,
		UserID: s.ref.UserID, Notes: s.ref.Notes,
	}
}

func (s *session) save(c *entity.Balance, m *entity.Movement) error {
	m.BalanceAfter = c.OnHand
	s.dirty[c] = true
	if err := s.repo.CreateMovement(s.ctx, s.tx, m); err != nil {
		return internal(s.ctx, "failed to write stock movement", err)
	}
	return s.journals.PostMovement(s.ctx, s.tx, m)
}

// flush saves the changed cells. Every operation ends with it.
func (s *session) flush() error {
	for _, p := range s.order {
		for _, c := range s.cells[p] {
			if !s.dirty[c] {
				continue
			}
			if err := s.repo.SaveCell(s.ctx, s.tx, c, s.ref.OccurredAt); err != nil {
				return internal(s.ctx, "failed to save stock", err)
			}
			delete(s.dirty, c)
		}
	}
	return nil
}

// --- errors -----------------------------------------------------------------

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}

func validLine(l *Line) error {
	if l.Qty.Sign() <= 0 || l.Factor.Sign() <= 0 {
		return apperror.New(apperror.ValidationFailed, "quantity must be positive").
			WithDetails(map[string]string{"variant_id": l.VariantID})
	}
	return nil
}

// Shortage is one line that lacks stock, as INSUFFICIENT_STOCK lists it.
type Shortage struct {
	VariantID string `json:"variant_id"`
	SKU       string `json:"sku"`
	Requested string `json:"requested"`
	Available string `json:"available"`
}

func insufficient(list []Shortage) error {
	b, _ := json.Marshal(list)
	return apperror.New(apperror.InsufficientStock, "not enough stock").WithDetails(map[string]string{"lines": string(b)})
}

func (s *session) short(variantID string, requested, available decimal.Decimal) Shortage {
	return Shortage{VariantID: variantID, SKU: s.info[variantID].SKU, Requested: requested.String(), Available: available.String()}
}

func (s *session) missingCell(l *Line) error {
	return internal(s.ctx, "stock cell missing", fmt.Errorf("cell %s/%s", l.VariantID, l.WarehouseID))
}
