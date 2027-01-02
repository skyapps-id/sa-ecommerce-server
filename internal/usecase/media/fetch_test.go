package media

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"

	"sa-ecommerce/server/internal/storage/local"
)

func TestFetchImage(t *testing.T) {
	ctx := context.Background()
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write(pngBytes(t))
		case "/moved":
			http.Redirect(w, r, "/ok", http.StatusFound)
		default:
			_, _ = w.Write([]byte("<html>"))
		}
	}))
	t.Cleanup(srv.Close)
	u := NewUsecase(local.New(t.TempDir()), "https://cdn.test/", places{}, nil, true)
	if _, err := u.FetchImage(ctx, srv.URL+"/ok"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/moved", "/page"} {
		if _, err := u.FetchImage(ctx, srv.URL+path); err == nil {
			t.Error(path, " passed")
		}
	}
	// One of its own needs no network.
	own, err := u.UploadImage(ctx, pngBytes(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.FetchImage(ctx, own); err != nil {
		t.Fatal(err)
	}

	// On the internet: https only, and nothing on the server's own network.
	hits = 0
	u = NewUsecase(local.New(t.TempDir()), "https://cdn.test/", places{}, nil, false)
	tls := httptest.NewTLSServer(srv.Config.Handler)
	t.Cleanup(tls.Close)
	u.web.Transport.(*http.Transport).TLSClientConfig = tls.Client().Transport.(*http.Transport).TLSClientConfig
	for _, link := range []string{srv.URL + "/ok", tls.URL + "/ok", "file:///etc/passwd"} {
		if _, err := u.FetchImage(ctx, link); err == nil {
			t.Error(link, " passed")
		}
	}
	if hits > 0 {
		t.Error("reached the private network")
	}
}

func TestPlainImage(t *testing.T) {
	webp, _ := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	data, kind, err := PlainImage(webp)
	if err != nil || kind != "image/jpeg" || http.DetectContentType(data) != kind {
		t.Fatal(kind, err)
	}
	if _, kind, _ := PlainImage(pngBytes(t)); kind != "image/png" {
		t.Fatal(kind)
	}
}
