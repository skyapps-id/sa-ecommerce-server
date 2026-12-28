package media

import (
	"io"
	"net/http"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
	"sa-ecommerce/server/internal/usecase/media"
)

type MediaHandler struct {
	uc usecase.MediaUsecase
}

func NewMediaHandler(uc usecase.MediaUsecase) *MediaHandler {
	return &MediaHandler{uc: uc}
}

// @Summary Upload product image
// @Description JPEG, PNG or WebP, at most 5 MB. Put the returned url in a product's images.
// @Tags Admin Media
// @Accept multipart/form-data
// @Produce json
// @Param file formData file true "Image"
// @Success 201 {object} response.SuccessResponse{data=model.ImageUploadResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/uploads/images [post]
func (h *MediaHandler) UploadImage(c echo.Context) error {
	// Leave room for the multipart envelope around the file.
	c.Request().Body = http.MaxBytesReader(c.Response(), c.Request().Body, media.MaxImageBytes+64<<10)
	fh, err := c.FormFile("file")
	if err != nil {
		return apperror.New(apperror.ImageInvalid, "send the image as multipart field 'file', at most 5 MB")
	}
	f, err := fh.Open()
	if err != nil {
		return apperror.New(apperror.ImageInvalid, "cannot read image")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, media.MaxImageBytes+1))
	if err != nil {
		return apperror.New(apperror.ImageInvalid, "cannot read image")
	}
	url, err := h.uc.UploadImage(c.Request().Context(), data)
	if err != nil {
		return err
	}
	return response.Created(c, model.ImageUploadResponse{URL: url})
}
