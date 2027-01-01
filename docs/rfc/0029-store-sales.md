# RFC 0029: Penjualan Toko

- **Status:** Implemented
- **Tanggal:** 2027-01-01
- **Terkait:** [RFC 0010](0010-inventory.md) (stok), [RFC 0012](0012-cash-bank.md) (kas & bank), [RFC 0014](0014-reports.md) §8 (kanal di laporan), [RFC 0017](0017-general-ledger.md) (jurnal), [RFC 0021](0021-users-roles-audit.md) (hak akses), [RFC 0027](0027-multi-branch.md) (cabang)

## Ringkasan

Admin mencatat penjualan langsung di toko lewat menu **Penjualan Toko**, seperti penjualan grosir di SA-POS. Penjualan dibayar lunas saat itu juga: posting mengurangi stok, memasukkan uang ke kas atau bank, dan membuat jurnalnya. Stoknya sama dengan stok toko online.

## Bukan Tujuan

- **Bon (piutang).** Semua penjualan lunas; lihat Pengembangan Nanti.
- Shift, laci kas, dan aplikasi kasir tersendiri (khusus SA-POS).
- Poin, voucher, promosi, dan harga flash sale. Itu semua milik toko online.

## Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| T1 | Dokumen **terpisah dari pesanan online**, dengan nomor sendiri `SO-2027-00001`. | Pesanan online punya checkout, batas waktu bayar, dan pengiriman yang tidak ada di toko. |
| T2 | Satu cara bayar per penjualan. **Tunai masuk akun kas; transfer dan QRIS masuk bank atau e-wallet.** | Uang tunai tidak mungkin langsung ada di rekening. Akunnya milik cabang itu atau akun bersama. |
| T3 | Yang bisa dijual adalah stok **tersedia**: fisik dikurangi yang dipesan online. | Barang di pesanan online yang belum dibayar sudah dijanjikan ke pembelinya. |
| T4 | Harga terisi dari harga produk dan boleh diubah atau didiskon, per baris dan per nota. | Harga di toko sering ditawar. Harga jual di bawah HPP tidak ditolak. |
| T5 | Nama dan HP pembeli **opsional**, tidak terhubung ke akun pelanggan. | Pembeli di toko biasanya tidak punya akun. |
| T6 | Tanggal boleh mundur, tidak boleh setelah hari ini. | Nota kertas kadang baru dicatat besoknya. |
| T7 | Kasir tidak melihat HPP. Barang dicari lewat `/items`, bukan `/inventory/stock`. | HPP hanya untuk yang berhak melihat stok. |

## Alur

`draf → diposting → di-void`, atau `draf → dibatalkan`. Draf tidak menggerakkan stok maupun uang, dan tidak bernomor.

- **Posting**, satu transaksi: kunci dokumen, ambil nomor, keluarkan stok (batch yang lebih dulu kedaluwarsa keluar dulu), catat uang masuk, antrekan jurnal. Stok kurang membatalkan semuanya.
- **Uang diterima** hanya untuk tunai dan boleh kosong; dipakai menghitung kembalian di nota.
- **Void** mengembalikan semua barang dengan HPP semula dan mengeluarkan uangnya dari akun yang sama. Ditolak (`STORE_SALE_HAS_RETURNS`) bila sudah ada retur.
- **Retur** sebagian atau seluruhnya, berkali-kali, bernomor `RSO-2027-00001`, bertanggal hari ini. Setiap baris memilih masuk stok lagi atau tidak; yang tidak masuk stok dicatat sebagai kerugian. Uang kembali dihitung dari harga setelah semua diskon, dan retur terakhir mendapat sisanya supaya jumlahnya pas. Permintaan yang terkirim dua kali (`client_id` sama) menghasilkan satu retur. Retur tidak bisa di-void.
- **Nota** selebar 72 mm, dicetak lewat browser.

## Jurnal

| Kejadian | Debit | Kredit |
|---|---|---|
| Penjualan | Kas/bank, diskon, HPP | Penjualan, PPN keluaran (PKP), persediaan |
| Retur | Penjualan, PPN keluaran, persediaan, kerugian barang yang tidak masuk stok | Kas/bank, HPP |

Pendapatan diakui saat posting, karena barangnya sudah diserahkan. Jurnal penjualan yang di-void dibalik.

## Hak Akses

| Izin | Untuk |
|---|---|
| `store_sale.view` | Daftar, rincian, cetak nota |
| `store_sale.manage` | Membuat, mengubah, memposting, dan membatalkan draf |
| `store_sale.void` | Void dan **retur**, karena keduanya mengeluarkan uang |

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

## Pengembangan Nanti: Bon

Penjualan sudah menyimpan totalnya terpisah dari pembayarannya di buku kas. Bon menambah jenis pembayaran tempo, jatuh tempo, tabel pelunasan, dan akun Piutang Usaha, seperti hutang di pembelian (RFC 0011). Penjualan yang sudah ada tetap lunas dan tidak perlu diubah.
