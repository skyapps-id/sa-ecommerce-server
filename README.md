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

## API

| Method | Path | Keterangan |
|---|---|---|
| GET | `/health` | Liveness probe |
| GET | `/v1/categories` | Daftar kategori (`search`, `parent_id`, `top_level`, `is_active`, `page`, `limit`) |
| GET | `/v1/categories/:id` | Detail kategori |
| POST | `/v1/categories` | Buat kategori |
| PUT | `/v1/categories/:id` | Ubah kategori |
| DELETE | `/v1/categories/:id` | Hapus kategori (ditolak bila masih punya sub-kategori) |

Format respons:

```json
{ "data": { ... } }
{ "data": { "list": [ ... ], "pagination": { "page": 1, "limit": 20, "has_more": false } } }
{ "error": { "code": "CATEGORY_NOT_FOUND", "message": "category not found", "details": {} } }
```
