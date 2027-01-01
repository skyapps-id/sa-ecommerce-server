# RFC 0015: Pelanggan & Loyalty

- **Status:** Implemented
- **Tanggal:** 2026-12-29
- **Terkait:** [RFC 0004](0004-core-commerce-flow.md), [RFC 0006](0006-auth.md), [RFC 0013](0013-store-settings.md)

## Ringkasan

Satu daftar pelanggan untuk toko online dan toko fisik: profil, alamat, pesanan, belanja di toko, dan hutangnya. Pelanggan mengumpulkan poin dari pesanan yang selesai dan penjualan toko yang lunas. Poin tahun berjalan menentukan golongannya (Bronze, Silver, Gold, Platinum), yang nanti dipakai untuk voucher per golongan.

## Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| L1 | Poin diberikan saat pesanan **COMPLETED**, ke pelanggan yang punya akun. Tamu tidak dapat poin. | Pesanan COMPLETED tidak bisa dibatalkan lagi, jadi poin tidak perlu ditarik. |
| L2 | Poin = (subtotal − diskon) ÷ nominal per poin, dibulatkan ke bawah. Ongkir tidak dihitung. | Ongkir bukan pendapatan barang. |
| L3 | Poin dicatat **per tahun (WIB)**, menurut waktu pesanan selesai. | Tahun baru mulai tanpa baris, jadi reset terjadi sendiri tanpa job terjadwal, dan poin tahun lalu tetap tersimpan. |
| L4 | Golongan dihitung dari poin tahun berjalan, tidak disimpan. Golongan ikut kembali ke tingkat terendah tiap 1 Januari. | Batas yang diubah di pengaturan langsung berlaku. |
| L5 | Poin tidak dibelanjakan. Voucher memilih golongan, bukan menukar poin. | Sesuai kebutuhan: poin untuk menentukan golongan. |
| L6 | Tiap golongan punya `id` dari server yang tidak pernah berubah. | Voucher menunjuk `id`, jadi mengganti nama golongan tidak merusak voucher. |
| L7 | Perubahan nominal per poin hanya berlaku untuk pesanan yang selesai sesudahnya. | Poin yang sudah didapat tidak berubah. |
| L8 | Penjualan toko ([RFC 0029](0029-store-sales.md)) memberi poin begitu **lunas**, dari total dikurangi retur. Retur, void, dan void pelunasan menariknya kembali dengan nominal per poin saat itu. | Penjualan toko bisa berubah setelah lunas, berbeda dengan pesanan COMPLETED. |
| L9 | Staf boleh menambah pelanggan dengan HP atau email. HP atau email yang sudah dipakai ditolak (`CUSTOMER_EXISTS`) dan pelanggan yang ada ditawarkan. | Mencegah satu orang tercatat dua kali. |
| L10 | Pelanggan dari toko **melanjutkan akunnya** saat mendaftar online, lengkap dengan poin dan riwayatnya. Dengan **HP** yang sama langsung tersambung; dengan **email** yang sama, tautan untuk membuat password dikirim ke email itu (`ACCOUNT_SETUP_SENT`). | Poin dari toko tidak hilang dan pelanggan tidak perlu mendaftar ulang. |
| L11 | Nama, HP, dan email pelanggan yang sudah punya akun hanya bisa diubah oleh dirinya. | Itu data untuk masuk ke akunnya. |

**Risiko L10:** nomor HP tidak diverifikasi. Orang yang mendaftar online dengan nomor HP pelanggan toko yang belum punya akun akan mendapat poin dan riwayat pelanggan itu. Nama di toko disimpan di catatan supaya bisa diperiksa. Menutupnya butuh kode OTP lewat SMS atau WhatsApp. Lewat email aman, karena tautannya dikirim ke pemilik email.

## Pengaturan

Satu dokumen JSON di `store_settings` dengan key `loyalty`, diubah di Pengaturan → Loyalty. Nilai awal:

| Pengaturan | Nilai awal |
|---|---|
| Aktif | ya |
| Belanja per 1 poin | Rp 10.000 |
| Bronze | mulai 0 poin |
| Silver | mulai 100 poin (belanja Rp 1 juta) |
| Gold | mulai 500 poin (Rp 5 juta) |
| Platinum | mulai 1.000 poin (Rp 10 juta) |

Boleh 1 sampai 10 golongan, nama dan batas tidak boleh sama, dan satu golongan harus mulai dari 0. Saat dimatikan, pesanan selesai tidak menghasilkan poin dan golongan tidak ditampilkan; poin yang sudah ada tetap tersimpan.

## Data

```
customers         + address, notes, credit_limit, credit_allowed; email boleh kosong
point_entries     id, customer_id, order_id UNIQUE | store_sale_id + rate, year, points, created_at
customer_points   (customer_id, year) PK, points
```

`order_id` unik, jadi satu pesanan tidak bisa memberi poin dua kali. Entri dan total ditulis dalam satu perintah SQL, di transaksi yang sama dengan perubahan status pesanan. Satu batch menulis total urut `customer_id` agar dua batch tidak saling mengunci.

Migrasi memberi poin untuk pesanan yang sudah selesai sebelumnya, dengan nilai awal Rp 10.000 per poin.

## API

| Method | Path | Keterangan |
|---|---|---|
| GET | `/v1/admin/customers` | `q`, `tier` (beberapa id, dipisah koma), `page`, `limit`; terbaru dulu, `has_more` |
| GET | `/v1/admin/customers/:id` | Profil, alamat, belanja online dan toko, hutang, loyalty |
| POST | `/v1/admin/customers` | Menambah pelanggan; `store_sale.manage` atau `receivable.manage` |
| PUT | `/v1/admin/customers/:id` | Mengubah pelanggan; `receivable.manage` |
| GET | `/v1/admin/orders?customer_id=` | Pesanan satu pelanggan |
| GET, PUT | `/v1/admin/settings/loyalty` | Pengaturan |
| GET | `/v1/account/loyalty` | Poin dan golongan pelanggan yang login, beserta semua golongan (`tiers`) untuk tangga golongan di profil |

Daftar pelanggan tidak memakai `count(*)`. Pesanan terakhir dibaca per baris halaman lewat `idx_orders_customer`.

## Belum termasuk

- Menggabungkan dua pelanggan yang sudah ada.
- Verifikasi nomor HP.
- Voucher per golongan: dikerjakan di [RFC 0018](0018-promotions-vouchers.md).
- Koreksi poin manual dan penukaran poin.
- Memblokir akun pelanggan.
