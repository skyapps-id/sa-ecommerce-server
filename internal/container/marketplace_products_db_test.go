package container_test

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
)

func (m *market) listing(sku string) entity.MarketplaceListing {
	m.t.Helper()
	l, err := m.c.MarketplaceUsecase.Listings(ctx, entity.MarketplaceListingFilter{Search: sku})
	if err != nil || len(l.Items) != 1 {
		m.t.Fatal(sku, l, err)
	}
	return l.Items[0]
}

func (m *market) category() (id string) {
	m.get(&id, "SELECT category_id FROM products LIMIT 1")
	return id
}

func (m *market) pushStock() {
	m.t.Helper()
	if _, err := m.c.MarketplaceUsecase.SaveShop(ctx, m.conn.ID, entity.MarketplaceShopInput{WarehouseID: m.online,
		CashAccountID: m.conn.CashAccountID, PushStock: true}); err != nil {
		m.t.Fatal(err)
	}
}

func TestMarketplaceImport(t *testing.T) {
	m := openMarket(t)
	uc := m.c.MarketplaceUsecase
	m.pushStock()
	const sku = "SHP-TOTE-KREM-L"
	no := m.buy(sku, 2, 0)
	if o := m.order(no); o.Hold != entity.HoldUnmapped {
		t.Fatalf("%+v", o)
	}
	l := m.listing(sku)
	if _, err := uc.Import(ctx, m.admin, l.ID, ""); code(err) != apperror.ValidationFailed {
		t.Fatal(err)
	}
	out, err := uc.Import(ctx, m.admin, l.ID, m.category())
	if err != nil || !out.Created || out.ImagesFailed != 0 {
		t.Fatalf("%+v, %v", out, err)
	}
	p, err := m.c.ProductUsecase.Get(ctx, out.ProductID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != entity.ProductDraft || len(p.Variants) != 4 || strings.Join(p.OptionNames, ",") != "Warna,Ukuran" || len(p.Images) != 2 ||
		!strings.Contains(p.Images[0].URL, "/uploads/products/") || !strings.Contains(p.Description, "saku dalam") || p.ShopLinks["shopee"] != "" {
		t.Fatalf("%+v", p)
	}
	for _, v := range p.Variants {
		if v.SKU == sku && (v.Price.String() != "75000" || v.WeightGram != 350 || v.Options["Warna"] != "Krem" || v.Options["Ukuran"] != "L") {
			t.Fatalf("%+v", v)
		}
	}
	if l = m.listing(sku); l.VariantID == nil || l.ProductID != p.ID {
		t.Fatalf("%+v", l)
	}
	// Nobody counted it here yet, so Shopee keeps the number it has.
	m.work()
	if _, _, n := m.listed(sku); n != 10 {
		t.Fatal("stock there was overwritten: ", n)
	}
	// The order goes on: it now waits for stock instead.
	if o := m.order(no); o.Hold != entity.HoldStock {
		t.Fatalf("%+v", o)
	}
	// Again, it is the same product.
	if again, err := uc.Import(ctx, m.admin, l.ID, m.category()); err != nil || again.Created || again.ProductID != p.ID {
		t.Fatalf("%+v, %v", again, err)
	}
	if _, err := uc.SyncShop(ctx, m.conn.ID); err != nil {
		t.Fatal(err)
	}
	m.work()
	if l = m.listing(sku); l.VariantID == nil {
		t.Fatal("the mapping was lost")
	}
}

func TestMarketplaceImportPartlyMapped(t *testing.T) {
	m := openMarket(t)
	uc := m.c.MarketplaceUsecase
	if _, err := uc.MapListing(ctx, m.listing("SHP-TOTE-HITAM-S").ID, &m.variants[0], false); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Import(ctx, m.admin, m.listing("SHP-TOTE-HITAM-L").ID, m.category()); code(err) != apperror.MarketplacePartlyMapped {
		t.Fatal(err)
	}
}

func TestMarketplacePublish(t *testing.T) {
	m := openMarket(t)
	uc := m.c.MarketplaceUsecase
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	photo, err := m.c.MediaUsecase.UploadImage(ctx, pic.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	make := func(name string, photos ...entity.ProductImage) *entity.Product {
		t.Helper()
		v := func(size string, price int64) entity.ProductVariant {
			return entity.ProductVariant{SKU: name + "-" + size, Price: decimal.NewFromInt(price), WeightGram: 200, IsActive: true, Options: map[string]string{"Ukuran": size}}
		}
		p, err := m.c.ProductUsecase.Create(ctx, m.admin, entity.Product{Name: "Kaos " + name, Description: "Kaos katun yang adem dipakai seharian.",
			CategoryID: m.category(), Status: entity.ProductDraft, OptionNames: []string{"Ukuran"}, Images: photos,
			Variants: []entity.ProductVariant{v("S", 50000), v("L", 55050)}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := make("BARU", entity.ProductImage{URL: photo})
	shop := m.conn.ID

	if d, err := uc.Draft(ctx, shop, make("POLOS").ID); err != nil || len(d.Problems) != 1 || d.Problems[0] != entity.MarketProblemImage {
		t.Fatalf("%+v, %v", d, err)
	}
	d, err := uc.Draft(ctx, shop, p.ID)
	if err != nil || len(d.Problems) != 0 || d.Settings != nil || len(d.Suggestions) != 1 || d.Suggestions[0].Path != "Fashion › Kaos" {
		t.Fatalf("%+v, %v", d, err)
	}
	form, err := uc.CategoryForm(ctx, shop, d.Suggestions[0].ID)
	if err != nil || len(form.Attributes) != 3 || form.Attributes[0].Name != "Bahan" || len(form.Channels) != 2 {
		t.Fatalf("%+v, %v", form, err)
	}
	brands, err := uc.Brands(ctx, shop, "101", "jaya")
	if err != nil || len(brands) != 1 {
		t.Fatal(brands, err)
	}

	in := entity.MarketplacePublishInput{ProductID: p.ID, Active: true, MarketplacePublishSettings: entity.MarketplacePublishSettings{
		Category: d.Suggestions[0], Brand: brands[0], ChannelIDs: []string{"8003"}, MarkupPercent: 10}}
	if _, err := uc.Publish(ctx, shop, in); code(err) != apperror.ValidationFailed {
		t.Fatal("a required attribute is missing: ", err)
	}
	in.Attributes = []entity.MarketplaceAttributeChoice{{ID: "2", Values: []entity.MarketplaceChosenValue{{ID: "21"}}}}
	out, err := uc.Publish(ctx, shop, in)
	if err != nil || !out.Active || out.ItemID == "" || out.URL != "" {
		t.Fatalf("%+v, %v", out, err)
	}
	items, _, err := m.sim.View(ctx)
	if err != nil {
		t.Fatal(err)
	}
	it := items[len(items)-1]
	if it.Name != p.Name || it.Unlisted || len(it.Models) != 2 || len(it.Images) != 1 || it.Models[0].Price != 55000 || it.Models[1].Price != 60600 {
		t.Fatalf("%+v", it)
	}
	if l := m.listing("BARU-S"); l.VariantID == nil || l.ProductID != p.ID {
		t.Fatalf("%+v", l)
	}
	if _, err := uc.Publish(ctx, shop, in); code(err) != apperror.MarketplaceListed {
		t.Fatal(err)
	}
	// What was chosen is there for the next one.
	q := make("LAIN", entity.ProductImage{URL: photo})
	if d, err = uc.Draft(ctx, shop, q.ID); err != nil || d.Settings == nil || d.Settings.Brand != brands[0] || d.Settings.MarkupPercent != 10 ||
		d.Settings.Attributes[0].Values[0].Name != "Katun" {
		t.Fatalf("%+v, %v", d, err)
	}
	// Reading the shop's products again keeps it, and an order takes it.
	if _, err := uc.SyncShop(ctx, shop); err != nil {
		t.Fatal(err)
	}
	m.work()
	if l := m.listing("BARU-L"); l.VariantID == nil || l.Status != "active" {
		t.Fatalf("%+v", l)
	}

	// A refusal says why, and leaves nothing.
	m.exec("UPDATE products SET description = 'pendek' WHERE id = ?", q.ID)
	in.ProductID = q.ID
	n := len(items)
	_, err = uc.Publish(ctx, shop, in)
	var refusal *apperror.AppError
	if !errors.As(err, &refusal) || code(err) != apperror.MarketplaceRefused || !strings.Contains(fmt.Sprint(refusal.Details), "description") {
		t.Fatal(err, refusal)
	}
	if items, _, _ = m.sim.View(ctx); len(items) != n {
		t.Fatal("half a product stayed")
	}
}
