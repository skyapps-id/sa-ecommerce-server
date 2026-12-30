// Package review serves product reviews and their settings (RFC 0016).
package review

import (
	"strconv"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type ReviewHandler struct {
	uc usecase.ReviewUsecase
}

func NewReviewHandler(uc usecase.ReviewUsecase) *ReviewHandler { return &ReviewHandler{uc: uc} }

func filter(c echo.Context) entity.ReviewFilter {
	page, limit := response.ParsePagination(c)
	f := entity.ReviewFilter{Statuses: request.CSV[entity.ReviewStatus](c, "status"), Query: c.QueryParam("q"),
		Sort: entity.ReviewSort(c.QueryParam("sort")), Page: page, Limit: limit}
	for _, s := range request.CSV[string](c, "rating") {
		n, _ := strconv.Atoi(s) // not a number is 0, which is refused
		f.Ratings = append(f.Ratings, n)
	}
	return f
}

// @Summary A product's reviews
// @Description Visible reviews; always empty while the store has reviews switched off.
// @Tags Products
// @Produce json
// @Param id path string true "Product id"
// @Param rating query []int false "Any of these stars, comma separated; empty for all" collectionFormat(csv)
// @Param sort query string false "newest (default), highest or lowest"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.PublicReviewListResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Router /v1/products/{id}/reviews [get]
func (h *ReviewHandler) PublicList(c echo.Context) error {
	f := filter(c)
	f.ProductID = c.Param("id")
	rows, more, err := h.uc.ListPublic(c.Request().Context(), f)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToPublicReviewListResponse(rows, f.Page, f.Limit, more))
}

// @Summary List reviews (admin)
// @Description Newest first unless sorted, hidden ones too.
// @Tags Admin Reviews
// @Produce json
// @Param q query string false "Product, author, comment or order number"
// @Param rating query []int false "Any of these stars, comma separated; empty for all" collectionFormat(csv)
// @Param status query []string false "visible and/or hidden, comma separated; empty for all" collectionFormat(csv)
// @Param sort query string false "newest (default), highest or lowest"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.AdminReviewListResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Router /v1/admin/reviews [get]
func (h *ReviewHandler) List(c echo.Context) error {
	f := filter(c)
	rows, more, err := h.uc.List(c.Request().Context(), f)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToAdminReviewListResponse(rows, f.Page, f.Limit, more))
}

// @Summary Show or hide a review
// @Description A hidden review leaves the product page and its rating; its shopper still sees it on the order.
// @Tags Admin Reviews
// @Accept json
// @Produce json
// @Param id path string true "Review id"
// @Param body body model.ReviewVisibilityRequest true "Hidden or not"
// @Success 200 {object} response.SuccessResponse{data=model.AdminReviewResponse}
// @Failure 404 {object} response.ErrorResponse "REVIEW_NOT_FOUND"
// @Router /v1/admin/reviews/{id}/visibility [put]
func (h *ReviewHandler) SetVisibility(c echo.Context) error {
	var req model.ReviewVisibilityRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	r, err := h.uc.SetHidden(c.Request().Context(), c.Param("id"), req.Hidden)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToAdminReviewResponse(r))
}

// @Summary Reply to a review
// @Tags Admin Reviews
// @Accept json
// @Produce json
// @Param id path string true "Review id"
// @Param body body model.ReviewReplyRequest true "The reply; empty takes it away"
// @Success 200 {object} response.SuccessResponse{data=model.AdminReviewResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 404 {object} response.ErrorResponse "REVIEW_NOT_FOUND"
// @Router /v1/admin/reviews/{id}/reply [put]
func (h *ReviewHandler) Reply(c echo.Context) error {
	var req model.ReviewReplyRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	r, err := h.uc.Reply(c.Request().Context(), c.Param("id"), req.Reply)
	if err != nil {
		return err
	}
	return response.OK(c, model.ToAdminReviewResponse(r))
}

// @Summary Review settings
// @Tags Admin Settings
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.ReviewSettingsBody}
// @Router /v1/admin/settings/reviews [get]
func (h *ReviewHandler) GetSettings(c echo.Context) error {
	s, err := h.uc.Settings(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ReviewSettingsBody{Enabled: s.Enabled})
}

// @Summary Save review settings
// @Description Off hides every review and rating in the storefront and takes no new ones; nothing is deleted.
// @Tags Admin Settings
// @Accept json
// @Produce json
// @Param body body model.ReviewSettingsBody true "Settings"
// @Success 200 {object} response.SuccessResponse{data=model.ReviewSettingsBody}
// @Router /v1/admin/settings/reviews [put]
func (h *ReviewHandler) PutSettings(c echo.Context) error {
	var req model.ReviewSettingsBody
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	s, err := h.uc.SaveSettings(c.Request().Context(), entity.ReviewSettings{Enabled: req.Enabled})
	if err != nil {
		return err
	}
	return response.OK(c, model.ReviewSettingsBody{Enabled: s.Enabled})
}
