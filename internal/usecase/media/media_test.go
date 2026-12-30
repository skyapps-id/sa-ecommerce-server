package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"sa-ecommerce/server/internal/pkg/apperror"
)

type fakeStorage struct{ keys []string }

func (f *fakeStorage) Put(_ context.Context, key, _ string, _ []byte) (string, error) {
	f.keys = append(f.keys, key)
	return "https://cdn.test/" + key, nil
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func jpegBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// hugePNG is a small file whose header claims a 50000 x 50000 canvas.
func hugePNG(t *testing.T) []byte {
	data := pngBytes(t)
	binary.BigEndian.PutUint32(data[16:], 50000)
	binary.BigEndian.PutUint32(data[20:], 50000)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	return data
}

func TestUploadImageAccepts(t *testing.T) {
	webpData, err := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{"png": pngBytes(t), "jpg": jpegBytes(t), "webp": webpData}
	for ext, data := range cases {
		store := &fakeStorage{}
		url, err := NewUsecase(store).UploadImage(context.Background(), data)
		if err != nil {
			t.Errorf("%s: %v", ext, err)
			continue
		}
		if !strings.HasPrefix(store.keys[0], "products/") || !strings.HasSuffix(url, "."+ext) {
			t.Errorf("%s: key %q url %q", ext, store.keys[0], url)
		}
	}
}

func TestUploadImageRejects(t *testing.T) {
	script := "<script>alert(1)</script>"
	valid := pngBytes(t)
	cases := map[string][]byte{
		"empty":              nil,
		"html":               []byte("<html>" + script + "</html>"),
		"svg":                []byte(`<svg xmlns="http://www.w3.org/2000/svg">` + script + `</svg>`),
		"pdf":                []byte("%PDF-1.7\n"),
		"program":            []byte("MZ\x90\x00\x03"),
		"gif":                []byte("GIF89a\x01\x00\x01\x00"),
		"png signature only": []byte("\x89PNG\r\n\x1a\n" + script),
		"jpeg start only":    []byte("\xff\xd8\xff\xe0" + script),
		"webp header only":   []byte("RIFF\x20\x00\x00\x00WEBPVP8 " + script),
		"cut short":          valid[:len(valid)-20],
		"huge canvas":        hugePNG(t),
		"too large":          append(append([]byte{}, valid...), make([]byte, MaxImageBytes)...),
	}
	for label, data := range cases {
		store := &fakeStorage{}
		_, err := NewUsecase(store).UploadImage(context.Background(), data)
		var appErr *apperror.AppError
		if !errors.As(err, &appErr) || appErr.BizCode != apperror.ImageInvalid {
			t.Errorf("%s: error = %v, want IMAGE_INVALID", label, err)
		}
		if len(store.keys) != 0 {
			t.Errorf("%s: stored although rejected", label)
		}
	}
}
