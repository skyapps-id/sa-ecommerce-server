# RFC 0014: Laporan

- **Status:** Implemented
- **Penulis:** Tim SA E-commerce
- **Tanggal:** 2026-12-29
- **Terkait:** RFC 0010 (tahap 4), RFC 0011 §4 dan §7, RFC 0012 §11

## Ringkasan

Lima laporan di menu **Laporan**: Laba Rugi, Umur Hutang, Payment Gateway, Nilai Stok, dan Pembelian. Halaman depannya berisi kartu per kelompok seperti SA-POS; setiap kartu membuka satu laporan.

## Keputusan

Periode adalah **tanggal bisnis WIB**, kedua ujungnya termasuk, paling lama 366 hari. Bawaan: tanggal 1 bulan ini sampai hari ini.

### 1. Laba Rugi

| Baris | Sumber |
|---|---|
| Penjualan barang | `orders.subtotal`, pesanan dibayar & tidak dibatalkan, menurut tanggal bayar |
| − Diskon pesanan | `orders.discount` |
| − PPN di dalam harga jual | Hanya bila toko PKP: `(barang − diskon) × tarif / (100 + tarif)` |
| **= Penjualan bersih** | |
| − HPP | `order_items.cogs_amount` |
| ± Selisih retur ke supplier | `purchase_returns.total_amount − cogs_amount`, kecuali retur tukar barang |
| **= Laba kotor** | |
| + Ongkir dari pembeli | `orders.shipping_cost`; ongkir ke kurir ada di biaya |
| + Pendapatan lain | Transaksi kas `other_income` |
| ± Selisih & kerusakan stok | Penyesuaian `loss`, `damage`, `scrap`, `expiry`; selisih opname; barang pesanan batal yang tidak kembali ke stok |
| ± Selisih kas | Transaksi kas `adjustment` |
| − Biaya | Transaksi kas `expense` per kategori + potongan pencairan (kategori `gateway_fee`) |
| **= Laba bersih** | |

- Dokumen yang dibatalkan tidak dihitung. Modal dan prive bukan laba.
- Penyesuaian `opening` dan `found` **tidak dihitung**. "Atur stok" di produk mencatat barang masuk sebagai `found`, jadi menghitungnya akan membuat stok yang diisi manual terlihat sebagai untung.
- Pesanan yang barangnya tanpa HPP (kosong atau 0) dihitung jumlahnya dan diperingatkan, karena labanya terlihat terlalu besar.
- Pembandingnya periode sama panjang tepat sebelumnya.

### 2. Nilai Stok

Stok saat ini × HPP, per gudang (dari penghitung RFC 0010 §14) dan per kategori. Varian yang ada stoknya tapi tanpa HPP dihitung dan ditandai.

### 3. Pembelian

Pembelian terposting menurut tanggal pembelian: total, tunai/tempo, PPN masukan, dan retur, per supplier (100 terbesar; total tetap mencakup semuanya).

### 4. Umur Hutang

Sisa hutang hari ini: belum jatuh tempo, lewat 1–30, 31–60, 61–90, dan > 90 hari. Jatuh tempo hari ini belum dihitung lewat.

### 5. Payment Gateway

Potongan dari pencairan terposting menurut tanggal dana masuk, per metode. Satu pencairan bisa berisi beberapa metode, sedangkan potongannya hanya satu angka, jadi dibagi menurut nilai pembayaran.

## API

`GET /v1/admin/reports/` `profit`, `purchases`, `gateway-fees` (dengan `from`, `to`), `stock-value`, `payable-aging`. Periode terbalik atau terlalu panjang: `VALIDATION_FAILED`.

Migrasi `2026122906` menambah indeks tanggal di pesanan, pembelian, dan retur, supaya laporan hanya membaca periodenya.

## Batasan

- Status PKP dan tarif memakai **pengaturan saat ini**, juga untuk periode lama, karena pesanan belum menyimpan status PKP saat dibayar.
- Potongan gateway masuk biaya pada tanggal dana cair, bukan tanggal penjualan.
- Kalau uang pesanan batal hanya dikembalikan sebagian, sisanya tidak dihitung sebagai pendapatan.
- Belum ada: laporan penjualan per produk/kategori, PPN masukan vs keluaran, dan ekspor.
