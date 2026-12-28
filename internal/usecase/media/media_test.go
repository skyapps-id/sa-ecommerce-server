package media

import (
	"context"
	"errors"
	"strings"
	"testing"

	"sa-ecommerce/server/internal/pkg/apperror"
)

type fakeStorage struct{ keys []string }

func (f *fakeStorage) Put(_ context.Context, key, _ string, _ []byte) (string, error) {
	f.keys = append(f.keys, key)
	return "https://cdn.test/" + key, nil
}

var pngHeader = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

func TestUploadImageAcceptsPNG(t *testing.T) {
	store := &fakeStorage{}
	url, err := NewUsecase(store).UploadImage(context.Background(), pngHeader)
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	if !strings.HasPrefix(store.keys[0], "products/") || !strings.HasSuffix(url, ".png") {
		t.Errorf("key %q url %q", store.keys[0], url)
	}
}

func TestUploadImageRejects(t *testing.T) {
	cases := map[string][]byte{
		"empty":     nil,
		"html":      []byte("<html><script>alert(1)</script></html>"),
		"too large": append(append([]byte{}, pngHeader...), make([]byte, MaxImageBytes)...),
	}
	for label, data := range cases {
		_, err := NewUsecase(&fakeStorage{}).UploadImage(context.Background(), data)
		var appErr *apperror.AppError
		if !errors.As(err, &appErr) || appErr.BizCode != apperror.ImageInvalid {
			t.Errorf("%s: error = %v, want IMAGE_INVALID", label, err)
		}
	}
}
