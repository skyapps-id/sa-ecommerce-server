# RFC 0002: Struktur Kode & Konvensi Server

- **Status:** Accepted
- **Penulis:**
- **Tanggal:** 2026-12-28
- **Terkait:** RFC 0001; SA-POS RFC-002 §12 (`sa-pos-server/docs/rfc/RFC-002-code-structure.md`); project `license-manager`

## Ringkasan

Server e-commerce memakai konvensi backend Go yang sama dengan **SA-POS** (RFC-002 §12), yang sendiri mengikuti **license-manager**. Bootstrap untuk cloud (config dari env, Docker, `cmd/rest` + `cmd/migrate`) diambil dari license-manager. Bagian khusus POS offline (Windows Service, DPAPI, TLS LAN, discovery, lisensi) tidak dibawa.

## Stack

| Bagian | Pilihan |
|---|---|
| Bahasa | Go 1.26 |
| HTTP | Echo v4 |
| DB | PostgreSQL 17, GORM + pgx v5 |
| Validasi | go-playground/validator v10 |
| Dokumentasi API | swaggo (Swagger UI di `/swagger/*` bila `ENABLE_SWAGGER=true`) |
| Log | `log/slog` JSON ke stdout |
| ID | UUIDv7 (`utils.NewID`) |

## Struktur Folder

```
server/
├── cmd/
│   ├── rest/                 # main: jalankan HTTP API (graceful shutdown SIGINT/SIGTERM)
│   └── migrate/              # up / down / status
├── docs/                     # RFC + hasil swag (docs.go, swagger.json/yaml)
└── internal/
    ├── config/               # Config + Load() dari env (.env untuk development)
    ├── container/            # composition root: repository → usecase
    ├── driver/               # NewPostgresDB
    ├── migration/            # migrasi sebagai kode Go + RegisterAll
    ├── entity/               # struct domain murni, Filter, ListResult — satu file per domain
    ├── ports/
    │   ├── repository/       # interface repository per domain
    │   └── usecase/          # interface usecase per domain + TransactionManager
    ├── repository/
    │   ├── model/            # model GORM + mapper ToEntity() / ToXxxModel()
    │   └── <domain>/         # <domain>.go (struct + New) + file per kata kerja
    ├── usecase/<domain>/     # logika bisnis + test dengan fake repository
    ├── handler/
    │   ├── model/            # DTO HTTP (request/response + mapper)
    │   └── <domain>/         # handler Echo tipis + anotasi swaggo
    ├── middleware/           # TraceID, AccessLog, ErrorHandler, Recover
    ├── router/               # semua route di satu tempat
    ├── server/               # Run(): DB → container → router → listen
    ├── pkg/                  # apperror, response, request, validator, logger, clock, password, slug
    └── utils/                # NewID (UUIDv7)
```

## Aturan Utama

Sama dengan SA-POS RFC-002 §12.2–§12.5, ringkasnya:

- **Layering:** handler → `ports/usecase` → `usecase/<domain>` → `ports/repository` → `repository/<domain>` → `repository/model`. Implementasi bernama `Usecase` / `Repository` / `XxxHandler`, dengan assertion `var _ repository.XxxRepository = (*Repository)(nil)`.
- **Handler tipis:** `request.Bind` (bind + validasi) → map DTO ke entity → panggil usecase → `response.X`. Handler mengembalikan error, tidak menulis JSON error sendiri.
- **Usecase** memegang validasi bisnis, logging, dan penerjemahan error ke `apperror`. **Repository** mengembalikan error GORM apa adanya dan membuat ID saat create.
- **Transaksi:** `TransactionManager.WithTransaction(ctx, func(tx *gorm.DB) error)`. `tx` diteruskan eksplisit ke repository, bukan lewat context.
- **Envelope:** sukses `{"data": ...}`. Daftar `{"data":{"list":[...],"pagination":{"page","limit","has_more"}}}` (ambil `limit+1`, tanpa total). Error `{"error":{"code","message","details"}}`.
- **Kode error** `UPPER_SNAKE` per domain di `pkg/apperror/codes.go`, beserta status HTTP-nya. Kode yang sudah dipakai UI tidak boleh diganti nama.
- **Route:** `/health` di root, bisnis di `/v1`, resource jamak kebab-case, aksi sebagai sub-path POST (`/v1/orders/:id/cancel`).
- **JSON** snake_case, waktu RFC3339 UTC.
- **Skema DB:** `id uuid`, `timestamptz`, `created_at`/`updated_at`, index `idx_<tabel>_<kolom>` / `uq_<tabel>_<kolom>`, tanpa soft delete.
- **Migrasi:** satu file `YYYYMMDDNN_<kata-kerja>_<tabel>.go`, didaftarkan berurutan di `register.go`. Tiap migrasi berjalan dalam satu transaksi bersama baris `migrations`-nya. Hanya dijalankan oleh `cmd/migrate`, tidak oleh server.
- **Isi migrasi hanya `CREATE`, tanpa `ALTER`** (sejak 2026-12-29). Migrasi lama sudah digabung menjadi bentuk akhir tiap tabel. Versi baru harus lebih besar dari 2026122910, karena database lama sudah mencatat nomor-nomor sebelumnya. Database lama yang berisi data harus sudah sampai versi 2026122909 sebelum memakai file gabungan ini.
- **Testing:** paket `testing` standar, table-driven, fake repository tulisan tangan, tanpa testify/mockery.

## Urutan Menambah Fitur

1. `entity/<x>.go`
2. migrasi di `internal/migration` + daftarkan di `register.go`
3. `repository/model/<x>.go` + mapper
4. `ports/repository/<x>.go`
5. `repository/<x>/`
6. `ports/usecase/<x>.go`
7. `usecase/<x>/` + test
8. `handler/model/<x>.go`
9. `handler/<x>/` + anotasi swaggo
10. wiring di `container`
11. route di `router`
12. kode error di `apperror/codes.go`
13. `make swag`, lalu `pnpm gen:api` di `ui/`

Slice **category** (`/v1/categories`) adalah contoh referensi lengkap untuk pola ini.

## Perbedaan dari SA-POS

| Hal | SA-POS | E-commerce |
|---|---|---|
| Deploy | Windows Service di PC toko, offline | Container di cloud |
| Config | `config.json` (DPAPI) + `.env` dev | Env var (+ `.env` dev) |
| Log | File berotasi (lumberjack) | stdout (dikumpulkan platform) |
| Listener | TLS LAN + discovery | HTTP biasa di belakang reverse proxy/TLS |
| Migrasi | Backup pre-migrate, impor goose | Tanpa backup/impor (dikelola di level DB) |

## Pertanyaan Terbuka

1. ~~Auth: JWT + refresh token (license-manager) atau token sesi opaque yang disimpan di DB (SA-POS)?~~ **Diputuskan:** token sesi opaque di DB (RFC 0006).
2. Uang: `decimal.Decimal` + kolom `numeric` (SA-POS) atau `int64` rupiah (RFC 0001)? Diputuskan di RFC 0004 A2: `decimal.Decimal` + `numeric`, seperti SA-POS.
3. ~~Kontrak untuk UI: cukup swagger.json hasil swag, atau perlu `api/openapi.yaml` OpenAPI 3?~~ **Diputuskan:** cukup swagger.json, dikonversi otomatis ke tipe TypeScript (RFC 0003).
