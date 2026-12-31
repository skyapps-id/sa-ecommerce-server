package container_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"sa-ecommerce/server/internal/container"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/utils"
)

// TestObjectStorage needs a server that speaks S3 next to the database.
func TestObjectStorage(t *testing.T) {
	endpoint := os.Getenv("TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("TEST_S3_ENDPOINT is not set")
	}
	k := openKeeper(t)
	k.cfg.SettingsSecret = strings.Repeat("s", 32)
	k.cfg.Upload.PublicURL = "http://toko.test/uploads"
	var err error
	k.c, err = container.New(k.cfg, k.db)
	k.must(err)

	s3, err := minio.New(strings.TrimPrefix(endpoint, "http://"), &minio.Options{Region: "us-east-1",
		Creds: credentials.NewStaticV4(os.Getenv("TEST_S3_KEY"), os.Getenv("TEST_S3_SECRET"), "")})
	k.must(err)
	id := strings.ReplaceAll(utils.NewID(), "-", "")
	images, backups := "img-"+id, "bak-"+id
	for _, b := range []string{images, backups} {
		k.must(s3.MakeBucket(ctx, b, minio.MakeBucketOptions{}))
		t.Cleanup(func() {
			_ = s3.RemoveBucketWithOptions(context.Background(), b, minio.RemoveBucketOptions{ForceDelete: true})
		})
	}
	names := func(bucket string) string {
		var out []string
		for o := range s3.ListObjects(ctx, bucket, minio.ListObjectsOptions{Recursive: true}) {
			k.must(o.Err)
			out = append(out, o.Key)
		}
		return strings.Join(out, " ")
	}

	// An image from before, and everything that links to it.
	var pic bytes.Buffer
	k.must(png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 4, 4))))
	old, err := k.c.MediaUsecase.UploadImage(ctx, pic.Bytes())
	k.must(err)
	key := strings.TrimPrefix(old, k.cfg.Upload.PublicURL+"/")
	if _, err := os.Stat(filepath.Join(k.cfg.Upload.Dir, key)); err != nil {
		t.Fatalf("not on disk: %v", err)
	}
	k.exec("UPDATE order_items SET image_url = ?", old)
	k.exec("UPDATE product_snapshots SET content = jsonb_set(content, '{images}', jsonb_build_array(jsonb_build_object('url', ?::text)))", old)
	k.exec("UPDATE store_settings SET value = value || jsonb_build_object('logo_url', ?::text) WHERE key = 'store'", old)
	// One product has the snapshot of after the move already.
	cdn := endpoint + "/" + images
	k.exec(`INSERT INTO product_snapshots (id, product_id, content) SELECT gen_random_uuid(), product_id, replace(content::text, ?, ?)::jsonb
		FROM product_snapshots LIMIT 1`, k.cfg.Upload.PublicURL, cdn)
	snapshots := k.count("SELECT count(*) FROM product_snapshots")
	bought := k.count("SELECT count(*) FROM order_item_snapshots")

	uc := k.c.StorageUsecase
	in := entity.ProviderInput{Values: map[string]string{"endpoint": endpoint, "region": "us-east-1", "access_key_id": os.Getenv("TEST_S3_KEY"),
		"image_bucket": images, "backup_bucket": backups}, Secrets: map[string]string{"secret_access_key": "salah"}}
	if err := uc.Save(ctx, "s3compatible", in); codeOf(err) != apperror.StorageRefused {
		t.Fatalf("saved a wrong secret: %v", err)
	}
	if err := uc.SaveStorageRoutes(ctx, entity.StorageRoutes{Images: "s3compatible"}); codeOf(err) != apperror.ValidationFailed {
		t.Fatalf("routed to nothing: %v", err)
	}
	in.Secrets["secret_access_key"] = os.Getenv("TEST_S3_SECRET")
	k.must(uc.Save(ctx, "s3compatible", in))
	if s := k.text("SELECT value::text FROM store_settings WHERE key = 'provider:s3compatible'"); strings.Contains(s, os.Getenv("TEST_S3_SECRET")) {
		t.Error("the secret is not encrypted")
	}
	for _, p := range k.c.ProviderUsecase.States() {
		if p.Spec.Kind == entity.ProviderStorage {
			t.Error("storage is among the providers others may change")
		}
	}
	k.must(uc.SaveStorageRoutes(ctx, entity.StorageRoutes{Images: "s3compatible", Backups: "s3compatible"}))
	if err := uc.Disconnect(ctx, "s3compatible"); codeOf(err) != apperror.ProviderInUse {
		t.Errorf("disconnected while in use: %v", err)
	}
	if err := uc.Save(ctx, "s3compatible", entity.ProviderInput{Values: map[string]string{"backup_bucket": ""}}); codeOf(err) != apperror.ValidationFailed {
		t.Errorf("took the bucket away from the backups: %v", err)
	}

	// Without a public address the links stay, and this server passes the
	// images on.
	fresh, err := k.c.MediaUsecase.UploadImage(ctx, pic.Bytes())
	k.must(err)
	freshKey := strings.TrimPrefix(fresh, k.cfg.Upload.PublicURL+"/")
	if names(images) != freshKey {
		t.Errorf("bucket has %q, want %q", names(images), freshKey)
	}
	body, _, size, err := k.c.MediaUsecase.OpenImage(ctx, freshKey)
	k.must(err)
	_ = body.Close()
	if size != int64(pic.Len()) {
		t.Errorf("%d bytes, want %d", size, pic.Len())
	}

	// With one, they are moved and the links with them.
	k.must(s3.SetBucketPolicy(ctx, images, `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":"*",
		"Action":["s3:GetObject"],"Resource":["arn:aws:s3:::`+images+`/*"]}]}`))
	k.must(uc.Save(ctx, "s3compatible", entity.ProviderInput{Values: map[string]string{"image_url": cdn}}))
	_, err = k.c.MaintenanceUsecase.StartMoveImages(ctx, k.by)
	k.must(err)
	j := k.wait()
	if j.Status != entity.DataJobDone || j.Images != (entity.ImageMove{Total: 1, Done: 1}) {
		t.Fatalf("job = %+v", j)
	}
	if !strings.Contains(names(images), key) {
		t.Errorf("bucket has %q", names(images))
	}
	for _, q := range []string{"order_items WHERE image_url", "product_snapshots WHERE content::text", "store_settings WHERE value::text"} {
		if n := k.count("SELECT count(*) FROM " + q + " LIKE '%toko.test/uploads/products/%'"); n != 0 {
			t.Errorf("%d old links in %s", n, q)
		}
		if n := k.count("SELECT count(*) FROM " + q + " LIKE '%" + cdn + "/" + key + "%'"); n == 0 {
			t.Errorf("no new links in %s", q)
		}
	}
	if a, b := k.count("SELECT count(*) FROM product_snapshots"), k.count("SELECT count(*) FROM order_item_snapshots"); a != snapshots-1 || b != bought {
		t.Errorf("%d snapshots of %d products, want %d of %d", b, a, bought, snapshots-1)
	}

	// Every backup gets a copy; one deleted here goes there too.
	k.c.MaintenanceUsecase.RunDaily(ctx)
	list, err := k.c.MaintenanceUsecase.Backups(ctx)
	k.must(err)
	if c := k.c.MaintenanceUsecase.Copies(); c.Failed || c.Running || !c.Names[list[0].Name] || names(backups) != "backups/"+list[0].Name {
		t.Errorf("copies = %+v, bucket has %q", c, names(backups))
	}
	k.must(k.c.MaintenanceUsecase.DeleteBackup(ctx, list[0].Name))
	if got := names(backups); got != "" {
		t.Errorf("bucket still has %q", got)
	}

	// The backup before a wipe gets out before the keys are gone.
	if j = k.purge(entity.PurgeOptions{Scope: entity.PurgeAll}); j.Status != entity.DataJobDone {
		t.Fatalf("job = %+v", j)
	}
	if got := names(backups); got != "backups/"+j.Backup {
		t.Errorf("bucket has %q, want %s", got, j.Backup)
	}
	if uc.StorageRoutes() != (entity.StorageRoutes{}) {
		t.Errorf("routes = %+v after a wipe", uc.StorageRoutes())
	}
	if !strings.Contains(names(images), key) {
		t.Error("the images in the bucket are gone")
	}
}
