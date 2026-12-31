package product

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/importfile"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary CSV template of products
// @Description The columns and example rows.
// @Tags Admin Products
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.ImportTemplateResponse}
// @Router /v1/admin/products/import [get]
func (h *ProductHandler) ImportTemplate(c echo.Context) error {
	return response.OK(c, model.ToImportTemplateResponse(h.uc.ImportTemplate()))
}

// @Summary Check a CSV file of products
// @Description Says what importing the file would do, line by line, without saving anything (RFC 0024).
// @Tags Admin Products
// @Accept multipart/form-data
// @Produce json
// @Param file formData file true "CSV file, at most 2 MB and 2000 lines"
// @Success 200 {object} response.SuccessResponse{data=model.ImportResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/products/import/preview [post]
func (h *ProductHandler) PreviewImport(c echo.Context) error { return h.runImport(c, false) }

// @Summary Import products from CSV
// @Description Saves every line that is right; the others come back with their reason.
// @Tags Admin Products
// @Accept multipart/form-data
// @Produce json
// @Param file formData file true "CSV file, at most 2 MB and 2000 lines"
// @Success 200 {object} response.SuccessResponse{data=model.ImportResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/products/import [post]
func (h *ProductHandler) Import(c echo.Context) error { return h.runImport(c, true) }

func (h *ProductHandler) runImport(c echo.Context, commit bool) error {
	data, err := importfile.Read(c)
	if err != nil {
		return err
	}
	res, err := h.uc.Import(c.Request().Context(), middleware.AdminFrom(c).Subject.ID, data, commit)
	return importfile.Answer(c, res, err)
}
