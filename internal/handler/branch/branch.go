// Package branch serves the branches orders ship from (RFC 0027).
package branch

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type BranchHandler struct {
	uc usecase.BranchUsecase
}

func NewBranchHandler(uc usecase.BranchUsecase) *BranchHandler { return &BranchHandler{uc: uc} }

func reply(c echo.Context, b *entity.Branch, err error) error {
	if err != nil {
		return err
	}
	return response.OK(c, model.ToBranchResponse(b))
}

// @Summary List branches
// @Description Those the admin may work in, the head office first. The branch in the X-Branch-ID header narrows other lists, not this one.
// @Tags Admin Branches
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=[]model.BranchResponse}
// @Router /v1/admin/branches [get]
func (h *BranchHandler) List(c echo.Context) error {
	bs, err := h.uc.List(c.Request().Context())
	if err != nil {
		return err
	}
	return response.OK(c, model.ToBranchResponses(bs))
}

// @Summary Get a branch
// @Tags Admin Branches
// @Produce json
// @Param id path string true "Branch ID"
// @Success 200 {object} response.SuccessResponse{data=model.BranchResponse}
// @Failure 404 {object} response.ErrorResponse "BRANCH_NOT_FOUND"
// @Router /v1/admin/branches/{id} [get]
func (h *BranchHandler) Get(c echo.Context) error {
	b, err := h.uc.Get(c.Request().Context(), c.Param("id"))
	return reply(c, b, err)
}

// @Summary Create a branch
// @Description It is off until it has an address with a pin and a warehouse for web orders.
// @Tags Admin Branches
// @Accept json
// @Produce json
// @Param body body model.BranchRequest true "Branch"
// @Success 201 {object} response.SuccessResponse{data=model.BranchResponse}
// @Failure 400 {object} response.ErrorResponse "VALIDATION_FAILED"
// @Failure 409 {object} response.ErrorResponse "BRANCH_CODE_TAKEN"
// @Router /v1/admin/branches [post]
func (h *BranchHandler) Create(c echo.Context) error {
	var req model.BranchRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	b, err := h.uc.Save(c.Request().Context(), "", req.ToEntity())
	if err != nil {
		return err
	}
	return response.Created(c, model.ToBranchResponse(b))
}

// @Summary Change a branch
// @Tags Admin Branches
// @Accept json
// @Produce json
// @Param id path string true "Branch ID"
// @Param body body model.BranchRequest true "Branch"
// @Success 200 {object} response.SuccessResponse{data=model.BranchResponse}
// @Failure 404 {object} response.ErrorResponse "BRANCH_NOT_FOUND"
// @Failure 409 {object} response.ErrorResponse "BRANCH_CODE_TAKEN"
// @Router /v1/admin/branches/{id} [put]
func (h *BranchHandler) Update(c echo.Context) error {
	var req model.BranchRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	b, err := h.uc.Save(c.Request().Context(), c.Param("id"), req.ToEntity())
	return reply(c, b, err)
}

// @Summary Open or close a branch
// @Description Open, it sells online. It cannot open before it can ship, nor close while it holds stock, unfinished orders or trips.
// @Tags Admin Branches
// @Accept json
// @Produce json
// @Param id path string true "Branch ID"
// @Param body body model.BranchActiveRequest true "Open or closed"
// @Success 200 {object} response.SuccessResponse{data=model.BranchResponse}
// @Failure 409 {object} response.ErrorResponse "BRANCH_NOT_READY or BRANCH_IN_USE (details: what is missing or left)"
// @Router /v1/admin/branches/{id}/active [put]
func (h *BranchHandler) SetActive(c echo.Context) error {
	var req model.BranchActiveRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	b, err := h.uc.SetActive(c.Request().Context(), c.Param("id"), req.IsActive)
	return reply(c, b, err)
}
