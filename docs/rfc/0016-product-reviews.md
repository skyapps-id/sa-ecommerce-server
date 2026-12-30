# RFC 0016: Ulasan Produk

- **Status:** Implemented
- **Tanggal:** 2026-12-30
- **Terkait:** [RFC 0004](0004-core-commerce-flow.md), [RFC 0013](0013-store-settings.md)

## Ringkasan

Pembeli memberi bintang (1–5) dan komentar untuk barang yang dibelinya. Rata-rata bintang tampil di kartu dan halaman produk. Admin bisa menyembunyikan satu ulasan, membalasnya, atau mematikan ulasan untuk seluruh toko.

## Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| U1 | Ulasan melekat ke **barang pesanan** (`order_items`), satu per barang, hanya setelah pesanan **COMPLETED**. | Hanya yang benar-benar membeli yang bisa menilai. |
| U2 | Tamu juga bisa, lewat token pesanannya. | Aksesnya sama dengan membuka pesanan. |
| U3 | Ulasan langsung tampil dan boleh diubah pembeli. Admin menyembunyikan yang tidak pantas. | Tidak ada antrean persetujuan. |
| U4 | Ulasan yang disembunyikan tidak ikut dihitung di rata-rata. Pembelinya tetap melihatnya di pesanan, dengan keterangan. Mengubahnya tidak memunculkannya lagi. | Rata-rata selalu sama dengan ulasan yang terlihat. |
| U5 | Saklar toko di `store_settings` key `reviews` (`enabled`, awalnya aktif), diatur di Pengaturan → Umum. Saat mati, API publik tidak mengirim bintang maupun ulasan dan menolak ulasan baru (`REVIEW_NOT_ALLOWED`). Data tidak dihapus. | Server yang menyembunyikan, jadi tidak bocor lewat API atau data terstruktur. |
| U6 | Jumlah per bintang disimpan di `product_rating_totals`, dijaga trigger. | Tidak ada `count(*)` saat halaman dibuka. |
| U7 | Nama yang tampil hanya nama depan dan inisial nama belakang. | Privasi pembeli. |

## Data

- `product_reviews`: `order_item_id` (unik), `product_id`, `rating`, `comment`, `is_hidden`, `reply`, `replied_at`. Nama, varian, dan nomor pesanan dibaca dari pesanannya.
- `product_rating_totals`: `product_id`, `star1` … `star5`, hanya ulasan yang tampil.

## API

| Endpoint | Untuk |
|---|---|
| `GET /v1/products/:id/reviews?rating=&sort=` | Ulasan yang tampil (`newest`, `highest`, `lowest`) |
| `PUT /v1/orders/:order_no/items/:variant_id/review` | Pembeli menulis atau mengubah |
| `GET /v1/admin/reviews?q=&rating=&status=` | Daftar admin, bintang dan status multi pilih |
| `PUT /v1/admin/reviews/:id/visibility`, `PUT /v1/admin/reviews/:id/reply` | Tampilkan/sembunyikan, balas |
| `GET`/`PUT /v1/admin/settings/reviews` | Saklar toko |

`rating` di detail produk bernilai `null` saat ulasan dimatikan, dan berjumlah 0 saat aktif tapi belum ada ulasan.

## Belum dikerjakan

- Foto di ulasan
- Urutkan produk menurut bintang
