package container

import (
	"fmt"
	"strconv"

	"gorm.io/gorm"

	"sa-ecommerce/server/internal/config"
	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/gateway/marketplace/shopee"
	"sa-ecommerce/server/internal/gateway/marketplace/simulator"
	"sa-ecommerce/server/internal/ports/marketplace"
	repomarketplace "sa-ecommerce/server/internal/repository/marketplace"
	usecasemarketplace "sa-ecommerce/server/internal/usecase/marketplace"
)

// marketplaces wires the shops on a marketplace (RFC 0031). The simulator is
// nil outside local development.
func marketplaces(cfg *config.Config, db *gorm.DB, d usecasemarketplace.Deps) (*usecasemarketplace.Usecase, *simulator.Simulator, error) {
	repo := repomarketplace.NewRepository(db)
	var sim *simulator.Simulator
	if !cfg.CookieSecure {
		sim = simulator.New(d.Settings, repo.SampleProducts, cfg.PublicURL, usecasemarketplace.PushPath)
	}
	d.Repo = repo
	d.Connector = func(k marketplace.Keys) (marketplace.Client, error) {
		if k.Mode == entity.MarketSimulator {
			if sim == nil {
				return nil, fmt.Errorf("the simulator is for development only")
			}
			return shopee.New(sim.Config()), nil
		}
		id, err := strconv.ParseInt(k.PartnerID, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("partner id: %w", err)
		}
		host, auth := shopee.Hosts(k.Mode == entity.MarketProduction)
		return shopee.New(shopee.Config{PartnerID: id, PartnerKey: k.PartnerKey, PushKey: k.PushKey, Host: host, AuthURL: auth}), nil
	}
	uc, err := usecasemarketplace.NewUsecase(d, usecasemarketplace.Config{Secret: cfg.SettingsSecret, PublicURL: cfg.PublicURL, Simulator: sim != nil})
	return uc, sim, err
}
