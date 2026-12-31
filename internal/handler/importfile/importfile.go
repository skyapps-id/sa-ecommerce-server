// Package importfile is what the import routes share (RFC 0024 §1): reading
// the uploaded CSV file and answering with what each line does.
package importfile

import (
	"io"
	"net/http"
	"strconv"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/middleware"
	"sa-ecommerce/server/internal/pkg/csvfile"
	"sa-ecommerce/server/internal/pkg/response"
)

const nameKey = "import.file"

// Read takes the multipart field "file". What it holds is checked from its
// bytes, never from its name or type.
func Read(c echo.Context) ([]byte, error) {
	// Leave room for the multipart envelope around the file.
	c.Request().Body = http.MaxBytesReader(c.Response(), c.Request().Body, csvfile.MaxBytes+64<<10)
	fh, err := c.FormFile("file")
	if err != nil {
		if c.Request().ContentLength > csvfile.MaxBytes {
			return nil, csvfile.Invalid("too_large")
		}
		return nil, csvfile.Invalid("no_file")
	}
	f, err := fh.Open()
	if err != nil {
		return nil, csvfile.Invalid("no_file")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, csvfile.MaxBytes+1))
	if err != nil {
		return nil, csvfile.Invalid("no_file")
	}
	c.Set(nameKey, fh.Filename)
	return data, nil
}

// Answer sends the result, and tells the audit log how much was imported.
func Answer(c echo.Context, res *entity.ImportResult, err error) error {
	if err != nil {
		return err
	}
	var changes map[string]any
	if res.Saved && res.Created+res.Updated > 0 {
		name, _ := c.Get(nameKey).(string)
		changes = map[string]any{"id": res.DocumentID, "name": name, "rows_created": strconv.Itoa(res.Created),
			"rows_updated": strconv.Itoa(res.Updated), "rows_failed": strconv.Itoa(res.Failed)}
	}
	middleware.SetAuditChanges(c, changes)
	return response.OK(c, model.ToImportResponse(res))
}
