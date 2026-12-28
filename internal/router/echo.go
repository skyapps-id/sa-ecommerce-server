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
	"sa-ecommerce/server/internal/middleware"
)

// @title SA E-commerce API
// @version 1.0
// @description SA E-commerce server API (storefront & admin).
// @BasePath /
func NewWithEcho(cfg *config.Config, ctn *container.Container) *echo.Echo {
	healthH := handlerhealth.NewHealthHandler()
	categoryH := handlercategory.NewCategoryHandler(ctn.CategoryUsecase)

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

	v1 := e.Group("/v1")

	// Catalog
	// TODO: protect writes with admin auth once the auth module lands.
	categories := v1.Group("/categories")
	categories.GET("", categoryH.List)
	categories.GET("/:id", categoryH.Get)
	categories.POST("", categoryH.Create)
	categories.PUT("/:id", categoryH.Update)
	categories.DELETE("/:id", categoryH.Delete)

	return e
}
