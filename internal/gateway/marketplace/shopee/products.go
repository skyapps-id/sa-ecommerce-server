package shopee

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/httpjson"
	"sa-ecommerce/server/internal/ports/marketplace"
)

// Products whole: reading one, and adding one. The names of the fields come
// from third-party SDKs, as Shopee's documentation is not public.

const (
	pathCategories = "/api/v2/product/get_category"
	pathSuggest    = "/api/v2/product/category_recommend"
	pathAttributes = "/api/v2/product/get_attribute_tree"
	pathBrands     = "/api/v2/product/get_brand_list"
	pathChannels   = "/api/v2/logistics/get_channel_list"
	pathImage      = "/api/v2/media_space/upload_image"
	pathAdd        = "/api/v2/product/add_item"
	pathTiers      = "/api/v2/product/init_tier_variation"
	pathUnlist     = "/api/v2/product/unlist_item"
	pathDelete     = "/api/v2/product/delete_item"

	language = "id"
	// maxBrandPages bounds a category with endless brands.
	maxBrandPages = 50
)

// kilos is a weight as text or number, in kg.
type kilos int

func (k *kilos) UnmarshalJSON(b []byte) error {
	var t text
	if err := t.UnmarshalJSON(b); err != nil || t == "" {
		return err
	}
	d, err := decimal.NewFromString(string(t))
	if err != nil {
		return nil
	}
	*k = kilos(d.Mul(decimal.NewFromInt(1000)).Round(0).IntPart())
	return nil
}

func (p prices) original() decimal.Decimal {
	if len(p) > 0 && !p[0].Original.IsZero() {
		return p[0].Original.Decimal
	}
	return p.value()
}

func (c *Client) Item(ctx context.Context, a marketplace.Access, itemID string) (*marketplace.Item, error) {
	var base struct {
		envelope
		Response struct {
			Items []struct {
				item
				Text   string `json:"description"`
				Weight kilos  `json:"weight"`
				Rich   struct {
					Extended struct {
						Fields []struct {
							Type string `json:"field_type"`
							Text string `json:"text"`
						} `json:"field_list"`
					} `json:"extended_description"`
				} `json:"description_info"`
			} `json:"item_list"`
		} `json:"response"`
	}
	if err := c.get(ctx, a, pathItem, url.Values{"item_id_list": {itemID}}, &base); err != nil {
		return nil, err
	}
	if len(base.Response.Items) == 0 {
		return nil, marketplace.ErrNotFound
	}
	it := base.Response.Items[0]
	out := &marketplace.Item{ID: string(it.ID), Name: it.Name, Description: it.Text, Images: it.Image.URLs, WeightGram: int(it.Weight),
		Active: it.Status == "NORMAL"}
	if out.Description == "" {
		var parts []string
		for _, f := range it.Rich.Extended.Fields {
			if f.Text != "" {
				parts = append(parts, f.Text)
			}
		}
		out.Description = strings.Join(parts, "\n")
	}
	if !it.HasModel {
		out.Models = []marketplace.ItemModel{{ID: "0", SKU: it.SKU, Price: it.Prices.original(), Current: it.Prices.value(), Stock: it.Stock.value(),
			WeightGram: int(it.Weight)}}
		return out, nil
	}
	var m models
	if err := c.get(ctx, a, pathModels, url.Values{"item_id": {itemID}}, &m); err != nil {
		return nil, err
	}
	for _, t := range m.Response.Tiers {
		out.Tiers = append(out.Tiers, t.Name)
	}
	// A model that does not say which option it is leaves only its name.
	byName := len(out.Tiers) == 0
	for _, x := range m.Response.Models {
		byName = byName || len(x.Tiers) != len(m.Response.Tiers)
		for i, j := range x.Tiers {
			byName = byName || i >= len(m.Response.Tiers) || j < 0 || j >= len(m.Response.Tiers[i].Options)
		}
	}
	if byName {
		out.Tiers = []string{""}
	}
	for _, x := range m.Response.Models {
		n := marketplace.ItemModel{ID: x.ID.or("0"), SKU: x.SKU, Price: x.Prices.original(), Current: x.Prices.value(), Stock: x.Stock.value(),
			WeightGram: int(x.Weight)}
		if n.WeightGram == 0 {
			n.WeightGram = out.WeightGram
		}
		if byName {
			n.Options = []string{x.Name}
		} else {
			for i, j := range x.Tiers {
				n.Options = append(n.Options, m.Response.Tiers[i].Options[j].Name)
			}
		}
		out.Models = append(out.Models, n)
	}
	return out, nil
}

func (c *Client) Categories(ctx context.Context, a marketplace.Access) ([]marketplace.Category, error) {
	var got struct {
		envelope
		Response struct {
			List []struct {
				ID       text   `json:"category_id"`
				Parent   text   `json:"parent_category_id"`
				Original string `json:"original_category_name"`
				Display  string `json:"display_category_name"`
				Children bool   `json:"has_children"`
			} `json:"category_list"`
		} `json:"response"`
	}
	if err := c.get(ctx, a, pathCategories, url.Values{"language": {language}}, &got); err != nil {
		return nil, err
	}
	out := make([]marketplace.Category, len(got.Response.List))
	for i, x := range got.Response.List {
		out[i] = marketplace.Category{ID: string(x.ID), ParentID: string(x.Parent), Name: x.Display, Leaf: !x.Children}
		if x.Display == "" {
			out[i].Name = x.Original
		}
	}
	return out, nil
}

func (c *Client) SuggestCategories(ctx context.Context, a marketplace.Access, name string) ([]string, error) {
	var got struct {
		envelope
		Response struct {
			IDs []text `json:"category_id"`
		} `json:"response"`
	}
	if err := c.get(ctx, a, pathSuggest, url.Values{"item_name": {name}}, &got); err != nil {
		return nil, err
	}
	out := make([]string, len(got.Response.IDs))
	for i, x := range got.Response.IDs {
		out[i] = string(x)
	}
	return out, nil
}

type translated []struct {
	Language string `json:"language"`
	Value    string `json:"value"`
}

func (t translated) or(name string) string {
	for _, x := range t {
		if strings.EqualFold(x.Language, language) && x.Value != "" {
			return x.Value
		}
	}
	return name
}

type attribute struct {
	ID        text       `json:"attribute_id"`
	Mandatory bool       `json:"mandatory"`
	Name      string     `json:"name"`
	Langs     translated `json:"multi_lang"`
	Values    []struct {
		ID       text        `json:"value_id"`
		Name     string      `json:"name"`
		Unit     string      `json:"value_unit"`
		Langs    translated  `json:"multi_lang"`
		Children []attribute `json:"child_attribute_list"`
	} `json:"attribute_value_list"`
	Info struct {
		Input  int      `json:"input_type"`
		Check  int      `json:"input_validation_type"`
		Format int      `json:"format_type"`
		Date   int      `json:"date_format_type"`
		Units  []string `json:"attribute_unit_list"`
		Max    int      `json:"max_value_count"`
	} `json:"attribute_info"`
}

func (x *attribute) read() entity.MarketplaceAttribute {
	out := entity.MarketplaceAttribute{ID: string(x.ID), Name: x.Langs.or(x.Name), Required: x.Mandatory, Kind: entity.MarketAttrText, Max: 1,
		// 1 one of the list, 2 one of it or typed, 3 typed, 4 several of the list, 5 several or typed.
		Multiple: x.Info.Input == 4 || x.Info.Input == 5, Free: x.Info.Input == 2 || x.Info.Input == 3 || x.Info.Input == 5,
		Units: []string{}, Values: make([]entity.MarketplaceAttributeValue, len(x.Values))}
	if out.Multiple {
		out.Max = max(x.Info.Max, 1)
	}
	switch x.Info.Check {
	case 1, 3:
		out.Kind = entity.MarketAttrNumber
	case 4:
		if out.Kind = entity.MarketAttrDate; x.Info.Date == 1 {
			out.Kind = entity.MarketAttrMonth
		}
	}
	if x.Info.Format == 2 {
		out.Units = append(out.Units, x.Info.Units...)
	}
	for i, v := range x.Values {
		n := entity.MarketplaceAttributeValue{ID: string(v.ID), Name: strings.TrimSpace(v.Langs.or(v.Name) + " " + v.Unit),
			Children: make([]entity.MarketplaceAttribute, len(v.Children))}
		for j := range v.Children {
			n.Children[j] = v.Children[j].read()
		}
		out.Values[i] = n
	}
	// A list too long to send has to be typed.
	out.Free = out.Free || len(out.Values) == 0
	return out
}

func (c *Client) Attributes(ctx context.Context, a marketplace.Access, categoryID string) ([]entity.MarketplaceAttribute, error) {
	var got struct {
		envelope
		Response struct {
			List []struct {
				Tree []attribute `json:"attribute_tree"`
			} `json:"list"`
		} `json:"response"`
	}
	if err := c.get(ctx, a, pathAttributes, url.Values{"category_id_list": {categoryID}, "language": {language}}, &got); err != nil {
		return nil, err
	}
	out := []entity.MarketplaceAttribute{}
	for _, l := range got.Response.List {
		for i := range l.Tree {
			out = append(out, l.Tree[i].read())
		}
	}
	slices.SortStableFunc(out, func(a, b entity.MarketplaceAttribute) int {
		switch {
		case a.Required == b.Required:
			return 0
		case a.Required:
			return -1
		}
		return 1
	})
	return out, nil
}

func (c *Client) Brands(ctx context.Context, a marketplace.Access, categoryID string) ([]entity.MarketplaceBrand, error) {
	out := []entity.MarketplaceBrand{}
	offset := int64(0)
	for range maxBrandPages {
		var got struct {
			envelope
			Response struct {
				List []struct {
					ID       text   `json:"brand_id"`
					Original string `json:"original_brand_name"`
				} `json:"brand_list"`
				More bool   `json:"has_next_page"`
				Next number `json:"next_offset"`
			} `json:"response"`
		}
		if err := c.get(ctx, a, pathBrands, url.Values{"category_id": {categoryID}, "offset": {strconv.FormatInt(offset, 10)},
			"page_size": {strconv.Itoa(pageSize)}, "status": {"1"}, "language": {language}}, &got); err != nil {
			return nil, err
		}
		for _, b := range got.Response.List {
			if b.ID != "" && b.ID != "0" {
				out = append(out, entity.MarketplaceBrand{ID: string(b.ID), Name: b.Original})
			}
		}
		if next := int64(got.Response.Next); got.Response.More && next > offset {
			offset = next
			continue
		}
		break
	}
	return out, nil
}

func (c *Client) Channels(ctx context.Context, a marketplace.Access) ([]entity.MarketplaceChannel, error) {
	var got struct {
		envelope
		Response struct {
			List []struct {
				ID      text   `json:"logistics_channel_id"`
				Name    string `json:"logistics_channel_name"`
				Enabled bool   `json:"enabled"`
				Fee     string `json:"fee_type"`
				Mask    text   `json:"mask_channel_id"`
				Weight  struct {
					Max kilos `json:"item_max_weight"`
				} `json:"weight_limit"`
			} `json:"logistics_channel_list"`
		} `json:"response"`
	}
	if err := c.get(ctx, a, pathChannels, nil, &got); err != nil {
		return nil, err
	}
	out := []entity.MarketplaceChannel{}
	for _, x := range got.Response.List {
		// Those below another are Shopee's own choice; those with a fee or a
		// size per product are not for here.
		if !x.Enabled || x.Mask != "" && x.Mask != "0" || x.Fee == "SIZE_SELECTION" || x.Fee == "CUSTOM_PRICE" {
			continue
		}
		out = append(out, entity.MarketplaceChannel{ID: string(x.ID), Name: x.Name, MaxGram: int(x.Weight.Max)})
	}
	return out, nil
}

func (c *Client) UploadImage(ctx context.Context, data []byte, contentType string) (string, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {contentType},
		"Content-Disposition": {`form-data; name="image"; filename="image.` + strings.TrimPrefix(contentType, "image/") + `"`}})
	if err == nil {
		_, err = part.Write(data)
	}
	if err == nil {
		err = w.Close()
	}
	if err != nil {
		return "", err
	}
	var got struct {
		envelope
		Response struct {
			Info struct {
				ID string `json:"image_id"`
			} `json:"image_info"`
			List []struct {
				Info struct {
					ID string `json:"image_id"`
				} `json:"image_info"`
			} `json:"image_info_list"`
		} `json:"response"`
	}
	if err := c.send(ctx, http.MethodPost, pathImage, c.query(pathImage, ""), w.FormDataContentType(), body.Bytes(), &got); err != nil {
		return "", err
	}
	id := got.Response.Info.ID
	if id == "" && len(got.Response.List) > 0 {
		id = got.Response.List[0].Info.ID
	}
	if id == "" {
		return "", fmt.Errorf("shopee %s: no image id", pathImage)
	}
	return id, nil
}

type object = map[string]any

func kg(gram int) float64 { return math.Max(float64(gram), 1) / 1000 }

func seller(n int) []object { return []object{{"stock": n}} }

func (c *Client) post(ctx context.Context, a marketplace.Access, path string, body any, out answer) error {
	return c.call(ctx, http.MethodPost, path, c.shopQuery(path, a), body, out)
}

func (c *Client) AddItem(ctx context.Context, a marketplace.Access, in marketplace.NewItem) (*marketplace.Added, error) {
	if len(in.Models) == 0 {
		return nil, errors.New("shopee: a product without models")
	}
	category, err := id("category_id", in.CategoryID)
	if err != nil {
		return nil, err
	}
	brand, err := id("brand_id", in.Brand.ID)
	if err != nil {
		return nil, err
	}
	channels := make([]object, len(in.ChannelIDs))
	for i, s := range in.ChannelIDs {
		n, err := id("logistic_id", s)
		if err != nil {
			return nil, err
		}
		channels[i] = object{"logistic_id": n, "enabled": true}
	}
	attributes := make([]object, len(in.Attributes))
	for i, x := range in.Attributes {
		n, err := id("attribute_id", x.ID)
		if err != nil {
			return nil, err
		}
		values := make([]object, len(x.Values))
		for j, v := range x.Values {
			vid, err := id("value_id", v.ID)
			if err != nil {
				return nil, err
			}
			values[j] = object{"value_id": vid}
			if vid == 0 {
				values[j]["original_value_name"] = v.Name
			}
			if v.Unit != "" {
				values[j]["value_unit"] = v.Unit
			}
		}
		attributes[i] = object{"attribute_id": n, "attribute_value_list": values}
	}
	varied := len(in.Tiers) > 0
	cheapest, stock := in.Models[0].Price, 0
	for _, m := range in.Models {
		cheapest, stock = min(cheapest, m.Price), stock+m.Stock
	}
	status := "UNLIST"
	if in.Active && !varied {
		status = "NORMAL"
	}
	body := object{"item_name": in.Name, "description": in.Description, "original_price": cheapest, "weight": kg(in.WeightGram),
		"item_status": status, "category_id": category, "logistic_info": channels, "attribute_list": attributes,
		"image": object{"image_id_list": in.ImageIDs}, "brand": object{"brand_id": brand, "original_brand_name": in.Brand.Name},
		"condition": "NEW", "item_dangerous": 0, "seller_stock": seller(stock)}
	if !varied {
		body["item_sku"] = in.Models[0].SKU
	}
	if in.LengthCM > 0 && in.WidthCM > 0 && in.HeightCM > 0 {
		body["dimension"] = object{"package_length": in.LengthCM, "package_width": in.WidthCM, "package_height": in.HeightCM}
	}
	var added struct {
		envelope
		Response struct {
			ID text `json:"item_id"`
		} `json:"response"`
	}
	if err := c.post(ctx, a, pathAdd, body, &added); err != nil {
		return nil, err
	}
	out := &marketplace.Added{ItemID: string(added.Response.ID), Active: status == "NORMAL"}
	n, err := id("item_id", out.ItemID)
	if err != nil {
		return nil, err
	}
	if !varied {
		out.ModelIDs = []string{"0"}
		return out, nil
	}
	// Until it has its variations nobody may buy it, so it starts hidden.
	if out.ModelIDs, err = c.addTiers(ctx, a, n, &in); err != nil {
		var done envelopeOnly
		if e := c.post(ctx, a, pathDelete, object{"item_id": n}, &done); e != nil {
			return nil, errors.Join(err, e)
		}
		return nil, err
	}
	if in.Active {
		var shown struct {
			envelope
			Response struct {
				Failures []object `json:"failure_list"`
			} `json:"response"`
		}
		// It is there, whatever becomes of this: staff can show it there.
		err := c.post(ctx, a, pathUnlist, object{"item_list": []object{{"item_id": n, "unlist": false}}}, &shown)
		out.Active = err == nil && len(shown.Response.Failures) == 0
	}
	return out, nil
}

type envelopeOnly struct{ envelope }

func (c *Client) addTiers(ctx context.Context, a marketplace.Access, itemID int64, in *marketplace.NewItem) ([]string, error) {
	tiers := make([]object, len(in.Tiers))
	for i, t := range in.Tiers {
		options := make([]object, len(t.Options))
		for j, o := range t.Options {
			options[j] = object{"variation_option_id": 0, "variation_option_name": o}
		}
		tiers[i] = object{"variation_id": 0, "variation_group_id": 0, "variation_name": t.Name, "variation_option_list": options}
	}
	list := make([]object, len(in.Models))
	for i, m := range in.Models {
		list[i] = object{"tier_index": m.Tier, "original_price": m.Price, "model_sku": m.SKU, "seller_stock": seller(m.Stock)}
		if m.WeightGram != in.WeightGram {
			list[i]["weight"] = kg(m.WeightGram)
		}
	}
	var done envelopeOnly
	if err := c.post(ctx, a, pathTiers, object{"item_id": itemID, "standardise_tier_variation": tiers, "model": list}, &done); err != nil {
		return nil, err
	}
	var got models
	if err := c.get(ctx, a, pathModels, url.Values{"item_id": {strconv.FormatInt(itemID, 10)}}, &got); err != nil {
		return nil, err
	}
	out := make([]string, len(in.Models))
	for i, m := range in.Models {
		for _, x := range got.Response.Models {
			if slices.Equal(x.Tiers, m.Tier) {
				out[i] = string(x.ID)
			}
		}
		if out[i] == "" {
			return nil, &marketplace.Error{Code: "model_missing", Message: "a variation was not saved: " + m.SKU}
		}
	}
	return out, nil
}

// send is call for a body that is not JSON.
func (c *Client) send(ctx context.Context, method, path string, q url.Values, contentType string, raw []byte, out answer) error {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.cfg.Host, "/")+path+"?"+q.Encode(), bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	status, got, err := httpjson.Send(c.http, req)
	return c.read(path, status, got, err, out)
}

func (c *Client) read(path string, status int, got []byte, err error, out answer) error {
	if err != nil {
		// The address in it has the token.
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return fmt.Errorf("shopee %s: %w", path, err)
	}
	if err := json.NewDecoder(bytes.NewReader(got)).Decode(out); err != nil {
		return fmt.Errorf("shopee %s: http %d, unreadable answer", path, status)
	}
	// An error is in the body, whatever the status says.
	if h := out.head(); h.Error != "" {
		return refusal(h)
	}
	if status >= http.StatusBadRequest {
		return &marketplace.Error{Code: "http_" + strconv.Itoa(status), Message: path, Limited: status == http.StatusTooManyRequests}
	}
	return nil
}
