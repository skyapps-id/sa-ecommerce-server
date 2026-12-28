// Package banner serves the home page banners (RFC 0008).
package banner

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type BannerHandler struct {
	uc usecase.BannerUsecase
}

func NewBannerHandler(uc usecase.BannerUsecase) *BannerHandler {
	return &BannerHandler{uc: uc}
}

// @Summary List live banners
// @Description Active banners inside their schedule, by sort order, at most 10.
// @Tags Banners
// @Produce json
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Success 200 {object} response.SuccessResponse{data=model.PublicBannerListResponse}
// @Router /v1/banners [get]
func (h *BannerHandler) PublicList(c echo.Context) error {
	out, err := h.uc.ListLive(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPublicBannerListResponse(out, locale.Parse(c.QueryParam("locale"))))
}

// @Summary List banners (admin)
// @Description Every banner, scheduled and inactive ones included, by sort order.
// @Tags Admin Banners
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.BannerListResponse}
// @Router /v1/admin/banners [get]
func (h *BannerHandler) List(c echo.Context) error {
	out, err := h.uc.List(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToBannerListResponse(out))
}

// @Summary Get banner (admin)
// @Tags Admin Banners
// @Produce json
// @Param id path string true "Banner ID"
// @Success 200 {object} response.SuccessResponse{data=model.BannerResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/banners/{id} [get]
func (h *BannerHandler) Get(c echo.Context) error {
	out, err := h.uc.Get(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToBannerResponse(out))
}

// @Summary Create banner
// @Description The new banner goes last.
// @Tags Admin Banners
// @Accept json
// @Produce json
// @Param body body model.BannerRequest true "Banner"
// @Success 201 {object} response.SuccessResponse{data=model.BannerResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Router /v1/admin/banners [post]
func (h *BannerHandler) Create(c echo.Context) error {
	var req model.BannerRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.Create(c.Request().Context(), req.Entity(""))
	if err != nil {
		return err
	}
	return response.Created(c, model.ToBannerResponse(out))
}

// @Summary Update banner
// @Tags Admin Banners
// @Accept json
// @Produce json
// @Param id path string true "Banner ID"
// @Param body body model.BannerRequest true "Banner"
// @Success 200 {object} response.SuccessResponse{data=model.BannerResponse}
// @Failure 400 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/banners/{id} [put]
func (h *BannerHandler) Update(c echo.Context) error {
	var req model.BannerRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.Update(c.Request().Context(), req.Entity(c.Param("id")))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToBannerResponse(out))
}

// @Summary Reorder banners
// @Tags Admin Banners
// @Accept json
// @Produce json
// @Param body body model.BannerReorderRequest true "Every banner id, in the new order"
// @Success 200 {object} response.SuccessResponse{data=model.BannerListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/banners/reorder [put]
func (h *BannerHandler) Reorder(c echo.Context) error {
	var req model.BannerReorderRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	out, err := h.uc.Reorder(c.Request().Context(), req.IDs)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToBannerListResponse(out))
}

// @Summary Delete banner
// @Tags Admin Banners
// @Produce json
// @Param id path string true "Banner ID"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/banners/{id} [delete]
func (h *BannerHandler) Delete(c echo.Context) error {
	if err := h.uc.Delete(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "banner deleted")
}
