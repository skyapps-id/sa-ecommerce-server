package migration

// RegisterAll registers every migration in order; append new ones at the end.
func RegisterAll(m *Migrator) {
	m.Register(categoriesMigration())
	m.Register(productsMigration())
	m.Register(translationsMigration())
	m.Register(authMigration())
	m.Register(regionsMigration())
	m.Register(cartsMigration())
	m.Register(bannersMigration())
	m.Register(ordersMigration())
	m.Register(storeSettingsMigration())
	m.Register(shipmentsMigration())
	m.Register(flashSalesMigration())
	m.Register(inventoryMigration())
	m.Register(countersMigration())
	m.Register(purchasingMigration())
	m.Register(variantBarcodeMigration())
	m.Register(financeMigration())
	m.Register(reportIndexesMigration())
	m.Register(reportTableIndexesMigration())
	m.Register(stockValuesMigration())
	m.Register(dropStockValuesMigration())
}
