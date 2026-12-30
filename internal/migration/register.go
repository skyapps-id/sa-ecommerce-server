package migration

// RegisterAll registers every migration in order; append new ones at the end.
func RegisterAll(m *Migrator) {
	m.Register(categoriesMigration())
	m.Register(unitsMigration())
	m.Register(productsMigration())
	m.Register(authMigration())
	m.Register(regionsMigration())
	m.Register(cartsMigration())
	m.Register(bannersMigration())
	m.Register(storeSettingsMigration())
	m.Register(flashSalesMigration())
	m.Register(documentNumbersMigration())
	m.Register(inventoryMigration())
	m.Register(stockDocumentsMigration())
	m.Register(financeMigration())
	m.Register(ordersMigration())
	m.Register(purchasingMigration())
	m.Register(countersMigration())
	m.Register(loyaltyMigration())
	m.Register(paymentCodesMigration())
	m.Register(orderCancelRequestsMigration())
	m.Register(invoicesMigration())
	m.Register(productSnapshotsMigration())
	m.Register(specsMigration())
	m.Register(productReviewsMigration())
	m.Register(productsCategoryIndexMigration())
}
