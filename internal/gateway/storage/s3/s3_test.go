package s3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/minio/minio-go/v7"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/storage"
	"sa-ecommerce/server/internal/utils"
)

func TestFields(t *testing.T) {
	good := Config{Endpoint: "https://s3.test", AccessKey: "a", SecretKey: "b", ImageBucket: "gambar", BackupBucket: "cadangan"}
	if _, err := New(good); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		change      func(*Config)
		key, reason string
	}{
		"plain http":       {func(c *Config) { c.Endpoint = "http://s3.test" }, "endpoint", entity.ReasonURL},
		"endpoint path":    {func(c *Config) { c.Endpoint = "https://s3.test/bucket" }, "endpoint", entity.ReasonURL},
		"no scheme":        {func(c *Config) { c.Endpoint = "s3.test" }, "endpoint", entity.ReasonURL},
		"image url query":  {func(c *Config) { c.ImageURL = "https://cdn.test/?a=1" }, "image_url", entity.ReasonURL},
		"image url markup": {func(c *Config) { c.ImageURL = `https://cdn.test/"><b>` }, "image_url", entity.ReasonURL},
		"bucket name":      {func(c *Config) { c.ImageBucket = "a/../b" }, "image_bucket", entity.ReasonBucketName},
		"no bucket":        {func(c *Config) { c.ImageBucket, c.BackupBucket = "", "" }, "image_bucket", entity.ReasonNoBucket},
		"one for both":     {func(c *Config) { c.BackupBucket = c.ImageBucket }, "backup_bucket", entity.ReasonSameBucket},
	} {
		cfg := good
		c.change(&cfg)
		_, err := New(cfg)
		var f *entity.ProviderFieldError
		if !errors.As(err, &f) || f.Key != c.key || f.Reason != c.reason {
			t.Errorf("%s: %v", name, err)
		}
	}
	s, _ := New(Config{Endpoint: "https://s3.test", AccessKey: "a", SecretKey: "b", BackupBucket: "cadangan"})
	if s.Images() != nil || s.Backups() == nil {
		t.Error("a bucket left out must be nil")
	}
}

// live is a server that speaks S3, given in TEST_S3_ENDPOINT, TEST_S3_KEY and
// TEST_S3_SECRET.
func live(t *testing.T) Config {
	t.Helper()
	cfg := Config{Name: "s3compatible", Endpoint: os.Getenv("TEST_S3_ENDPOINT"), Region: "us-east-1", AccessKey: os.Getenv("TEST_S3_KEY"),
		SecretKey: os.Getenv("TEST_S3_SECRET"), AllowHTTP: true}
	if cfg.Endpoint == "" {
		t.Skip("TEST_S3_ENDPOINT is not set")
	}
	id := strings.ReplaceAll(utils.NewID(), "-", "")
	cfg.ImageBucket, cfg.BackupBucket = "img-"+id, "bak-"+id
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{cfg.ImageBucket, cfg.BackupBucket} {
		if err := s.client.MakeBucket(t.Context(), b, minio.MakeBucketOptions{}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = s.client.RemoveBucketWithOptions(context.Background(), b, minio.RemoveBucketOptions{ForceDelete: true})
		})
	}
	return cfg
}

func TestBucket(t *testing.T) {
	cfg := live(t)
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, b := t.Context(), s.Backups()
	// More than one part, so it goes up in pieces.
	big := bytes.Repeat([]byte("0123456789abcdef"), (partSize+(1<<20))/16)
	for key, data := range map[string][]byte{"backups/besar.bin": big, "backups/a b+c.txt": []byte("kecil"), "lain/x": []byte("x")} {
		if err := b.Put(ctx, key, "text/plain", int64(len(data)), bytes.NewReader(data)); err != nil {
			t.Fatalf("put %s: %v", key, err)
		}
		r, size, err := b.Get(ctx, key)
		if err != nil {
			t.Fatalf("get %s: %v", key, err)
		}
		got, err := io.ReadAll(r)
		_ = r.Close()
		if err != nil || size != int64(len(data)) || !bytes.Equal(got, data) {
			t.Errorf("%s came back as %d of %d bytes, %v", key, len(got), len(data), err)
		}
	}
	list, err := b.List(ctx, "backups/")
	if err != nil || len(list) != 2 {
		t.Errorf("list = %+v, %v", list, err)
	}
	for range 2 {
		if err := b.Delete(ctx, "backups/besar.bin"); err != nil {
			t.Errorf("delete: %v", err)
		}
	}
	if _, _, err := b.Get(ctx, "backups/besar.bin"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("get what is gone: %v", err)
	}
}

func TestPing(t *testing.T) {
	cfg := live(t)
	ping := func(change func(*Config)) string {
		c := cfg
		change(&c)
		s, err := New(c)
		if err != nil {
			t.Fatal(err)
		}
		err = s.Ping(t.Context())
		if err == nil {
			return "ok"
		}
		var no interface{ KeysRefused() string }
		if !errors.As(err, &no) {
			return "no answer"
		}
		return no.KeysRefused()
	}
	// What a visitor would get at the public address.
	s, _ := New(cfg)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _, err := s.Images().Get(r.Context(), strings.TrimPrefix(r.URL.Path, "/"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer body.Close()
		_, _ = io.Copy(w, body)
	}))
	defer cdn.Close()
	for name, c := range map[string]struct {
		change func(*Config)
		want   string
	}{
		"good":          {func(*Config) {}, "ok"},
		"public":        {func(c *Config) { c.ImageURL = cdn.URL }, "ok"},
		"wrong address": {func(c *Config) { c.ImageURL = cdn.URL + "/lain" }, "IMAGE_URL 404"},
		"private":       {func(c *Config) { c.ImageURL = c.Endpoint + "/" + c.ImageBucket }, "IMAGE_URL 403"},
		"no bucket":     {func(c *Config) { c.ImageBucket = "tidak-ada" }, "NoSuchBucket tidak-ada"},
		"wrong secret":  {func(c *Config) { c.SecretKey = "salah" }, "SignatureDoesNotMatch " + cfg.ImageBucket},
		"nobody there":  {func(c *Config) { c.Endpoint = "http://127.0.0.1:1" }, "no answer"},
	} {
		if got := ping(c.change); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if err := s.client.SetBucketPolicy(t.Context(), cfg.BackupBucket, fmt.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow",
		"Principal":"*","Action":["s3:GetObject"],"Resource":["arn:aws:s3:::%s/*"]}]}`, cfg.BackupBucket)); err != nil {
		t.Fatal(err)
	}
	if got := ping(func(*Config) {}); got != "BACKUP_PUBLIC "+cfg.BackupBucket {
		t.Errorf("public backups: %q", got)
	}
	left, err := s.Images().List(t.Context(), "")
	if err != nil || len(left) > 0 {
		t.Errorf("left behind: %v, %v", left, err)
	}
}
