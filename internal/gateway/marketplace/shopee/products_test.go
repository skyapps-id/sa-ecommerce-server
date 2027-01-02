package shopee

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/marketplace"
)

func TestItem(t *testing.T) {
	c := serve(t, map[string]string{
		pathItem: `{"response":{"item_list":[{"item_id":5,"item_name":"Tas","item_status":"NORMAL","has_model":true,"weight":"0.25",
			"description":"","description_info":{"extended_description":{"field_list":[{"field_type":"text","text":"Satu"},{"field_type":"image"},{"field_type":"text","text":"Dua"}]}},
			"image":{"image_url_list":["https://a/1","https://a/2"]}}]}}`,
		pathModels: `{"response":{"tier_variation":[{"name":"Warna","option_list":[{"option":"Hitam"},{"option":"Krem"}]}],
			"model":[{"model_id":8,"tier_index":[1],"model_sku":"T-K","price_info":[{"original_price":100,"current_price":80}],"weight":"0.4"},
			{"model_id":7,"tier_index":[0],"model_sku":"T-H","price_info":[{"original_price":90,"current_price":90}]}]}}`})
	it, err := c.Item(ctx, marketplace.Access{ShopID: "1", Token: "t"}, "5")
	if err != nil {
		t.Fatal(err)
	}
	if it.Description != "Satu\nDua" || len(it.Images) != 2 || !it.Active || it.WeightGram != 250 || !slices.Equal(it.Tiers, []string{"Warna"}) {
		t.Fatalf("%+v", it)
	}
	a, b := it.Models[0], it.Models[1]
	if a.ID != "8" || a.Options[0] != "Krem" || a.Price.String() != "100" || a.Current.String() != "80" || a.WeightGram != 400 || b.WeightGram != 250 {
		t.Fatalf("%+v", it.Models)
	}
	gone := serve(t, map[string]string{pathItem: `{"response":{"item_list":[]}}`})
	if _, err := gone.Item(ctx, marketplace.Access{ShopID: "1"}, "5"); !errors.Is(err, marketplace.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestAttributesAndChannels(t *testing.T) {
	c := serve(t, map[string]string{
		pathAttributes: `{"response":{"list":[{"category_id":1,"attribute_tree":[
			{"attribute_id":1,"name":"Origin","mandatory":false,"multi_lang":[{"language":"id","value":"Asal"}],"attribute_info":{"input_type":4,"max_value_count":3},
			 "attribute_value_list":[{"value_id":11,"name":"Indonesia","child_attribute_list":[{"attribute_id":9,"name":"Kota","mandatory":true,"attribute_info":{"input_type":3}}]}]},
			{"attribute_id":2,"name":"Isi","mandatory":true,"attribute_info":{"input_type":3,"input_validation_type":3,"format_type":2,"attribute_unit_list":["ml","l"]}}]}]}}`,
		pathChannels: `{"response":{"logistics_channel_list":[
			{"logistics_channel_id":1,"logistics_channel_name":"Reguler","enabled":true,"fee_type":"SIZE_INPUT","mask_channel_id":0,"weight_limit":{"item_max_weight":5}},
			{"logistics_channel_id":2,"enabled":true,"mask_channel_id":1},{"logistics_channel_id":3,"enabled":false},
			{"logistics_channel_id":4,"enabled":true,"fee_type":"CUSTOM_PRICE"}]}}`})
	list, err := c.Attributes(ctx, marketplace.Access{}, "1")
	if err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}
	if x := list[0]; x.ID != "2" || x.Kind != entity.MarketAttrNumber || !x.Free || x.Multiple || len(x.Units) != 2 {
		t.Errorf("%+v", x)
	}
	if x := list[1]; x.Name != "Asal" || x.Max != 3 || !x.Multiple || x.Free || !x.Values[0].Children[0].Required {
		t.Errorf("%+v", x)
	}
	ch, err := c.Channels(ctx, marketplace.Access{})
	if err != nil || len(ch) != 1 || ch[0].ID != "1" || ch[0].MaxGram != 5000 {
		t.Fatal(ch, err)
	}
}

// calls records what is sent, in order.
func calls(t *testing.T, answers map[string]string) (*Client, *[]string, map[string]map[string]any) {
	t.Helper()
	paths, bodies := &[]string{}, map[string]map[string]any{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*paths = append(*paths, strings.TrimPrefix(r.URL.Path, "/api/v2/product/"))
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		bodies[r.URL.Path] = b
		a := answers[r.URL.Path]
		if a == "" {
			a = `{"response":{}}`
		}
		_, _ = w.Write([]byte(a))
	}))
	t.Cleanup(s.Close)
	return New(Config{PartnerID: 7, PartnerKey: "key", Host: s.URL}), paths, bodies
}

func TestAddItem(t *testing.T) {
	in := marketplace.NewItem{Name: "Kaos", CategoryID: "101", Brand: entity.MarketplaceBrand{ID: "0", Name: "NoBrand"}, ChannelIDs: []string{"8003"},
		ImageIDs: []string{"x"}, WeightGram: 200, Active: true, Tiers: []marketplace.Tier{{Name: "Ukuran", Options: []string{"S", "L"}}},
		Attributes: []entity.MarketplaceAttributeChoice{{ID: "2", Values: []entity.MarketplaceChosenValue{{ID: "0", Name: "Katun"}}}},
		Models: []marketplace.NewModel{{Tier: []int{0}, SKU: "S", Price: 200, Stock: 1, WeightGram: 200},
			{Tier: []int{1}, SKU: "L", Price: 100, Stock: 2, WeightGram: 150}}}
	answers := map[string]string{pathAdd: `{"response":{"item_id":55}}`,
		pathModels: `{"response":{"model":[{"model_id":2,"tier_index":[1]},{"model_id":1,"tier_index":[0]}]}}`}
	c, paths, bodies := calls(t, answers)
	out, err := c.AddItem(ctx, marketplace.Access{}, in)
	if err != nil || out.ItemID != "55" || !slices.Equal(out.ModelIDs, []string{"1", "2"}) || !out.Active {
		t.Fatalf("%+v, %v", out, err)
	}
	if !slices.Equal(*paths, []string{"add_item", "init_tier_variation", "get_model_list", "unlist_item"}) {
		t.Fatal(*paths)
	}
	// Hidden until its variations are there; the weight is in kg.
	if b := bodies[pathAdd]; b["item_status"] != "UNLIST" || b["weight"] != 0.2 || b["original_price"] != 100.0 {
		t.Fatal(b)
	}

	// Refused variations leave nothing behind, and say why.
	answers[pathTiers] = `{"error":"product.error_param","message":"option too long"}`
	c, paths, _ = calls(t, answers)
	var e *marketplace.Error
	if _, err = c.AddItem(ctx, marketplace.Access{}, in); !errors.As(err, &e) || e.Message != "option too long" {
		t.Fatal(err)
	}
	if !slices.Equal(*paths, []string{"add_item", "init_tier_variation", "delete_item"}) {
		t.Fatal(*paths)
	}

	in.Tiers, in.Models = nil, in.Models[:1]
	c, paths, bodies = calls(t, answers)
	if out, err = c.AddItem(ctx, marketplace.Access{}, in); err != nil || !out.Active || out.ModelIDs[0] != "0" || len(*paths) != 1 ||
		bodies[pathAdd]["item_status"] != "NORMAL" || bodies[pathAdd]["item_sku"] != "S" {
		t.Fatal(out, err, *paths)
	}
}
