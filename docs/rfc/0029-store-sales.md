# RFC 0029: Penjualan Toko

- **Status:** Implemented
- **Tanggal:** 2027-01-01
- **Terkait:** [RFC 0010](0010-inventory.md) (stok), [RFC 0012](0012-cash-bank.md) (kas & bank), [RFC 0014](0014-reports.md) §8 (kanal di laporan), [RFC 0017](0017-general-ledger.md) (jurnal), [RFC 0021](0021-users-roles-audit.md) (hak akses), [RFC 0027](0027-multi-branch.md) (cabang)

## Ringkasan

Admin mencatat penjualan langsung di toko lewat menu **Penjualan Toko**, seperti penjualan grosir di SA-POS. Penjualan dibayar lunas saat itu juga atau dengan **bon**. Posting mengurangi stok, memasukkan uang ke kas atau bank (atau mencatat piutangnya), dan membuat jurnalnya. Stoknya sama dengan stok toko online.

## Bukan Tujuan

- Bunga, denda, dan pengingat otomatis untuk bon.
- Satu pelunasan untuk bon di beberapa cabang; catat satu per cabang.
- Shift, laci kas, dan aplikasi kasir tersendiri (khusus SA-POS).
- Poin, voucher, promosi, dan harga flash sale. Itu semua milik toko online.

## Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| T1 | Dokumen **terpisah dari pesanan online**, dengan nomor sendiri `SO-2027-00001`. | Pesanan online punya checkout, batas waktu bayar, dan pengiriman yang tidak ada di toko. |
| T2 | Satu cara bayar per penjualan. **Tunai masuk akun kas; transfer dan QRIS masuk bank atau e-wallet.** | Uang tunai tidak mungkin langsung ada di rekening. Akunnya milik cabang itu atau akun bersama. |
| T3 | Yang bisa dijual adalah stok **tersedia**: fisik dikurangi yang dipesan online. | Barang di pesanan online yang belum dibayar sudah dijanjikan ke pembelinya. |
| T4 | Harga terisi dari harga produk dan boleh diubah atau didiskon, per baris dan per nota. | Harga di toko sering ditawar. Harga jual di bawah HPP tidak ditolak. |
| T5 | Nama dan HP pembeli **opsional** bila lunas, tidak terhubung ke akun pelanggan. | Pembeli di toko biasanya tidak punya akun. |
| T6 | Tanggal boleh mundur, tidak boleh setelah hari ini. | Nota kertas kadang baru dicatat besoknya. |
| T7 | Kasir tidak melihat HPP. Barang dicari lewat `/items`, bukan `/inventory/stock`. | HPP hanya untuk yang berhak melihat stok. |
| T8 | Bon **wajib** untuk pembeli dari daftar **Pembeli Toko** (nama, HP, alamat) dan wajib punya jatuh tempo. | Hutang harus jelas milik siapa dan kapan ditagih. |
| T9 | Batas bon per pembeli, boleh kosong. Bon yang melewatinya **ditolak**. Mengisi batas perlu `receivable.manage`. | Kasir boleh menambah pembeli, tetapi tidak menentukan batasnya. |
| T10 | Retur bon memotong sisa hutangnya dulu; uang hanya keluar untuk kelebihannya. | Pembeli belum membayar barang itu. |

## Alur

`draf → diposting → di-void`, atau `draf → dibatalkan`. Draf tidak menggerakkan stok maupun uang, dan tidak bernomor.

- **Posting**, satu transaksi: kunci dokumen, ambil nomor, keluarkan stok (batch yang lebih dulu kedaluwarsa keluar dulu), catat uang masuk, antrekan jurnal. Stok kurang membatalkan semuanya.
- **Uang diterima** hanya untuk tunai dan boleh kosong; dipakai menghitung kembalian di nota.
- **Void** mengembalikan semua barang dengan HPP semula dan mengeluarkan uangnya dari akun yang sama. Ditolak bila sudah ada retur (`STORE_SALE_HAS_RETURNS`) atau pelunasan (`STORE_SALE_HAS_PAYMENTS`).
- **Retur** sebagian atau seluruhnya, berkali-kali, bernomor `RSO-2027-00001`, bertanggal hari ini. Setiap baris memilih masuk stok lagi atau tidak; yang tidak masuk stok dicatat sebagai kerugian. Uang kembali dihitung dari harga setelah semua diskon, dan retur terakhir mendapat sisanya supaya jumlahnya pas. Permintaan yang terkirim dua kali (`client_id` sama) menghasilkan satu retur. Retur tidak bisa di-void.
- **Nota** selebar 72 mm, dicetak lewat browser. Nota bon menampilkan uang muka, pelunasan, sisa, dan jatuh tempo.

## Bon dan Pelunasan

Penjualan dengan cara bayar `credit` mengurangi stok saat itu juga. Uang mukanya (boleh kosong, harus di bawah total) masuk kas atau bank; sisanya menjadi piutang.

- **Pelunasan** bernomor `PP-2027-00001`, boleh dicicil, dengan tunai, transfer, atau QRIS. Satu pelunasan untuk satu pembeli di satu cabang dan boleh menutup beberapa bon. Tanpa pilihan, bon yang paling dulu jatuh tempo dilunasi dulu. Tidak boleh melebihi sisa bon.
- **Void pelunasan** mengeluarkan lagi uangnya dan memunculkan kembali sisa bonnya.
- **Sisa bon** disimpan di penjualannya dan selalu sama dengan total − uang muka − pelunasan − potongan retur.
- **Pembeli nonaktif** tidak bisa mengambil bon baru; bon lamanya tetap bisa dilunasi.
- **Laporan umur piutang** (`receivable-aging`) membagi sisa bon per pembeli: belum jatuh tempo, 1–30, 31–60, 61–90, dan lebih dari 90 hari.

## Jurnal

| Kejadian | Debit | Kredit |
|---|---|---|
| Penjualan | Kas/bank, diskon, HPP | Penjualan, PPN keluaran (PKP), persediaan |
| Bon | Uang muka ke kas/bank, sisanya ke Piutang Usaha, diskon, HPP | Penjualan, PPN keluaran (PKP), persediaan |
| Pelunasan | Kas/bank | Piutang Usaha |
| Retur | Penjualan, PPN keluaran, persediaan, kerugian barang yang tidak masuk stok | Piutang Usaha (sisa bon), kas/bank, HPP |

Pendapatan diakui saat posting, karena barangnya sudah diserahkan. Jurnal penjualan dan pelunasan yang di-void dibalik.

## Hak Akses

| Izin | Untuk |
|---|---|
| `store_sale.view` | Daftar, rincian, cetak nota |
| `store_sale.manage` | Membuat, mengubah, memposting, dan membatalkan draf |
| `store_sale.void` | Void dan **retur**, karena keduanya mengeluarkan uang |
| `receivable.view` | Piutang, pelunasan, dan daftar pembeli |
| `receivable.pay` | Mencatat pelunasan |
| `receivable.manage` | Mengubah pembeli dan batas bonnya, **void pelunasan** |

Peran bawaan tidak diubah: awalnya hanya Owner yang punya. Semua perubahan masuk audit log.

## API

`/v1/admin/store-sales`:

| Endpoint | Kegunaan |
|---|---|
| `GET /` | Daftar; filter `status`, `payment_method`, `from`, `to`, `search` (nomor, pembeli, catatan, nomor retur) |
| `GET /items` | Barang satu gudang: harga, satuan, dan stok tersedia |
| `POST /calculate` | Menghitung nota tanpa menyimpan |
| `POST /`, `GET`, `PUT`, `DELETE /:id` | Draf |
| `POST /:id/post`, `/cancel`, `/void`, `/returns` | Mengubah keadaan |

`GET /` juga menerima `owing=true` untuk bon yang belum lunas.

| Endpoint (`/v1/admin`) | Kegunaan |
|---|---|
| `GET`, `POST /store-buyers`, `PUT /store-buyers/:id` | Pembeli toko |
| `GET /receivables`, `/receivables/:id` | Piutang per pembeli, dan bon satu pembeli |
| `GET`, `POST /receivable-payments`, `GET /:id`, `POST /:id/void` | Pelunasan |
