package category

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/importfile"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary CSV template of categories
// @Description The columns and example rows.
// @Tags Admin Categories
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.ImportTemplateResponse}
// @Router /v1/admin/categories/import [get]
func (h *CategoryHandler) ImportTemplate(c echo.Context) error {
	return response.OK(c, model.ToImportTemplateResponse(h.uc.ImportTemplate()))
}

// @Summary Check a CSV file of categories
// @Description Says what importing the file would do, line by line, without saving anything (RFC 0024).
// @Tags Admin Categories
// @Accept multipart/form-data
// @Produce json
// @Param file formData file true "CSV file, at most 2 MB and 2000 lines"
// @Success 200 {object} response.SuccessResponse{data=model.ImportResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/categories/import/preview [post]
func (h *CategoryHandler) PreviewImport(c echo.Context) error { return h.runImport(c, false) }

// @Summary Import categories from CSV
// @Description Saves every line that is right; the others come back with their reason.
// @Tags Admin Categories
// @Accept multipart/form-data
// @Produce json
// @Param file formData file true "CSV file, at most 2 MB and 2000 lines"
// @Success 200 {object} response.SuccessResponse{data=model.ImportResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/categories/import [post]
func (h *CategoryHandler) Import(c echo.Context) error { return h.runImport(c, true) }

func (h *CategoryHandler) runImport(c echo.Context, commit bool) error {
	data, err := importfile.Read(c)
	if err != nil {
		return err
	}
	res, err := h.uc.Import(c.Request().Context(), data, commit)
	return importfile.Answer(c, res, err)
}
