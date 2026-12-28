# RFC 0001: Fondasi Sistem E-commerce

- **Status:** Draft
- **Penulis:**
- **Tanggal:** 2026-12-28
- **Terkait:** RFC 0002 (struktur kode server)

## Ringkasan

Mendefinisikan ruang lingkup awal (MVP), arsitektur tingkat tinggi, domain utama, dan struktur repositori untuk platform e-commerce SA. Repositori dibagi menjadi dua bagian: `server/` (backend API) dan `ui/` (frontend).

## Latar Belakang & Motivasi

Proyek baru dimulai dari nol. Dibutuhkan kesepakatan awal soal batasan MVP, pembagian domain, dan pilihan teknologi agar pengembangan server dan UI bisa berjalan paralel dengan kontrak yang jelas.

## Tujuan

- Pelanggan dapat melihat katalog, mencari produk, menambah ke keranjang, checkout, dan membayar.
- Admin dapat mengelola produk, stok, dan pesanan.
- Kontrak API antara `server` dan `ui` terdokumentasi (OpenAPI).
- Fondasi yang mudah dikembangkan ke fitur lanjutan (promo, multi-gudang, dsb).

## Bukan Tujuan (untuk MVP)

- Marketplace multi-seller.
- Aplikasi mobile native.
- Rekomendasi produk berbasis ML.
- Multi-mata uang. (Multi-bahasa id/en masuk MVP lewat RFC 0005.)

## Desain yang Diusulkan

### Struktur Repositori

```
sa-ecommerce/
├── server/          # Backend API (Go) — struktur detail di RFC 0002
│   └── docs/
│       └── rfc/     # Dokumen RFC
└── ui/              # Frontend (front + admin)
```

### Arsitektur Tingkat Tinggi

```
[ UI: Front / Admin ]
            │  HTTPS (REST/JSON)
            ▼
     [ Server API ]  ──►  [ Payment Gateway ]
        │      │     ──►  [ Layanan Pengiriman ]
        ▼      ▼
  [ Database ] [ Cache / Queue ]
                     │
                     ▼
           [ Object Storage (gambar) ]
```

Server dimulai sebagai **modular monolith**: satu deployable, tetapi kode dipisah per domain dengan batas yang jelas, sehingga bisa dipecah menjadi service terpisah bila diperlukan.

### Domain / Modul

| Modul | Tanggung jawab |
|---|---|
| **Auth & User** | Registrasi, login, token (access/refresh), role (customer, admin), alamat |
| **Catalog** | Kategori, produk, varian (ukuran/warna), gambar, harga |
| **Inventory** | Stok per varian, reservasi stok saat checkout |
| **Cart** | Keranjang (guest & user login), merge saat login |
| **Order** | Checkout, pembuatan pesanan, status pesanan |
| **Payment** | Integrasi payment gateway, webhook, rekonsiliasi |
| **Shipping** | Hitung ongkir, nomor resi, tracking |
| **Admin** | Manajemen produk, stok, pesanan, pengguna |

### Model Data Inti (awal)

- `users` (id, email, password_hash, name, phone, role, created_at)
- `addresses` (id, user_id, label, recipient, phone, address, city, province, postal_code, is_default)
- `categories` (id, parent_id, name, slug)
- `products` (id, category_id, name, slug, description, status, created_at)
- `product_variants` (id, product_id, sku, name, price, weight_gram, attributes)
- `product_images` (id, product_id, url, sort_order)
- `inventories` (variant_id, quantity, reserved)
- `carts` / `cart_items` (cart_id, variant_id, quantity)
- `orders` (id, order_no, user_id, status, subtotal, shipping_cost, discount, total, shipping_address_snapshot, created_at)
- `order_items` (order_id, variant_id, product_name_snapshot, price_snapshot, quantity)
- `payments` (id, order_id, provider, provider_ref, amount, status, paid_at)
- `shipments` (id, order_id, courier, service, tracking_no, status)

Catatan: harga dan alamat di pesanan disimpan sebagai **snapshot** agar perubahan katalog/alamat tidak mengubah histori pesanan. Nilai uang disimpan sebagai `numeric` dan diolah dengan `shopspring/decimal` (RFC 0004 A2).

### Alur Status Pesanan

```
PENDING_PAYMENT ──► PAID ──► PROCESSING ──► SHIPPED ──► DELIVERED ──► COMPLETED
       │                         │
       └──► CANCELLED / EXPIRED  └──► CANCELLED (refund)
```

- Stok di-*reserve* saat pesanan dibuat, di-*commit* saat `PAID`, dan dilepas saat `CANCELLED`/`EXPIRED`.
- Pesanan `PENDING_PAYMENT` kedaluwarsa otomatis setelah batas waktu (mis. 24 jam).

### Konvensi API

- REST JSON, prefix versi: `/v1/...` (mengikuti konvensi SA-POS, lihat RFC 0002).
- Dokumentasi API dari anotasi swaggo (`server/docs/swagger.json`) sebagai kontrak dengan `ui`.
- Format error seragam: `{ "error": { "code": "...", "message": "...", "details": {} } }`
- Pagination: `?page=&limit=` atau cursor untuk list besar.
- Idempotency key untuk endpoint checkout & pembayaran.

### Keamanan

- Password di-hash (bcrypt/argon2).
- JWT access token berumur pendek + refresh token.
- Verifikasi signature webhook payment gateway.
- Validasi input di semua endpoint; rate limiting untuk auth & checkout.

## Alternatif yang Dipertimbangkan

- **Microservices sejak awal** — ditolak untuk MVP karena overhead operasional terlalu besar untuk tim kecil.
- **Platform SaaS (Shopify, dsb)** — kurang fleksibel untuk kebutuhan kustom dan integrasi internal.

## Pertanyaan Terbuka

1. ~~**Stack server:** Go, Node.js (NestJS), atau lainnya?~~ **Diputuskan (2026-12-28):** Go + Echo + GORM, mengikuti SA-POS (RFC 0002).
2. ~~**Stack UI:** Next.js, Nuxt, atau SPA (React/Vue + Vite)? Storefront dan admin dalam satu app atau terpisah?~~ **Diputuskan (2026-12-28):** SvelteKit 3, dua app terpisah (storefront SSR, admin SPA) — RFC 0003.
3. ~~**Database:** PostgreSQL (usulan) atau MySQL?~~ **Diputuskan:** PostgreSQL.
4. **Payment gateway:** Midtrans, Xendit, atau lainnya?
5. **Ongkir:** RajaOngkir, Biteship, atau integrasi kurir langsung?
6. **Hosting/deployment:** VPS + Docker, Kubernetes, atau cloud managed?
7. Apakah checkout sebagai guest diizinkan di MVP?

## Rencana Implementasi

1. **M0 — Setup:** inisialisasi proyek server & ui, Docker Compose (DB, cache), CI dasar, OpenAPI skeleton.
2. **M1 — Auth & Catalog:** registrasi/login, CRUD produk & kategori (admin), listing & detail produk (front).
3. **M2 — Cart & Checkout:** keranjang, alamat, hitung ongkir, pembuatan pesanan, reservasi stok.
4. **M3 — Payment:** integrasi gateway, webhook, update status pesanan, expiry.
5. **M4 — Order Management:** dashboard admin pesanan, input resi, riwayat pesanan pelanggan.
6. **M5 — Hardening:** logging, monitoring, rate limit, uji beban, dokumentasi.
