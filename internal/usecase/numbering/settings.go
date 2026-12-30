package numbering

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/repository"
	"sa-ecommerce/server/internal/ports/usecase"
)

var _ usecase.NumberingUsecase = (*Settings)(nil)

// Settings lets the owner change how documents are numbered.
type Settings struct {
	repo repository.NumberingRepository
	tm   usecase.TransactionManager
}

func NewSettings(repo repository.NumberingRepository, tm usecase.TransactionManager) *Settings {
	return &Settings{repo: repo, tm: tm}
}

func (s *Settings) List(ctx context.Context) ([]entity.NumberConfigView, error) {
	day := clock.Today()
	out := make([]entity.NumberConfigView, 0, len(entity.DocTypes))
	err := s.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		configs, err := s.repo.Configs(ctx, tx)
		if err != nil {
			return err
		}
		for _, t := range entity.DocTypes {
			c, ok := configs[t]
			if !ok {
				continue
			}
			last, err := s.repo.Last(ctx, tx, t, c.PeriodKey(day))
			if err != nil {
				return err
			}
			out = append(out, view(c, last, day))
		}
		return nil
	})
	if err != nil {
		return nil, internal(ctx, "failed to list number formats", err)
	}
	return out, nil
}

// Update changes one format. Documents keep the number they have, and the
// counter carries on. When the next number would not be above the numbers
// already used in the new format, the start number must be: it moves the
// counter there. Otherwise the change is refused with START_NUMBER_USED.
func (s *Settings) Update(ctx context.Context, in entity.NumberConfig) (*entity.NumberConfigView, error) {
	in.Prefix, in.Format = strings.TrimSpace(in.Prefix), strings.TrimSpace(in.Format)
	if field, reason := in.Validate(); field != "" {
		return nil, apperror.New(apperror.ValidationFailed, "invalid "+field).
			WithDetails(map[string]string{field: reason})
	}
	day := clock.Today()
	var out entity.NumberConfigView
	err := s.tm.WithTransaction(ctx, func(tx *gorm.DB) error {
		cur, err := s.repo.LockConfig(ctx, tx, in.DocType)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperror.New(apperror.NotFound, "unknown document type")
		}
		if err != nil {
			return internal(ctx, "failed to lock number format", err)
		}
		key := in.PeriodKey(day)
		last, err := s.repo.Last(ctx, tx, in.DocType, key)
		if err != nil {
			return internal(ctx, "failed to read counter", err)
		}
		used, err := s.repo.HighestUsed(ctx, tx, &in, day)
		if err != nil {
			return internal(ctx, "failed to read used numbers", err)
		}
		if in.StartNumber != cur.StartNumber || view(in, last, day).NextNumber <= used {
			if last != nil {
				used = max(used, *last)
			}
			if in.StartNumber <= used {
				return apperror.New(apperror.StartNumberUsed, "the start number is already used").
					WithDetails(map[string]string{"start_number": "used", "last_used": strconv.Itoa(used)})
			}
			if last != nil {
				*last = in.StartNumber - in.IncrementBy
				if err := s.repo.SetLast(ctx, tx, in.DocType, key, *last); err != nil {
					return internal(ctx, "failed to move counter", err)
				}
			}
		}
		if err := s.repo.SaveConfig(ctx, tx, &in); err != nil {
			return internal(ctx, "failed to save number format", err)
		}
		out = view(in, last, day)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func view(c entity.NumberConfig, last *int, day time.Time) entity.NumberConfigView {
	next := c.StartNumber
	if last != nil {
		next = *last + c.IncrementBy
	}
	return entity.NumberConfigView{NumberConfig: c, LastNumber: last, NextNumber: next, NextPreview: c.FormatNumber(next, day)}
}

func internal(ctx context.Context, msg string, err error) error {
	logger.ErrorCtx(ctx, msg, "error", err)
	return apperror.New(apperror.InternalError, msg).WithCause(err)
}
