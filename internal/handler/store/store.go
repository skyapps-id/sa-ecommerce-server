// Package store serves the store's identity and SEO settings (RFC 0013).
package store

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type StoreHandler struct {
	uc       usecase.StoreUsecase
	branches usecase.BranchUsecase
}

func NewStoreHandler(uc usecase.StoreUsecase, branches usecase.BranchUsecase) *StoreHandler {
	return &StoreHandler{uc: uc, branches: branches}
}

// @Summary Store identity
// @Description Name, logo, contact, social links, SEO defaults in one language, and the places products ship from.
// @Tags Store
// @Produce json
// @Param locale query string false "id (default) or en" Enums(id, en)
// @Success 200 {object} response.SuccessResponse{data=model.PublicStoreResponse}
// @Router /v1/store [get]
func (h *StoreHandler) Public(c echo.Context) error {
	ctx := c.Request().Context()
	p, err := h.uc.Profile(ctx)
	if err != nil {
		return err
	}
	s, err := h.uc.SEO(ctx)
	if err != nil {
		return err
	}
	front, err := h.uc.Storefront(ctx)
	if err != nil {
		return err
	}
	places, err := h.branches.AllPlaces(ctx)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPublicStoreResponse(p, s, front, places, locale.Parse(c.QueryParam("locale"))))
}

// @Summary Store profile
// @Tags Admin Settings
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.StoreProfileBody}
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/admin/settings/store [get]
func (h *StoreHandler) GetProfile(c echo.Context) error {
	p, err := h.uc.Profile(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToStoreProfileBody(p))
}

// @Summary Save store profile
// @Tags Admin Settings
// @Accept json
// @Produce json
// @Param body body model.StoreProfileBody true "Profile"
// @Success 200 {object} response.SuccessResponse{data=model.StoreProfileBody}
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/admin/settings/store [put]
func (h *StoreHandler) PutProfile(c echo.Context) error {
	var req model.StoreProfileBody
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	p, err := h.uc.SaveProfile(c.Request().Context(), req.Entity())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToStoreProfileBody(p))
}

// @Summary Storefront settings
// @Description Catalog mode and the links to other online shops.
// @Tags Admin Settings
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.StorefrontSettingsBody}
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/admin/settings/storefront [get]
func (h *StoreHandler) GetStorefront(c echo.Context) error {
	s, err := h.uc.Storefront(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.StorefrontSettingsBody(*s))
}

// @Summary Save storefront settings
// @Tags Admin Settings
// @Accept json
// @Produce json
// @Param body body model.StorefrontSettingsBody true "Storefront"
// @Success 200 {object} response.SuccessResponse{data=model.StorefrontSettingsBody}
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/admin/settings/storefront [put]
func (h *StoreHandler) PutStorefront(c echo.Context) error {
	var req model.StorefrontSettingsBody
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	s, err := h.uc.SaveStorefront(c.Request().Context(), entity.StorefrontSettings(req))
	if err != nil {
		return err
	}
	return response.OK(c, model.StorefrontSettingsBody(*s))
}

// @Summary SEO settings
// @Tags Admin Settings
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.StoreSEOBody}
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/admin/settings/seo [get]
func (h *StoreHandler) GetSEO(c echo.Context) error {
	s, err := h.uc.SEO(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToStoreSEOBody(s))
}

// @Summary Save SEO settings
// @Tags Admin Settings
// @Accept json
// @Produce json
// @Param body body model.StoreSEOBody true "SEO"
// @Success 200 {object} response.SuccessResponse{data=model.StoreSEOBody}
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/admin/settings/seo [put]
func (h *StoreHandler) PutSEO(c echo.Context) error {
	var req model.StoreSEOBody
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	s, err := h.uc.SaveSEO(c.Request().Context(), req.Entity())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToStoreSEOBody(s))
}
