# SA E-commerce — Server

Backend API untuk SA E-commerce. Ditulis dengan Go, Echo, GORM, dan PostgreSQL. Konvensi kodenya ada di [docs/rfc/0002-server-code-structure.md](docs/rfc/0002-server-code-structure.md).

## Prasyarat

- Go 1.26
- PostgreSQL 17 (atau Docker)
- [swag](https://github.com/swaggo/swag) untuk generate dokumentasi API: `go install github.com/swaggo/swag/cmd/swag@latest`

## Menjalankan

### Dengan Docker (postgres + migrate + server)

```bash
make up        # http://localhost:8080
make down
```

### Lokal

```bash
cp .env.example .env    # sesuaikan koneksi DB
make migrate-up
make seed               # opsional: katalog contoh (35 produk + foto)
make dev                # http://localhost:8080
```

Swagger UI ada di `http://localhost:8080/swagger/index.html` bila `ENABLE_SWAGGER=true`.

## Perintah

| Perintah | Fungsi |
|---|---|
| `make dev` | Jalankan server (`go run ./cmd/rest`) |
| `make build` | Build ke `bin/server` |
| `make test` | `go test ./...` |
| `make vet` | `go vet ./...` |
| `make migrate-up` / `migrate-down` / `migrate-status` | Jalankan, rollback 1 langkah, atau lihat status migrasi |
| `make seed` | Isi katalog contoh untuk development: 16 kategori, 35 produk dengan varian, stok, dan foto. Aman dijalankan ulang (yang sudah ada dilewati). Foto diunduh dari CDN demo DummyJSON, jadi hanya untuk development. |
| `make demo` | Lanjutkan toko demo hari demi hari sampai kemarin: pesanan, penjualan toko, bon dan pelunasannya, pembayaran, pengiriman, pembelian stok, biaya, dan pencairan. Rekonsiliasi bank dan tutup bulan tidak disentuh, dikerjakan sendiri di dashboard. Aman dijalankan ulang, hanya untuk toko sandbox. Otomatis tiap pagi (macOS): `scripts/demo-daily.sh install`. |
| `make swag` | Generate ulang `docs/docs.go`, `swagger.json`, `swagger.yaml` |

## Konfigurasi

Semua lewat environment variable (lihat [.env.example](.env.example)):

| Variabel | Default | Keterangan |
|---|---|---|
| `SERVER_PORT` | `8080` | Port HTTP |
| `LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `ENABLE_CORS` | `true` | Aktifkan CORS |
| `CORS_ALLOW_ORIGINS` | `*` | Daftar origin, dipisah koma |
| `ENABLE_SWAGGER` | `false` | Sajikan Swagger UI |
| `DB_HOST` / `DB_PORT` / `DB_USER` / `DB_PASSWORD` / `DB_NAME` | `localhost` / `5432` / `postgres` / `postgres` / `sa_ecommerce` | Koneksi PostgreSQL |
| `DB_SSLMODE` | `disable` | sslmode PostgreSQL |
| `DB_LOG_LEVEL` | `warn` | Log GORM: `silent` / `error` / `warn` / `info` |
| `UPLOAD_DIR` | `./uploads` | Folder gambar upload (disk lokal sampai object storage dipilih) |
| `UPLOAD_PUBLIC_URL` | `http://localhost:8080/uploads` | URL publik folder upload |

## API

| Method | Path | Keterangan |
|---|---|---|
| GET | `/health` | Liveness probe |

Publik (dipakai front, hanya data yang boleh tampil di toko):

| Method | Path | Keterangan |
|---|---|---|
| GET | `/v1/categories` | Kategori aktif (`search`, `parent_id`, `top_level`, `page`, `limit`) |
| GET | `/v1/categories/slug/:slug` | Kategori aktif berdasarkan slug |
| GET | `/v1/products` | Produk aktif (`category` slug termasuk sub-kategori, `q`, `sort`, `page`, `limit`) |
| GET | `/v1/products/slug/:slug` | Detail produk, varian aktif tanpa angka stok |

Admin (`/v1/admin`, belum dilindungi auth, lihat ROADMAP M2):

| Method | Path | Keterangan |
|---|---|---|
| CRUD | `/v1/admin/categories` | Kategori, termasuk yang nonaktif |
| CRUD | `/v1/admin/products` | Produk beserta varian dan gambar dalam satu request |
| POST | `/v1/admin/variants/:id/stock-adjustments` | Tambah/kurangi stok, tercatat di `stock_movements` |
| POST | `/v1/admin/uploads/images` | Upload gambar (multipart `file`, JPEG/PNG/WebP, maks 5 MB) |

Detail lengkap di Swagger UI (`/swagger/index.html`) atau `docs/swagger.json`.

Format respons:

```json
{ "data": { ... } }
{ "data": { "list": [ ... ], "pagination": { "page": 1, "limit": 20, "has_more": false } } }
{ "error": { "code": "CATEGORY_NOT_FOUND", "message": "category not found", "details": {} } }
```
