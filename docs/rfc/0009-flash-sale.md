# RFC 0009: Flash Sale

- **Status:** Accepted
- **Penulis:** Tim SA E-commerce
- **Tanggal:** 2026-12-28
- **Terkait:** RFC 0004 (stok, keranjang, checkout), RFC 0005 (multi-bahasa), RFC 0008 (banner)

## Ringkasan

Flash sale adalah sesi berjadwal (misalnya pukul 12.00–14.00) yang menjual varian tertentu dengan harga khusus dan kuota terbatas. Selama sesi berjalan, harga flash dipakai di katalog, keranjang, dan checkout. Begitu sesi selesai atau kuota habis, harga kembali normal. Kuota diklaim secara atomik saat pesanan dibuat, dengan cara yang sama seperti reservasi stok, sehingga tidak bisa oversell.

## Latar Belakang & Motivasi

Saat ini promo hanya memakai harga coret (`compare_at_price`) di varian. Harga coret berlaku terus sampai admin mengubahnya, tanpa jadwal dan tanpa batas jumlah. Flash sale butuh tiga hal yang belum ada:

1. **Jadwal.** Harga khusus hanya berlaku di jam tertentu dan otomatis berakhir.
2. **Kuota.** Misalnya hanya 50 unit dengan harga flash. Setelah itu harga normal, walaupun stok masih ada.
3. **Rasa mendesak di UI.** Hitung mundur dan progres "Terjual 34" yang mendorong pembeli segera checkout.

## Tujuan

- Admin bisa membuat sesi flash sale, memilih varian, lalu menentukan harga flash, kuota, dan batas beli per pembeli.
- Harga flash berlaku otomatis di semua tempat selama sesi berjalan dan kuota masih ada.
- Kuota tidak pernah terlampaui, walaupun banyak pembeli checkout bersamaan.
- Beranda menampilkan sesi yang sedang berjalan, atau sesi berikutnya, lengkap dengan hitung mundur.

## Bukan Tujuan

- Voucher atau kode kupon. Itu akan dibahas di RFC terpisah.
- Antrean atau *waiting room* untuk trafik sangat tinggi.
- Harga flash yang berbeda per wilayah atau per kelompok pembeli.

## Desain yang Diusulkan

### 1. Model data

```
flash_sales
  id          uuid PK (v7)
  title       text                 -- untuk admin, mis. "Flash sale 12.12 siang"
  starts_at   timestamptz NOT NULL
  ends_at     timestamptz NOT NULL -- CHECK starts_at < ends_at
  is_active   bool NOT NULL DEFAULT true
  created_at, updated_at

flash_sale_items
  id                 uuid PK (v7)
  flash_sale_id      uuid FK → flash_sales ON DELETE CASCADE
  variant_id         uuid FK → product_variants
  flash_price        numeric(18,2) NOT NULL  -- CHECK > 0
  quota              int NOT NULL            -- CHECK quota > 0
  sold               int NOT NULL DEFAULT 0  -- CHECK 0 <= sold AND sold <= quota
  per_customer_limit int NULL                -- NULL = tanpa batas
  sort_order         int NOT NULL DEFAULT 0
  UNIQUE (flash_sale_id, variant_id)
```

`order_items` mendapat kolom `flash_sale_item_id uuid NULL`. Kolom ini dipakai untuk mengembalikan kuota dan menghitung batas per pembeli.

**Aturan saat menyimpan (usecase):**

- Sesi yang aktif tidak boleh tumpang tindih waktunya (lihat pertanyaan terbuka no. 1).
- `flash_price` harus lebih kecil dari harga normal varian saat disimpan.
- Setelah sesi mulai, `flash_price` tidak bisa diubah, dan `quota` tidak bisa diturunkan di bawah `sold`. Item yang sudah terjual tidak bisa dihapus. Sesi bisa dihentikan lebih awal dengan `is_active = false`.
- Sesi yang sudah punya penjualan tidak bisa dihapus, hanya dinonaktifkan.
- Batas maksimal: 100 item per sesi.

### 2. Harga efektif

Satu fungsi, `EffectivePrice(variant, now)`, dipakai oleh katalog, keranjang, dan pembuatan pesanan. Fungsi ini mengembalikan harga flash bila semua syarat ini terpenuhi:

- sesi aktif dan `starts_at ≤ now < ends_at`, dan
- `sold < quota`.

Selain itu, fungsi mengembalikan harga normal. Saat harga flash berlaku, harga coret yang ditampilkan adalah yang lebih tinggi dari `compare_at_price` dan harga normal.

Di SQL daftar produk, sesi yang sedang berjalan di-*join* dengan `LATERAL`, sama seperti `cheapest` saat ini. Dengan begitu `price_min`, filter `on_sale`, dan urutan `discount` ikut memakai harga flash.

### 3. Klaim kuota saat pesanan dibuat

Klaim dilakukan di dalam transaksi pembuatan pesanan (RFC 0004 §4), tepat setelah reservasi stok, dengan pola update bersyarat yang sama:

```sql
UPDATE flash_sale_items fi
SET sold = sold + $qty
FROM flash_sales fs
WHERE fi.id = $item AND fs.id = fi.flash_sale_id
  AND fs.is_active AND fs.starts_at <= now() AND now() < fs.ends_at
  AND fi.sold + $qty <= fi.quota;
-- 0 baris → FLASH_SALE_SOLD_OUT, seluruh transaksi di-rollback
```

- **Batas per pembeli** dihitung dari `order_items` milik pelanggan itu untuk item yang sama, dengan status pesanan selain EXPIRED dan CANCELLED. Agar dua checkout bersamaan dari orang yang sama tidak lolos, transaksi mengambil `pg_advisory_xact_lock` dengan kunci gabungan pelanggan dan item.
- **Kuota dikembalikan** (`sold = sold - qty`) bila pesanan menjadi EXPIRED atau CANCELLED. Ini berlaku juga kalau sesi sudah berakhir, supaya angkanya tetap jujur di laporan.
- **Harga** tetap dihitung ulang di server. Kalau sesi berakhir di antara keranjang ditampilkan dan tombol bayar ditekan, server menjawab `409 PRICE_CHANGED`, seperti aturan yang sudah ada.
- **Batas waktu bayar** untuk pesanan berisi item flash dibuat lebih pendek (usulan: 30 menit, bukan 24 jam). Tanpa ini, kuota bisa "tertahan" oleh pesanan yang tidak pernah dibayar.

### 4. Keranjang

Keranjang tetap hanya menyimpan `variant_id` dan jumlah. Harga flash tidak "dikunci" di keranjang. Setiap kali keranjang dibaca, harga efektif dihitung ulang. Baris yang memakai harga flash mendapat `flash_sale: {ends_at, remaining}`, sehingga UI bisa menampilkan hitung mundur dan peringatan "harga flash berakhir dalam 5 menit".

Kalau jumlah melebihi `per_customer_limit` atau sisa kuota, baris itu ditandai `flash_limit`. Unit yang berlebih dihitung dengan harga normal, dan keterangan ini tampil jelas di UI. Usulan ini masih terbuka (no. 3).

### 5. API

| Method | Path | Keterangan |
|---|---|---|
| GET | `/v1/flash-sales/current` | Sesi yang sedang berjalan. Kalau tidak ada, sesi berikutnya yang mulai dalam 24 jam. Berisi `server_time`, `starts_at`, `ends_at`, dan item (ringkasan produk, harga flash, harga normal, `sold_percent`, `sold_out`). Diberi cache 30 detik. |
| GET | `/v1/admin/flash-sales` | Daftar sesi beserta statusnya (scheduled/live/ended/inactive). |
| POST/PUT | `/v1/admin/flash-sales[/:id]` | Simpan sesi beserta item-nya, sekaligus dalam satu request seperti varian produk. |
| DELETE | `/v1/admin/flash-sales/:id` | Hanya untuk sesi yang belum punya penjualan. |

Halaman produk publik mendapat `flash_sale` per varian bila sedang berlaku.

Publik hanya menerima persentase terjual (`sold_percent`), bukan angka kuota pasti. Angka kuota pasti memberi tahu pesaing seberapa banyak stok yang kita jual.

Kode error baru: `FLASH_SALE_NOT_FOUND`, `FLASH_SALE_OVERLAP`, `FLASH_SALE_LOCKED` (mengubah hal yang dikunci setelah sesi mulai), `FLASH_SALE_IN_USE`, `FLASH_SALE_SOLD_OUT`, `FLASH_SALE_LIMIT_EXCEEDED`.

### 6. UI

**Front:**

- **Beranda:** bagian "Flash Sale" tampil di atas "Lagi promo". Isinya hitung mundur "Berakhir dalam 01:23:45" (atau "Mulai pukul 12.00" untuk sesi berikutnya), deretan kartu yang bisa digeser dengan harga flash, dan bar progres "Terjual 68%". Item yang kuotanya habis diberi label "Habis".
- **Hitung mundur** memakai `server_time` dari API, bukan jam perangkat. Pembaca layar tidak diberi tahu setiap detik; teks yang dibacakan hanya diperbarui per menit. Saat waktu habis, bagian ini memuat ulang datanya. Ini penting karena HTML beranda bisa tersimpan di cache sampai beberapa menit.
- **Halaman produk:** pita flash sale dengan harga, hitung mundur, dan sisa kuota dalam persen. JSON-LD `Offer` memakai harga flash dengan `priceValidUntil = ends_at`.
- **Keranjang:** baris dengan harga flash diberi badge dan hitung mundur.

**Admin:**

- Menu "Flash sale" di grup Toko, dengan daftar sesi dan statusnya.
- Form sesi berisi jadwal, lalu pencarian varian untuk ditambahkan. Per item diisi harga flash (dengan persen diskon yang dihitung otomatis), kuota (dengan peringatan bila melebihi stok tersedia), dan batas per pembeli.
- Saat sesi berjalan, admin melihat jumlah terjual secara langsung.

## Alternatif yang Dipertimbangkan

- **Memakai `compare_at_price` plus cron yang mengganti harga.** Ditolak karena tidak ada kuota, harga normal bisa tertimpa kalau cron gagal, dan riwayat sesi tidak tercatat.
- **Kuota sebagai stok terpisah (memindahkan stok ke "gudang flash").** Ditolak karena membuat ledger stok rumit. Kuota cukup sebagai batas harga, sementara stok fisik tetap satu.
- **Mengklaim kuota saat item masuk keranjang.** Ditolak karena alasannya sama dengan penolakan reservasi stok di keranjang (RFC 0004): kuota akan terkunci oleh keranjang yang ditinggal.
- **Redis untuk menghitung kuota.** Belum perlu. Update bersyarat di PostgreSQL cukup cepat untuk ratusan checkout per detik, dan tetap konsisten dengan transaksi pesanan.

## Dampak

- **Keamanan:** harga flash hanya dihitung di server, dan klien tidak pernah mengirim harga. Batas per pembeli dijaga dengan advisory lock.
- **Performa:** baris `flash_sale_items` menjadi titik panas saat sesi ramai karena banyak update pada baris yang sama. Transaksi pesanan harus singkat; Midtrans dipanggil setelah commit, sesuai yang sudah ada. Query daftar produk mendapat satu `LATERAL` tambahan yang memakai indeks `(variant_id)` dan `(starts_at, ends_at)`.
- **Cache:** beranda dan halaman produk di-cache 60 detik + `stale-while-revalidate`. Pada batas waktu sesi, HTML bisa sebentar menampilkan harga lama. Harga yang benar tetap dihitung server saat checkout, dan front memuat ulang data saat hitung mundur habis.
- **Ketergantungan:** klaim kuota (§3) baru bisa berjalan setelah checkout (M3) selesai. Sebelum itu, flash sale hanya bisa tampil di katalog dan keranjang.

## Pertanyaan Terbuka

Diputuskan 2026-12-28: semua usulan di bawah diterima (satu sesi pada satu waktu, wajib login untuk item yang punya batas per pembeli, kelebihan kuota ditolak, batas bayar 30 menit untuk pesanan berisi item flash, item flash tidak digabung dengan voucher).

1. **Bolehkah dua sesi berjalan bersamaan?** Usulan: tidak. Satu sesi pada satu waktu, seperti slot jam di marketplace. Ini membuat beranda dan hitung mundur sederhana.
2. **Apakah pembeli wajib login untuk membeli item flash?** Usulan: wajib, bila item punya `per_customer_limit`. Batas per pembeli tidak bisa dijaga untuk tamu, karena satu orang bisa checkout berkali-kali dengan email berbeda.
3. **Kalau jumlah di keranjang melebihi batas atau sisa kuota:** pakai harga campuran (sebagian harga flash, sisanya harga normal), atau tolak dan minta jumlah dikurangi? Usulan: tolak dengan `FLASH_SALE_LIMIT_EXCEEDED` dan tampilkan jumlah maksimalnya. Cara ini lebih mudah dipahami pembeli dan lebih sederhana di `order_items`.
4. **Batas waktu bayar untuk pesanan berisi item flash:** 30 menit cukup? Pertanyaan ini terkait pilihan metode bayar di Midtrans, karena VA bank biasanya diberi waktu lebih lama.
5. **Bolehkah flash sale digabung dengan voucher nanti?** Usulan: tidak, item flash dikecualikan dari voucher. Ini dicatat di sini supaya RFC voucher mengikutinya.

## Keputusan dan Penyesuaian saat Implementasi (Tahap 1 & 2, 2026-12-29)

- **Batas per pembeli tanpa advisory lock.** Keranjang customer hanya satu baris, dan checkout mengunci baris itu sebelum membaca isi keranjang. Karena itu dua checkout dari orang yang sama sudah berjalan bergantian, dan jumlah yang sudah dibeli dibaca setelah kunci didapat. `pg_advisory_xact_lock` hanya dipakai untuk menyimpan jadwal sesi, supaya dua admin tidak lolos cek bentrok bersamaan.
- **Batas yang sudah terpakai mengembalikan harga normal.** Kalau pembeli sudah membeli sebanyak `per_customer_limit`, harga flash tidak berlaku lagi untuknya, dan produk bisa dibeli dengan harga normal. Kalau jumlah di keranjang melebihi sisa jatah, baris keranjang ditandai `flash_limit`. Menambah melebihi jatah ditolak dengan `FLASH_SALE_LIMIT_EXCEEDED` (detail `max`).
- **Tamu boleh menaruh item flash berbatas di keranjang**, tetapi checkout ditolak dengan `FLASH_SALE_LOGIN_REQUIRED` (422). Keranjang menampilkan ajakan untuk masuk.
- **Bayar setelah kedaluwarsa** untuk pesanan berisi item flash tidak dipenuhi ulang. Kuota sudah dikembalikan dan sesinya mungkin sudah lewat, jadi pesanan ditandai perlu refund.
- **Kuota juga kembali** saat admin membatalkan pesanan yang sudah dibayar.
- **Sesi yang sudah selesai** tidak bisa diubah sama sekali. Sesi yang sedang berjalan boleh: diperpanjang, kuotanya ditambah, ditambah produk baru, dihapus produknya yang belum terjual, atau dinonaktifkan.
- **Harga katalog.** Daftar produk publik menghitung `price_min`, filter `on_sale`, dan urutan `discount` dengan harga flash. Daftar produk admin tetap memakai harga normal. `flash_ends_at` ditambahkan di ringkasan produk untuk badge "Flash Sale".
- **Cache.** `GET /v1/flash-sales/current` tidak memasang header cache. Beranda (di-cache 60 detik) mengambil ulang sesi lewat `/api/flash-sale` di front saat halaman dibuka dan saat hitung mundur habis, supaya `server_time` dan persen terjual tidak basi.
- **Pencarian varian admin:** `GET /v1/admin/variants?q=`, berisi nama produk atau SKU, maksimal 20 hasil.

## Rencana Implementasi

1. **Tahap 1 (bisa sebelum checkout):** migrasi, CRUD admin, harga efektif di katalog dan keranjang, `GET /v1/flash-sales/current`, bagian beranda, dan pita di halaman produk.
2. **Tahap 2 (bersama checkout M3):** klaim kuota, batas per pembeli, pengembalian kuota saat EXPIRED/CANCELLED, dan batas waktu bayar khusus.
3. **Tahap 3:** laporan per sesi (terjual, omzet, item yang habis paling cepat).
