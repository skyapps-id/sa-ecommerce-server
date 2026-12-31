package container

import (
	"context"
	"regexp"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/gateway/storage/s3"
	"sa-ecommerce/server/internal/ports/repository"
	usecaseprovider "sa-ecommerce/server/internal/usecase/provider"
)

// Parts of an endpoint's host name: anything else could lead to another host.
var (
	regionForm    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	r2AccountForm = regexp.MustCompile(`^[0-9a-f]{32}(\.(eu|fedramp))?$`)
)

// fileStores lists the object storage the server can use (RFC 0026). All of
// them speak the S3 API; they differ in their address and what it is made of.
func fileStores(cfg *config.Config, settings repository.SettingsRepository) (*usecaseprovider.Usecase, error) {
	region := func(def string) entity.ProviderField {
		return entity.ProviderField{Key: "region", Required: true, Default: def}
	}
	inRegion := func(before, after string) func(map[string]string) (string, string, error) {
		return func(f map[string]string) (string, string, error) {
			if !regionForm.MatchString(f["region"]) {
				return "", "", &entity.ProviderFieldError{Key: "region", Reason: entity.ReasonFormat}
			}
			return before + f["region"] + after, f["region"], nil
		}
	}
	list := []usecaseprovider.Adapter{
		fileStore(cfg, "s3", "Amazon S3", inRegion("https://s3.", ".amazonaws.com"), region("ap-southeast-3")),
		fileStore(cfg, "gcs", "Google Cloud Storage", func(map[string]string) (string, string, error) {
			return "https://storage.googleapis.com", "auto", nil
		}),
		fileStore(cfg, "wasabi", "Wasabi", inRegion("https://s3.", ".wasabisys.com"), region("ap-southeast-1")),
		fileStore(cfg, "r2", "Cloudflare R2", func(f map[string]string) (string, string, error) {
			if !r2AccountForm.MatchString(f["account_id"]) {
				return "", "", &entity.ProviderFieldError{Key: "account_id", Reason: entity.ReasonFormat}
			}
			return "https://" + f["account_id"] + ".r2.cloudflarestorage.com", "auto", nil
		}, entity.ProviderField{Key: "account_id", Required: true, Rebinds: true}),
		fileStore(cfg, "s3compatible", "S3-compatible", func(f map[string]string) (string, string, error) {
			return f["endpoint"], f["region"], nil
		}, entity.ProviderField{Key: "endpoint", Required: true, Rebinds: true}, region("us-east-1")),
	}
	uc, err := usecaseprovider.NewUsecase(settings, usecaseprovider.Config{Secret: cfg.SettingsSecret, Adapters: list, PublicURL: cfg.PublicURL})
	if err != nil {
		return nil, err
	}
	return uc, uc.Load(context.Background())
}

func fileStore(cfg *config.Config, id, name string, at func(map[string]string) (endpoint, region string, err error), own ...entity.ProviderField) usecaseprovider.Adapter {
	return usecaseprovider.Adapter{
		Spec: entity.ProviderSpec{ID: id, Name: name, Kind: entity.ProviderStorage, Groups: entity.StorageUses,
			Fields: append(own,
				entity.ProviderField{Key: "access_key_id", Required: true, Rebinds: true},
				entity.ProviderField{Key: "secret_access_key", Secret: true, Required: true},
				entity.ProviderField{Key: "image_bucket", Required: true},
				entity.ProviderField{Key: "image_url"},
				entity.ProviderField{Key: "backup_bucket", Required: true},
			)},
		Build: func(f map[string]string) (any, error) {
			endpoint, region, err := at(f)
			if err != nil {
				return nil, err
			}
			return build(s3.New(s3.Config{Name: id, Endpoint: endpoint, Region: region, AccessKey: f["access_key_id"],
				SecretKey: f["secret_access_key"], ImageBucket: f["image_bucket"], ImageURL: f["image_url"],
				BackupBucket: f["backup_bucket"], AllowHTTP: !cfg.CookieSecure}))
		},
	}
}
