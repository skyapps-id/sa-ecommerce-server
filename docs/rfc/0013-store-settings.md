# RFC 0013: Pengaturan Toko & SEO

- **Status:** Implemented
- **Penulis:** Tim SA E-commerce
- **Tanggal:** 2026-12-29
- **Terkait:** RFC 0005 (multi-bahasa), RFC 0008 (unggah gambar)

## Ringkasan

Admin bisa mengubah nama, logo, ikon, kontak, media sosial, dan SEO toko tanpa deploy. Semua pengaturan ada di satu menu dengan empat tab: Umum, SEO, Pengiriman, Pembayaran.

## Latar Belakang & Motivasi

Nama toko, tagline, dan deskripsi sebelumnya tertulis di kode front dan admin. Setiap perubahan identitas butuh deploy.

## Bukan Tujuan

- Warna tema atau tata letak toko.
- Script analitik pihak ketiga (butuh persetujuan cookie).
- SEO per produk; halaman produk tetap memakai nama, deskripsi, dan fotonya sendiri.

## Desain

### Data

Dua dokumen JSON di `store_settings`, tanpa migrasi:

| Key | Isi |
|---|---|
| `store` | `name` (wajib, maks. 60), `logo_url`, `show_name`, `icon_url`, `tagline`, `description`, `email`, `phone`, `whatsapp`, `address`, `hours`, `instagram`, `facebook`, `tiktok`, `youtube`, `translations.en` (`tagline`, `description`, `hours`) |
| `seo` | `title`, `description`, `image_url`, `google_verification`, `hidden`, `translations.en` (`title`, `description`) |

- Selama `store` belum disimpan, API mengembalikan identitas bawaan (`DefaultStoreProfile`).
- Media sosial menerima nama pengguna atau link, disimpan sebagai link `https`. Host harus milik jaringan tersebut.
- `google_verification` menerima kode atau seluruh tag meta; yang disimpan hanya kodenya.
- Terjemahan yang kosong memakai teks Indonesia (RFC 0005).

### API

| Method | Path | Keterangan |
|---|---|---|
| GET | `/v1/store?locale=` | Publik: identitas dan SEO dalam satu bahasa |
| GET/PUT | `/v1/admin/settings/store` | Profil toko |
| GET/PUT | `/v1/admin/settings/seo` | SEO |

### Front

- Layout utama memuat toko untuk setiap halaman, dengan cache memori 15 detik di server front. Kalau API mati, dipakai data terakhir, lalu identitas bawaan.
- Judul beranda: `seo.title`, lalu `nama — tagline`. Halaman lain: `judul | nama`.
- Deskripsi: milik halaman, lalu `seo.description`, lalu deskripsi toko, lalu tagline.
- Gambar saat dibagikan: milik halaman, lalu `seo.image_url`.
- `hidden` menambah `noindex, nofollow` di semua halaman. `robots.txt` tidak memblokir, karena mesin pencari harus bisa membaca `noindex`.
- JSON-LD `Organization` di beranda hanya memuat isian yang ada.

## Dampak

- Perubahan tampil di toko dalam sekitar satu menit (cache memori 15 detik ditambah `max-age=60` halaman), bisa lebih lama untuk pengunjung yang masih memegang salinan `stale-while-revalidate`.
- Gambar lama tidak dihapus dari penyimpanan saat diganti, sama seperti banner.
