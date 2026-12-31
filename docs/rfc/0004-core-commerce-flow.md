# RFC 0004: Alur Bisnis Inti (Katalog sampai Pengiriman)

- **Status:** Draft
- **Penulis:**
- **Tanggal:** 2026-12-28
- **Terkait:** RFC 0001 (domain & status pesanan), RFC 0002 (konvensi server), RFC 0003 (UI); [ROADMAP](../ROADMAP.md)

## Ringkasan

RFC ini merinci alur bisnis inti toko: produk dan varian, stok, keranjang, checkout, pesanan, pembayaran, dan pengiriman. Isinya mencakup model data, aturan bisnis, transisi status, dan daftar endpoint. Tujuannya agar server dan UI bisa dikerjakan per modul dengan kontrak yang sama.

Auth (login admin dan customer) dibahas di [RFC 0006](0006-auth.md). RFC ini hanya mengasumsikan ada `customer_id` opsional dan endpoint admin yang dilindungi.

## Asumsi

Asumsi ini dipakai sampai diputuskan lain. Kalau ada yang berubah, cukup ubah baris di tabel ini beserta bagian yang terdampak.

| # | Asumsi | Dampak kalau diubah |
|---|---|---|
| A1 | **Single seller.** Satu toko, satu gudang/alamat asal pengiriman. | Marketplace butuh tabel `sellers` dan pesanan dipecah per seller. |
| A2 | **Uang memakai `shopspring/decimal`** (diputuskan 2026-12-28, mengikuti SA-POS): kolom `numeric(18,2)`, `decimal.Decimal` di Go (`internal/pkg/money`), string desimal di JSON (`"75000"`), helper BigInt di TS (`@sa-ecommerce/api` `money.ts`). Nilai yang diterima rupiah bulat (`money.Decimals = 0`) karena Midtrans hanya menerima rupiah bulat. Menutup pertanyaan no. 2 di RFC 0002. | Semua kolom harga, total, dan pembayaran. |
| A3 | **Setiap produk punya minimal satu varian.** Produk tanpa pilihan (ukuran/warna) punya satu varian default. Harga, berat, dan stok ada di varian. | Query katalog dan keranjang. |
| A4 | **Guest boleh checkout** dengan nama, email, dan nomor HP. Akun customer opsional. | Order wajib punya `customer_id`, alur checkout jadi butuh login. |
| A5 | **Pembayaran memakai Midtrans Snap** (VA, e-wallet, QRIS, kartu dalam satu halaman). | Ganti adapter `payment` (mis. Xendit). Model data tetap. |
| A6 | **Ongkir memakai Biteship** (tarif banyak kurir lewat satu API). Resi diinput manual oleh admin di MVP. | Ganti adapter `shipping` (mis. RajaOngkir). |
| A7 | Harga sudah termasuk pajak. Belum ada voucher atau diskon di MVP, tapi kolom `discount` disiapkan. | Perhitungan total di checkout. |
| A8 | Batas waktu bayar **24 jam**, sama dengan masa berlaku transaksi Midtrans. | Worker kedaluwarsa dan konfigurasi Midtrans. |

## Gambaran Alur

```
Admin                         Pembeli (front)                    Sistem
─────                         ───────────────                    ──────
Buat kategori & produk  ──►   Lihat katalog / cari
Atur varian, harga, stok      Tambah ke keranjang
                              Isi alamat, pilih kurir   ──►  Hitung ongkir (Biteship)
                              Buat pesanan              ──►  Reservasi stok, order PENDING_PAYMENT
                              Bayar (Midtrans Snap)     ──►  Webhook: PAID, stok dipotong
Proses pesanan (PROCESSING)
Input resi (SHIPPED)    ──►   Lacak pesanan
Tandai diterima (DELIVERED)                             ──►  Otomatis COMPLETED setelah 3 hari
                                                        ──►  Tidak dibayar 24 jam: EXPIRED, stok dilepas
```

## 1. Katalog

### Model data

```
products
  id               uuid PK
  category_id      uuid FK categories (RESTRICT)
  name             text
  slug             text UNIQUE
  description      text            -- teks biasa (lihat Catatan Implementasi)
  status           text            -- draft | active | archived
  option_names     jsonb           -- mis. ["Ukuran","Warna"], maksimal 3, [] untuk varian default
  created_at, updated_at

product_variants
  id               uuid PK
  product_id       uuid FK products (CASCADE)
  sku              text UNIQUE
  options          jsonb           -- mis. {"Ukuran":"M","Warna":"Merah"}, {} untuk varian default
  price            numeric(18,2)   -- rupiah, > 0
  compare_at_price numeric(18,2) NULL -- harga coret, harus > price
  weight_gram      int             -- > 0, dipakai untuk ongkir
  stock_on_hand    int             -- stok fisik
  stock_reserved   int             -- dipesan tapi belum dibayar
  is_active        bool
  sort_order       int
  created_at, updated_at
  CHECK (stock_reserved >= 0 AND stock_on_hand >= stock_reserved)
  UNIQUE (product_id, options)

product_images
  id, product_id FK (CASCADE), variant_id FK NULL, object_key, url, alt, sort_order, created_at

product_specs       -- mis. RAM: 8 GB
  product_id FK (CASCADE), sort_order, name, value, translations jsonb
  PK (product_id, sort_order)

category_specs      -- baris yang ditawarkan form produk, tanpa isi
  category_id FK (CASCADE), sort_order, name, translations jsonb
  PK (category_id, sort_order)
```

### Aturan

- Slug dibuat dari nama, sama seperti kategori. Slug bentrok menghasilkan `409 PRODUCT_SLUG_TAKEN`.
- Produk tampil di front hanya jika `status = active`, punya minimal satu varian aktif, dan kategorinya aktif.
- Stok tersedia dihitung sebagai `stock_on_hand - stock_reserved`. Front hanya menampilkan "tersedia/habis/sisa sedikit", bukan angka pasti.
- Produk yang pernah dipesan tidak boleh dihapus, hanya di-`archived`. Histori pesanan memakai snapshot (lihat bagian 4).
- Gambar disimpan di object storage S3-compatible. Server menerima upload multipart, memvalidasi tipe (JPEG/PNG/WebP) dan ukuran (maks 5 MB), lalu menyimpan `object_key`. Tipe dibaca dari isi file, bukan dari ekstensi atau `Content-Type` kiriman klien, dan gambar didekode utuh (maks 25 megapiksel) sehingga file yang hanya berawalan seperti gambar ditolak. WebP bergerak tidak diterima. `/uploads` disajikan dengan `nosniff` dan CSP `sandbox`; driver object storage nanti harus memberi header yang sama.

### Spesifikasi produk

Ditambahkan 2026-12-30, untuk barang seperti handphone yang perlu data teknis selain deskripsi.

- Spesifikasi adalah daftar nama dan isi, maksimal 50 baris. Nama maksimal 60 karakter dan tidak boleh sama dalam satu produk, isi maksimal 500 karakter. Urutannya mengikuti form.
- Teks bahasa lain boleh kosong per kolom; yang kosong memakai teks bahasa Indonesia, karena "8 GB" tidak perlu diterjemahkan.
- Kategori bisa punya baris bawaan. Form produk menampilkannya saat kategori dipilih. Kategori tanpa baris memakai milik induk terdekat yang punya. Baris ini hanya bantuan mengisi: mengubahnya tidak mengubah produk yang sudah ada, dan baris yang isinya kosong tidak disimpan.
- Baris bisa ditandai sebagai unggulan (`is_highlight`), maksimal 4 per produk. Di halaman produk baris ini tampil sebagai kotak di atas daftar dan tidak diulang di daftar. Tanpa tanda, tidak ada kotak. Tanda pada baris kategori menjadi nilai awal di form produk.
- Yang membedakan harga atau stok (warna, memori) tetap memakai opsi varian, bukan spesifikasi.
- Tampil di halaman produk, di JSON-LD sebagai `additionalProperty`, dan ikut disimpan di snapshot pesanan.
- Belum ada: filter produk menurut spesifikasi dan perbandingan produk.

### Produk terkait

Bagian "Mungkin Kamu Juga Suka" di bawah halaman produk, dari `GET /v1/products/:id/related`.

- Urutan: yang ada stoknya dulu, lalu kategori yang sama, lalu kategori lain di bawah induk teratas yang sama, lalu harga yang paling dekat (rasio, bukan selisih).
- Maksimal 10 produk. Kalau yang terkait kurang dari 5, sisanya diisi produk dari kategori lain sampai 5, supaya barisnya penuh.
- Kandidat dibatasi: per kategori hanya 12 produk yang dibuat tepat sebelum dan 12 tepat sesudahnya, lewat indeks `idx_products_category_created`. Biayanya tetap walau produknya jutaan, dan tiap produk mendapat daftar yang berbeda.
- Belum ada: produk yang sering dibeli bersamaan.

## 2. Stok

Setiap perubahan stok dicatat di ledger agar bisa diaudit:

```
stock_movements
  id, variant_id FK, delta_on_hand int, delta_reserved int,
  reason text      -- adjustment | order_reserve | order_commit | order_release
  ref_type, ref_id -- mis. ("order", <order_id>)
  note, actor_id NULL, created_at
```

| Kejadian | on_hand | reserved |
|---|---|---|
| Admin menambah/mengurangi stok | ± n | 0 |
| Pesanan dibuat | 0 | + qty |
| Pesanan dibayar | − qty | − qty |
| Pesanan batal/kedaluwarsa sebelum bayar | 0 | − qty |
| Pesanan batal setelah bayar (refund) | + qty (kalau barang kembali) | 0 |

Reservasi dilakukan dengan update bersyarat di dalam transaksi pembuatan pesanan. Tidak ada read-then-write:

```sql
UPDATE product_variants
SET stock_reserved = stock_reserved + $qty
WHERE id = $id AND is_active AND stock_on_hand - stock_reserved >= $qty;
-- 0 baris terpengaruh → OUT_OF_STOCK, seluruh transaksi di-rollback
```

Varian diproses berurutan menurut `id` untuk menghindari deadlock antar checkout.

## 3. Keranjang

```
carts       id, token text UNIQUE, customer_id NULL, expires_at, created_at, updated_at
cart_items  id, cart_id FK (CASCADE), variant_id FK, quantity int (1..99), created_at, updated_at
            UNIQUE (cart_id, variant_id)
```

- Keranjang disimpan di server. Guest diidentifikasi dengan `token` acak (32 byte).
- Front menyimpan token di cookie `httpOnly` miliknya sendiri, lalu meneruskannya ke API lewat header `X-Cart-Token` dari `+page.server.ts`/form action. Token tidak pernah dibaca JavaScript di browser.
- Keranjang hanya menyimpan `variant_id` dan jumlah. Harga dan stok selalu dibaca ulang dari katalog saat keranjang ditampilkan, dan item yang bermasalah (habis, nonaktif, stok kurang) ditandai.
- Masa berlaku 30 hari sejak update terakhir. Saat customer login, keranjang guest digabung ke keranjang akunnya (jumlah dijumlahkan, dibatasi stok).

## 4. Checkout & Pesanan

### Langkah checkout

1. **Kontak & alamat.** Nama, email, HP, alamat lengkap, dan area tujuan (dari pencarian area Biteship). Pembeli yang login tidak mengisi kontak: server selalu memakai nama, email, dan HP akunnya; HP hanya diminta bila akun dan alamatnya belum punya.
2. **Pilih kurir.** Server menghitung total berat dari keranjang lalu meminta tarif ke Biteship.
3. **Review & buat pesanan.** `POST /v1/checkout/orders` dengan header `Idempotency-Key`.
4. **Bayar.** Respons berisi `snap_token`/`redirect_url` Midtrans.

Saat membuat pesanan, server **menghitung ulang semuanya** dan tidak percaya angka dari klien: harga varian, ongkir (tarif diambil ulang dan dicocokkan dengan kurir yang dipilih), dan total. Kalau harga berubah sejak keranjang ditampilkan, server menolak dengan `409 PRICE_CHANGED` dan UI menampilkan harga baru.

Dalam satu transaksi: reservasi stok → insert `orders` + `order_items` → catat `stock_movements` → kosongkan keranjang. Pembuatan transaksi Midtrans dilakukan setelah commit. Kalau gagal, pesanan tetap ada dan pembeli bisa mencoba bayar lagi dari halaman pesanan.

### Model data

```
orders
  id               uuid PK
  order_no         text UNIQUE     -- SA-YYMMDD-XXXXX (5 karakter acak base32, tanpa huruf ambigu)
  customer_id      uuid NULL
  access_token     text            -- untuk guest membuka halaman pesanan dari link email
  status           text
  contact_name, email, phone
  shipping_address jsonb           -- snapshot alamat + area id
  courier_code, courier_service, shipping_etd
  subtotal, shipping_cost, discount, total   numeric(18,2)
  total_weight_gram int
  note             text
  idempotency_key  text UNIQUE
  expires_at, paid_at, shipped_at, delivered_at, completed_at, cancelled_at  timestamptz NULL
  cancel_reason    text
  created_at, updated_at

order_items
  id, order_id FK (CASCADE), product_id, variant_id,
  product_name, variant_label, sku, image_url,   -- snapshot
  price numeric(18,2), quantity int, weight_gram int, line_total numeric(18,2)

order_status_histories
  id, order_id FK, from_status, to_status, actor text (system|admin|customer), actor_id NULL, note, created_at
```

### Snapshot produk

Produk bisa berubah setelah dibeli. Pembeli dan toko tetap perlu tahu apa yang ditawarkan saat itu (2026-12-29).

```
product_snapshots
  id, product_id FK, content jsonb, content_hash (dihitung database), created_at
  UNIQUE (product_id, content_hash)

order_item_snapshots
  order_item_id PK, snapshot_id FK, options jsonb, compare_at_price
```

- `content` berisi nama, slug, deskripsi, nama opsi, spesifikasi, terjemahan, kategori, dan semua gambar. Harga, label varian, SKU, dan berat tetap di `order_items`.
- Disimpan di transaksi yang membuat pesanan. Pesanan dari produk yang tidak berubah memakai baris yang sama, jadi deskripsi tidak disalin per pesanan. Baris baru muncul hanya kalau produknya berubah.
- View `product_contents` menyusun isinya, dipakai saat checkout dan oleh migrasi.
- Gambar disimpan sebagai URL. File upload tidak pernah dihapus atau ditimpa; kalau nanti ada pembersihan file, URL di snapshot harus dikecualikan.
- Pesanan lama diberi snapshot hanya kalau produk dan kategorinya belum disimpan ulang sejak dipesan. Sisanya tampil dengan data `order_items` saja (`is_complete: false`).
- Klik produk di detail pesanan membuka `/orders/[no]/items/[variant]`: isi saat dipesan, harga sekarang, dan tombol ke produk live. Kalau produk sudah tidak dijual, tombolnya tidak ada. Aksesnya sama seperti pesanannya.

### Status & transisi

```
PENDING_PAYMENT ──► PAID ──► PROCESSING ──► SHIPPED ──► DELIVERED ──► COMPLETED
       │              │           │
       ├──► EXPIRED   └───────────┴──► CANCELLED (refund manual)
       └──► CANCELLED
```

| Dari | Ke | Oleh | Efek |
|---|---|---|---|
| PENDING_PAYMENT | PAID | sistem (webhook) | Stok dipotong (commit), `paid_at` |
| PENDING_PAYMENT | EXPIRED | sistem (worker/webhook) | Reservasi dilepas |
| PENDING_PAYMENT | CANCELLED | customer/admin | Reservasi dilepas, transaksi Midtrans dibatalkan |
| PAID | PROCESSING | admin | — |
| PAID | CANCELLED | customer | Alasan dan rekening refund (RFC 0019) wajib, `needs_refund`, stok selalu dikembalikan (belum dikemas) |
| PAID, PROCESSING | CANCELLED | admin | Refund manual, stok dikembalikan opsional |
| PROCESSING | *(tetap)* | customer | Hanya **mengajukan** batal; penjual menyetujui (→ CANCELLED) atau menolak |
| PROCESSING | SHIPPED | admin (input resi) | Buat `shipments`, `shipped_at` |
| SHIPPED | DELIVERED | sistem (webhook kurir) / admin | `delivered_at` |
| DELIVERED | COMPLETED | sistem (3 hari) / customer | `completed_at`, poin loyalty untuk pelanggan berakun ([RFC 0015](0015-customers-loyalty.md)) |

Transisi di luar tabel ini ditolak dengan `409 ORDER_INVALID_TRANSITION`. Aturan transisi ditulis sebagai fungsi murni di `entity` dan wajib punya unit test. Update status memakai `WHERE status = <status lama>` agar dua proses tidak bisa mengubah pesanan yang sama bersamaan.

### Pembatalan yang butuh persetujuan penjual

Begitu pesanan diproses (PROCESSING, mulai dikemas), pembeli tidak bisa membatalkan sendiri (2026-12-29):

- `POST /v1/orders/:order_no/cancel` (`{reason}`) dipakai untuk semua keadaan. PENDING_PAYMENT dan PAID langsung CANCELLED. PROCESSING membuat baris `pending` di `order_cancel_requests` dan status pesanan tidak berubah. Jadi kalau admin memproses pesanan tepat saat pembeli menekan batal, hasilnya pengajuan, bukan pembatalan.
- **Satu pengajuan per pesanan** (`order_id` = primary key). Penolakan bersifat final: pengajuan berikutnya dijawab `CANCEL_REQUEST_REJECTED`.
- Selama pengajuan menunggu, pesanan tidak bisa dikirim atau diserahkan (`CANCEL_REQUEST_PENDING`), dan `next_actions` hanya berisi `approve_cancel` dan `reject_cancel`.
- Admin: `POST /v1/admin/orders/:order_no/cancel-request/approve` (`{restock}`) membatalkan dengan alasan pembeli dan menandai `needs_refund`; `…/reject` (`{reason}`) melanjutkan pesanan, alasannya dibaca pembeli. Batal biasa oleh admin ikut menutup pengajuan yang terbuka.
- Daftar pesanan admin punya filter `cancel_requested` dan jumlah `cancel_requests`, dihitung dari partial index `pending` dengan batas 100, bukan dari seluruh tabel.
- Tidak ada persetujuan otomatis: pengajuan menunggu sampai penjual menjawab.

### Perubahan status langsung (SSE)

Halaman pesanan mendengarkan `GET /v1/orders/:order_no/events` (server-sent events), menggantikan pengecekan tiap 5 detik (2026-12-29):

- **Sumber:** trigger di `orders` (status, `needs_refund`), `payments`, `shipments`, `order_cancel_requests`, dan `order_refund_accounts` (termasuk pesanan baru) memanggil `pg_notify('order_events', order_id)`. PostgreSQL mengirimnya saat transaksi commit, jadi semua jalur kode tercakup dan perubahan yang di-rollback tidak pernah terkirim.
- **Server:** satu koneksi `LISTEN` per proses (`driver.OrderEvents`), di luar pool, melayani semua halaman yang terbuka. Aman untuk beberapa instance tanpa Redis. Kalau koneksinya putus, server menyambung lagi dan menyuruh semua halaman membaca ulang.
- **Isi:** event `change` tanpa data. Halaman membaca ulang pesanan lewat jalur biasa, jadi aturan akses hanya ada di satu tempat. Ada ping tiap 25 detik, dan stream ditutup setelah 30 menit supaya akses diperiksa lagi saat browser menyambung ulang.
- **Front:** `/api/orders/[no]/events` meneruskan stream, karena hanya server front yang memegang sesi dan token pesanan guest. Halaman membaca ulang setiap kali stream terbuka, untuk perubahan yang terjadi sebelum tersambung.
- **Tab tersembunyi melepas stream-nya**, karena browser membatasi 6 koneksi per situs di HTTP/1.1. Saat stream mati, halaman memeriksa tiap 30 detik. Pesanan COMPLETED dan CANCELLED tidak membuka stream.
- **Deploy:** proxy tidak boleh menahan stream (`X-Accel-Buffering: no` sudah dikirim untuk nginx), dan batas waktunya harus di atas 25 detik.

### Worker

Worker berjalan di dalam proses server (ticker tiap 1 menit), tanpa queue eksternal di MVP:

- Pesanan `PENDING_PAYMENT` dengan `expires_at < now()` diubah ke EXPIRED. Query memakai `FOR UPDATE SKIP LOCKED` agar aman kalau server berjalan lebih dari satu instance. Pesanan yang gagal diproses dicatat di log, dilewati, dan dicoba lagi menit berikutnya, jadi tidak menahan pesanan lain.
- Pesanan `DELIVERED` lebih dari 3 hari diubah ke COMPLETED.

## 5. Pembayaran

```
payments
  id, order_id FK, provider text ('midtrans'), provider_ref text,   -- transaction_id
  method text NULL, amount numeric(18,2), status text,                    -- pending | paid | failed | expired | refunded
  snap_token, redirect_url, paid_at, created_at, updated_at
  UNIQUE (provider, provider_ref)

payment_notifications
  id, provider, provider_ref, payload jsonb, signature_valid bool, processed_at NULL, created_at
```

- Webhook `POST /v1/payments/midtrans/notifications` mencatat payload mentah ke `payment_notifications` sebelum diproses.
- Signature diverifikasi (`SHA512(order_id + status_code + gross_amount + server_key)`), lalu status dicek ulang ke API Midtrans. Payload webhook tidak dipercaya mentah-mentah.
- `gross_amount` harus sama dengan `orders.total`. Kalau berbeda, pembayaran ditolak dan dicatat.
- Pemrosesan idempoten: notifikasi yang sama boleh datang berkali-kali, transisi status yang sudah terjadi diabaikan.
- **Bayar terlambat** (pesanan sudah EXPIRED): kalau stok masih cukup, reservasi dibuat ulang dan pesanan menjadi PAID. Kalau tidak, pembayaran dicatat sebagai `paid`, pesanan tetap EXPIRED, dan pesanan muncul di daftar "perlu refund" di admin.
- Kredensial Midtrans (server key, mode sandbox/production) diatur lewat env.

### Invoice

`invoices` (`order_id` PK, `number` unik, `issued_at`): satu invoice per pesanan yang dibayar (2026-12-29).

- **Nomor pesanan** acak dan dipakai pembeli. **Nomor invoice** berurutan untuk pembukuan: `SALES_INVOICE`, bawaan `INV-{YYYY}-{SEQ}`, formatnya diatur di Pengaturan → Penomoran ([RFC 0010 §10](0010-inventory.md)).
- Terbit di transaksi yang mengubah pesanan menjadi PAID, paling akhir, jadi nomornya tidak lompat dan tidak kembar. Pesanan yang tidak dibayar tidak punya invoice; pembayaran kedua atau yang terlambat (perlu refund) tidak menerbitkan nomor.
- Isi lainnya diambil dari pesanan, yang sudah menyimpan salinan produk, harga, dan alamat. Nama, logo, dan alamat toko memakai pengaturan saat dibuka.
- Pesanan yang batal setelah dibayar tetap punya invoice, dengan tanda dibatalkan. Belum ada nota kredit.
- Halaman `/orders/[no]/invoice` bisa dicetak atau disimpan sebagai PDF lewat browser, dengan aturan akses yang sama seperti pesanannya. Ini bukan faktur pajak.

## 6. Pengiriman

```
shipments
  id, order_id FK UNIQUE, courier_code, courier_service, tracking_no,
  status text (shipped | delivered), shipped_at, delivered_at, created_at, updated_at
```

- Alamat asal (area Biteship, alamat, kontak) disimpan di pengaturan toko yang bisa diubah admin.
- MVP: tarif dari Biteship, resi diinput manual oleh admin. Memanggil kurir lewat provider: RFC 0022 §4.

### Laporan dari kurir (webhook)

Status sampai datang dari kurir, bukan hanya dari tombol admin (2026-12-29):

- `POST /v1/webhooks/shipping/:provider`: adapter `shipping.Carrier` memverifikasi signature (`ParseNotification`, 401 `SHIPPING_SIGNATURE_INVALID`) dan mengubah callback menjadi `Event` yang sama untuk semua provider.
- `delivered` memindahkan pesanan SHIPPED ke DELIVERED sebagai `system` dengan catatan `delivered by courier`. Paket dicari dari kode kurir + no. resi. Callback berulang, atau yang datang setelah pembeli/admin lebih dulu, tidak mengubah apa pun.
- **Perjalanan paket (2026-12-30):** datanya dari kurir, disimpan di `shipment_events` supaya halaman pesanan tidak memanggil API kurir dan riwayatnya tidak hilang.
  - Langkahnya sama untuk semua provider: `picked_up`, `in_transit`, `out_for_delivery`, `delivery_failed`, dengan lokasi, keterangan, dan waktu dari kurir. Adapter menerjemahkan status providernya. Status di luar itu diabaikan. "Sampai" tetap status pesanan (DELIVERED), jadi tidak dicatat dua kali.
  - Di halaman pesanan hanya langkah terbaru yang tampil. Seluruh perjalanan ada di modal "Lacak paket", yang juga jadi tempat peta kalau nanti provider mengirim posisi kurir (belum dikerjakan: `shipping.Event` belum membawa koordinat).
  - Laporan yang sama (pesanan, resi, langkah, lokasi, waktu) hanya disimpan sekali. Laporan boleh terlambat atau tidak berurutan, karena diurutkan menurut waktu kejadian.
  - Laporan melekat ke nomor resi. Kalau resi dikoreksi, langkah milik resi lama tidak ditampilkan lagi.
  - **Kurir toko** tidak punya pelapor, jadi admin yang mencatat: `POST /v1/admin/orders/:order_no/shipment/events` (`{status, location, note}`, aksi `track`). Untuk kurir provider ditolak (409), supaya sumbernya tetap satu.
  - Trigger memanggil `notify_order_event()`, jadi halaman pembeli dan admin berubah lewat SSE. Pesanan membawa `shipment.events`, terbaru di atas (kosong di daftar).
- **Kurir toko** tidak lewat provider, jadi admin yang menandai sampai. Untuk kurir provider tombol admin tetap ada sebagai cadangan kalau callback tidak datang.
- **Sandbox:** `GET /v1/sandbox/shipments` adalah simulator kurir (hanya development): masukkan no. resi, lalu laporkan tiap langkah sampai "Paket sampai ke penerima". Callback-nya bertanda tangan (`SHIPPING_SANDBOX_SECRET`) dan lewat jalur yang sama dengan webhook. Detail pesanan admin memberi tautannya (`courier_simulator_url`).

## 7. Endpoint

Route publik dipakai front. Route admin dipindah ke prefix `/v1/admin/...` dan dilindungi middleware auth (RFC auth). Endpoint tulis kategori yang sekarang ada di `/v1/categories` ikut dipindah ke `/v1/admin/categories`, sedangkan GET tetap publik.

### Publik

| Method | Path | Keterangan |
|---|---|---|
| GET | `/v1/categories/slug/:slug` | Detail kategori untuk halaman `/categories/[slug]` |
| GET | `/v1/products` | Filter `category`, `q`, `sort` (terbaru, termurah, termahal), pagination |
| GET | `/v1/products/slug/:slug` | Detail produk + varian + gambar |
| GET | `/v1/products/:id/related` | Produk terkait, maksimal 10 |
| POST | `/v1/carts` | Buat keranjang, mengembalikan token |
| GET | `/v1/carts/current` | Header `X-Cart-Token` |
| PUT | `/v1/carts/current/items/:variant_id` | Set jumlah (0 berarti hapus) |
| GET | `/v1/shipping/areas?q=` | Cari area tujuan |
| POST | `/v1/checkout/shipping-rates` | Tarif untuk keranjang + area tujuan |
| POST | `/v1/checkout/orders` | Buat pesanan, header `Idempotency-Key` |
| GET | `/v1/orders/:order_no` | Guest: `?token=`, customer: dari sesi |
| POST | `/v1/orders/:order_no/payment` | Buat ulang transaksi bayar kalau yang lama gagal |
| POST | `/v1/orders/:order_no/cancel` | `{reason}`; langsung batal sebelum PROCESSING, saat PROCESSING menjadi pengajuan |
| GET | `/v1/orders/:order_no/items/:variant_id` | Produk seperti saat dipesan + harga sekarang (`live`) |
| GET | `/v1/orders/:order_no/events` | Stream perubahan pesanan (SSE) |
| GET | `/v1/admin/orders/events` | Stream semua pesanan untuk admin (SSE): event `order` berisi ringkasan pesanan, `resync` bila ada yang terlewat |
| POST | `/v1/payments/midtrans/notifications` | Webhook, tanpa auth, diverifikasi signature |

### Admin

| Method | Path | Keterangan |
|---|---|---|
| CRUD | `/v1/admin/categories` | Pindahan dari route sekarang |
| CRUD | `/v1/admin/products` | Termasuk status draft/active/archived |
| ~~CRUD~~ | ~~`/v1/admin/products/:id/variants`~~ | Diganti: varian disimpan bersama produk (lihat Catatan Implementasi) |
| POST | `/v1/admin/variants/:id/stock-adjustments` | `{delta, note}`, tercatat di ledger |
| POST | `/v1/admin/uploads/images` | Multipart |
| GET | `/v1/admin/orders` | Filter status, tanggal, cari order_no/email |
| GET | `/v1/admin/orders/:id` | Detail + histori status + pembayaran |
| POST | `/v1/admin/orders/:id/{process,ship,deliver,cancel}` | `ship` menerima `{tracking_no}` |
| GET/PUT | `/v1/admin/settings/store` | Alamat asal, kontak toko |

### Kode error baru

`PRODUCT_NOT_FOUND`, `PRODUCT_SLUG_TAKEN`, `VARIANT_NOT_FOUND`, `VARIANT_SKU_TAKEN`, `OUT_OF_STOCK`, `CART_NOT_FOUND`, `CART_EMPTY`, `PRICE_CHANGED`, `SHIPPING_UNAVAILABLE`, `ORDER_NOT_FOUND`, `ORDER_INVALID_TRANSITION`, `IDEMPOTENCY_CONFLICT`, `PAYMENT_SIGNATURE_INVALID`, `PAYMENT_AMOUNT_MISMATCH`. Semua ditambahkan ke `apperror` beserta pesan Indonesianya di `ERROR_MESSAGES`.

## Catatan Implementasi

Penyesuaian saat M1 (katalog) dikerjakan, 2026-12-28:

- **Varian disimpan bersama produk.** `POST/PUT /v1/admin/products` menerima `variants[]`: varian dengan `id` diubah, tanpa `id` dibuat, yang tidak dikirim dihapus (ditolak `VARIANT_IN_USE` bila sudah direferensikan). Lebih cocok dengan satu form produk di admin daripada CRUD varian terpisah. Stok tidak bisa diubah lewat endpoint ini; varian baru boleh membawa `initial_stock` (tercatat di ledger dengan `reason = initial`).
- **Deskripsi berupa teks biasa**, ditampilkan dengan baris baru apa adanya. Tidak perlu sanitasi HTML. Bisa diganti markdown nanti.
- **`product_images` belum punya `variant_id`.** Gambar per varian menyusul bila dibutuhkan.
- **`stock_movements` belum punya `actor_id`**, ditambahkan bersama auth (M2).
- **Upload gambar memakai port `ObjectStorage`** dengan driver disk lokal (`UPLOAD_DIR`, disajikan di `/uploads`). Object storage: RFC 0026.
- **`GET /v1/categories` publik hanya mengembalikan kategori aktif**; admin memakai `GET /v1/admin/categories`.
- Kode error tambahan: `PRODUCT_IN_USE`, `VARIANT_IN_USE`, `STOCK_BELOW_RESERVED`, `IMAGE_INVALID`.

Penyesuaian saat keranjang (M3 tahap 1) dikerjakan, 2026-12-28:

- **Tanpa `POST /v1/carts`.** Keranjang guest dibuat otomatis saat barang pertama ditambahkan. Responsnya membawa `token` sekali itu saja, dan front menyimpannya di cookie `sa_cart` (httpOnly, 30 hari). `GET` tidak pernah membuat keranjang.
- **Endpoint:** `GET /v1/carts/current`, `POST /v1/carts/current/items` (`{variant_id, quantity}`, menambah ke jumlah yang ada), `PUT /v1/carts/current/items/:variant_id` (set jumlah, 0 berarti hapus), `DELETE /v1/carts/current/items/:variant_id`. Semua respons `Cache-Control: private, no-store`.
- **Token disimpan sebagai hash SHA-256** (`carts.token_hash`), sama seperti sesi. Keranjang milik guest *atau* customer, tidak pernah keduanya (`CHECK`). Satu customer punya paling banyak satu keranjang, dan keranjang customer tidak kedaluwarsa.
- **Penggabungan otomatis.** Setiap panggilan yang membawa bearer token customer *dan* `X-Cart-Token` menggabungkan keranjang guest ke keranjang akun, lalu menghapus keranjang guest. Front cukup menghapus cookie `sa_cart` setelah login, dan tidak perlu endpoint merge sendiri. Jumlah dijumlahkan, dibatasi 99 per item dan sisa stok.
- **Batas:** 1–99 per item, 50 baris per keranjang (`CART_FULL`).
- **Stok dicek saat menambah, tidak direservasi.** Jumlah yang melebihi sisa stok ditolak dengan `OUT_OF_STOCK`, disertai `details.available` dan `details.in_cart`. Menurunkan jumlah selalu boleh, supaya baris yang kelebihan bisa disesuaikan.
- **Masalah per baris** dihitung saat dibaca: `unavailable` (produk, varian, atau kategori tidak dijual), `out_of_stock`, dan `insufficient_stock`. Baris bermasalah tidak ikut subtotal dan berat. `max_quantity` memberi tahu UI batas stepper.
- **Badge keranjang di front** dibaca dari cookie `sa_cart_count` yang diperbarui setiap kali keranjang berubah, jadi tidak ada panggilan API per halaman. Halaman yang punya cookie sesi atau keranjang dikirim `private`.
- Kode error tambahan: `CART_FULL`. `CART_NOT_FOUND` tidak dipakai, karena keranjang yang tidak ada dianggap kosong.
- **Belum dikerjakan:** pembersihan keranjang guest yang kedaluwarsa. Barisnya sudah diabaikan saat dibaca; worker penghapusnya menyusul bersama worker kedaluwarsa pesanan (M4).

Keputusan dan penyesuaian saat checkout (M3 tahap 2) dikerjakan, 2026-12-28:

- **A4 dikonfirmasi:** guest boleh checkout dengan nama, email, dan nomor HP.
- **A5 diganti: payment gateway tidak terikat merek.** Server hanya mengenal port `payment.Gateway` (`CreateCheckout`, `ParseNotification`). Adapter dipilih dengan `PAYMENT_PROVIDER`. Pilihan pertama untuk produksi adalah **DOKU** (terpasang, RFC 0022). Untuk development dipakai adapter **`sandbox`** bawaan: halaman bayar tiruan di `/v1/sandbox/payments/:invoice` (bayar dengan VA/QRIS/e-wallet/kartu tiruan, gagal, atau kedaluwarsa) yang mengirim callback ber-HMAC lewat jalur webhook yang sama. Adapter sandbox ditolak saat `COOKIE_SECURE=true`.
- **A6 diganti: courier rate provider tidak terikat merek.** Port `shipping.Carrier` (`Couriers`, `Rates`), dipilih dengan `SHIPPING_PROVIDER`. Biteship dan KiriminAja sudah terpasang (RFC 0022). Untuk development dipakai adapter **`sandbox`**: tiga kurir fiktif dengan tarif per zona (sesama provinsi, sesama pulau, beda pulau) dan per kg.
- **Pilihan kurir dari toko** (pengaturan admin `store_settings.shipping`, `GET/PUT /v1/admin/settings/shipping`): alamat asal, kurir provider yang ditawarkan (kosong berarti semua), **kurir milik toko** dengan area layanan per provinsi/kota/kecamatan/kelurahan (area paling spesifik menang, ongkir dan estimasi per area, batas berat opsional), dan **ambil di toko** (Rp 0, tanpa alamat; `orders.shipping_address` NULL). Tarif dari ketiganya digabung di `POST /v1/checkout/quote`: kurir toko, lalu provider dari yang termurah, lalu ambil di toko. Provider yang gagal tidak memblokir pilihan lain.
- **Endpoint final:** `POST /v1/checkout/quote` (ganti `shipping-rates`; tujuan berupa `address_id` atau alamat yang diketik), `POST /v1/checkout/orders` (header `Idempotency-Key`, query `locale`), `GET /v1/orders/:order_no`, `POST /v1/orders/:order_no/cancel`, `POST /v1/orders/:order_no/pay` (ganti `/payment`), `GET /v1/account/orders`, dan webhook generik `POST /v1/webhooks/payments/:provider` (ganti `/payments/midtrans/notifications`).
- **Akses pesanan guest:** token = HMAC-SHA256(`ORDER_TOKEN_SECRET`, id pesanan), dikirim lewat header `X-Order-Token` dari server front. Tidak disimpan di database (kolom `access_token` dihapus), sehingga retry dengan `Idempotency-Key` yang sama tetap mendapat token yang sama. Token yang salah dijawab `ORDER_NOT_FOUND`, supaya nomor pesanan tidak bisa ditebak-tebak.
- **Satu pembayaran = satu percobaan** di tabel `payments` (`provider`, `invoice_no` = `<order_no>-P<n>`), karena provider menolak nomor invoice yang dipakai ulang. Kolom `snap_token` diganti `redirect_url` yang berlaku untuk semua provider. `payment_notifications` menyimpan setiap callback mentah, termasuk yang signature-nya salah.
- **Pembayaran yang terlambat atau dobel:** pesanan EXPIRED yang dibayar dibuat PAID bila stok masih ada (transisi EXPIRED → PAID oleh sistem). Bila stok tidak cukup, atau pesanan sudah CANCELLED atau sudah dibayar percobaan lain, pesanan ditandai `needs_refund` dan dicatat di riwayat.
- **Total dicek dua kali:** sebelum transaksi (dibandingkan dengan `expected_total` → `PRICE_CHANGED` beserta `details.total`), lalu sekali lagi di bawah lock keranjang. Keranjang yang masih punya baris bermasalah ditolak `CART_NOT_READY`.
- **Worker kedaluwarsa** berjalan tiap menit di proses API (`FOR UPDATE SKIP LOCKED`, satu pesanan per transaksi), melepas reservasi dan menandai percobaan bayar yang tertunda sebagai `expired`.
- **Nomor pesanan** memakai tanggal WIB, dan alfabetnya tanpa 0/O/1/I/L. Awalan, format, dan panjang kode acaknya bisa diubah di Pengaturan → Penomoran (RFC 0010 §10). Kalau nomor acaknya kebetulan sudah terpakai, checkout mencoba nomor lain (maks. 5 kali).
- Kode error tambahan: `CART_EMPTY`, `CART_NOT_READY`, `ORDER_EXPIRED`, `PAYMENT_UNAVAILABLE`.
- **Metode bayar dipilih di toko, kodenya tampil di halaman pesanan** (2026-12-29, mengganti alur "langsung ke halaman bayar"):
  - `Gateway.Options()` memberi daftar metode (`va`, `qris`, `ewallet`, `card`), dibaca front lewat `GET /v1/checkout/payment-methods`. Gateway yang memakai halaman bayarnya sendiri mengembalikan daftar kosong, dan alur redirect lama tetap berlaku.
  - `POST /v1/checkout/orders` dan `POST /v1/orders/:order_no/pay` menerima `payment_method`. VA dan QRIS menghasilkan kode (nomor VA atau teks QR) yang disimpan di tabel `payment_codes` dan dikirim di `order.payment.code` + `code_kind` selama masih bisa dibayar. E-wallet dan kartu tetap lewat `redirect_url`.
  - Kalau `payment_method` kosong, pesanan tetap dibuat dan halaman pesanan meminta pembeli memilih metode.
  - Ganti metode membuat percobaan baru dan menutup yang lama, jadi hanya satu kode yang berlaku. Uang yang telanjur masuk ke kode lama tetap diterima, atau ditandai `needs_refund`.
  - Halaman pesanan berubah sendiri begitu pembayaran masuk (lihat §4, "Perubahan status langsung").
  - Sandbox: `GET /v1/sandbox/payments` adalah simulator tempat kode dimasukkan, lalu dibayar, digagalkan, atau dibuat kedaluwarsa. Nomor VA-nya berawalan `99` dan teks QR-nya bukan QRIS asli, jadi tidak bisa dibayar sungguhan. `/v1/sandbox/payments/:invoice` hanya untuk e-wallet dan kartu.
- **Belum dikerjakan:** pembersihan keranjang guest. Adapter DOKU, Biteship, dan KiriminAja: RFC 0022.

Keputusan dan penyesuaian saat pengelolaan pesanan (M5 tahap 1) dikerjakan, 2026-12-28:

- **Endpoint admin memakai nomor pesanan**, bukan id: `GET /v1/admin/orders` (filter `status` (boleh beberapa, dipisah koma), `needs_refund`, `q` = nomor/nama/email/HP/resi, `from`/`to` tanggal WIB, `customer_id` = pesanan satu pelanggan (RFC 0015); respons membawa jumlah per status dan jumlah "perlu refund"), `GET /v1/admin/orders/:order_no`, `POST …/process`, `POST …/ship` (`{tracking_no, note}`), `PUT …/shipment` (koreksi resi selama SHIPPED), `POST …/deliver`, `POST …/cancel` (`{reason, restock}`), `POST …/refund-done` (`{note}`). Respons admin membawa `next_actions` supaya UI tidak menebak aturan transisi.
- **`shipments` disederhanakan:** satu baris per pesanan (kurir, layanan, `tracking_no`). Waktu tiap langkah disimpan di `orders` (`processing_at`, `shipped_at`, `delivered_at`, `completed_at`) beserta `cancel_reason`, jadi kolom status dan waktu di `shipments` tidak dipakai. Pesanan lama diisi dari riwayat status saat migrasi.
- **Resi wajib** kecuali dikirim kurir toko. Resi dirapikan (spasi dibuang, huruf besar), hanya huruf, angka, `- / .`, maks. 50.
- **Ambil di toko tidak pernah SHIPPED:** PROCESSING ("disiapkan") langsung ke DELIVERED ("sudah diambil") oleh admin. Aturan ini ada di `Order.CanMove` dan diuji.
- **Pembeli bisa menekan "Sudah saya terima"** hanya saat DELIVERED (`POST /v1/orders/:order_no/complete`), lalu pesanan COMPLETED. Selama SHIPPED ditolak `ORDER_INVALID_TRANSITION` dan tombolnya tidak tampil, karena paket masih di jalan (diubah 2026-12-30, sebelumnya boleh sejak SHIPPED). Kalau laporan "sampai" dari kurir tidak datang, atau dikirim kurir toko, admin yang menandai sampai.
- **Batal oleh admin setelah dibayar:** alasan wajib, pesanan ditandai `needs_refund` (uang dikembalikan manual), stok dikembalikan ke `stock_on_hand` hanya bila `restock` dicentang (ledger `order_restock`). Batal sebelum dibayar melepas reservasi seperti biasa.
- **Worker** yang sama juga menyelesaikan pesanan DELIVERED lebih dari 3 hari (`FOR UPDATE SKIP LOCKED`, satu pesanan per transaksi).
- Riwayat yang tidak mengubah status (refund selesai, koreksi resi) hanya terlihat di admin, tidak di halaman pembeli.
- Memanggil kurir dan pelacakan otomatis: RFC 0022. Email notifikasi: RFC 0020.

## Alternatif yang Dipertimbangkan

- **Stok terpisah di tabel `inventories`** (RFC 0001). Ditunda: single gudang (A1) membuat kolom di varian cukup, dan pemindahan ke tabel per gudang nanti cukup satu migrasi.
- **Reservasi stok saat masuk keranjang.** Ditolak: stok bisa "terkunci" oleh keranjang yang ditinggal. Reservasi baru dibuat saat pesanan dibuat.
- **Keranjang di localStorage.** Ditolak: tidak bisa divalidasi server dan tidak ikut saat pindah perangkat setelah login.
- **Queue eksternal (Redis/RabbitMQ) untuk worker.** Belum perlu. Ticker di proses dengan `SKIP LOCKED` cukup sampai volume besar.

## Dampak

- **Keamanan:** harga dihitung ulang di server, signature webhook diverifikasi, token keranjang dan akses pesanan acak dan tidak bisa ditebak, idempotency untuk checkout.
- **Konsistensi:** reservasi stok bersyarat dalam transaksi mencegah overselling, dan ledger stok bisa direkonsiliasi dengan `stock_on_hand`.
- **Migrasi:** route tulis kategori pindah ke `/v1/admin/categories`, jadi admin UI dan `@sa-ecommerce/api` ikut diubah.
- **Operasional:** butuh akun DOKU dan Biteship atau KiriminAja untuk produksi (cara memasang: RFC 0022 §5) (sandbox bawaan untuk dev), object storage, dan email untuk notifikasi pesanan guest. Webhook pembayaran butuh URL publik; di lokal pakai adapter sandbox atau tunnel.

## Pertanyaan Terbuka

1. Konfirmasi asumsi A1 sampai A8, terutama guest checkout (A4), Midtrans (A5), dan Biteship (A6).
2. ~~Object storage yang dipakai?~~ Dipilih Owner di dashboard (RFC 0026).
3. ~~Layanan email untuk konfirmasi pesanan?~~ Mailjet (RFC 0020).
4. Perlukah batas jumlah per produk per pesanan (mis. untuk barang promo)?
5. Refund: cukup manual di dashboard Midtrans di MVP, atau perlu API refund?

## Rencana Implementasi

Urutan dan progresnya dilacak di [ROADMAP](../ROADMAP.md). Setiap modul dikerjakan sebagai satu slice lengkap mengikuti RFC 0002 (migrasi, entity, repository, usecase + test, handler, swagger, `pnpm gen:api`, lalu UI).
