# RFC 0008: Banner Beranda

- **Status:** Implemented
- **Penulis:** Tim SA E-commerce
- **Tanggal:** 2026-12-28
- **Terkait:** RFC 0004 §1 (katalog), RFC 0005 (multi-bahasa)

## Ringkasan

Admin bisa mengelola banner promo yang tampil sebagai carousel di bagian atas beranda toko. Setiap banner punya gambar desktop, gambar HP (opsional), judul, link, urutan, status aktif, dan jadwal tayang. Versi bahasa Inggrisnya juga opsional.

## Latar Belakang & Motivasi

Beranda sebelumnya hanya berisi teks sambutan dan kotak kosong yang disiapkan untuk gambar. Toko butuh tempat untuk promo musiman (akhir tahun, pekan olahraga, gratis ongkir) yang bisa diganti tanpa deploy.

## Tujuan

- CRUD banner di admin, termasuk unggah gambar dan mengatur urutan.
- Jadwal tayang (mulai dan selesai), supaya promo bisa disiapkan lebih awal dan berhenti sendiri.
- Endpoint publik yang hanya mengembalikan banner yang sedang tayang, dalam bahasa yang diminta.

## Bukan Tujuan

- Penempatan banner selain beranda (halaman kategori, pop-up).
- Statistik klik atau A/B test.
- Banner per segmen pelanggan.

## Desain yang Diusulkan

### Data

Tabel `banners`:

| Kolom | Keterangan |
|---|---|
| `title` | Wajib, maks. 100 karakter. Juga dipakai sebagai teks alternatif gambar. |
| `image_url` | Wajib, http(s). Rasio 3:1 (mis. 1500 × 500). |
| `mobile_image_url` | Opsional, rasio 2:1 (mis. 1000 × 500). Kalau kosong, gambar desktop dipotong di HP. |
| `link_url` | Opsional. Path toko (`/categories/x`) atau URL http(s). `//host`, `javascript:`, dan spasi ditolak. |
| `is_active`, `sort_order` | Urutan diatur lewat endpoint reorder; banner baru masuk di urutan terakhir. |
| `starts_at`, `ends_at` | Opsional; batas yang kosong berarti terbuka. Constraint `starts_at < ends_at`. |
| `translations` | `{"en": {title, image_url, mobile_image_url}}`; field kosong memakai versi Indonesia. Kalau gambar desktop diterjemahkan, gambar HP versi Indonesia tidak dipakai, supaya bahasanya tidak tercampur. |

Banner disebut **tayang** bila aktif dan `starts_at <= now < ends_at`. Admin bisa menyimpan maks. 30 banner (`BANNER_LIMIT_REACHED`), dan toko menampilkan maks. 10.

### API

| Method | Path | Keterangan |
|---|---|---|
| GET | `/v1/banners?locale=` | Publik: banner tayang, sudah diterjemahkan |
| GET | `/v1/admin/banners` | Semua banner beserta `is_live` |
| GET/POST/PUT/DELETE | `/v1/admin/banners[/:id]` | CRUD |
| PUT | `/v1/admin/banners/reorder` | `{ids: [...]}` berisi semua id dalam urutan baru |

Gambar diunggah lewat endpoint yang sudah ada, `POST /v1/admin/uploads/images`.

### UI

- Admin: menu **Tampilan toko → Banner**. Daftarnya berupa kartu bergambar dengan status (Tayang, Terjadwal, Berakhir, Nonaktif) dan tombol naik/turun. Dialog form berisi pratinjau gambar sesuai rasio di toko.
- Front: carousel scroll-snap (swipe bawaan browser), autoplay 5 detik, tombol jeda (WCAG 2.2.2), titik navigasi 44 px, tombol panah di desktop. Autoplay berhenti saat kursor di atas banner, saat fokus keyboard, 8 detik setelah disentuh, saat tab tersembunyi, dan dimatikan untuk `prefers-reduced-motion`. Slide pertama dimuat `eager` + `fetchpriority=high` (LCP), dan rasio tetap mencegah layout shift. Tanpa banner tayang, beranda menampilkan sambutan biasa. Link path otomatis diberi prefix `/en`.

## Alternatif yang Dipertimbangkan

- **Library carousel (Swiper, Embla):** menambah bundle; scroll-snap sudah memberi swipe yang natural.
- **Drag-and-drop untuk urutan:** tombol naik/turun lebih mudah diakses keyboard dan pembaca layar, dan jumlah banner sedikit.

## Dampak

- Beranda di-cache `max-age=60`, jadi banner yang baru tayang atau berakhir terlambat paling lama sekitar 1 menit (ditambah `stale-while-revalidate`).
- Gambar banner disimpan dengan prefix yang sama dengan gambar produk sampai ada object storage (RFC 0004 no. 2).

## Pertanyaan Terbuka

- Perlukah ruang banner kedua (mis. strip di tengah beranda)?

## Rencana Implementasi

Selesai 2026-12-28: migrasi, API, admin, front, dan test usecase/entity/UI.
