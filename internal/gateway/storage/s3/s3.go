// Package s3 talks to object storage with the S3 API: Amazon S3, Google Cloud
// Storage, Wasabi, Cloudflare R2 and others (RFC 0026).
package s3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/storage"
	"sa-ecommerce/server/internal/utils"
)

var _ storage.Remote = (*Store)(nil)

const (
	// partSize splits big files; a failed part is sent again, not the file.
	partSize = 64 << 20
	retries  = 3
	// cacheForever is right for images: a changed one gets another name.
	cacheForever = "public, max-age=31536000, immutable"

	imagePrefix  = "products/"
	backupPrefix = "backups/"
)

type Config struct {
	// Name is the provider's ID.
	Name string
	// Endpoint is a URL without a path.
	Endpoint  string
	Region    string
	AccessKey string
	SecretKey string

	ImageBucket string
	// ImageURL is where the public reads ImageBucket; empty when it cannot.
	ImageURL     string
	BackupBucket string
	// AllowHTTP is for development.
	AllowHTTP bool
}

type Store struct {
	cfg             Config
	client          *minio.Client
	web             *http.Client
	images, backups *bucket
}

var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,220}[a-z0-9]$`)

func field(key, reason string) error { return &entity.ProviderFieldError{Key: key, Reason: reason} }

// address accepts an http(s) URL without a query, and a path only where asked.
func address(s string, allowHTTP, path bool) (*url.URL, bool) {
	u, err := url.Parse(s)
	ok := err == nil && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" &&
		(u.Scheme == "https" || u.Scheme == "http" && allowHTTP) && (path || u.Path == "") && !strings.ContainsAny(s, `"'<>\`)
	return u, ok
}

func New(cfg Config) (*Store, error) {
	cfg.ImageURL = strings.TrimRight(cfg.ImageURL, "/")
	at, ok := address(strings.TrimRight(cfg.Endpoint, "/"), cfg.AllowHTTP, false)
	if !ok {
		return nil, field("endpoint", entity.ReasonURL)
	}
	if cfg.ImageURL != "" {
		if _, ok := address(cfg.ImageURL, cfg.AllowHTTP, true); !ok {
			return nil, field("image_url", entity.ReasonURL)
		}
	}
	for key, name := range map[string]string{"image_bucket": cfg.ImageBucket, "backup_bucket": cfg.BackupBucket} {
		if name != "" && !bucketName.MatchString(name) {
			return nil, field(key, entity.ReasonBucketName)
		}
	}
	switch {
	case cfg.ImageBucket == "" && cfg.BackupBucket == "":
		return nil, field("image_bucket", entity.ReasonNoBucket)
	case cfg.ImageBucket == cfg.BackupBucket:
		// Everyone may read the images.
		return nil, field("backup_bucket", entity.ReasonSameBucket)
	}
	client, err := minio.New(at.Host, &minio.Options{Creds: credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: at.Scheme == "https", Region: cfg.Region, MaxRetries: retries})
	if err != nil {
		return nil, err
	}
	s := &Store{cfg: cfg, client: client, web: &http.Client{Timeout: 10 * time.Second}}
	if cfg.ImageBucket != "" {
		s.images = &bucket{client, cfg.ImageBucket, cacheForever}
	}
	if cfg.BackupBucket != "" {
		s.backups = &bucket{client, cfg.BackupBucket, ""}
	}
	return s, nil
}

func (s *Store) Name() string     { return s.cfg.Name }
func (s *Store) ImageURL() string { return s.cfg.ImageURL }

// A nil *bucket would not be a nil storage.Bucket.
func (s *Store) Images() storage.Bucket {
	if s.images == nil {
		return nil
	}
	return s.images
}

func (s *Store) Backups() storage.Bucket {
	if s.backups == nil {
		return nil
	}
	return s.backups
}

type bucket struct {
	client *minio.Client
	name   string
	cache  string
}

func (b *bucket) Put(ctx context.Context, key, contentType string, size int64, r io.Reader) error {
	// MD5 rather than newer checksums: every provider takes it.
	_, err := b.client.PutObject(ctx, b.name, key, r, size, minio.PutObjectOptions{ContentType: contentType, CacheControl: b.cache,
		PartSize: partSize, SendContentMd5: true})
	return err
}

func (b *bucket) Get(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	o, err := b.client.GetObject(ctx, b.name, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, 0, err
	}
	// GetObject asks nothing yet.
	st, err := o.Stat()
	if err != nil {
		_ = o.Close()
		if minio.ToErrorResponse(err).Code == "NoSuchKey" {
			return nil, 0, storage.ErrNotFound
		}
		return nil, 0, err
	}
	return o, st.Size, nil
}

func (b *bucket) List(ctx context.Context, prefix string) ([]storage.Object, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var out []storage.Object
	for o := range b.client.ListObjects(ctx, b.name, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if o.Err != nil {
			return nil, o.Err
		}
		out = append(out, storage.Object{Key: o.Key, Bytes: o.Size})
	}
	return out, nil
}

func (b *bucket) Delete(ctx context.Context, key string) error {
	return b.client.RemoveObject(ctx, b.name, key, minio.RemoveObjectOptions{})
}

// --- Checking the settings --------------------------------------------------

// refused is a clear no from the provider: a code, and the bucket it is about.
type refused struct{ code, about string }

func (r refused) Error() string       { return "refused: " + r.KeysRefused() }
func (r refused) KeysRefused() string { return strings.TrimSpace(r.code + " " + r.about) }

// refusal tells the provider's no from no answer.
func refusal(err error, bucket string) error {
	var e minio.ErrorResponse
	if errors.As(err, &e) && e.Code != "" && e.StatusCode >= 300 && e.StatusCode < 500 {
		return refused{e.Code, bucket}
	}
	return err
}

// Ping writes, lists, reads and deletes a small file in each bucket, the way
// the server will. It also reads it as a visitor would: images must be there
// for everyone, backups for nobody.
func (s *Store) Ping(ctx context.Context) error {
	if b := s.images; b != nil {
		if err := s.try(ctx, b, imagePrefix, func(key string, data []byte) error {
			if s.cfg.ImageURL == "" {
				return nil
			}
			got, status, err := s.visit(ctx, s.cfg.ImageURL+"/"+key)
			if err != nil {
				return refused{entity.StorageImageURL, ""}
			}
			if status != http.StatusOK || !bytes.Equal(got, data) {
				return refused{entity.StorageImageURL, fmt.Sprint(status)}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if b := s.backups; b != nil {
		return s.try(ctx, b, backupPrefix, func(key string, data []byte) error {
			got, _, err := s.visit(ctx, s.client.EndpointURL().String()+"/"+b.name+"/"+key)
			if err == nil && bytes.Equal(got, data) {
				return refused{entity.StorageBackupPublic, b.name}
			}
			return nil
		})
	}
	return nil
}

func (s *Store) try(ctx context.Context, b *bucket, prefix string, visit func(key string, data []byte) error) error {
	id := utils.NewID()
	key, data := prefix+"check-"+id+".txt", []byte(id)
	if err := b.Put(ctx, key, "text/plain", int64(len(data)), bytes.NewReader(data)); err != nil {
		return refusal(err, b.name)
	}
	err := func() error {
		if _, err := b.List(ctx, key); err != nil {
			return refusal(err, b.name)
		}
		r, _, err := b.Get(ctx, key)
		if err != nil {
			return refusal(err, b.name)
		}
		_ = r.Close()
		return visit(key, data)
	}()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if derr := b.Delete(ctx, key); err == nil && derr != nil {
		err = refusal(derr, b.name)
	}
	return err
}

func (s *Store) visit(ctx context.Context, at string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
	if err != nil {
		return nil, 0, err
	}
	res, err := s.web.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1024))
	return data, res.StatusCode, err
}
