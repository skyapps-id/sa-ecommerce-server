# RFC 0031: Toko Shopee

- **Status:** Implemented
- **Tanggal:** 2027-01-02
- **Terkait:** [RFC 0012](0012-cash-bank.md) (kas & bank), [RFC 0017](0017-general-ledger.md) (jurnal), [RFC 0021](0021-users-roles-audit.md) (hak akses), [RFC 0022](0022-provider-adapters.md) (kunci terenkripsi), [RFC 0027](0027-multi-branch.md) (cabang)

## Ringkasan

Toko Shopee dihubungkan lewat Shopee Open Platform (API v2). Pesanan dan mutasi saldonya dibaca ke sini. Pesanan memotong stok, dan keduanya masuk pembukuan. Stok di sini bisa dikirim balik ke Shopee. Produk bisa diimpor dari Shopee, dan dijual ke Shopee dari sini. Untuk mencoba tanpa akun Shopee ada **simulator** bawaan.

## Bukan Tujuan

- Mengatur pengiriman, mencetak label, serta menjawab permintaan batal atau retur. Semua itu tetap di Seller Center; hasilnya terbaca ke sini.
- Menjaga nama, foto, atau harga tetap sama di kedua sisi. Impor dan publikasi menyalin sekali; setelah itu hanya stok yang ikut.
- Iklan yang dibayar langsung dari bank, bukan dari saldo Shopee. Itu dicatat sendiri sebagai transaksi kas.
- Marketplace selain Shopee. Tabelnya sudah punya kolom `platform`.

## Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| M1 | Pesanan Shopee punya tabel sendiri, bukan `orders`. | Status, pembayaran, dan pengirimannya milik Shopee. |
| M2 | Push Shopee hanya memberi tahu nomor pesanan yang berubah. Isinya selalu dibaca dari API. | Push bisa datang dobel, terlambat, atau tidak urut. |
| M3 | Pesanan juga dibaca tiap 5 menit. | Push bisa hilang atau belum diatur. |
| M4 | SKU yang sama dipasangkan otomatis. Pilihan staf tidak ditimpa. | SKU di kedua sisi biasanya sama. |
| M5 | Produk yang belum dipasangkan atau stok yang kurang **menahan** pesanan, bukan menolaknya. Pesanan berjalan sendiri setelah penyebabnya hilang. | Pesanannya sudah terjadi di Shopee. |
| M6 | Stok disisihkan sejak pesanan masuk dan dipotong saat dikirim. Penjualan dijurnal saat dikirim. | Sama dengan barang keluar gudang. |
| M7 | Uang diakui saat pesanan selesai, dari rincian escrow Shopee (`escrow_amount`). Potongan setelahnya datang dari mutasi saldo. | Biaya baru pasti saat itu. |
| M8 | Hasil penjualan masuk akun **Saldo Shopee**. Mutasi lain pada saldo dicatat sebagai transaksi kas biasa. | Saldonya bisa dicocokkan dengan Seller Center. |
| M9 | Kirim stok mati sampai dinyalakan per toko, dengan stok cadangan. | Menimpa angka stok di toko yang sedang berjualan. |
| M10 | Pesanan dari gudang Shopee hanya ditampilkan. | Barangnya bukan stok di sini. |
| M11 | Ganti mode atau Partner ID memutuskan toko yang terhubung. | Token milik satu aplikasi. |
| M12 | Biaya dipecah ke kategori admin, komisi afiliasi, ongkir, dan iklan. | Laba rugi menunjukkan biaya mana yang besar. |
| M13 | Jenis mutasi yang tidak dikenal menunggu staf, tidak ditebak. | Salah kategori lebih sulit ditemukan daripada yang belum dicatat. |
| M14 | Impor mengambil satu produk utuh beserta variannya sebagai **draf berstok 0**, langsung dipasangkan. | Staf memeriksa dan mengisi stok sebelum tayang. |
| M15 | Stok varian yang belum pernah punya catatan stok di sini tidak dikirim. | Produk hasil impor akan mengosongkan stok di Shopee. |
| M16 | Produk bervarian dibuat tersembunyi di Shopee, baru ditayangkan setelah variannya masuk. Bila variannya ditolak, produknya dihapus lagi. | Tidak ada produk setengah jadi yang bisa dibeli. |
| M17 | Pilihan saat menjual (kategori, merek, atribut, jasa kirim, ukuran, kenaikan harga) diingat per toko dan kategori toko ini. | Produk sekategori hampir selalu sama isinya. |

## Menghubungkan

1. Simpan Partner ID dan Partner Key di **Pengaturan → Shopee**. Push Partner Key opsional.
2. Daftarkan Redirect URL dan Push URL dari halaman itu di konsol Shopee. Untuk toko asli, `PUBLIC_API_URL` harus alamat https publik.
3. **Hubungkan toko**, pilih gudang pengirim dan akun saldonya, lalu setujui sebagai pemilik toko di Shopee.

Kunci dan token disimpan terenkripsi dengan `SETTINGS_SECRET`. Token diperbarui sendiri. Kalau izinnya habis, statusnya **Izin habis** dan perlu dihubungkan lagi.

Memutuskan toko melepas stok yang disisihkan. Menghubungkannya lagi membaca ulang pesanan yang masih terbuka.

## Alur Pesanan

`unpaid → to_ship → packed → shipped → delivered → completed`, atau `cancelled`.

| Kejadian | Stok | Uang |
|---|---|---|
| Masuk, sampai siap diambil | Disisihkan | – |
| Dikirim | Dipotong | Penjualan dan HPP |
| Selesai | – | Cair dikurangi biaya |
| Batal sebelum dikirim | Dilepas | – |
| Batal setelah dikirim, atau dana kembali | Menunggu staf mencatat barang yang kembali | Piutangnya dibalik |

## Halaman

Menu **Penjualan → Pesanan Shopee** punya dua tab: pesanan, dan produk beserta pasangannya. Angka di tab produk adalah yang belum dipasangkan.

## Impor Produk

Di tab Produk, centang produk yang belum dipasangkan, lalu **Impor ke toko** dan pilih kategorinya.

- Disalin: nama, deskripsi, varian, SKU, berat, harga sebelum diskon, dan maksimal 10 foto. Foto disimpan di penyimpanan toko; yang gagal dilewati dan dihitung.
- SKU yang semuanya sudah ada di toko hanya dipasangkan. Yang baru sebagian dipasangkan ditolak, dan sisanya dipasangkan satu per satu.
- SKU kosong menjadi `SHP-<nomor produk>`; karakter yang tidak diterima diganti `-`. Berat kosong menjadi 1 kg.
- Pesanan yang menunggu produk ini berjalan lagi.

## Menjual ke Shopee

Tombol **Jual di Shopee** ada di halaman produk.

- Syarat: belum dijual di toko itu, ada foto, maksimal 2 jenis varian dan 50 varian aktif.
- Harga adalah harga di sini ditambah kenaikan (persen), dibulatkan ke atas ke Rp100. Stok adalah yang boleh dijual toko itu.
- Maksimal 9 foto; WebP diubah menjadi JPEG.
- Alasan penolakan Shopee ditampilkan apa adanya.
- Merek dan atribut mengikuti kategori. Jasa kirim yang butuh ukuran atau ongkir per produk tidak ditawarkan.
- Pilihannya disimpan di `marketplace_publish_settings`.

Aplikasi di Shopee perlu izin produk. Nama kolom API-nya dari SDK pihak ketiga; baru diuji dengan simulator.

## Saldo Shopee

Mutasi dibaca tiap 15 menit dari `get_wallet_transaction_list`, sejak toko dihubungkan, dengan membaca ulang 14 hari terakhir. Setiap mutasi disimpan sekali di `marketplace_wallet_entries`.

| Mutasi | Dicatat sebagai |
|---|---|
| Pencairan pesanan | Tidak dicatat lagi; sudah ada di pencairan pesanannya |
| Iklan | Biaya Iklan & Promosi |
| Komisi afiliasi | Biaya Komisi Afiliasi Marketplace |
| Penyesuaian | Biaya Admin Marketplace, atau pendapatan lain bila uangnya masuk |
| Pengembalian iklan atau komisi | Pendapatan lain |
| Penarikan | Transfer ke rekening penarikan toko; menunggu staf bila belum diatur |
| Penarikan batal | Transfernya dibatalkan |
| Lainnya | Menunggu staf |

Membatalkan transaksi kasnya membuat mutasi itu menunggu staf lagi. Staf juga bisa mengabaikan mutasi yang sudah dicatat dengan cara lain. Gagal membaca saldo tidak menghentikan pesanan.

Halaman **Saldo Shopee** (menu Keuangan) membandingkan saldo di Shopee dengan saldo di buku. Saldo dari sebelum toko dihubungkan tampil sebagai selisih dan perlu dikoreksi sekali di akun kasnya.

Nama jenis mutasi dan kolomnya diambil dari SDK pihak ketiga, karena dokumentasi resmi tidak terbuka. Belum diuji dengan toko asli.

## Jurnal

| Sumber | Debit | Kredit |
|---|---|---|
| `marketplace_order` | 1-1203 Piutang Marketplace, Diskon Penjualan; HPP | Penjualan; Persediaan |
| `marketplace_settlement` | Saldo Shopee, biaya per kategori, 1-1404 PPh Dibayar di Muka, voucher, retur penjualan | 1-1203 Piutang Marketplace |
| Transaksi kas dari mutasi saldo | Biaya, atau rekening penarikan | Saldo Shopee |
| `marketplace_return` | Persediaan, atau kerugian bila rusak | HPP |

Laporan penjualan punya kanal `shopee` dan `shopee_return`.

## Hak Akses

- `marketplace.view`: pesanan dan produk Shopee.
- `marketplace.manage`: memasangkan dan menjual produk, membaca ulang, dan mencatat barang kembali.
- `product.manage`: mengimpor produk, hanya untuk yang memegang semua cabang.
- `integration.manage`: kunci dan toko.
- `cash.view`: saldo dan mutasinya. `cash.manage`: mencatat atau mengabaikan mutasi.

Peran bawaan tidak diubah: awalnya hanya Owner yang punya dua izin `marketplace`.

## Simulator

`/v1/sandbox/shopee`, hanya saat `COOKIE_SECURE=false`. Memakai tanda tangan, token, dan push yang sama dengan Shopee, dengan produk toko ini saat pertama dibuka dan dua produk yang belum ada di toko. Produk yang dibuat setelahnya bisa dicoba dijual ke sana. Halamannya berperan sebagai pembeli dan kurir, dan bisa menggerakkan saldo: iklan, komisi, potongan, kompensasi, penarikan, dan jenis yang tidak dikenal.

## API

Semua di bawah `/v1/admin/marketplace`.

| Endpoint | Kegunaan |
|---|---|
| `GET`, `PUT /app` | Mode dan kunci |
| `POST /connect` | Alamat persetujuan di Shopee |
| `GET /shops`, `PUT /shops/:id` | Toko, gudang, akun, dan kirim stok |
| `POST /shops/:id/disconnect`, `/sync`, `/links` | Putuskan, baca sekarang, isi link Shopee di produk |
| `GET /listings`, `PUT /listings/:id/variant` | Produk Shopee dan pasangannya |
| `POST /listings/:id/import` | Impor produk |
| `GET /shops/:id/draft`, `/categories`, `/categories/:category_id`, `/categories/:category_id/brands` | Isian untuk menjual produk |
| `POST /shops/:id/publish` | Jual produk ke toko |
| `GET /orders`, `GET /orders/:id` | Pesanan |
| `POST /orders/:id/refresh`, `/returns` | Baca ulang, catat barang kembali |
| `GET /wallet` | Saldo di Shopee dan di buku, serta mutasinya |
| `POST /wallet/:id/book`, `/ignore` | Catat atau abaikan mutasi |

Dari Shopee: `GET /v1/marketplace/shopee/callback` dan `POST /v1/webhooks/shopee`.
