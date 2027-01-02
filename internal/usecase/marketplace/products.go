package marketplace

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/branch"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/marketplace"
	"sa-ecommerce/server/internal/usecase/media"
)

// Products that go from a shop to the store, and from the store to a shop.

const (
	// What a product of the store holds: see usecase/product.
	maxName        = 150
	maxDescription = 5000
	maxImages      = 10
	maxOptionName  = 30
	maxOption      = 50
	maxSKU         = 64
	// defaultWeight stands in for one the shop did not say.
	defaultWeight = 1000

	// What the platform takes.
	maxShopTiers    = 2
	maxShopModels   = 50
	maxShopImages   = 9
	maxMarkup       = 300
	maxSize         = 500
	maxShopChoices  = 100
	suggestions     = 5
	categoriesShown = 50

	listsTTL = 12 * time.Hour
	// publishTime is how long a product may take to get there, pictures and all.
	publishTime = 4 * time.Minute
)

// --- Lists of the platform ---------------------------------------------------------

type memo struct {
	mu   sync.Mutex
	kept map[string]kept
}

type kept struct {
	at    time.Time
	value any
}

// remember reads a list at most twice a day. Two asking at once both read it.
func remember[T any](m *memo, key string, read func() (T, error)) (T, error) {
	m.mu.Lock()
	k, ok := m.kept[key]
	m.mu.Unlock()
	if ok && clock.Now().Sub(k.at) < listsTTL {
		return k.value.(T), nil
	}
	v, err := read()
	if err != nil {
		return v, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.kept == nil || len(m.kept) > 200 {
		m.kept = map[string]kept{}
	}
	m.kept[key] = kept{clock.Now(), v}
	return v, nil
}

// answer makes an error of the platform one for the dashboard.
func (u *Usecase) answer(ctx context.Context, s *entity.MarketplaceShop, msg string, err error) error {
	if errors.Is(err, marketplace.ErrNotFound) {
		return errNotFound()
	}
	var ae *apperror.AppError
	if errors.As(err, &ae) {
		return err
	}
	return refused(ctx, msg, u.failed(ctx, s, err))
}

// open is access for someone at the dashboard.
func (u *Usecase) open(ctx context.Context, shopID string) (*entity.MarketplaceShop, marketplace.Client, marketplace.Access, error) {
	s, c, a, err := u.access(ctx, shopID)
	var ae *apperror.AppError
	if err != nil && !errors.As(err, &ae) {
		err = refused(ctx, "failed to reach the shop", err)
	}
	return s, c, a, err
}

func (u *Usecase) categories(ctx context.Context, s *entity.MarketplaceShop, c marketplace.Client, a marketplace.Access) ([]entity.MarketplaceCategory, error) {
	return remember(&u.known, "categories:"+s.Mode, func() ([]entity.MarketplaceCategory, error) {
		list, err := c.Categories(ctx, a)
		if err != nil {
			return nil, u.answer(ctx, s, "failed to read categories", err)
		}
		return leaves(list), nil
	})
}

// leaves are the categories that take products, named with those above them.
func leaves(list []marketplace.Category) []entity.MarketplaceCategory {
	by := make(map[string]marketplace.Category, len(list))
	for _, c := range list {
		by[c.ID] = c
	}
	out := []entity.MarketplaceCategory{}
	for _, c := range list {
		if !c.Leaf {
			continue
		}
		path, at := c.Name, c
		for range 10 {
			up, ok := by[at.ParentID]
			if !ok || up.ID == at.ID {
				break
			}
			path, at = up.Name+" › "+path, up
		}
		out = append(out, entity.MarketplaceCategory{ID: c.ID, Path: path})
	}
	slices.SortFunc(out, func(a, b entity.MarketplaceCategory) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// search finds the entries that have every word of q.
func search[T any](list []T, q string, text func(T) string, limit int) []T {
	words := strings.Fields(strings.ToLower(q))
	out := []T{}
	for _, x := range list {
		s := strings.ToLower(text(x))
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(s, w) }) {
			if out = append(out, x); len(out) == limit {
				break
			}
		}
	}
	return out
}

func (u *Usecase) Categories(ctx context.Context, shopID, q string) ([]entity.MarketplaceCategory, error) {
	s, c, a, err := u.open(ctx, shopID)
	if err != nil {
		return nil, err
	}
	list, err := u.categories(ctx, s, c, a)
	if err != nil {
		return nil, err
	}
	return search(list, q, func(x entity.MarketplaceCategory) string { return x.Path }, categoriesShown), nil
}

func (u *Usecase) attributes(ctx context.Context, s *entity.MarketplaceShop, c marketplace.Client, a marketplace.Access, categoryID string) ([]entity.MarketplaceAttribute, error) {
	return remember(&u.known, "attributes:"+s.Mode+":"+categoryID, func() ([]entity.MarketplaceAttribute, error) {
		list, err := c.Attributes(ctx, a, categoryID)
		if err != nil {
			return nil, u.answer(ctx, s, "failed to read attributes", err)
		}
		return list, nil
	})
}

func (u *Usecase) CategoryForm(ctx context.Context, shopID, categoryID string) (*entity.MarketplaceCategoryForm, error) {
	s, c, a, err := u.open(ctx, shopID)
	if err != nil {
		return nil, err
	}
	out := &entity.MarketplaceCategoryForm{}
	if out.Attributes, err = u.attributes(ctx, s, c, a, categoryID); err != nil {
		return nil, err
	}
	// Not remembered: the owner may have switched one on just now.
	if out.Channels, err = c.Channels(ctx, a); err != nil {
		return nil, u.answer(ctx, s, "failed to read couriers", err)
	}
	return out, nil
}

func (u *Usecase) Brands(ctx context.Context, shopID, categoryID, q string) ([]entity.MarketplaceBrand, error) {
	s, c, a, err := u.open(ctx, shopID)
	if err != nil {
		return nil, err
	}
	list, err := remember(&u.known, "brands:"+s.Mode+":"+categoryID, func() ([]entity.MarketplaceBrand, error) {
		list, err := c.Brands(ctx, a, categoryID)
		if err != nil {
			return nil, u.answer(ctx, s, "failed to read brands", err)
		}
		return list, nil
	})
	if err != nil {
		return nil, err
	}
	return search(list, q, func(x entity.MarketplaceBrand) string { return x.Name }, categoriesShown), nil
}

// --- From a shop to the store ------------------------------------------------------

func cut[S ~string](s S, n int) string {
	t := strings.TrimSpace(string(s))
	if utf8.RuneCountInString(t) <= n {
		return t
	}
	return strings.TrimSpace(string([]rune(t)[:n]))
}

// distinct makes name one that used does not have yet.
func distinct(used map[string]bool, name string, limit int) string {
	out := name
	for i := 2; used[strings.ToLower(out)]; i++ {
		end := fmt.Sprintf("-%d", i)
		out = cut(name, limit-len(end)) + end
	}
	used[strings.ToLower(out)] = true
	return out
}

var notSKU = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// toProduct fits what the shop says into a product of the store, a draft. Its
// variants are in the order of the models.
func toProduct(it *marketplace.Item, categoryID string) entity.Product {
	p := entity.Product{CategoryID: categoryID, Name: cut(it.Name, maxName), Description: cut(it.Description, maxDescription),
		Status: entity.ProductDraft, ShopLinks: map[string]string{}}
	names := map[string]bool{}
	for _, t := range it.Tiers {
		if t = cut(t, maxOptionName); t == "" {
			t = "Variasi"
		}
		p.OptionNames = append(p.OptionNames, distinct(names, t, maxOptionName))
	}
	// Cut short, two options may look the same.
	options := make([]map[string]string, len(p.OptionNames))
	used := make([]map[string]bool, len(p.OptionNames))
	for i := range options {
		options[i], used[i] = map[string]string{}, map[string]bool{}
	}
	skus := map[string]bool{}
	for i, m := range it.Models {
		v := entity.ProductVariant{Price: m.Price, WeightGram: m.WeightGram, IsActive: true, Options: map[string]string{}}
		if v.WeightGram < 1 {
			v.WeightGram = defaultWeight
		}
		if v.SKU = strings.Trim(cut(notSKU.ReplaceAllString(strings.TrimSpace(m.SKU), "-"), maxSKU), "-"); v.SKU == "" {
			if v.SKU = "SHP-" + it.ID; len(it.Models) > 1 {
				v.SKU += fmt.Sprintf("-%d", i+1)
			}
		}
		v.SKU = distinct(skus, v.SKU, maxSKU)
		for j, name := range p.OptionNames {
			raw := ""
			if j < len(m.Options) {
				raw = m.Options[j]
			}
			if _, ok := options[j][raw]; !ok {
				value := cut(raw, maxOption)
				if value == "" {
					value = fmt.Sprintf("Pilihan %d", len(options[j])+1)
				}
				options[j][raw] = distinct(used[j], value, maxOption)
			}
			v.Options[name] = options[j][raw]
		}
		p.Variants = append(p.Variants, v)
	}
	return p
}

func shopLink(s *entity.MarketplaceShop, itemID string) string {
	if s.Mode != entity.MarketProduction {
		return ""
	}
	return "https://shopee.co.id/product/" + s.ExternalID + "/" + itemID
}

func (u *Usecase) begin(shopID, what string) (end func(), ok bool) {
	// For two clicks; two servers would still meet at the SKU.
	key := shopID + ":" + what
	_, busy := u.publishing.LoadOrStore(key, true)
	return func() { u.publishing.Delete(key) }, !busy
}

func (u *Usecase) Import(ctx context.Context, actor, listingID, categoryID string) (*entity.MarketplaceImported, error) {
	l, err := u.listing(ctx, listingID)
	if err != nil {
		return nil, err
	}
	if !validID(categoryID) {
		return nil, invalid("category_id", "choose a category")
	}
	end, ok := u.begin(l.ShopID, "item:"+l.ItemID)
	if !ok {
		return nil, apperror.New(apperror.MarketplaceListed, "this product is being imported")
	}
	defer end()
	rows, err := u.Repo.ItemListings(ctx, l.ShopID, l.ItemID)
	if err != nil {
		return nil, internal(ctx, "failed to read marketplace product", err)
	}
	var mapped *entity.MarketplaceListing
	n := 0
	for i := range rows {
		if rows[i].VariantID != nil {
			mapped = &rows[i]
			n++
		}
	}
	if n > 0 && n < len(rows) {
		return nil, apperror.New(apperror.MarketplacePartlyMapped, "some variations are products of the store already")
	}
	if mapped != nil {
		u.goOn(ctx, rows)
		p, err := u.Products.Get(ctx, mapped.ProductID)
		if err != nil {
			return nil, err
		}
		return &entity.MarketplaceImported{ProductID: p.ID, Product: p.Name}, nil
	}

	s, c, a, err := u.open(ctx, l.ShopID)
	if err != nil {
		return nil, err
	}
	it, err := c.Item(ctx, a, l.ItemID)
	if err != nil {
		return nil, u.answer(ctx, s, "failed to read the product from the marketplace", err)
	}
	out := &entity.MarketplaceImported{Created: true}
	p := toProduct(it, categoryID)
	if link := shopLink(s, it.ID); link != "" {
		p.ShopLinks[entity.PlatformShopee] = link
	}
	for _, link := range it.Images[:min(len(it.Images), maxImages)] {
		data, err := u.Images.FetchImage(ctx, link)
		if err == nil {
			link, err = u.Images.UploadImage(ctx, data)
		}
		if err != nil {
			logger.WarnCtx(ctx, "failed to copy a marketplace image", "item", it.ID, "error", err)
			out.ImagesFailed++
			continue
		}
		p.Images = append(p.Images, entity.ProductImage{URL: link})
	}
	saved, err := u.Products.Create(ctx, actor, p)
	if err != nil {
		return nil, err
	}
	out.ProductID, out.Product = saved.ID, saved.Name

	image := ""
	if len(it.Images) > 0 {
		image = it.Images[0]
	}
	status := "inactive"
	if it.Active {
		status = "active"
	}
	variant := map[string]string{}
	for _, v := range saved.Variants {
		variant[v.SKU] = v.ID
	}
	list := make([]entity.MarketplaceListing, len(it.Models))
	for i, m := range it.Models {
		id := variant[p.Variants[i].SKU]
		list[i] = entity.MarketplaceListing{ItemID: it.ID, ModelID: m.ID, Name: it.Name, Variation: strings.Join(m.Options, ", "), SKU: m.SKU,
			ImageURL: image, Status: status, Price: m.Current, Stock: m.Stock, VariantID: &id}
	}
	if err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error { return u.Repo.AddListings(ctx, tx, s.ID, list) }); err != nil {
		return nil, internal(ctx, "failed to map the product", err)
	}
	u.goOn(ctx, rows)
	return out, nil
}

// goOn moves the orders that waited for these; the worker takes those that fail.
func (u *Usecase) goOn(ctx context.Context, rows []entity.MarketplaceListing) {
	for _, l := range rows {
		_ = u.retryHeld(branch.Everywhere(ctx), l.ID)
	}
}

// --- From the store to a shop ------------------------------------------------------

func active(p *entity.Product) []entity.ProductVariant {
	var out []entity.ProductVariant
	for _, v := range p.Variants {
		if v.IsActive {
			out = append(out, v)
		}
	}
	return out
}

func (u *Usecase) problems(ctx context.Context, shopID string, p *entity.Product) ([]string, error) {
	out := []string{}
	listed, err := u.Repo.Listed(ctx, shopID, p.ID)
	if err != nil {
		return nil, internal(ctx, "failed to read marketplace products", err)
	}
	n := len(active(p))
	for _, x := range []struct {
		yes  bool
		code string
	}{{listed, entity.MarketProblemListed}, {len(p.Images) == 0, entity.MarketProblemImage}, {len(p.OptionNames) > maxShopTiers, entity.MarketProblemOptions},
		{n > maxShopModels, entity.MarketProblemVariants}, {n == 0, entity.MarketProblemNone}} {
		if x.yes {
			out = append(out, x.code)
		}
	}
	return out, nil
}

func (u *Usecase) Draft(ctx context.Context, shopID, productID string) (*entity.MarketplaceDraft, error) {
	p, err := u.Products.Get(ctx, productID)
	if err != nil {
		return nil, err
	}
	s, c, a, err := u.open(ctx, shopID)
	if err != nil {
		return nil, err
	}
	out := &entity.MarketplaceDraft{Suggestions: []entity.MarketplaceCategory{}}
	if out.Problems, err = u.problems(ctx, s.ID, p); err != nil || len(out.Problems) > 0 {
		return out, err
	}
	if out.Settings, err = u.Repo.PublishSettings(ctx, s.ID, p.CategoryID); err != nil {
		return nil, internal(ctx, "failed to read publish settings", err)
	}
	list, err := u.categories(ctx, s, c, a)
	if err != nil {
		return nil, err
	}
	// Only a help: the form goes on without it.
	ids, err := c.SuggestCategories(ctx, a, p.Name)
	if err != nil {
		logger.WarnCtx(ctx, "no category suggestions", "error", err)
	}
	for _, id := range ids {
		if i := slices.IndexFunc(list, func(x entity.MarketplaceCategory) bool { return x.ID == id }); i >= 0 && len(out.Suggestions) < suggestions {
			out.Suggestions = append(out.Suggestions, list[i])
		}
	}
	return out, nil
}

// checkChoices keeps the answers that are asked for and misses none required.
func checkChoices(list []entity.MarketplaceAttribute, in map[string][]entity.MarketplaceChosenValue) ([]entity.MarketplaceAttributeChoice, error) {
	out := []entity.MarketplaceAttributeChoice{}
	for _, x := range list {
		field := "attributes." + x.ID
		values := in[x.ID]
		if len(values) == 0 {
			if x.Required {
				return nil, invalid(field, "required")
			}
			continue
		}
		if len(values) > max(x.Max, 1) {
			return nil, invalid(field, fmt.Sprintf("at most %d", max(x.Max, 1)))
		}
		var below []entity.MarketplaceAttributeChoice
		for i := range values {
			v := &values[i]
			if v.ID == "" || v.ID == "0" {
				v.ID, v.Name = "0", strings.TrimSpace(v.Name)
				if !x.Free || v.Name == "" || utf8.RuneCountInString(v.Name) > maxName {
					return nil, invalid(field, "choose one from the list")
				}
				if len(x.Units) > 0 && !slices.Contains(x.Units, v.Unit) {
					return nil, invalid(field, "choose a unit")
				}
				continue
			}
			j := slices.IndexFunc(x.Values, func(y entity.MarketplaceAttributeValue) bool { return y.ID == v.ID })
			if j < 0 {
				return nil, invalid(field, "choose one from the list")
			}
			v.Name, v.Unit = x.Values[j].Name, ""
			more, err := checkChoices(x.Values[j].Children, in)
			if err != nil {
				return nil, err
			}
			below = append(below, more...)
		}
		out = append(append(out, entity.MarketplaceAttributeChoice{ID: x.ID, Values: values}), below...)
	}
	return out, nil
}

// shopPrice adds the markup, and then rounds up to a hundred rupiah.
func shopPrice(p decimal.Decimal, markup int) int64 {
	if markup == 0 {
		return p.Ceil().IntPart()
	}
	hundred := decimal.NewFromInt(100)
	return p.Mul(decimal.NewFromInt(int64(100 + markup))).Div(hundred).Div(hundred).Ceil().Mul(hundred).IntPart()
}

// toItem is the product as the platform takes it; variants are in the order of
// its models.
func toItem(p *entity.Product, in *entity.MarketplacePublishInput, stock map[string]int) (marketplace.NewItem, []entity.ProductVariant) {
	variants := active(p)
	out := marketplace.NewItem{Name: p.Name, Description: p.Description, CategoryID: in.Category.ID, Brand: in.Brand, Attributes: in.Attributes,
		ChannelIDs: in.ChannelIDs, LengthCM: in.LengthCM, WidthCM: in.WidthCM, HeightCM: in.HeightCM, Active: in.Active}
	for _, name := range p.OptionNames {
		t := marketplace.Tier{Name: name}
		for _, v := range variants {
			if !slices.Contains(t.Options, v.Options[name]) {
				t.Options = append(t.Options, v.Options[name])
			}
		}
		out.Tiers = append(out.Tiers, t)
	}
	for _, v := range variants {
		m := marketplace.NewModel{SKU: v.SKU, Price: shopPrice(v.Price, in.MarkupPercent), Stock: stock[v.ID], WeightGram: v.WeightGram}
		for _, t := range out.Tiers {
			m.Tier = append(m.Tier, slices.Index(t.Options, v.Options[t.Name]))
		}
		out.WeightGram = max(out.WeightGram, v.WeightGram)
		out.Models = append(out.Models, m)
	}
	return out, variants
}

func checkPublish(in *entity.MarketplacePublishInput) error {
	size := func(n int) bool { return n >= 0 && n <= maxSize }
	some := in.LengthCM > 0 || in.WidthCM > 0 || in.HeightCM > 0
	switch {
	case len(in.ChannelIDs) == 0 || len(in.ChannelIDs) > maxShopChoices:
		return invalid("channel_ids", "choose at least one")
	case in.MarkupPercent < 0 || in.MarkupPercent > maxMarkup:
		return invalid("markup_percent", fmt.Sprintf("between 0 and %d", maxMarkup))
	case !size(in.LengthCM) || !size(in.WidthCM) || !size(in.HeightCM) || some && (in.LengthCM == 0 || in.WidthCM == 0 || in.HeightCM == 0):
		return invalid("size", fmt.Sprintf("length, width and height, at most %d cm", maxSize))
	}
	if in.Brand.ID == "" || in.Brand.ID == "0" {
		in.Brand = entity.MarketplaceBrand{ID: "0", Name: "NoBrand"}
	}
	return nil
}

func (u *Usecase) Publish(ctx context.Context, shopID string, in entity.MarketplacePublishInput) (*entity.MarketplacePublished, error) {
	if err := checkPublish(&in); err != nil {
		return nil, err
	}
	p, err := u.Products.Get(ctx, in.ProductID)
	if err != nil {
		return nil, err
	}
	s, c, a, err := u.open(ctx, shopID)
	if err != nil {
		return nil, err
	}
	end, ok := u.begin(s.ID, "product:"+p.ID)
	if !ok {
		return nil, apperror.New(apperror.MarketplaceListed, "this product is on its way to the shop")
	}
	defer end()
	problems, err := u.problems(ctx, s.ID, p)
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		if problems[0] == entity.MarketProblemListed {
			return nil, apperror.New(apperror.MarketplaceListed, "the shop sells this product already")
		}
		return nil, invalid("product_id", problems[0])
	}
	list, err := u.categories(ctx, s, c, a)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(x entity.MarketplaceCategory) bool { return x.ID == in.Category.ID })
	if i < 0 {
		return nil, invalid("category_id", "choose a category")
	}
	in.Category = list[i]
	asked, err := u.attributes(ctx, s, c, a, in.Category.ID)
	if err != nil {
		return nil, err
	}
	chosen := map[string][]entity.MarketplaceChosenValue{}
	for _, x := range in.Attributes {
		chosen[x.ID] = x.Values
	}
	if in.Attributes, err = checkChoices(asked, chosen); err != nil {
		return nil, err
	}
	stock, err := u.Repo.ShopStock(ctx, s.ID, p.ID)
	if err != nil {
		return nil, internal(ctx, "failed to read stock", err)
	}

	// From here on it is finished even if the browser is closed: half a product
	// over there is worse.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), publishTime)
	defer cancel()
	item, variants := toItem(p, &in, stock)
	for _, img := range p.Images[:min(len(p.Images), maxShopImages)] {
		data, err := u.Images.FetchImage(ctx, img.URL)
		if err != nil {
			return nil, err
		}
		data, kind, err := media.PlainImage(data)
		if err != nil {
			return nil, internal(ctx, "failed to convert an image", err)
		}
		id, err := c.UploadImage(ctx, data, kind)
		if err != nil {
			return nil, u.answer(ctx, s, "failed to send an image to the marketplace", err)
		}
		item.ImageIDs = append(item.ImageIDs, id)
	}
	added, err := c.AddItem(ctx, a, item)
	if err != nil {
		// It may be there after all: reading the shop's products finds it by SKU.
		u.note(ctx, s.ID, map[string]any{"products_wanted": true})
		return nil, u.answer(ctx, s, "failed to add the product to the marketplace", err)
	}

	out := &entity.MarketplacePublished{ItemID: added.ItemID, Active: added.Active, URL: shopLink(s, added.ItemID)}
	status := "inactive"
	if added.Active {
		status = "active"
	}
	rows := make([]entity.MarketplaceListing, len(variants))
	for i, v := range variants {
		n := item.Models[i].Stock
		rows[i] = entity.MarketplaceListing{ItemID: added.ItemID, ModelID: added.ModelIDs[i], Name: p.Name, Variation: v.Label(p.OptionNames),
			SKU: v.SKU, ImageURL: p.Images[0].URL, Status: status, Price: decimal.NewFromInt(item.Models[i].Price), Stock: &n, VariantID: &v.ID}
	}
	if err := u.TM.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := u.Repo.AddListings(ctx, tx, s.ID, rows); err != nil {
			return err
		}
		return u.Repo.SavePublishSettings(ctx, tx, s.ID, p.CategoryID, &in.MarketplacePublishSettings)
	}); err != nil {
		u.note(ctx, s.ID, map[string]any{"products_wanted": true})
		return nil, internal(ctx, "the product is at the marketplace, but was not saved here", err)
	}
	if out.URL != "" && added.Active {
		if _, err := u.Repo.FillLinks(ctx, s.ID, p.ID); err != nil {
			_ = internal(ctx, "failed to link the product", err)
		}
	}
	return out, nil
}
