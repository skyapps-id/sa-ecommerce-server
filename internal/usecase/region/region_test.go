package region

import (
	"context"
	"errors"
	"testing"

	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/usecase/region/regionfake"
)

func TestChildren(t *testing.T) {
	uc := NewUsecase(regionfake.Repo{})
	ctx := context.Background()

	provinces, err := uc.Children(ctx, "")
	if err != nil || len(provinces) != 2 {
		t.Fatalf("provinces = %v, %v", provinces, err)
	}
	villages, err := uc.Children(ctx, "31.71.01")
	if err != nil || len(villages) != 2 || villages[0].Name != "Cideng" {
		t.Fatalf("villages = %v, %v", villages, err)
	}

	for _, code := range []string{"99", "3", "31.71.01.1001", "x"} {
		_, err := uc.Children(ctx, code)
		var appErr *apperror.AppError
		if !errors.As(err, &appErr) || appErr.BizCode != apperror.RegionNotFound {
			t.Errorf("Children(%q) error = %v, want REGION_NOT_FOUND", code, err)
		}
	}
}
