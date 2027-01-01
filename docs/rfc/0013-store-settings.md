# RFC 0013: Pengaturan Toko & SEO

- **Status:** Implemented
- **Penulis:** Tim SA E-commerce
- **Tanggal:** 2026-12-29
- **Terkait:** RFC 0005 (multi-bahasa), RFC 0008 (unggah gambar)

## Ringkasan

Admin bisa mengubah nama, logo, ikon, warna, kontak, media sosial, dan SEO toko tanpa deploy. Semua pengaturan ada di satu menu: halaman Pengaturan menampilkan kartu per kelompok (Toko, Penjualan, Keuangan, Sistem), dan tiap kartu membuka halamannya sendiri.

## Latar Belakang & Motivasi

Nama toko, tagline, dan deskripsi sebelumnya tertulis di kode front dan admin. Setiap perubahan identitas butuh deploy.

## Bukan Tujuan

- Tata letak toko, dan warna dashboard admin.
- Script analitik pihak ketiga (butuh persetujuan cookie).
- SEO per produk; halaman produk tetap memakai nama, deskripsi, dan fotonya sendiri.

## Desain

### Data

Tiga dokumen JSON di `store_settings`, tanpa migrasi:

| Key | Isi |
|---|---|
| `store` | `name` (wajib, maks. 60), `logo_url`, `show_name`, `icon_url`, `theme_color`, `header_color`, `footer_color`, `tagline`, `description`, `email`, `phone`, `whatsapp`, `address`, `hours`, `instagram`, `facebook`, `tiktok`, `youtube`, `translations.en` (`tagline`, `description`, `hours`) |
| `seo` | `title`, `description`, `image_url`, `google_verification`, `hidden`, `translations.en` (`title`, `description`) |
| `storefront` | `catalog_mode`, `show_shop_links` |

- Selama `store` belum disimpan, API mengembalikan identitas bawaan (`DefaultStoreProfile`).
- `theme_color` berformat `#rrggbb`. Kosong berarti warna bawaan (indigo).
- `header_color` dan `footer_color`: kosong (terang), `brand` (warna toko), `deep` (versi gelapnya), atau `#rrggbb`. `brand` dan `deep` ikut berubah saat warna toko diganti.
- Media sosial menerima nama pengguna atau link, disimpan sebagai link `https`. Host harus milik jaringan tersebut.
- `google_verification` menerima kode atau seluruh tag meta; yang disimpan hanya kodenya.
- Terjemahan yang kosong memakai teks Indonesia (RFC 0005).

### Mode katalog & link olshop

Dokumen `storefront` berisi `catalog_mode` (bawaan mati) dan `show_shop_links` (bawaan nyala).

- **Mode katalog:** website hanya menampilkan produk. Menambah isi keranjang, menghitung ongkir, dan membuat pesanan ditolak dengan `CATALOG_MODE`; mengeluarkan barang dari keranjang tetap boleh. Pesanan yang sudah ada tetap bisa dibayar, dikirim, dan di-refund, dan permintaan ulang dengan `Idempotency-Key` yang sama tetap dijawab. Penjualan Offline tidak terpengaruh.
- **Front saat mode katalog:** keranjang, info belanja, voucher, flash sale di beranda, dan status stok disembunyikan; `/cart` dan `/checkout` pindah ke beranda. Harga flash sale yang masih berjalan tetap tampil di kartu dan halaman produk, jadi akhiri dulu kalau tidak dipakai.
- **Link olshop:** `products.shop_links` (jsonb) menyimpan satu link per toko. Sekarang baru `shopee`; toko lain ditambah di `entity.Shops` dan `SHOPS` (`packages/api`). Link harus berada di domain toko itu sendiri. Kalau `show_shop_links` mati, API publik mengirim daftar kosong, tapi link tetap tersimpan.
- Di mode katalog tombolnya "Beli di Shopee" dan seterusnya, ditambah WhatsApp kalau nomornya diisi. Di luar mode katalog, link tampil sebagai satu baris "Juga dijual di Shopee" di kotak beli.

### Dijual di mana, per produk

Di luar mode katalog, tiap produk punya pilihan sendiri. `products.shop_only` (bawaan `false`) dan `shop_links` menentukan tiga keadaan:

| Dijual di | `shop_only` | `shop_links` |
|---|---|---|
| Website | false | kosong |
| Website + Shopee | false | terisi |
| Shopee saja | true | wajib terisi (dijaga `ck_products_shop_only`) |

- **Shopee saja:** produk tetap tampil, tanpa keranjang, status stok, kota pengiriman, promo, dan harga flash sale. Server menolaknya di keranjang; yang sudah telanjur di keranjang ditandai `unavailable`, jadi checkout berhenti sampai barangnya dikeluarkan. Penjualan Offline dan pembelian tidak terpengaruh.
- `PUT /v1/admin/products/shop-only` mengubah sampai 100 produk sekaligus. Produk tanpa link dilewati dan dikembalikan di `without_link`.
- Mode katalog mengalahkan pilihan ini. `show_shop_links` yang mati juga menyembunyikan link produk "Shopee saja".

### API

| Method | Path | Keterangan |
|---|---|---|
| GET | `/v1/store?locale=` | Publik: identitas dan SEO dalam satu bahasa |
| GET/PUT | `/v1/admin/settings/store` | Profil toko |
| GET/PUT | `/v1/admin/settings/seo` | SEO |
| GET/PUT | `/v1/admin/settings/storefront` | Mode katalog dan link olshop |

### Front

- Layout utama memuat toko untuk setiap halaman, dengan cache memori 15 detik di server front. Kalau API mati, dipakai data terakhir, lalu identitas bawaan.
- Warna: penjual memilih satu warna, turunannya dihitung `deriveTheme` di `packages/api/src/theme.ts` dan ditulis sebagai variabel CSS saat server merender, jadi halaman tidak berkedip dari warna lama. Aturannya:
  - Teks di atas tombol putih selama kontrasnya bisa mencapai 4,5:1 dengan sedikit menggelapkan warna; kalau warnanya terlalu terang (kuning, oranye muda), teksnya gelap.
  - Tautan, garis pilihan, dan cincin fokus memakai versi lebih gelap (`primary-strong`), minimal 4,5:1 di atas putih dan latar mudanya.
  - Warna yang hampir putih digelapkan supaya tombol tetap terlihat.
  - Header dan footer berwarna menimpa variabel CSS di elemennya sendiri (`deriveSurface`), jadi teks, ikon, dan garis di dalamnya ikut. Kolom cari tetap putih.
  - Warna promo (oranye) dan error (merah) tidak ikut berubah karena punya arti sendiri.
- Tanpa ikon sendiri, tab browser memakai huruf pertama nama toko di atas warna toko.
- Judul beranda: `seo.title`, lalu `nama — tagline`. Halaman lain: `judul | nama`.
- Deskripsi: milik halaman, lalu `seo.description`, lalu deskripsi toko, lalu tagline.
- Gambar saat dibagikan: milik halaman, lalu `seo.image_url`.
- `hidden` menambah `noindex, nofollow` di semua halaman. `robots.txt` tidak memblokir, karena mesin pencari harus bisa membaca `noindex`.
- JSON-LD `Organization` di beranda hanya memuat isian yang ada.

## Dampak

- Perubahan tampil di toko dalam sekitar satu menit (cache memori 15 detik ditambah `max-age=60` halaman), bisa lebih lama untuk pengunjung yang masih memegang salinan `stale-while-revalidate`.
- Gambar lama tidak dihapus dari penyimpanan saat diganti, sama seperti banner.
