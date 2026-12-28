package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/ports/usecase"
)

func TestCheckOrigin(t *testing.T) {
	e := echo.New()
	e.Use(ErrorHandler)
	e.Any("/x", func(c echo.Context) error { return c.NoContent(http.StatusNoContent) },
		CheckOrigin([]string{"http://admin.local"}))

	cases := []struct {
		method, origin string
		want           int
	}{
		{http.MethodPost, "http://admin.local", http.StatusNoContent},
		{http.MethodPost, "http://evil.example", http.StatusForbidden},
		{http.MethodDelete, "http://shop.local", http.StatusForbidden},
		{http.MethodPost, "", http.StatusNoContent},
		{http.MethodGet, "http://evil.example", http.StatusNoContent},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, "/x", nil)
		if c.origin != "" {
			req.Header.Set(echo.HeaderOrigin, c.origin)
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s from %q = %d, want %d", c.method, c.origin, rec.Code, c.want)
		}
	}
}

func TestBearerToken(t *testing.T) {
	e := echo.New()
	for header, want := range map[string]string{
		"Bearer abc":   "abc",
		"bearer  abc ": "abc",
		"Basic abc":    "",
		"Bearer":       "",
		"":             "",
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(echo.HeaderAuthorization, header)
		if got := BearerToken(e.NewContext(req, httptest.NewRecorder())); got != want {
			t.Errorf("BearerToken(%q) = %q, want %q", header, got, want)
		}
	}
}

// customerAuth accepts only the token "good".
type customerAuth struct{ usecase.AuthUsecase }

func (customerAuth) CustomerAuthenticate(_ context.Context, token string) (*entity.Authenticated[entity.Customer], error) {
	if token != "good" {
		return nil, apperror.New(apperror.Unauthorized, "sign in required")
	}
	return &entity.Authenticated[entity.Customer]{Subject: &entity.Customer{ID: "c1"}}, nil
}

func TestOptionalCustomer(t *testing.T) {
	e := echo.New()
	e.Use(ErrorHandler)
	e.GET("/x", func(c echo.Context) error {
		if a := CustomerFrom(c); a != nil {
			return c.String(http.StatusOK, a.Subject.ID)
		}
		return c.String(http.StatusOK, "guest")
	}, OptionalCustomer(customerAuth{}))

	for header, want := range map[string]struct {
		code int
		body string
	}{
		"":            {http.StatusOK, "guest"},
		"Bearer good": {http.StatusOK, "c1"},
		"Bearer old":  {http.StatusUnauthorized, ""},
	} {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		if header != "" {
			req.Header.Set(echo.HeaderAuthorization, header)
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != want.code || (want.body != "" && rec.Body.String() != want.body) {
			t.Errorf("%q = %d %q, want %d %q", header, rec.Code, rec.Body.String(), want.code, want.body)
		}
	}
}
