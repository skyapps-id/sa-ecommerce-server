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
	"sa-ecommerce/server/internal/ports/storage"
	"sa-ecommerce/server/internal/storage/local"
)

// place is an account whose buckets are folders.
type place struct {
	name, url string
	images    storage.Bucket
}

func (p place) Name() string            { return p.name }
func (p place) Images() storage.Bucket  { return p.images }
func (p place) ImageURL() string        { return p.url }
func (p place) Backups() storage.Bucket { return nil }

type places struct {
	now storage.Remote
	all []storage.Remote
}

func (p places) Images() storage.Remote  { return p.now }
func (p places) Backups() storage.Remote { return nil }
func (p places) All() []storage.Remote   { return p.all }

func keysIn(t *testing.T, b storage.Bucket) []string {
	t.Helper()
	list, err := b.List(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, o := range list {
		out = append(out, o.Key)
	}
	return out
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
		store := local.New(t.TempDir())
		url, err := NewUsecase(store, "https://cdn.test/", places{}, nil).UploadImage(context.Background(), data)
		if err != nil {
			t.Errorf("%s: %v", ext, err)
			continue
		}
		if key := keysIn(t, store)[0]; !imageKey.MatchString(key) || !strings.HasSuffix(key, "."+ext) || url != "https://cdn.test/"+key {
			t.Errorf("%s: key %q url %q", ext, key, url)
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
		store := local.New(t.TempDir())
		_, err := NewUsecase(store, "https://cdn.test", places{}, nil).UploadImage(context.Background(), data)
		var appErr *apperror.AppError
		if !errors.As(err, &appErr) || appErr.BizCode != apperror.ImageInvalid {
			t.Errorf("%s: error = %v, want IMAGE_INVALID", label, err)
		}
		if len(keysIn(t, store)) != 0 {
			t.Errorf("%s: stored although rejected", label)
		}
	}
}
