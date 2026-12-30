package stockengine

import (
	"context"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
)

// AdjustLine is a signed adjustment: positive adds, negative removes.
type AdjustLine struct {
	Line
	Positive bool
}

// Adjust posts adjustments and stock counts: positive lines like Receive,
// negative like Issue; never below zero.
func (e *Engine) Adjust(ctx context.Context, tx *gorm.DB, ref Ref, lines []AdjustLine) ([]Posted, error) {
	all := make([]Line, len(lines))
	for i := range lines {
		if err := validLine(&lines[i].Line); err != nil {
			return nil, err
		}
		all[i] = lines[i].Line
	}
	s, err := e.begin(ctx, tx, ref, all)
	if err != nil {
		return nil, err
	}
	var ins, outs []Line
	var inIdx, outIdx []int
	for i := range lines {
		if lines[i].Positive {
			ins, inIdx = append(ins, lines[i].Line), append(inIdx, i)
		} else {
			outs, outIdx = append(outs, lines[i].Line), append(outIdx, i)
		}
	}
	result := make([]Posted, len(lines))
	// Removals first: a stock count may take from one batch and add to another.
	outPosted, _, err := s.issueAll(entity.MoveAdjustment, outs)
	if err != nil {
		return nil, err
	}
	for j, p := range outPosted {
		result[outIdx[j]] = p
	}
	inPosted, err := s.receiveAll(entity.MoveAdjustment, ins)
	if err != nil {
		return nil, err
	}
	for j, p := range inPosted {
		result[inIdx[j]] = p
	}
	return result, s.flush()
}
