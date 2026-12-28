package response

import (
	"net/http"
	"strconv"

	"github.com/labstack/echo/v4"
)

func OK(c echo.Context, data any) error {
	return c.JSON(http.StatusOK, SuccessResponse{Data: data})
}

func Created(c echo.Context, data any) error {
	return c.JSON(http.StatusCreated, SuccessResponse{Data: data})
}

func OKMessage(c echo.Context, message string) error {
	return c.JSON(http.StatusOK, SuccessResponse{Data: MessageData{Message: message}})
}

// ParsePagination reads ?page= (default 1) and ?limit= (default 20, max 100).
func ParsePagination(c echo.Context) (page, limit int) {
	page = 1
	if v := c.QueryParam("page"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			page = n
		}
	}

	limit = 20
	if v := c.QueryParam("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}

	return page, limit
}

// HasMorePaginationMeta has no total count: repositories fetch limit+1 rows instead.
type HasMorePaginationMeta struct {
	Page    int  `json:"page"`
	Limit   int  `json:"limit"`
	HasMore bool `json:"has_more"`
}

func NewHasMorePaginationMeta(page, limit int, hasMore bool) HasMorePaginationMeta {
	return HasMorePaginationMeta{Page: page, Limit: limit, HasMore: hasMore}
}
