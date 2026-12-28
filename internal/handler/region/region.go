// Package region serves the administrative region list (RFC 0007).
package region

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

// The list changes once a year at most.
const cacheControl = "public, max-age=86400"

type RegionHandler struct {
	uc usecase.RegionUsecase
}

func NewRegionHandler(uc usecase.RegionUsecase) *RegionHandler {
	return &RegionHandler{uc: uc}
}

// @Summary List provinces
// @Tags Regions
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.RegionListResponse}
// @Router /v1/regions [get]
func (h *RegionHandler) Provinces(c echo.Context) error {
	return h.children(c, "")
}

// @Summary List the regions under a region
// @Description Cities under a province, districts under a city, villages under a district. Villages carry their postal code.
// @Tags Regions
// @Produce json
// @Param code path string true "Region code" example(31.71.01)
// @Success 200 {object} response.SuccessResponse{data=model.RegionListResponse}
// @Failure 404 {object} response.ErrorResponse "REGION_NOT_FOUND"
// @Router /v1/regions/{code}/children [get]
func (h *RegionHandler) Children(c echo.Context) error {
	return h.children(c, c.Param("code"))
}

func (h *RegionHandler) children(c echo.Context, code string) error {
	out, err := h.uc.Children(c.Request().Context(), code)
	if err != nil {
		return err
	}
	c.Response().Header().Set(echo.HeaderCacheControl, cacheControl)
	return response.OK(c, model.ToRegionListResponse(out))
}
