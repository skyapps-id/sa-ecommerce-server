package simulator

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Products a seller adds, with about the rules Shopee has.

type Tier struct {
	Name    string   `json:"name"`
	Options []string `json:"options"`
}

func (it *Item) status() string {
	if it.Unlisted {
		return "UNLIST"
	}
	return "NORMAL"
}

func (it *Item) photos() []string {
	if len(it.Images) > 0 {
		return it.Images
	}
	if it.Image != "" {
		return []string{it.Image}
	}
	return []string{}
}

func (m *Simulator) photoURL(id string) string { return m.baseURL + "/images/" + id }

// Photo is an uploaded picture, or a plain one.
func (m *Simulator) Photo(id string) []byte {
	m.mu.Lock()
	data := m.photos[id]
	m.mu.Unlock()
	if data != nil {
		return data
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	n := h.Sum32()
	img := image.NewRGBA(image.Rect(0, 0, 400, 400))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{uint8(120 + n%120), uint8(120 + n>>8%120), uint8(120 + n>>16%120), 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(120, 120, 280, 280), image.NewUniform(color.White), image.Point{}, draw.Src)
	var out bytes.Buffer
	_ = png.Encode(&out, img)
	return out.Bytes()
}

const sampleSKU = "SHP-TOTE-HITAM-S"

// sample is a product with variations that only Shopee has.
func (m *Simulator) sample(s *state) {
	if slices.ContainsFunc(s.Items, func(it Item) bool {
		return slices.ContainsFunc(it.Models, func(x Model) bool { return x.SKU == sampleSKU })
	}) {
		return
	}
	it := Item{ID: s.id(), Name: "Tas Tote Kanvas (belum ada di toko)", Weight: 250,
		Text:   "Tas kanvas tebal dengan saku dalam.\nCocok untuk belanja dan kuliah.",
		Images: []string{m.photoURL("tote-1"), m.photoURL("tote-2")},
		Tiers:  []Tier{{"Warna", []string{"Hitam", "Krem"}}, {"Ukuran", []string{"S", "L"}}}}
	for i, c := range it.Tiers[0].Options {
		for j, z := range it.Tiers[1].Options {
			x := Model{ID: s.id(), Name: c + "," + z, SKU: "SHP-TOTE-" + strings.ToUpper(c) + "-" + z, Price: 65000 + int64(j)*10000,
				Stock: 12, Tier: []int{i, j}, Weight: 250 + j*100}
			it.Models = append(it.Models, x)
		}
	}
	s.Items = append(s.Items, it)
}

func (m *Simulator) upload(r *http.Request) (obj, error) {
	f, _, err := r.FormFile("image")
	if err != nil {
		return nil, refusal{"error_param", "No image."}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 10<<20+1))
	if err != nil {
		return nil, err
	}
	if t := http.DetectContentType(data); t != "image/jpeg" && t != "image/png" || len(data) > 10<<20 {
		return nil, refusal{"error_param", "Images are JPG or PNG, at most 10 MB."}
	}
	id := "sim-" + random(8)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.photos == nil || len(m.photos) >= 200 {
		m.photos = map[string][]byte{}
	}
	m.photos[id] = data
	return obj{"image_info": obj{"image_id": id, "image_url_list": []obj{{"image_url_region": "ID", "image_url": m.photoURL(id)}}}}, nil
}

func category(id, parent int, name string, more bool) obj {
	return obj{"category_id": id, "parent_category_id": parent, "original_category_name": name, "display_category_name": name, "has_children": more}
}

var categories = []obj{
	category(100, 0, "Fashion", true), category(101, 100, "Kaos", false), category(102, 100, "Kemeja", false), category(103, 100, "Tas", false),
	category(200, 0, "Rumah Tangga", true), category(201, 200, "Dapur", true), category(202, 201, "Alat Masak", false), category(203, 200, "Dekorasi", false),
	category(300, 0, "Makanan & Minuman", true), category(301, 300, "Kopi", false), category(302, 300, "Camilan", false),
}

func attribute(id int, name string, must bool, info obj, values ...obj) obj {
	return obj{"attribute_id": id, "name": name, "mandatory": must, "attribute_info": info, "attribute_value_list": values}
}

func value(id int, name string, children ...obj) obj {
	return obj{"value_id": id, "name": name, "child_attribute_list": children}
}

// attributes of a category: all kinds there are, over the categories.
func attributes(category int64) []obj {
	origin := attribute(1, "Negara Asal", false, obj{"input_type": 1}, value(11, "Indonesia"), value(12, "Tiongkok"))
	switch {
	case category < 200:
		return []obj{origin, attribute(2, "Bahan", true, obj{"input_type": 2}, value(21, "Katun"), value(22, "Poliester"),
			value(23, "Campuran", attribute(5, "Keterangan Campuran", true, obj{"input_type": 3}))),
			attribute(3, "Motif", false, obj{"input_type": 4, "max_value_count": 2}, value(31, "Polos"), value(32, "Garis"), value(33, "Bunga"))}
	case category < 300:
		return []obj{origin}
	}
	return []obj{origin, attribute(6, "Masa Simpan", true, obj{"input_type": 3, "input_validation_type": 1, "format_type": 2,
		"attribute_unit_list": []string{"Bulan", "Hari"}}),
		attribute(7, "Tanggal Kedaluwarsa", false, obj{"input_type": 3, "input_validation_type": 4})}
}

func suggest(name string) int {
	name = strings.ToLower(name)
	for word, id := range map[string]int{"kaos": 101, "kemeja": 102, "tas": 103, "kopi": 301, "keripik": 302} {
		if strings.Contains(name, word) {
			return id
		}
	}
	return 202
}

func param(s string) error { return refusal{"product.error_param", s} }

type newStock []struct {
	Stock int `json:"stock"`
}

func (n newStock) count() int {
	if len(n) == 0 {
		return 0
	}
	return n[0].Stock
}

func (s *state) item(id int64) (*Item, error) {
	for i := range s.Items {
		if s.Items[i].ID == id {
			return &s.Items[i], nil
		}
	}
	return nil, refusal{"product.error_item_not_found", "Product not found."}
}

func (s *state) products(path string, q url.Values, raw []byte) (obj, error) {
	read := func(dst any) error {
		if json.Unmarshal(raw, dst) != nil {
			return refusal{"error_param", "Unreadable body."}
		}
		return nil
	}
	id, _ := strconv.ParseInt(q.Get("category_id"), 10, 64)
	switch path {
	case "/api/v2/product/get_category":
		return obj{"category_list": categories}, nil

	case "/api/v2/product/category_recommend":
		return obj{"category_id": []int{suggest(q.Get("item_name"))}}, nil

	case "/api/v2/product/get_attribute_tree":
		id, _ = strconv.ParseInt(q.Get("category_id_list"), 10, 64)
		return obj{"list": []obj{{"category_id": id, "attribute_tree": attributes(id)}}}, nil

	case "/api/v2/product/get_brand_list":
		offset, _ := strconv.Atoi(q.Get("offset"))
		names := []string{"Nusantara", "Maju Jaya", "Kopi Kita", "Rumahku"}
		list := []obj{}
		for i := offset; i < min(offset+2, len(names)); i++ {
			list = append(list, obj{"brand_id": 9001 + i, "original_brand_name": names[i], "display_brand_name": names[i]})
		}
		return obj{"brand_list": list, "has_next_page": offset+2 < len(names), "next_offset": offset + 2, "is_mandatory": true}, nil

	case "/api/v2/logistics/get_channel_list":
		return obj{"logistics_channel_list": []obj{
			{"logistics_channel_id": 8003, "logistics_channel_name": "Reguler (Cashless)", "enabled": true, "fee_type": "SIZE_INPUT", "mask_channel_id": 0,
				"weight_limit": obj{"item_max_weight": 50}},
			{"logistics_channel_id": 8005, "logistics_channel_name": "Hemat Kargo", "enabled": true, "fee_type": "SIZE_INPUT", "mask_channel_id": 0},
			{"logistics_channel_id": 80099, "logistics_channel_name": "SPX Standard", "enabled": true, "fee_type": "SIZE_INPUT", "mask_channel_id": 8003},
			{"logistics_channel_id": 8000, "logistics_channel_name": "Instant", "enabled": false, "fee_type": "SIZE_INPUT", "mask_channel_id": 0}}}, nil

	case "/api/v2/product/add_item":
		return s.add(read)

	case "/api/v2/product/init_tier_variation":
		return s.vary(read)

	case "/api/v2/product/unlist_item":
		var in struct {
			List []struct {
				ID     int64 `json:"item_id"`
				Unlist bool  `json:"unlist"`
			} `json:"item_list"`
		}
		if err := read(&in); err != nil {
			return nil, err
		}
		for _, x := range in.List {
			it, err := s.item(x.ID)
			if err != nil {
				return nil, err
			}
			it.Unlisted = x.Unlist
		}
		return obj{"failure_list": []obj{}}, nil

	case "/api/v2/product/delete_item":
		var in struct {
			ID int64 `json:"item_id"`
		}
		if err := read(&in); err != nil {
			return nil, err
		}
		s.Items = slices.DeleteFunc(s.Items, func(it Item) bool { return it.ID == in.ID })
		return obj{}, nil
	}
	return nil, refusal{"error_not_found", fmt.Sprintf("No such call: %s", path)}
}

func (s *state) add(read func(any) error) (obj, error) {
	var in struct {
		Name     string  `json:"item_name"`
		Text     string  `json:"description"`
		SKU      string  `json:"item_sku"`
		Status   string  `json:"item_status"`
		Category int64   `json:"category_id"`
		Price    float64 `json:"original_price"`
		Weight   float64 `json:"weight"`
		Image    struct {
			IDs []string `json:"image_id_list"`
		} `json:"image"`
		Channels []struct {
			ID      int64 `json:"logistic_id"`
			Enabled bool  `json:"enabled"`
		} `json:"logistic_info"`
		Attributes []struct {
			ID     int   `json:"attribute_id"`
			Values []obj `json:"attribute_value_list"`
		} `json:"attribute_list"`
		Stock newStock `json:"seller_stock"`
	}
	if err := read(&in); err != nil {
		return nil, err
	}
	leaf := slices.ContainsFunc(categories, func(c obj) bool { return int64(c["category_id"].(int)) == in.Category && c["has_children"] == false })
	n, d := utf8.RuneCountInString(in.Name), utf8.RuneCountInString(in.Text)
	switch {
	case !leaf:
		return nil, param("The category does not take products.")
	case n < 5 || n > 255:
		return nil, param("The name must have 5 to 255 characters.")
	case d < 20 || d > 5000:
		return nil, param("The description must have 20 to 5000 characters.")
	case len(in.Image.IDs) == 0 || len(in.Image.IDs) > 9:
		return nil, param("1 to 9 images are needed.")
	case len(in.Channels) == 0:
		return nil, param("Switch on at least one logistics channel.")
	case in.Price < 99 || in.Weight <= 0:
		return nil, param("Price or weight is too low.")
	}
	for _, a := range attributes(in.Category) {
		if a["mandatory"] == true && !slices.ContainsFunc(in.Attributes, func(x struct {
			ID     int   `json:"attribute_id"`
			Values []obj `json:"attribute_value_list"`
		}) bool {
			return x.ID == a["attribute_id"] && len(x.Values) > 0
		}) {
			return nil, param(fmt.Sprintf("Attribute %v is mandatory.", a["name"]))
		}
	}
	it := Item{ID: s.id(), Name: in.Name, Text: in.Text, Weight: int(in.Weight*1000 + 0.5), Unlisted: in.Status == "UNLIST",
		Models: []Model{{SKU: in.SKU, Price: int64(in.Price), Stock: in.Stock.count()}}}
	for _, id := range in.Image.IDs {
		it.Images = append(it.Images, s.base+"/images/"+id)
	}
	s.Items = append(s.Items, it)
	return obj{"item_id": it.ID, "item_status": in.Status}, nil
}

func (s *state) vary(read func(any) error) (obj, error) {
	var in struct {
		ID    int64 `json:"item_id"`
		Tiers []struct {
			Name    string `json:"variation_name"`
			Options []struct {
				Name string `json:"variation_option_name"`
			} `json:"variation_option_list"`
		} `json:"standardise_tier_variation"`
		Models []struct {
			Tier   []int    `json:"tier_index"`
			Price  float64  `json:"original_price"`
			SKU    string   `json:"model_sku"`
			Stock  newStock `json:"seller_stock"`
			Weight float64  `json:"weight"`
		} `json:"model"`
	}
	if err := read(&in); err != nil {
		return nil, err
	}
	it, err := s.item(in.ID)
	if err != nil {
		return nil, err
	}
	if len(in.Tiers) < 1 || len(in.Tiers) > 2 || len(in.Models) < 1 || len(in.Models) > 50 {
		return nil, param("1 or 2 variations and at most 50 models.")
	}
	var tiers []Tier
	for _, t := range in.Tiers {
		x := Tier{Name: t.Name}
		for _, o := range t.Options {
			if utf8.RuneCountInString(o.Name) > 30 {
				return nil, param("An option has at most 30 characters: " + o.Name)
			}
			x.Options = append(x.Options, o.Name)
		}
		tiers = append(tiers, x)
	}
	var list []Model
	for _, m := range in.Models {
		if len(m.Tier) != len(tiers) {
			return nil, param("Wrong tier_index.")
		}
		var names []string
		for i, j := range m.Tier {
			if j < 0 || j >= len(tiers[i].Options) {
				return nil, param("Wrong tier_index.")
			}
			names = append(names, tiers[i].Options[j])
		}
		list = append(list, Model{ID: s.id(), Name: strings.Join(names, ","), SKU: m.SKU, Price: int64(m.Price), Stock: m.Stock.count(),
			Tier: m.Tier, Weight: int(m.Weight*1000 + 0.5)})
	}
	it.Tiers, it.Models = tiers, list
	return obj{"item_id": it.ID}, nil
}
