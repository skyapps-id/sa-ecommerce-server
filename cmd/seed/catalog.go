package main

import "sa-ecommerce/server/internal/entity"

type category struct {
	name, en   string
	parent     string // name of a category listed earlier
	sort       int
	specs      [][]string // name, English name
	highlights []string   // names of specs
}

type product struct {
	name, en     string
	category     string
	desc, descEN string
	status       entity.ProductStatus // empty means active
	sku          string
	options      []string
	optionsEN    []string
	values       [][]string // one list per option
	price        int64      // rupiah
	compare      int64      // added to price for the crossed-out price; 0 for none
	weight       int        // grams
	stock        []int      // per variant, repeated when shorter
	image        string     // folder on the demo CDN
	photos       int
	specs        [][]string // name, English name, value, English value when it differs
	highlights   []string   // names of specs
}

var (
	sizes     = []string{"S", "M", "L", "XL"}
	shoeSizes = []string{"39", "40", "41", "42", "43"}
	womenShoe = []string{"36", "37", "38", "39", "40"}
)

// Parents come before their children. "Pakaian Pria" already exists in older
// development databases; it is then reused.
var categories = []category{
	{name: "Pakaian Pria", en: "Men's Clothing", sort: 1},
	{name: "Kemeja", en: "Shirts", parent: "Pakaian Pria", sort: 1},
	{name: "Sepatu Pria", en: "Men's Shoes", parent: "Pakaian Pria", sort: 2},
	{name: "Fashion Wanita", en: "Women's Fashion", sort: 2},
	{name: "Dress", en: "Dresses", parent: "Fashion Wanita", sort: 1},
	{name: "Tas Wanita", en: "Women's Bags", parent: "Fashion Wanita", sort: 2},
	{name: "Sepatu Wanita", en: "Women's Shoes", parent: "Fashion Wanita", sort: 3},
	{name: "Perhiasan", en: "Jewellery", parent: "Fashion Wanita", sort: 4},
	{name: "Aksesoris", en: "Accessories", sort: 3},
	{name: "Kacamata", en: "Sunglasses", parent: "Aksesoris", sort: 1},
	{name: "Jam Tangan", en: "Watches", parent: "Aksesoris", sort: 2},
	{name: "Kecantikan", en: "Beauty", sort: 4},
	{name: "Rumah & Dapur", en: "Home & Kitchen", sort: 5},
	{name: "Dekorasi Rumah", en: "Home Decor", parent: "Rumah & Dapur", sort: 1},
	{name: "Peralatan Dapur", en: "Kitchenware", parent: "Rumah & Dapur", sort: 2},
	{name: "Olahraga", en: "Sports", sort: 6},
	{name: "Elektronik", en: "Electronics", sort: 7},
	{name: "Handphone", en: "Mobile Phones", parent: "Elektronik", sort: 1, highlights: []string{"Layar", "RAM", "Baterai", "Kamera Belakang"}, specs: [][]string{
		{"Merek", "Brand"}, {"Layar", "Display"}, {"Prosesor", "Processor"}, {"RAM", ""},
		{"Memori Internal", "Storage"}, {"Kamera Belakang", "Rear Camera"}, {"Kamera Depan", "Front Camera"},
		{"Baterai", "Battery"}, {"Sistem Operasi", "Operating System"}, {"Jaringan", "Network"},
		{"Kartu SIM", "SIM Card"}, {"Garansi", "Warranty"},
	}},
}

var products = []product{
	// Kemeja
	{
		name: "Kemeja Kotak Biru Hitam", en: "Blue & Black Check Shirt", category: "Kemeja", sku: "KMJ",
		desc:    "Kemeja lengan panjang motif kotak dari katun twill yang lembut dan tidak mudah kusut. Potongan regular fit, nyaman untuk kerja maupun santai.",
		descEN:  "Long-sleeve check shirt in soft, crease-resistant cotton twill. Regular fit for work or weekends.",
		options: []string{"Ukuran"}, optionsEN: []string{"Size"}, values: [][]string{sizes},
		price: 189000, compare: 60000, weight: 300, stock: []int{14, 22, 18, 6},
		image: "mens-shirts/blue-&-black-check-shirt", photos: 3,
	},
	{
		name: "Kemeja Flanel Kotak Merah", en: "Red Plaid Flannel Shirt", category: "Kemeja", sku: "KMJ",
		desc:    "Flanel tebal yang hangat dengan motif kotak klasik. Dua saku dada berkancing, cocok dipakai sebagai outer.",
		descEN:  "Warm, heavy flannel in a classic plaid with two buttoned chest pockets. Works as an overshirt too.",
		options: []string{"Ukuran"}, optionsEN: []string{"Size"}, values: [][]string{sizes},
		price: 215000, weight: 380, stock: []int{3, 2, 4, 1},
		image: "mens-shirts/man-plaid-shirt", photos: 3,
	},
	{
		name: "Kemeja Lengan Pendek Polos", en: "Plain Short-Sleeve Shirt", category: "Kemeja", sku: "KMJ",
		desc:    "Kemeja lengan pendek berbahan linen campuran yang adem untuk cuaca panas. Kerah klasik, kancing kayu.",
		descEN:  "Breathable linen-blend short-sleeve shirt for hot days, with a classic collar and wooden buttons.",
		options: []string{"Ukuran", "Warna"}, optionsEN: []string{"Size", "Colour"},
		values: [][]string{{"M", "L", "XL"}, {"Putih", "Biru Muda"}},
		price:  159000, weight: 250, stock: []int{20, 15, 25, 12, 9, 0},
		image: "mens-shirts/man-short-sleeve-shirt", photos: 3,
	},
	{
		name: "Kemeja Kotak Kecil Abu", en: "Grey Gingham Shirt", category: "Kemeja", sku: "KMJ",
		desc:    "Kemeja motif kotak kecil (gingham) yang rapi untuk ke kantor. Bahan katun oxford, slim fit.",
		descEN:  "Neat gingham shirt for the office, in cotton oxford with a slim fit.",
		options: []string{"Ukuran"}, optionsEN: []string{"Size"}, values: [][]string{sizes},
		price: 175000, weight: 280, stock: []int{10, 12, 8, 5},
		image: "mens-shirts/men-check-shirt", photos: 3,
	},
	// Sepatu Pria
	{
		name: "Sneakers Putih Merah", en: "White & Red Sneakers", category: "Sepatu Pria", sku: "SPT",
		desc:    "Sneakers kasual dengan upper kulit sintetis dan sol karet empuk. Ringan dipakai seharian.",
		descEN:  "Casual sneakers with a synthetic leather upper and a cushioned rubber sole. Light enough for all day.",
		options: []string{"Ukuran"}, optionsEN: []string{"Size"}, values: [][]string{shoeSizes},
		price: 349000, compare: 100000, weight: 850, stock: []int{6, 9, 11, 7, 4},
		image: "mens-shoes/sports-sneakers-off-white-&-red", photos: 3,
	},
	{
		name: "Sneakers Lari Ringan", en: "Lightweight Running Sneakers", category: "Sepatu Pria", sku: "SPT",
		desc:    "Sepatu lari dengan rajutan mesh yang bernapas dan midsole responsif untuk jogging harian.",
		descEN:  "Running shoes with breathable knit mesh and a responsive midsole for daily jogs.",
		options: []string{"Ukuran"}, optionsEN: []string{"Size"}, values: [][]string{shoeSizes},
		price: 429000, weight: 780, stock: []int{0, 2, 3, 1, 0},
		image: "mens-shoes/sports-sneakers-off-white-red", photos: 3,
	},
	// Dress
	{
		name: "Gaun Malam Hitam", en: "Black Evening Gown", category: "Dress", sku: "DRS",
		desc:    "Gaun panjang hitam yang jatuh dengan anggun, cocok untuk pesta dan acara formal. Ada furing dan resleting belakang.",
		descEN:  "A floor-length black gown that drapes beautifully, for parties and formal events. Fully lined with a back zip.",
		options: []string{"Ukuran"}, optionsEN: []string{"Size"}, values: [][]string{{"S", "M", "L"}},
		price: 459000, compare: 140000, weight: 450, stock: []int{4, 6, 3},
		image: "womens-dresses/black-women's-gown", photos: 3,
	},
	{
		name: "Dress Polkadot Hijau", en: "Green Polka Dot Dress", category: "Dress", sku: "DRS",
		desc:    "Dress midi motif polkadot dengan karet di pinggang. Bahan rayon yang jatuh dan adem.",
		descEN:  "Midi polka dot dress with an elastic waist, in cool, flowing rayon.",
		options: []string{"Ukuran"}, optionsEN: []string{"Size"}, values: [][]string{{"S", "M", "L"}},
		price: 239000, weight: 300, stock: []int{12, 16, 9},
		image: "womens-dresses/dress-pea", photos: 3,
	},
	{
		name: "Dress Musim Panas Bunga", en: "Floral Summer Dress", category: "Dress", sku: "DRS",
		desc:    "Dress ringan bermotif bunga dengan tali bahu yang bisa diatur. Pas untuk liburan ke pantai.",
		descEN:  "Light floral dress with adjustable straps, made for beach holidays.",
		options: []string{"Ukuran"}, optionsEN: []string{"Size"}, values: [][]string{{"S", "M", "L"}},
		price: 199000, compare: 50000, weight: 250, stock: []int{18, 20, 11},
		image: "tops/girl-summer-dress", photos: 3,
	},
	{
		name: "Dress Abu Kasual", en: "Casual Grey Dress", category: "Dress", sku: "DRS",
		desc:    "Dress kaos abu yang simpel dan nyaman dipakai sehari-hari. Bahan katun stretch.",
		descEN:  "A simple, comfy grey T-shirt dress for every day, in stretch cotton.",
		options: []string{"Ukuran"}, optionsEN: []string{"Size"}, values: [][]string{sizes},
		price: 149000, weight: 230, stock: []int{25, 30, 22, 10},
		image: "tops/gray-dress", photos: 3,
	},
	{
		name: "Dress Kotak Tartan", en: "Tartan Dress", category: "Dress", sku: "DRS",
		desc:    "Dress tartan bergaya preppy dengan kerah putih. Koleksi musim depan, segera hadir.",
		descEN:  "Preppy tartan dress with a white collar. Next season's collection, coming soon.",
		status:  entity.ProductDraft,
		options: []string{"Ukuran"}, optionsEN: []string{"Size"}, values: [][]string{{"S", "M", "L"}},
		price: 269000, weight: 320, stock: []int{0},
		image: "tops/tartan-dress", photos: 3,
	},
	// Tas Wanita
	{
		name: "Tas Tangan Biru", en: "Blue Handbag", category: "Tas Wanita", sku: "TAS",
		desc:   "Tas tangan kulit sintetis warna biru dengan tali selempang yang bisa dilepas. Muat ponsel, dompet, dan pouch kecil.",
		descEN: "Blue faux leather handbag with a detachable shoulder strap. Fits a phone, wallet and a small pouch.",
		price:  289000, compare: 90000, weight: 600, stock: []int{8},
		image: "womens-bags/blue-women's-handbag", photos: 3,
	},
	{
		name: "Tas Kulit Cokelat", en: "Brown Leather Bag", category: "Tas Wanita", sku: "TAS",
		desc:   "Tas bahu dari kulit asli yang makin cantik seiring waktu. Ruang utama luas dengan saku resleting di dalam.",
		descEN: "Genuine leather shoulder bag that ages beautifully. Roomy main compartment with an inner zip pocket.",
		price:  649000, weight: 800, stock: []int{2},
		image: "womens-bags/heshe-women's-leather-bag", photos: 3,
	},
	{
		name: "Ransel Kulit Putih", en: "White Faux Leather Backpack", category: "Tas Wanita", sku: "TAS",
		desc:   "Ransel mini berbahan kulit sintetis putih, ringan dan praktis untuk jalan-jalan.",
		descEN: "Light, handy mini backpack in white faux leather for days out.",
		price:  259000, weight: 550, stock: []int{15},
		image: "womens-bags/white-faux-leather-backpack", photos: 3,
	},
	{
		name: "Tas Tangan Hitam", en: "Black Handbag", category: "Tas Wanita", sku: "TAS",
		desc:   "Tas tangan hitam berstruktur yang cocok untuk kerja. Tutup magnet dan kaki logam di bagian bawah.",
		descEN: "Structured black handbag for work, with a magnetic flap and metal feet underneath.",
		price:  319000, weight: 650, stock: []int{0},
		image: "womens-bags/women-handbag-black", photos: 3,
	},
	// Sepatu Wanita
	{
		name: "Sandal Selop Hitam Cokelat", en: "Black & Brown Slides", category: "Sepatu Wanita", sku: "SPW",
		desc:    "Sandal selop dengan alas empuk dan tali lebar. Nyaman untuk di rumah maupun jalan santai.",
		descEN:  "Cushioned slides with a wide strap, comfy at home or out and about.",
		options: []string{"Ukuran"}, optionsEN: []string{"Size"}, values: [][]string{womenShoe},
		price: 89000, weight: 400, stock: []int{20, 25, 30, 18, 10},
		image: "womens-shoes/black-&-brown-slipper", photos: 3,
	},
	{
		name: "Sepatu Hak Emas", en: "Gold Heels", category: "Sepatu Wanita", sku: "SPW",
		desc:    "Sepatu hak 7 cm warna emas untuk pesta. Bantalan busa di bagian depan supaya tidak cepat pegal.",
		descEN:  "7 cm gold party heels with foam padding at the front for longer wear.",
		options: []string{"Ukuran"}, optionsEN: []string{"Size"}, values: [][]string{womenShoe},
		price: 299000, compare: 100000, weight: 700, stock: []int{3, 5, 4, 2, 1},
		image: "womens-shoes/golden-shoes-woman", photos: 3,
	},
	{
		name: "Sepatu Merah Klasik", en: "Classic Red Shoes", category: "Sepatu Wanita", sku: "SPW",
		desc:    "Sepatu pantofel merah dengan hak rendah, nyaman untuk kerja seharian.",
		descEN:  "Low-heeled red pumps, comfortable for a full day at work.",
		status:  entity.ProductArchived,
		options: []string{"Ukuran"}, optionsEN: []string{"Size"}, values: [][]string{womenShoe},
		price: 249000, weight: 650, stock: []int{1, 0, 2, 0, 0},
		image: "womens-shoes/red-shoes", photos: 3,
	},
	// Perhiasan
	{
		name: "Anting Kristal Hijau", en: "Green Crystal Earrings", category: "Perhiasan", sku: "PRH",
		desc:   "Anting tusuk dengan kristal hijau zamrud. Kait berlapis perak, aman untuk kulit sensitif.",
		descEN: "Stud earrings with emerald green crystals and silver-plated, skin-friendly posts.",
		price:  129000, weight: 50, stock: []int{24},
		image: "womens-jewellery/green-crystal-earring", photos: 3,
	},
	{
		name: "Anting Tropis", en: "Tropical Earrings", category: "Perhiasan", sku: "PRH",
		desc:   "Anting gantung bermotif tropis yang ringan dan ceria untuk gaya liburan.",
		descEN: "Light, cheerful drop earrings with a tropical motif for a holiday look.",
		price:  79000, compare: 20000, weight: 40, stock: []int{40},
		image: "womens-jewellery/tropical-earring", photos: 3,
	},
	// Kacamata
	{
		name: "Kacamata Hitam Klasik", en: "Classic Sunglasses", category: "Kacamata", sku: "KCM",
		desc:   "Kacamata hitam dengan lensa UV400 dan bingkai ringan. Dilengkapi kotak dan lap lensa.",
		descEN: "Sunglasses with UV400 lenses and a light frame. Comes with a case and lens cloth.",
		price:  149000, weight: 150, stock: []int{30},
		image: "sunglasses/classic-sun-glasses", photos: 3,
	},
	{
		name: "Kacamata Hitam Bulat", en: "Round Sunglasses", category: "Kacamata", sku: "KCM",
		desc:   "Kacamata bingkai bulat bergaya retro dengan lensa terpolarisasi yang mengurangi silau.",
		descEN: "Retro round sunglasses with polarised lenses that cut glare.",
		price:  169000, compare: 40000, weight: 140, stock: []int{4},
		image: "sunglasses/black-sun-glasses", photos: 3,
	},
	// Jam Tangan
	{
		name: "Jam Tangan Tali Kulit Cokelat", en: "Brown Leather Strap Watch", category: "Jam Tangan", sku: "JAM",
		desc:   "Jam tangan analog dengan tali kulit cokelat dan kaca mineral. Tahan percikan air.",
		descEN: "Analogue watch with a brown leather strap and mineral glass. Splash resistant.",
		price:  389000, compare: 110000, weight: 200, stock: []int{7},
		image: "mens-watches/brown-leather-belt-watch", photos: 3,
	},
	// Kecantikan
	{
		name: "Palet Eyeshadow dengan Cermin", en: "Eyeshadow Palette with Mirror", category: "Kecantikan", sku: "KCN",
		desc:   "Palet 12 warna dari nude hingga smokey, teksturnya lembut dan mudah dibaurkan. Ada cermin di tutupnya.",
		descEN: "12 shades from nude to smoky, soft and easy to blend, with a mirror in the lid.",
		price:  99000, weight: 120, stock: []int{35},
		image: "beauty/eyeshadow-palette-with-mirror", photos: 1,
	},
	{
		name: "Lipstik Merah Matte", en: "Red Matte Lipstick", category: "Kecantikan", sku: "KCN",
		desc:   "Lipstik matte warna merah klasik yang tahan lama dan tidak membuat bibir kering.",
		descEN: "Long-lasting classic red matte lipstick that won't dry your lips.",
		price:  69000, weight: 30, stock: []int{50},
		image: "beauty/red-lipstick", photos: 1,
	},
	{
		name: "Kutek Merah", en: "Red Nail Polish", category: "Kecantikan", sku: "KCN",
		desc:   "Kutek merah cepat kering dengan hasil mengilap. Satu botol 10 ml.",
		descEN: "Quick-dry glossy red nail polish, 10 ml.",
		price:  35000, weight: 40, stock: []int{3},
		image: "beauty/red-nail-polish", photos: 1,
	},
	// Rumah & Dapur
	{
		name: "Pot Tanaman Keramik", en: "Ceramic Plant Pot", category: "Dekorasi Rumah", sku: "DKR",
		desc:   "Pot keramik dengan lubang drainase dan tatakan. Pas untuk tanaman hias meja.",
		descEN: "Ceramic pot with a drainage hole and saucer, sized for desk plants.",
		price:  85000, weight: 900, stock: []int{16},
		image: "home-decoration/plant-pot", photos: 3,
	},
	{
		name: "Lampu Meja Minimalis", en: "Minimalist Table Lamp", category: "Dekorasi Rumah", sku: "DKR",
		desc:   "Lampu meja dengan kap kain dan cahaya hangat. Fitting E27, bohlam dijual terpisah.",
		descEN: "Table lamp with a fabric shade and warm light. E27 fitting, bulb sold separately.",
		price:  239000, compare: 60000, weight: 1500, stock: []int{5},
		image: "home-decoration/table-lamp", photos: 1,
	},
	{
		name: "Spatula Bambu", en: "Bamboo Spatula", category: "Peralatan Dapur", sku: "DPR",
		desc:   "Spatula dari bambu alami yang tidak menggores wajan antilengket.",
		descEN: "Natural bamboo spatula that won't scratch non-stick pans.",
		price:  25000, weight: 80, stock: []int{60},
		image: "kitchen-accessories/bamboo-spatula", photos: 1,
	},
	{
		name: "Wajan Baja Karbon 30 cm", en: "30 cm Carbon Steel Wok", category: "Peralatan Dapur", sku: "DPR",
		desc:   "Wajan baja karbon untuk menumis dengan api besar. Makin sering dipakai, makin antilengket.",
		descEN: "Carbon steel wok for high-heat stir-frying; it gets more non-stick with use.",
		price:  179000, weight: 1800, stock: []int{9},
		image: "kitchen-accessories/carbon-steel-wok", photos: 1,
	},
	{
		name: "Talenan Kayu", en: "Wooden Chopping Board", category: "Peralatan Dapur", sku: "DPR",
		desc:   "Talenan kayu solid yang tebal dan awet, dengan alur penampung air di tepinya.",
		descEN: "Thick, durable solid wood board with a juice groove around the edge.",
		price:  95000, weight: 1200, stock: []int{14},
		image: "kitchen-accessories/chopping-board", photos: 1,
	},
	{
		name: "Blender Serbaguna", en: "Multi-purpose Blender", category: "Peralatan Dapur", sku: "DPR",
		desc:   "Blender 1,5 liter dengan 3 tingkat kecepatan dan tombol pulse. Pisau baja tahan karat.",
		descEN: "1.5 litre blender with 3 speeds and pulse, with stainless steel blades.",
		price:  459000, compare: 150000, weight: 3200, stock: []int{2},
		image: "kitchen-accessories/boxed-blender", photos: 3,
		highlights: []string{"Kapasitas", "Tingkat Kecepatan", "Bahan Pisau"},
		specs: [][]string{
			{"Kapasitas", "Capacity", "1,5 liter", "1.5 litres"},
			{"Tingkat Kecepatan", "Speed Settings", "3, ditambah tombol pulse", "3, plus pulse"},
			{"Bahan Pisau", "Blade Material", "Baja tahan karat", "Stainless steel"},
		},
	},
	// Handphone
	{
		name: "Realme C35", en: "Realme C35", category: "Handphone", sku: "HP",
		desc:    "Layar lebar Full HD+ dan baterai tahan seharian dalam bodi tipis.",
		descEN:  "A large Full HD+ screen and all-day battery in a slim body.",
		options: []string{"Memori"}, optionsEN: []string{"Memory"}, values: [][]string{{"4 GB / 64 GB", "4 GB / 128 GB"}},
		price: 1999000, compare: 200000, weight: 400, stock: []int{9, 6},
		image: "smartphones/realme-c35", photos: 3,
		highlights: []string{"Layar", "RAM", "Baterai", "Kamera Belakang"},
		specs: [][]string{
			{"Merek", "Brand", "Realme"},
			{"Layar", "Display", "6,6 inci IPS LCD, Full HD+", "6.6-inch IPS LCD, Full HD+"},
			{"Prosesor", "Processor", "Unisoc Tiger T616"},
			{"RAM", "", "4 GB"},
			{"Memori Internal", "Storage", "64 GB atau 128 GB, bisa ditambah microSD", "64 GB or 128 GB, expandable with microSD"},
			{"Kamera Belakang", "Rear Camera", "50 MP + 2 MP + 0,3 MP", "50 MP + 2 MP + 0.3 MP"},
			{"Kamera Depan", "Front Camera", "8 MP"},
			{"Baterai", "Battery", "5000 mAh, pengisian cepat 18 W", "5000 mAh, 18 W fast charging"},
			{"Sistem Operasi", "Operating System", "Android 11"},
			{"Jaringan", "Network", "4G LTE"},
			{"Kartu SIM", "SIM Card", "Dua nano-SIM", "Dual nano-SIM"},
		},
	},
	// Olahraga
	{
		name: "Bola Basket", en: "Basketball", category: "Olahraga", sku: "OLR",
		desc:   "Bola basket ukuran 7 dengan grip karet yang mantap, untuk lapangan indoor maupun outdoor.",
		descEN: "Size 7 basketball with a firm rubber grip, for indoor and outdoor courts.",
		price:  189000, weight: 650, stock: []int{12},
		image: "sports-accessories/basketball", photos: 1,
	},
	{
		name: "Bola Sepak", en: "Football", category: "Olahraga", sku: "OLR",
		desc:   "Bola sepak ukuran 5 dengan jahitan mesin yang kuat.",
		descEN: "Size 5 football with strong machine stitching.",
		price:  159000, compare: 40000, weight: 450, stock: []int{20},
		image: "sports-accessories/football", photos: 1,
	},
	{
		name: "Kok Bulu Tangkis (12 pcs)", en: "Feather Shuttlecocks (12 pcs)", category: "Olahraga", sku: "OLR",
		desc:   "Satu slop isi 12 kok bulu angsa dengan laju stabil, untuk latihan dan pertandingan.",
		descEN: "A tube of 12 goose-feather shuttlecocks with stable flight, for practice and matches.",
		price:  115000, weight: 200, stock: []int{1},
		image: "sports-accessories/feather-shuttlecock", photos: 1,
	},
}
