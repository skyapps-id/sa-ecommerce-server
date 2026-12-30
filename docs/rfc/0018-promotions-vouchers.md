# RFC 0018: Promosi & Voucher

- **Status:** Implemented
- **Tanggal:** 2026-12-30
- **Terkait:** [RFC 0004](0004-core-commerce-flow.md) (checkout), [RFC 0009](0009-flash-sale.md) (flash sale), [RFC 0015](0015-customers-loyalty.md) (golongan), [RFC 0017](0017-general-ledger.md) (jurnal)

## Ringkasan

Toko bisa membuat promosi dengan dua cara pakai: **otomatis** (langsung terpasang saat keranjang memenuhi syarat) dan **voucher** (pembeli memasukkan atau memilih kode). Keduanya memakai satu engine: cek syarat, hitung potongan, pilih kombinasi terbaik, lalu klaim kuota saat pesanan dibuat. Konsep engine mengikuti modul promotion SA-ERP, dengan penyesuaian untuk toko online.

## Istilah

| Istilah | Arti |
|---|---|
| Promosi | Aturan potongan: syarat, bentuk potongan, jadwal, dan batas pakai |
| Cara pakai | `auto` (tanpa kode) atau `voucher` (butuh kode) |
| Kode voucher | Kunci untuk membuka promosi `voucher`. Satu promosi bisa punya banyak kode |
| Voucher Saya | Promosi otomatis dan voucher yang bisa dipakai seorang pelanggan: yang ditujukan untuknya, yang dibagikan toko, dan yang kodenya ia simpan |

## Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| P1 | Satu promosi punya tepat **satu** bentuk potongan. "Diskon 10% dan gratis ongkir" dibuat sebagai dua promosi yang boleh digabung. | Sama dengan SA-ERP; aturan tetap mudah dibaca. |
| P2 | Bentuk potongan: persen (dengan maksimal rupiah), nominal, beli X gratis Y, dan gratis ongkir (dengan maksimal rupiah). | `sliding_fixed` dan `free_item` milik SA-ERP belum dipakai; lihat "Belum termasuk". |
| P3 | Item flash sale tidak ikut dihitung: tidak dipotong dan tidak menambah minimal belanja. | Keputusan RFC 0009 no. 5. |
| P4 | Minimal belanja dan minimal jumlah dihitung dari **barang yang termasuk promosi**, bukan seluruh keranjang. | "Min. belanja Rp 100.000 produk Fashion" harus berarti produk Fashion. |
| P5 | Kombinasi yang dipilih selalu yang **paling menguntungkan pembeli**. Bila nilainya sama, yang memuat voucher pembeli menang. | Di SA-ERP pilihan kasir selalu menang. Di toko online, memasukkan voucher tidak boleh membuat pembeli membayar lebih mahal. |
| P6 | Paling banyak **satu voucher potongan barang dan satu voucher ongkir** per pesanan, dan hanya bila keduanya boleh digabung. | Mudah dipahami pembeli, dan batas kerugian toko jelas. |
| P7 | Kuota diklaim saat pesanan **dibuat** dan dikembalikan saat pesanan kedaluwarsa atau dibatalkan. | Sama dengan stok dan flash sale; menggantikan status reserved/applied di SA-ERP. |
| P8 | Promosi yang butuh identitas (golongan, pelanggan baru, pelanggan tertentu, batas per pelanggan) tidak berlaku untuk tamu. | Batas per orang tidak bisa dijaga untuk tamu. |
| P9 | Potongan barang disimpan di `orders.discount`. Potongan ongkir **mengurangi `orders.shipping_cost`**, dan rinciannya ada di `order_promotions`. | Laporan laba, PPN, dan poin loyalty memakai `subtotal − discount`; potongan ongkir tidak boleh ikut mengurangi penjualan barang. |
| P10 | Pesanan menyimpan salinan nama, kode, dan nilai promosi. | Promosi boleh diubah tanpa mengubah pesanan lama. |

## 1. Promosi

### Syarat (semua harus terpenuhi)

| Syarat | Pilihan |
|---|---|
| Jadwal | Mulai, dan berakhir (boleh kosong) |
| Pembeli | Semua orang, semua member, pelanggan baru, golongan tertentu, pelanggan tertentu |
| Barang | Semua produk, kategori tertentu (termasuk subkategori), atau produk tertentu; bisa dengan daftar pengecualian |
| Minimal belanja | Rupiah, dari barang yang termasuk |
| Minimal jumlah | Buah, dari barang yang termasuk |

**Pelanggan baru** adalah pelanggan yang belum punya pesanan selain yang kedaluwarsa atau dibatalkan. Golongan menunjuk `id` golongan (RFC 0015 L6). Bila loyalty dimatikan, promosi per golongan tidak berlaku.

### Batas pakai (kosong = tanpa batas)

| Batas | Menghitung |
|---|---|
| Kuota promosi | Jumlah pesanan yang memakai promosi, semua kode digabung |
| Batas per pelanggan | Jumlah pesanan seorang pelanggan yang memakai promosi, lintas kode |
| Batas per kode | Jumlah pesanan yang memakai satu kode |

Yang paling ketat berlaku lebih dulu.

### Status

```
draft ──aktifkan──▶ active ◀──▶ paused
                       └────────────┴──akhiri──▶ ended
```

Yang tampil di admin dihitung juga dari jadwal: Draf, Terjadwal, Berjalan, Dijeda, Berakhir. `ended` tidak bisa dibuka lagi. Promosi yang pernah dipakai tidak bisa dihapus, dan cara pakainya tidak bisa diganti. Bagian lain bisa diubah dan berlaku untuk pesanan berikutnya, tetapi **tidak selama promosi berjalan**: jeda dulu, ubah, lalu lanjutkan. Menyimpan tidak pernah menjalankan promosi: yang baru menjadi draf, yang dijeda tetap dijeda. Kode voucher tetap bisa ditambah atau dinonaktifkan kapan saja.

## 2. Voucher

- Kode berisi 3–30 huruf, angka, atau tanda hubung, tidak membedakan huruf besar-kecil, dan unik untuk seluruh toko.
- Satu promosi bisa punya banyak kode: kode per kanal (`IG50`, `EMAIL50`) atau kode unik sekali pakai yang dibuat massal (maks. 1.000 sekali buat).
- Satu kode bisa dimatikan tanpa menghentikan promosinya.
- **Tampilkan kode di toko** (`is_listed`, **bawaannya mati** sejak 2026-12-30: kode voucher rahasia): bila dinyalakan, voucher muncul di halaman Promo, halaman produk, dan pilihan di checkout untuk pembeli yang boleh memakainya. Bila dimatikan, hanya yang tahu kodenya yang bisa memakai.
- **Voucher Saya** di akun berisi promosi otomatis yang berlaku untuk pelanggan itu (tanpa kode, terpotong sendiri saat checkout), voucher yang ditujukan ke pelanggan itu (pelanggan tertentu, golongannya, pelanggan baru), voucher yang ditampilkan toko, dan kode yang ia simpan sendiri. Voucher untuk pelanggan tertentu selalu tampil untuk pelanggan tersebut, walaupun `is_listed` dimatikan.

## 3. Engine

Engine adalah fungsi murni di `internal/entity` (tanpa akses database), dipakai oleh keranjang, checkout, dan pembuatan pesanan, sehingga angka yang ditampilkan sama dengan yang ditagih.

### 3.1 Menghitung satu himpunan promosi

1. **Persen.** Dihitung dari barang yang termasuk, dibatasi maksimal rupiah untuk seluruh promosi. Satu baris barang hanya mendapat satu persen: yang rupiahnya terbesar.
2. **Nominal dan beli X gratis Y**, urut prioritas, dari sisa nilai setiap baris. Nominal dibagi proporsional. Beli X gratis Y dihitung per produk (varian boleh campur); jumlah di keranjang sudah termasuk yang gratis, dan yang digratiskan adalah yang termurah. Contoh beli 2 gratis 1 dengan 6 buah: bayar 4.
3. **Gratis ongkir** memotong ongkir, paling banyak sebesar ongkirnya.

Setiap baris tidak pernah menjadi negatif. Semua hasil dibulatkan ke bawah ke rupiah penuh.

### 3.2 Memilih kombinasi

`is_combinable` = boleh digabung dengan promosi lain yang juga boleh digabung. Kandidatnya:

- semua promosi yang boleh digabung, bersama-sama, dan
- setiap promosi yang tidak boleh digabung, sendirian.

Setiap kandidat dihitung nilainya (potongan barang + ongkir), lalu yang terbesar dipakai (P5).

### 3.3 Alasan voucher tidak terpakai

`not_found`, `not_started`, `ended`, `used_up`, `customer_limit`, `login_required`, `not_for_you`, `no_items`, `min_spend` dan `min_quantity` (dengan kekurangannya), `needs_delivery` (ongkir belum diketahui), `no_shipping_fee`, `one_per_kind`, `not_combinable`, `better_promo`.

Voucher yang tidak terpakai tidak menggagalkan checkout: total yang dilihat pembeli (`expected_total`) tetap menjadi penjaga. Bila hasil hitung ulang berbeda, server menjawab `PRICE_CHANGED`.

### 3.4 Klaim dan pengembalian

Di transaksi pembuatan pesanan, promosi dihitung ulang setelah keranjang dikunci, lalu diklaim **paling akhir**, urut `id` promosi, dengan update bersyarat:

```sql
UPDATE promotions SET used = used + 1, ...
WHERE id = $1 AND status = 'active' AND (usage_limit IS NULL OR used < usage_limit);
-- 0 baris → PROMOTION_USED_UP, seluruh transaksi dibatalkan
```

Kode dan pemakaian per pelanggan memakai pola yang sama. Baris promosi dipakai bersama oleh banyak pesanan, jadi dikunci sesingkat mungkin dan selalu dalam urutan yang sama agar tidak deadlock. Karena alasan yang sama, worker kedaluwarsa memproses satu pesanan per transaksi.

- **Kedaluwarsa atau batal:** klaim dikembalikan sekali saja (`released_at`).
- **Dibayar setelah kedaluwarsa** dan stok masih ada: pesanan tetap dipenuhi dengan harga yang sudah dibayar dan klaim dihitung lagi, walaupun kuotanya sudah penuh.

### 3.5 Pesanan Rp 0

Bila potongan menutup seluruh total, pesanan langsung berstatus PAID tanpa payment gateway. Membatalkannya tidak meminta refund.

## 4. Data

```
promotions                 aturan, jadwal, batas, used, discount_total
promotion_categories       (promotion_id, category_id)
promotion_products         (promotion_id, product_id, is_excluded)
promotion_customers        (promotion_id, customer_id)
promotion_vouchers         code UNIQUE, usage_limit, used, is_active
promotion_customer_usage   (promotion_id, customer_id) PK, used
customer_vouchers          (customer_id, voucher_id) PK: kode yang disimpan pelanggan
order_promotions           salinan nama & kode, discount, shipping_discount, released_at
order_item_discounts       pembagian potongan ke item pesanan, untuk laporan per produk
```

`used` dan `discount_total` dirawat saat klaim dan pengembalian, jadi daftar promosi tidak pernah menghitung `count(*)` dari pesanan.

## 5. Jurnal & laporan

Tidak ada jurnal baru. Saat pesanan selesai, `orders.discount` masuk ke **Potongan Penjualan** (RFC 0017), dan ongkir dicatat sebesar yang dibayar pembeli. Laporan per produk dan per kategori memakai penjualan setelah potongan. Laporan baru **Promosi** menampilkan jumlah pesanan, potongan, dan penjualan per promosi dan kode.

## 6. API

| Method | Path | Keterangan |
|---|---|---|
| GET | `/v1/promotions?product_id=` | Promosi otomatis yang berjalan dan voucher yang ditampilkan toko |
| GET, POST | `/v1/account/vouchers` | Voucher Saya; menyimpan kode |
| GET | `/v1/carts/current` | Ditambah `promotions`: potongan otomatis dan promosi terdekat yang belum tercapai |
| POST | `/v1/checkout/quote` | Menerima `voucher_codes`; setiap opsi kirim berisi `pricing`, dan ada `vouchers` yang bisa dipilih |
| POST | `/v1/checkout/orders` | Menerima `voucher_codes` |
| GET, POST | `/v1/admin/promotions` | Daftar (`q`, `state`, `kind`) dan buat |
| GET, PUT, DELETE | `/v1/admin/promotions/:id` | Baca, ubah, hapus yang belum dipakai |
| POST | `/v1/admin/promotions/:id/status` | `activate`, `pause`, `end` |
| GET, POST | `/v1/admin/promotions/:id/vouchers` | Kode: daftar, tambah satu, atau buat massal |
| PUT, DELETE | `/v1/admin/promotions/:id/vouchers/:voucher_id` | Batas dan aktif/nonaktif; hapus yang belum dipakai |
| GET | `/v1/admin/promotions/:id/orders` | Pesanan yang memakai promosi |

## 7. UI

- **Admin:** menu Promosi di grup Store Front. Daftar dengan filter status dan cara pakai, formulir dengan ringkasan aturan dalam kalimat, serta tab kode voucher dan pemakaian.
- **Front:** potongan otomatis dan "belanja Rp X lagi" di keranjang; kolom kode dan pilihan voucher di checkout; Voucher Saya di akun; promo di halaman Promo dan halaman produk; rincian potongan di pesanan dan invoice.

## Belum termasuk

- Hadiah barang gratis (`free_item`) dan potongan bertingkat (`sliding_fixed`).
- Batas pakai harian.
- Menukar poin dengan voucher (RFC 0015 L5).
- Mengirim voucher lewat email (menunggu layanan email).
