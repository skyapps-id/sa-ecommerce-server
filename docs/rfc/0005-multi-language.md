# RFC 0005: Multi-bahasa (Indonesia & Inggris)

- **Status:** Accepted
- **Penulis:**
- **Tanggal:** 2026-12-28
- **Terkait:** RFC 0001 (lingkup MVP), RFC 0003 (UI), RFC 0004 §1 (katalog); [ROADMAP](../ROADMAP.md)

## Ringkasan

Toko dan admin tersedia dalam dua bahasa: Indonesia (`id`, default) dan Inggris (`en`). Yang diterjemahkan adalah teks UI serta konten produk dan kategori (nama, slug, deskripsi, nama opsi). RFC 0001 sebelumnya menaruh multi-bahasa di luar lingkup MVP; RFC ini memasukkannya.

## Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| L1 | Bahasa: `id` (default) dan `en`. | Pasar utama Indonesia, Inggris untuk pembeli asing dan SEO. |
| L2 | URL toko: `id` di root, `en` dengan prefix `/en`. Path selalu bahasa Inggris. | `/products/kaos-polos` dan `/en/products/plain-tee`. URL bahasa utama tetap pendek. |
| L3 | Admin dua bahasa tanpa prefix URL; pilihan disimpan di browser. | Admin adalah SPA internal, tidak perlu SEO. |
| L4 | Konten default ada di kolom biasa; terjemahan di kolom `translations jsonb`. | Dua bahasa saja, jadi tabel terjemahan terpisah belum sepadan dengan join tambahannya. |
| L5 | Terjemahan yang kosong jatuh ke konten `id` per field. | Produk tetap tampil di `/en` walau belum diterjemahkan. |
| L6 | Slug satu ruang nama lintas bahasa. | `/en/products/<slug>` selalu menunjuk satu produk, juga untuk produk yang belum punya slug `en`. |

## Server

### Data

```
products.translations    jsonb NOT NULL DEFAULT '{}'
  -- {"en": {"name": "...", "slug": "...", "description": "...", "option_names": ["Size"]}}
categories.translations  jsonb NOT NULL DEFAULT '{}'
  -- {"en": {"name": "...", "slug": "..."}}
```

- Unique index ekspresi `(translations->'en'->>'slug')` di kedua tabel.
- Usecase menolak slug yang sudah dipakai produk/kategori lain di bahasa mana pun (`PRODUCT_SLUG_TAKEN` / `CATEGORY_SLUG_TAKEN`). Produk yang sama boleh memakai slug yang sama di dua bahasa.
- `option_names` terjemahan berurutan sama dengan `option_names` produk (posisi ke-i menerjemahkan opsi ke-i). Nilai opsi (mis. "Hitam") belum diterjemahkan; lihat pertanyaan terbuka.
- Paket `internal/pkg/locale`: daftar bahasa, default, dan `Parse` yang jatuh ke default untuk nilai tak dikenal.

### API

- Endpoint publik menerima `?locale=id|en` (default `id`) dan mengembalikan nama, slug, deskripsi, dan nama opsi dalam bahasa itu, termasuk kategori di dalam produk.
- Respons publik produk dan kategori menambah `slugs: {"id": "...", "en": "..."}` untuk pemilih bahasa, `hreflang`, dan sitemap.
- Lookup slug publik mencocokkan slug di bahasa mana pun. Kalau slug yang diminta bukan slug bahasa yang diminta, front me-redirect 301 ke slug yang benar.
- Pencarian mencocokkan nama di semua bahasa.
- Endpoint admin tetap mengembalikan konten default di field biasa, ditambah `translations` (objek per bahasa). Request admin mengirim `translations` yang sama. Terjemahan dengan nama kosong berarti tidak ada terjemahan. Error validasi memakai key seperti `translations.en.name`.

## UI

- Kamus teks per app (`src/lib/i18n/id.ts` sebagai sumber, `en.ts` bertipe sama sehingga key yang hilang gagal di typecheck). Tanpa library tambahan.
- **Front:** semua route di bawah `src/routes/[[lang=lang]]/`; matcher hanya menerima `en`. `<html lang>`, `hreflang` + `x-default`, `og:locale`, canonical per bahasa, dan sitemap dengan alternatif bahasa. Pemilih bahasa di header memakai `slugs` dari API untuk halaman produk dan kategori.
- **Admin:** pemilih bahasa di header (localStorage, default dari bahasa browser). Form produk dan kategori punya bagian "English" untuk nama, slug, deskripsi, dan nama opsi.
- Pesan error API (`ERROR_MESSAGES`) tersedia dalam dua bahasa di `@sa-ecommerce/api`.
- Format rupiah tetap `Rp 75.000` di kedua bahasa; tanggal mengikuti bahasa.

## Alternatif yang Dipertimbangkan

- **Tabel `product_translations` / `category_translations`.** Lebih umum untuk banyak bahasa, tapi butuh join di setiap query katalog. Bisa dimigrasikan dari jsonb kalau bahasa bertambah banyak.
- **Paraglide JS (inlang).** Pesan dikompilasi dan tree-shake per bahasa, tapi integrasinya dengan SvelteKit 3 belum terverifikasi; kamus TypeScript sudah cukup untuk dua bahasa.
- **Prefix untuk kedua bahasa (`/id`, `/en`).** Ditolak di L2 agar URL bahasa utama tetap pendek.

## Pertanyaan Terbuka

1. Terjemahan nilai opsi varian (mis. "Hitam" → "Black") dan teks alt gambar.
2. Bahasa email transaksi (M3/M4): ikut bahasa saat checkout?
3. Deteksi bahasa otomatis di root (redirect berdasarkan `Accept-Language`) — sementara tidak, agar crawler dan link tetap stabil.
