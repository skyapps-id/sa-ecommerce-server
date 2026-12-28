package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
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
