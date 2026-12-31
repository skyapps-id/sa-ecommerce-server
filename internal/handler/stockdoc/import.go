package stockdoc

import (
	"time"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/importfile"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/response"
)

// importDate reads the form's business_date, nil when empty.
func importDate(c echo.Context) (*time.Time, error) {
	v := c.FormValue("business_date")
	if v == "" {
		return nil, nil
	}
	var dec model.DecimalFields
	d := dec.Date("business_date", &v)
	return d, dec.Err()
}

// @Summary CSV template of stock adjustments
// @Description The columns and example rows.
// @Tags Admin Stock Documents
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.ImportTemplateResponse}
// @Router /v1/admin/stock-adjustments/import [get]
func (h *StockDocHandler) AdjustmentImportTemplate(c echo.Context) error {
	return response.OK(c, model.ToImportTemplateResponse(h.uc.AdjustmentImportTemplate()))
}

// @Summary Check a CSV file of a stock adjustment
// @Description Says what importing the file would do, line by line, without saving anything (RFC 0024).
// @Tags Admin Stock Documents
// @Accept multipart/form-data
// @Produce json
// @Param warehouse_id formData string true "Warehouse"
// @Param business_date formData string false "Defaults to today (yyyy-mm-dd)"
// @Param notes formData string false "Notes"
// @Param file formData file true "CSV file, at most 2 MB and 2000 lines"
// @Success 200 {object} response.SuccessResponse{data=model.ImportResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock-adjustments/import/preview [post]
func (h *StockDocHandler) PreviewAdjustmentImport(c echo.Context) error {
	return h.importAdjustment(c, false)
}

// @Summary Import a draft stock adjustment from CSV
// @Description Makes one draft of at most 500 lines; one bad line and nothing is saved.
// @Tags Admin Stock Documents
// @Accept multipart/form-data
// @Produce json
// @Param warehouse_id formData string true "Warehouse"
// @Param business_date formData string false "Defaults to today (yyyy-mm-dd)"
// @Param notes formData string false "Notes"
// @Param file formData file true "CSV file, at most 2 MB and 2000 lines"
// @Success 200 {object} response.SuccessResponse{data=model.ImportResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock-adjustments/import [post]
func (h *StockDocHandler) ImportAdjustment(c echo.Context) error { return h.importAdjustment(c, true) }

func (h *StockDocHandler) importAdjustment(c echo.Context, commit bool) error {
	data, err := importfile.Read(c)
	if err != nil {
		return err
	}
	day, err := importDate(c)
	if err != nil {
		return err
	}
	res, err := h.uc.ImportAdjustment(c.Request().Context(), actor(c), entity.AdjustmentInput{WarehouseID: c.FormValue("warehouse_id"),
		BusinessDate: day, Notes: c.FormValue("notes")}, data, commit)
	return importfile.Answer(c, res, err)
}

// @Summary CSV template of a stock count
// @Description The columns and example rows.
// @Tags Admin Stock Documents
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.ImportTemplateResponse}
// @Router /v1/admin/stock-opnames/import [get]
func (h *StockDocHandler) OpnameImportTemplate(c echo.Context) error {
	out, err := h.uc.OpnameImportTemplate(c.Request().Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return response.OK(c, model.ToImportTemplateResponse(out))
}

// @Summary Count sheet of a stock count
// @Description Its items that are not counted yet, to fill in and import.
// @Tags Admin Stock Documents
// @Produce json
// @Param id path string true "Stock count ID"
// @Success 200 {object} response.SuccessResponse{data=model.ImportTemplateResponse}
// @Failure 404 {object} response.ErrorResponse
// @Router /v1/admin/stock-opnames/{id}/import [get]
func (h *StockDocHandler) CountSheet(c echo.Context) error { return h.OpnameImportTemplate(c) }

// @Summary Check a CSV file of a new stock count
// @Description Says what importing the file would do, line by line, without saving anything (RFC 0024).
// @Tags Admin Stock Documents
// @Accept multipart/form-data
// @Produce json
// @Param warehouse_id formData string true "Warehouse"
// @Param business_date formData string false "Defaults to today (yyyy-mm-dd)"
// @Param notes formData string false "Notes"
// @Param file formData file true "CSV file, at most 2 MB and 2000 lines"
// @Success 200 {object} response.SuccessResponse{data=model.ImportResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock-opnames/import/preview [post]
func (h *StockDocHandler) PreviewOpnameImport(c echo.Context) error { return h.importOpname(c, false) }

// @Summary Import a new draft stock count from CSV
// @Description Lines without a quantity are left out; one bad line and nothing is saved.
// @Tags Admin Stock Documents
// @Accept multipart/form-data
// @Produce json
// @Param warehouse_id formData string true "Warehouse"
// @Param business_date formData string false "Defaults to today (yyyy-mm-dd)"
// @Param notes formData string false "Notes"
// @Param file formData file true "CSV file, at most 2 MB and 2000 lines"
// @Success 200 {object} response.SuccessResponse{data=model.ImportResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock-opnames/import [post]
func (h *StockDocHandler) ImportOpname(c echo.Context) error { return h.importOpname(c, true) }

// @Summary Check a CSV file of counted quantities
// @Description Says what importing the file would do, line by line, without saving anything (RFC 0024).
// @Tags Admin Stock Documents
// @Accept multipart/form-data
// @Produce json
// @Param id path string true "Stock count ID"
// @Param file formData file true "CSV file, at most 2 MB and 2000 lines"
// @Success 200 {object} response.SuccessResponse{data=model.ImportResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock-opnames/{id}/import/preview [post]
func (h *StockDocHandler) PreviewCountImport(c echo.Context) error { return h.importOpname(c, false) }

// @Summary Import counted quantities into a draft
// @Description The system quantity is taken now; counting a cell again replaces it.
// @Tags Admin Stock Documents
// @Accept multipart/form-data
// @Produce json
// @Param id path string true "Stock count ID"
// @Param file formData file true "CSV file, at most 2 MB and 2000 lines"
// @Success 200 {object} response.SuccessResponse{data=model.ImportResponse}
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/stock-opnames/{id}/import [post]
func (h *StockDocHandler) ImportCount(c echo.Context) error { return h.importOpname(c, true) }

func (h *StockDocHandler) importOpname(c echo.Context, commit bool) error {
	data, err := importfile.Read(c)
	if err != nil {
		return err
	}
	day, err := importDate(c)
	if err != nil {
		return err
	}
	res, err := h.uc.ImportOpname(c.Request().Context(), actor(c), c.Param("id"), entity.OpnameInput{
		WarehouseID: c.FormValue("warehouse_id"), BusinessDate: day, Notes: c.FormValue("notes")}, data, commit)
	return importfile.Answer(c, res, err)
}
