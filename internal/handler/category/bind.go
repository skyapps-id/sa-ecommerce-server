package category

import (
	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/pkg/request"
)

func bindCategory(c echo.Context, id string) (entity.Category, error) {
	var req model.CategoryRequest
	if err := request.Bind(c, &req); err != nil {
		return entity.Category{}, err
	}
	active := true
	if req.IsActive != nil {
		active = *req.IsActive
	}
	return entity.Category{ID: id, ParentID: req.ParentID, Name: req.Name, Slug: req.Slug,
		IsActive: active, SortOrder: req.SortOrder, Translations: req.TranslationsEntity(), Specs: req.SpecsEntity()}, nil
}
