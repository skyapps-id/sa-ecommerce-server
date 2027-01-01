# RFC 0014: Laporan

- **Status:** Implemented
- **Penulis:** Tim SA E-commerce
- **Tanggal:** 2026-12-29
- **Terkait:** RFC 0010 (tahap 4), RFC 0011 §4 dan §7, RFC 0012 §11, RFC 0029

## Ringkasan

50 laporan di menu **Laporan**, mengikuti daftar SA-POS yang relevan untuk toko ini. Lima punya halaman sendiri (Laba Penjualan, Umur Hutang, Payment Gateway, Nilai Stok, Pembelian); 45 lainnya berupa satu tabel (§6). Halaman depannya berisi kartu per kelompok seperti SA-POS; setiap kartu membuka satu laporan.

## Keputusan

Periode adalah **tanggal bisnis WIB**, kedua ujungnya termasuk, paling lama 366 hari. Bawaan: tanggal 1 bulan ini sampai hari ini.

### 1. Laba Penjualan

Laba dari pesanan yang **dibayar** dan penjualan toko (§8) di periode itu. Laba resmi toko ada di Akuntansi → Laba Rugi (RFC 0017), yang menghitung pesanan saat selesai dan memuat penyusutan; halaman ini menautkannya. Dulu keduanya bernama Laba Rugi dengan angka berbeda.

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
| **= Laba setelah biaya** | |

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

Per **sumber** (`payment_channels.provider`) dan metode:

- **Dibayar pembeli:** pembayaran di periode ini, sudah cair atau belum.
- **Sudah cair & potongan:** dari pencairan terposting menurut tanggal dana masuk. Satu pencairan bisa berisi beberapa metode, sedangkan potongannya hanya satu angka, jadi dibagi menurut nilai pembayaran.
- **Belum cair:** yang masih ditahan gateway saat ini, dikurangi refund lewat gateway.

Setiap pembayaran, dengan sumber dan nomor pencairannya, ada di laporan `payments`.

### 6. Laporan tabel

Satu endpoint menjalankan semua laporan yang berupa satu query, seperti SA-POS: definisinya kolom, query, dan urutan di `repository/report/tables.go`. Jawabannya kolom bertipe, baris (teks), dan total. Isi 50 baris per halaman dengan `has_more`; total dihitung dari semua baris di periode itu.

| Kelompok | Kode |
|---|---|
| Penjualan | `sales-summary` (per hari/minggu/bulan), `sales-transactions`, `sales-by-product`, `sales-by-category`, `sales-by-branch`, `sales-by-method`, `sales-by-seller`, `sales-discounts`, `sales-returns`, `sales-by-courier`, `sales-by-region`, `sales-by-hour`, `sales-flash`, `sales-promotions` (RFC 0018), `sales-cancelled`, `sales-unpaid`, `delivery-speed`, `deliveries-by-driver`, `flash-sessions` (RFC 0009) |
| Keuangan | `payments`, `cash-flow`, `cash-book`, `expenses`, `tax-vat`, `receivable-aging`, `receivable-payments`, `refunds` |
| Stok | `stock-low`, `stock-movements`, `stock-slow`, `stock-expiry`, `stock-opname`, `stock-as-of`, `stock-adjustments`, `stock-transfers` |
| Pembelian | `purchases-transactions`, `purchases-by-product`, `purchases-returns`, `purchases-payments` |
| Pelanggan | `top-customers`, `sales-by-buyer`, `customers-retention`, `loyalty-tiers`, `loyalty-points` (RFC 0015), `reviews-by-product` |

- Penjualan memakai aturan yang sama dengan Laba Penjualan: dibayar, tidak dibatalkan, menurut tanggal bayar. `sales-by-method` dan `payments` mencatat **uang**, jadi pesanan yang batal setelah dibayar tetap ada di sana sampai di-refund.
- Laba kotor per produk, kategori, dan periode belum dikurangi selisih retur ke supplier. Kalau toko PKP, PPN sudah dikeluarkan.
- `stock-movements`: stok akhir = stok sekarang − mutasi setelah periode, jadi mutasi lama tidak dibaca. Transfer antar gudang tidak dihitung.
- `stock-low`, `stock-expiry`, dan `receivable-aging` adalah keadaan saat ini, tanpa periode. Kedaluwarsa: sudah lewat atau dalam 90 hari.
- `tax-vat`: PPN masukan hanya dari pembelian yang diposting saat toko PKP. Retur pembelian belum mengurangi PPN masukan, karena retur tidak menyimpan PPN-nya.
- `top-customers` dan `customers-retention`: pesanan tamu digabung ke pelanggan dengan email yang sama. `top-customers` menjumlahkan belanja online dan toko; `customers-retention` hanya online.
- `sales-unpaid`: pesanan yang kedaluwarsa atau batal tanpa pernah dibayar, menurut tanggal dipesan.
- `delivery-speed`: rata-rata waktu dari dibayar, dikemas, dikirim, sampai tiba, per kurir dan layanan. Ambil di toko tidak dihitung.
- `flash-sessions`: sesi yang mulai di periode itu, termasuk yang tidak menjual apa pun.
- `customers-retention`: pembeli **baru** di sebuah periode belum pernah membeli sebelumnya; selebihnya pembeli lama.
- `loyalty-tiers`: hanya pelanggan yang mendapat poin tahun ini.
- `sales-by-seller`, `sales-by-buyer`, `sales-discounts`, `sales-returns`: hanya penjualan toko. Kasir adalah yang memposting; retur dihitung ke yang menerimanya. Penjualan tanpa pelanggan digabung di satu baris. Sisa kredit adalah keadaan sekarang.
- `sales-discounts`: hanya diskon yang diisi kasir. Harga jual yang diubah kasir tidak terlihat, karena harga daftar saat itu tidak disimpan.
- `deliveries-by-driver`: perjalanan kurir toko yang mulai di periode itu. % sampai tidak menghitung paket yang belum selesai.
- `receivable-payments`: tanpa uang muka, karena itu bagian dari penjualannya. Yang di-void tidak dihitung, begitu juga di `purchases-payments`.
- `stock-adjustments` dan `stock-transfers`: jumlah dan nilainya dari mutasi, jadi baris yang sudah dibalik tidak muncul. Transfer antar cabang terlihat di kedua cabang.
- `purchases-transactions`: dibayar dan sisa adalah keadaan sekarang.
- `stock-as-of`: stok dan nilainya pada akhir satu tanggal, dihitung mundur dari stok sekarang. Memakai `to`; jawabannya berisi `as_of`.

### 7. Unduh Excel dan CSV

Semua laporan dan halaman akuntansi (neraca saldo, neraca, arus kas, laba rugi, buku besar) punya tombol **Unduh**. Berkas dibuat di browser, jadi label dan status sama dengan yang tampil di layar.

- Laporan tabel mengambil semua baris dengan `all=true`, paling banyak 50.000. Kalau lebih, `has_more` bernilai true dan admin diminta memperpendek periode; berkas yang terpotong tidak dibuat.
- Di Excel, angka dan tanggal tetap angka dan tanggal, waktu dalam WIB, durasi dalam jam. CSV hanya berisi tabelnya.
- Teks di CSV yang diawali `=`, `+`, `-`, atau `@` diberi tanda petik, supaya isian pembeli tidak dijalankan sebagai rumus.

### 8. Kanal: online dan toko

Laporan penjualan menggabungkan pesanan online dan penjualan toko (RFC 0029). Pilihan **Kanal** (`channel=online` atau `store`) menampilkan salah satunya di `sales-summary`, `sales-transactions`, `sales-by-product`, `sales-by-category`, `sales-by-branch`, `sales-by-hour`, `sales-by-method`, `sales-cancelled`, dan grafik penjualan di beranda. Jawaban laporan tabel berisi `channeled: true` bila kanalnya bisa dipilih.

- Penjualan toko dihitung pada tanggal bisnisnya. Yang di-void tidak dihitung, dan muncul di `sales-cancelled`.
- Retur toko mengurangi penjualan **pada hari returnya**, bukan hari penjualannya, dan tidak menambah jumlah pesanan. Jadi satu hari bisa bernilai minus.
- HPP barang retur yang tidak masuk stok lagi masuk **Selisih & kerusakan stok** di Laba Penjualan.
- Laba Penjualan dan `tax-vat` selalu menggabungkan keduanya, karena biaya dan PPN masukan tidak bisa dibagi per kanal.
- `stock-slow` melihat penjualan di kedua kanal. Laporan lain hanya berisi pesanan online: kurir, wilayah, flash sale, promosi, pelanggan, dan kecepatan kirim.

## API

`GET /v1/admin/reports/` `profit`, `purchases`, `gateway-fees` (dengan `from`, `to`), `stock-value`, `payable-aging`, dan `tables/:code` (dengan `from`, `to`, `group`, `channel`, `page`, `all`). Kode tidak dikenal: `NOT_FOUND`. Periode terbalik atau terlalu panjang: `VALIDATION_FAILED`.

Pesanan, pembelian, dan retur punya indeks tanggal, supaya laporan hanya membaca periodenya. Begitu juga pembayaran, refund, buku kas, opname, dan kedaluwarsa batch.

## Batasan

- Status PKP dan tarif memakai **pengaturan saat ini**, juga untuk periode lama, karena pesanan belum menyimpan status PKP saat dibayar.
- Potongan gateway masuk biaya pada tanggal dana cair, bukan tanggal penjualan.
- Kalau uang pesanan batal hanya dikembalikan sebagian, sisanya tidak dihitung sebagai pendapatan.
