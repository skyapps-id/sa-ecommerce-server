# Roadmap — SA E-commerce

Ringkasan progres pekerjaan untuk server dan UI. Detail desain ada di RFC masing-masing; dokumen ini hanya melacak apa yang sudah dan belum dikerjakan.

**Cara pakai:** centang `[x]` saat item selesai dan sudah diverifikasi (test lulus, dicoba end-to-end). Tambahkan item baru di milestone yang sesuai. Item yang masih menunggu keputusan diberi tanda ❓.

Terakhir diperbarui: 2026-12-28

## Ringkasan

| Milestone | Isi | RFC | Progres |
|---|---|---|---|
| M0 | Setup proyek | 0001, 0002, 0003 | 🟡 hampir selesai |
| M1 | Katalog produk | 0004 §1–2 | ⚪ belum mulai |
| M2 | Auth admin & customer | (RFC auth, belum ditulis) | ⚪ belum mulai |
| M3 | Keranjang & checkout | 0004 §3–4 | ⚪ belum mulai |
| M4 | Pembayaran | 0004 §5 | ⚪ belum mulai |
| M5 | Pengelolaan pesanan & pengiriman | 0004 §4, §6 | ⚪ belum mulai |
| M6 | Hardening & deploy | 0001 | ⚪ belum mulai |

## Keputusan yang Masih Terbuka

- [x] Stack server: Go + Echo + GORM + PostgreSQL (RFC 0001, 0002)
- [x] Stack UI: SvelteKit 3, dua app front + admin (RFC 0003)
- [x] Kontrak API: swagger.json → tipe TypeScript (RFC 0003)
- [ ] ❓ Tipe uang `BIGINT` rupiah (diusulkan RFC 0004 A2, menutup RFC 0002 no. 2)
- [ ] ❓ Auth: JWT + refresh token atau sesi opaque di DB (RFC 0002 no. 1)
- [ ] ❓ Guest checkout (RFC 0004 A4)
- [ ] ❓ Payment gateway: Midtrans (RFC 0004 A5)
- [ ] ❓ Ongkir: Biteship (RFC 0004 A6)
- [ ] ❓ Object storage gambar (RFC 0004 no. 2)
- [ ] ❓ Layanan email (RFC 0004 no. 3)
- [ ] ❓ Nama & brand toko (RFC 0003 no. 1)
- [ ] ❓ Hosting server, front, dan admin (RFC 0001 no. 6, RFC 0003 no. 3)

## M0 — Setup

### Server
- [x] Struktur proyek Go sesuai RFC 0002 (handler → usecase → repository)
- [x] Config dari env, logger slog JSON, trace id, access log, error handler
- [x] Format respons & error seragam, kode error di `apperror`
- [x] Migrasi Go (up/down/status)
- [x] TransactionManager
- [x] Healthcheck `/health` dan Swagger `/swagger/*`
- [x] Slice kategori: CRUD, slug otomatis, cek siklus parent, test usecase
- [x] Dockerfile + docker-compose (Postgres, migrate, server) — file ada, belum dicoba di Docker
- [ ] CI: build, vet, test, lint

### UI
- [x] pnpm workspace: `front`, `admin`, `packages/api`
- [x] Design system front & admin (kontras WCAG AA terverifikasi)
- [x] `@sa-ecommerce/api`: client, error Indonesia, tipe dari swagger (`pnpm gen:api`)
- [x] Front: SSR, komponen SEO (meta, OG, JSON-LD), `robots.txt`, `sitemap.xml`, beranda dengan kategori
- [x] Admin: layout sidebar + mobile nav, mode gelap, halaman kategori (list, cari, tambah, ubah, hapus)
- [ ] Dockerfile front (Node) & admin (static)
- [ ] CI: check, test, lint, build
- [ ] Uji interaksi admin di browser

### Repo
- [x] Repo `sa-ecommerce-server` dan `sa-ecommerce-ui` di GitHub

## M1 — Katalog Produk

### Server
- [ ] Migrasi `products`, `product_variants`, `product_images`, `stock_movements`
- [ ] Pindahkan route tulis kategori ke `/v1/admin/categories`
- [ ] `GET /v1/categories/slug/:slug`
- [ ] Admin: CRUD produk (draft/active/archived)
- [ ] Admin: CRUD varian (SKU unik, harga, harga coret, berat)
- [ ] Admin: penyesuaian stok + ledger
- [ ] Upload gambar ke object storage
- [ ] Publik: `GET /v1/products` (filter kategori, cari, urutan, pagination)
- [ ] Publik: `GET /v1/products/slug/:slug`
- [ ] Test usecase produk, varian, stok

### UI
- [ ] Admin: daftar produk, form produk + varian + gambar
- [ ] Admin: penyesuaian stok
- [ ] Front: halaman kategori `/kategori/[slug]`
- [ ] Front: daftar & pencarian produk
- [ ] Front: halaman produk `/produk/[slug]` + JSON-LD `Product`
- [ ] Front: sitemap berisi kategori & produk

## M2 — Auth

- [ ] Tulis RFC auth (menjawab RFC 0002 no. 1)
- [ ] Server: login admin + middleware untuk `/v1/admin/*`
- [ ] Admin: halaman login, guard route, logout
- [ ] Server: registrasi & login customer
- [ ] Front: login, daftar, akun (alamat tersimpan)
- [ ] Rate limit endpoint login

## M3 — Keranjang & Checkout

### Server
- [ ] Migrasi `carts`, `cart_items`, `orders`, `order_items`, `order_status_histories`
- [ ] Keranjang guest (token) + gabung saat login
- [ ] Integrasi Biteship: cari area, tarif ongkir
- [ ] Pengaturan toko: alamat asal pengiriman
- [ ] Buat pesanan: hitung ulang harga, reservasi stok, idempotency key
- [ ] Aturan transisi status sebagai fungsi murni + test
- [ ] Test konkurensi reservasi stok (tidak oversell)

### UI
- [ ] Front: tombol tambah ke keranjang, halaman keranjang (cookie httpOnly)
- [ ] Front: checkout (kontak, alamat, kurir, review)
- [ ] Admin: pengaturan alamat asal

## M4 — Pembayaran

- [ ] Migrasi `payments`, `payment_notifications`
- [ ] Integrasi Midtrans Snap (sandbox)
- [ ] Webhook: verifikasi signature, cek status, idempoten
- [ ] Penanganan bayar terlambat
- [ ] Worker kedaluwarsa pesanan (24 jam) + lepas reservasi
- [ ] Front: halaman bayar & halaman status pesanan (guest via token)
- [ ] Front: bayar ulang dan batalkan pesanan

## M5 — Pengelolaan Pesanan & Pengiriman

- [ ] Migrasi `shipments`
- [ ] Admin API: daftar & detail pesanan, proses, kirim (resi), diterima, batal
- [ ] Worker otomatis COMPLETED setelah 3 hari
- [ ] Admin UI: daftar pesanan, detail, aksi status, daftar "perlu refund"
- [ ] Email konfirmasi pesanan, pembayaran diterima, pesanan dikirim
- [ ] Front: riwayat pesanan customer
- [ ] Admin: dashboard angka penjualan (ganti placeholder "-")

## M6 — Hardening & Deploy

- [ ] CORS dibatasi ke origin admin & front di produksi
- [ ] Rate limit checkout & webhook
- [ ] Monitoring & alert (error rate, webhook gagal, worker macet)
- [ ] Backup database
- [ ] Deploy server, front, admin
- [ ] Uji beban checkout
- [ ] Audit SEO front (Core Web Vitals, structured data)
