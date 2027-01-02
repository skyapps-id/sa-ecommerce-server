# RFC — SA E-commerce

Folder ini berisi RFC (Request for Comments) untuk keputusan teknis dan desain sistem e-commerce. Progres implementasi dilacak di [ROADMAP](../ROADMAP.md).

## Proses

1. Salin `0000-template.md` menjadi `NNNN-judul-singkat.md` (nomor urut berikutnya).
2. Isi dengan status `Draft`, lalu ajukan untuk review.
3. Setelah disepakati, ubah status menjadi `Accepted`. Jika ditolak/diganti: `Rejected` / `Superseded by NNNN`.
4. RFC yang sudah `Accepted` tidak diedit isinya secara substansial — buat RFC baru untuk perubahan besar.

## Status

| Status | Arti |
|---|---|
| Draft | Masih ditulis / didiskusikan |
| Accepted | Disetujui, siap atau sedang diimplementasi |
| Implemented | Sudah berjalan di kode |
| Rejected | Tidak dilanjutkan |
| Superseded | Diganti oleh RFC lain |

## Daftar RFC

| No | Judul | Status |
|---|---|---|
| [0001](0001-ecommerce-foundation.md) | Fondasi Sistem E-commerce | Draft |
| [0002](0002-server-code-structure.md) | Struktur Kode & Konvensi Server | Accepted |
| [0003](0003-ui-stack-structure.md) | Stack & Struktur UI | Accepted |
| [0004](0004-core-commerce-flow.md) | Alur Bisnis Inti (Katalog sampai Pengiriman) | Draft |
| [0005](0005-multi-language.md) | Multi-bahasa (Indonesia & Inggris) | Accepted |
| [0006](0006-auth.md) | Auth Admin & Customer | Accepted |
| [0007](0007-addresses-regions.md) | Alamat & Data Wilayah | Accepted |
| [0008](0008-home-banners.md) | Banner Beranda | Implemented |
| [0009](0009-flash-sale.md) | Flash Sale | Accepted |
| [0010](0010-inventory.md) | Inventori (mengikuti SA-POS) | Accepted |
| [0011](0011-purchasing.md) | Pembelian & Supplier (mengikuti SA-POS) | Accepted |
| [0012](0012-cash-bank.md) | Kas, Bank & Kliring Payment Gateway (mengikuti SA-POS) | Accepted |
| [0013](0013-store-settings.md) | Pengaturan Toko & SEO | Implemented |
| [0014](0014-reports.md) | Laporan | Implemented |
| [0015](0015-customers-loyalty.md) | Pelanggan & Loyalty | Implemented |
| [0016](0016-product-reviews.md) | Ulasan Produk | Implemented |
| [0017](0017-general-ledger.md) | Akuntansi (Bagan Akun & Buku Besar) | Implemented |
| [0018](0018-promotions-vouchers.md) | Promosi & Voucher | Implemented |
| [0019](0019-refunds.md) | Pengembalian Dana (Refund) | Implemented |
| [0020](0020-email.md) | Email Transaksi | Implemented |
| [0021](0021-users-roles-audit.md) | Pengguna, Peran & Audit Log | Implemented |
| [0022](0022-provider-adapters.md) | Adapter DOKU, Biteship & KiriminAja | Implemented |
| [0023](0023-store-delivery-cod.md) | Pengantaran Toko & Bayar di Tempat (COD) | Implemented |
| [0024](0024-csv-import.md) | Impor CSV | Implemented |
| [0025](0025-backup-reset-data.md) | Backup & Reset Data | Implemented |
| [0026](0026-object-storage.md) | Penyimpanan File (Object Storage) | Implemented |
| [0027](0027-multi-branch.md) | Multi Cabang | Implemented |
| [0028](0028-meilisearch.md) | Pencarian Produk dengan Meilisearch | Draft |
| [0029](0029-store-sales.md) | Penjualan Offline | Implemented |
| [0030](0030-bank-transfer.md) | Transfer Bank Manual | Implemented |
| [0031](0031-marketplace-shopee.md) | Toko Shopee | Implemented |
