package purchasing

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/importfile"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/response"
)

// @Summary CSV template of suppliers
// @Description The columns and example rows.
// @Tags Admin Purchasing
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.ImportTemplateResponse}
// @Router /v1/admin/suppliers/import [get]
func (h *PurchasingHandler) SupplierImportTemplate(c echo.Context) error {
	return response.OK(c, model.ToImportTemplateResponse(h.uc.SupplierImportTemplate()))
}

// @Summary Check a CSV file of suppliers
// @Description Says what importing the file would do, line by line, without saving anything (RFC 0024).
// @Tags Admin Purchasing
// @Accept multipart/form-data
// @Produce json
// @Param file formData file true "CSV file, at most 2 MB and 2000 lines"
// @Success 200 {object} response.SuccessResponse{data=model.ImportResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/suppliers/import/preview [post]
func (h *PurchasingHandler) PreviewSupplierImport(c echo.Context) error {
	return h.importSuppliers(c, false)
}

// @Summary Import suppliers from CSV
// @Description Saves every line that is right; the others come back with their reason.
// @Tags Admin Purchasing
// @Accept multipart/form-data
// @Produce json
// @Param file formData file true "CSV file, at most 2 MB and 2000 lines"
// @Success 200 {object} response.SuccessResponse{data=model.ImportResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/suppliers/import [post]
func (h *PurchasingHandler) ImportSuppliers(c echo.Context) error { return h.importSuppliers(c, true) }

func (h *PurchasingHandler) importSuppliers(c echo.Context, commit bool) error {
	data, err := importfile.Read(c)
	if err != nil {
		return err
	}
	res, err := h.uc.ImportSuppliers(c.Request().Context(), data, commit)
	return importfile.Answer(c, res, err)
}
