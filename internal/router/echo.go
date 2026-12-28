package router

import (
	"github.com/labstack/echo/v4"
	echomw "github.com/labstack/echo/v4/middleware"
	echoSwagger "github.com/swaggo/echo-swagger"

	_ "sa-ecommerce/server/docs"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/container"
	handlercategory "sa-ecommerce/server/internal/handler/category"
	handlerhealth "sa-ecommerce/server/internal/handler/health"
	handlermedia "sa-ecommerce/server/internal/handler/media"
	handlerproduct "sa-ecommerce/server/internal/handler/product"
	"sa-ecommerce/server/internal/middleware"
)

// @title SA E-commerce API
// @version 1.0
// @description SA E-commerce server API (storefront & admin).
// @BasePath /
func NewWithEcho(cfg *config.Config, ctn *container.Container) *echo.Echo {
	healthH := handlerhealth.NewHealthHandler()
	categoryH := handlercategory.NewCategoryHandler(ctn.CategoryUsecase)
	productH := handlerproduct.NewProductHandler(ctn.ProductUsecase)
	mediaH := handlermedia.NewMediaHandler(ctn.MediaUsecase)

	e := echo.New()
	e.HideBanner = true
	e.HidePort = true

	if cfg.EnableCORS {
		e.Use(echomw.CORSWithConfig(echomw.CORSConfig{
			AllowOrigins:  cfg.CORSOrigins,
			ExposeHeaders: []string{middleware.TraceIDHeader},
		}))
	}
	// Recover sits inside ErrorHandler so a panic still gets a JSON error body.
	e.Use(middleware.TraceID)
	e.Use(middleware.AccessLog)
	e.Use(middleware.ErrorHandler)
	e.Use(middleware.Recover)

	e.GET("/health", healthH.Check)
	if cfg.EnableSwagger {
		e.GET("/swagger/*", echoSwagger.WrapHandler)
	}

	// Local uploads (development); object storage serves them later.
	e.Static("/uploads", cfg.Upload.Dir)

	v1 := e.Group("/v1")

	// Storefront (public, read only)
	v1.GET("/categories", categoryH.PublicList)
	v1.GET("/categories/slug/:slug", categoryH.GetBySlug)
	v1.GET("/products", productH.PublicList)
	v1.GET("/products/slug/:slug", productH.PublicGetBySlug)

	// Admin
	// TODO: protect with admin auth once the auth module lands (ROADMAP M2).
	admin := v1.Group("/admin")

	categories := admin.Group("/categories")
	categories.GET("", categoryH.List)
	categories.GET("/:id", categoryH.Get)
	categories.POST("", categoryH.Create)
	categories.PUT("/:id", categoryH.Update)
	categories.DELETE("/:id", categoryH.Delete)

	products := admin.Group("/products")
	products.GET("", productH.List)
	products.GET("/:id", productH.Get)
	products.POST("", productH.Create)
	products.PUT("/:id", productH.Update)
	products.DELETE("/:id", productH.Delete)

	admin.POST("/variants/:id/stock-adjustments", productH.AdjustStock)
	admin.POST("/uploads/images", mediaH.UploadImage)

	return e
}
