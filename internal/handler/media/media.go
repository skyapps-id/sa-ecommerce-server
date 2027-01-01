package media

import (
	"errors"
	"io"
	"net/http"
	"strconv"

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
	data, err := ReadImage(c, "file")
	if err != nil {
		return err
	}
	url, err := h.uc.UploadImage(c.Request().Context(), data)
	if err != nil {
		return err
	}
	return response.Created(c, model.ImageUploadResponse{URL: url})
}

// ReadImage is the image in a multipart field, not checked yet.
func ReadImage(c echo.Context, field string) ([]byte, error) {
	// Leave room for the multipart envelope around the file.
	c.Request().Body = http.MaxBytesReader(c.Response(), c.Request().Body, media.MaxImageBytes+64<<10)
	fh, err := c.FormFile(field)
	if err != nil {
		return nil, apperror.New(apperror.ImageInvalid, "send the image as multipart field '"+field+"', at most 5 MB")
	}
	f, err := fh.Open()
	if err != nil {
		return nil, apperror.New(apperror.ImageInvalid, "cannot read image")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, media.MaxImageBytes+1))
	if err != nil {
		return nil, apperror.New(apperror.ImageInvalid, "cannot read image")
	}
	return data, nil
}

// Serve is where images without another address are read: from disk, else from
// object storage that visitors cannot reach themselves (RFC 0026).
func (h *MediaHandler) Serve(disk echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		err := disk(c)
		if !errors.Is(err, echo.ErrNotFound) {
			return err
		}
		body, contentType, size, err := h.uc.OpenImage(c.Request().Context(), c.Param("*"))
		if err != nil {
			return err
		}
		defer body.Close()
		head := c.Response().Header()
		head.Set(echo.HeaderContentLength, strconv.FormatInt(size, 10))
		// A changed image gets another name.
		head.Set(echo.HeaderCacheControl, "public, max-age=31536000, immutable")
		return c.Stream(http.StatusOK, contentType, body)
	}
}
