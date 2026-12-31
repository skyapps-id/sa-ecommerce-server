# RFC 0027: Multi Cabang

- **Status:** Implemented
- **Tanggal:** 2026-12-31
- **Terkait:** [RFC 0010](0010-inventory.md) (gudang), [RFC 0004](0004-core-commerce-flow.md) (checkout), [RFC 0023](0023-store-delivery-cod.md) (pengantaran toko), [RFC 0021](0021-users-roles-audit.md) (hak akses), [RFC 0017](0017-general-ledger.md) (jurnal), [RFC 0018](0018-promotions-vouchers.md) (promo), SA-POS RFC-006 (konsep cabang)

## Ringkasan

Satu perusahaan bisa punya beberapa cabang, misalnya Jakarta dan Bandung. **Toko online tetap satu**: satu alamat web, satu katalog, satu keranjang. Setiap barang diberi keterangan cabang yang punya stoknya. Setiap pesanan dikirim dari **satu cabang**. Kalau isi keranjang berasal dari beberapa cabang, pembeli tetap checkout dan membayar **sekali**, lalu terbentuk satu pesanan per cabang. Pengantaran toko memakai alamat, wilayah, tarif, dan kurir cabang pengirimnya.

Selama hanya ada satu cabang, **toko** tidak menampilkan keterangan cabang. **Dashboard** dan aplikasi kurir selalu menyebut cabangnya, walau baru satu, supaya jelas setiap dokumen milik siapa.

**Bukan tujuan:** banyak toko dengan pemilik berbeda dalam satu aplikasi (SaaS).

## 1. Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| C1 | Satu pesanan = satu cabang. | Ongkir, resi, pembatalan, dan refund tetap satu per pesanan. |
| C2 | Setiap cabang punya tepat satu gudang online. Gudang lain di cabang itu untuk stok cadangan. | Aturan yang sama dengan sekarang, hanya cakupannya per cabang. |
| C3 | Cabang pengirim dipilih server: yang stoknya lengkap, lalu yang terdekat dari alamat. | Pembeli tidak perlu tahu susunan gudang toko. |
| C4 | Stok yang boleh dibeli = stok di **satu cabang terbanyak**, bukan jumlah semua cabang. | Jakarta 3 dan Bandung 3 tidak bisa memenuhi pesanan 5 buah dari satu cabang. |
| C5 | Produk, harga, promo, voucher, flash sale, pelanggan, poin, dan COA berlaku untuk semua cabang. | Pembeli melihat satu toko. |
| C6 | Cabang dokumen ditentukan server dari gudang, kurir, atau kas yang dipakai, lalu disimpan di dokumen. | Tidak bisa dipalsukan dari browser, dan laporan tidak perlu join. |
| C7 | Satu checkout = satu pembayaran, dan bisa berisi beberapa pesanan. | Seperti Shopee dan Tokopedia. Pembeli tidak membayar dua kali, dan promo tidak gugur hanya karena barangnya beda cabang. |
| C8 | Syarat promo dihitung dari gabungan semua cabang. Potongannya dibagi prorate ke barang, sehingga setiap pesanan membawa bagiannya sendiri. | Pembagian per barang sudah ada (`order_item_discounts`). |
| C9 | Membatalkan satu pesanan tidak mengubah pesanan lain dalam checkout yang sama. | Harga yang sudah dibayar tidak berubah, dan kerugian toko paling besar sebatas bagian prorate-nya. |
| C10 | Harga sama di semua cabang. Rekening bank milik perusahaan dan dipakai bersama; kas tunai per cabang. | Uang payment gateway tetap masuk ke satu rekening. |

## 2. Yang dilihat pembeli

**Kartu produk** (beranda, pencarian, kategori): baris paling bawah berisi ikon lokasi dan kota cabang.

| Stok | Keterangan |
|---|---|
| Hanya di Jakarta | Jakarta |
| Di Jakarta dan Bandung | Jakarta +1 |
| Habis di semua cabang | tidak ada, kartu menampilkan "Habis" |

Kota yang ditulis pertama adalah cabang terdekat dari alamat utama pembeli. Tanpa alamat, cabang utama lebih dulu.

**Filter Lokasi** ada di pencarian, kategori, dan promo, di samping urutan. Isinya kota semua cabang aktif, dan hanya tampil kalau kotanya lebih dari satu. Memilih Jakarta menyisakan produk yang stoknya ada di Jakarta, dan kartunya menulis Jakarta lebih dulu. Filter ini hanya menyaring produk: cabang pengirim tetap dipilih server (C3).

**Halaman produk:** daftar cabang yang punya stok varian terpilih, misalnya "Tersedia di Jakarta, Bandung". Jumlah stok per cabang tidak ditampilkan.

**Keranjang & checkout:** barang dikelompokkan per cabang pengirim, dengan judul "Dikirim dari Bandung" dan pilihan pengiriman sendiri di setiap kelompok. Di bawahnya satu ringkasan dan satu tombol bayar. **Ambil di toko** dipilih per kelompok. Kalau semua barang ada di satu cabang, hanya ada satu kelompok.

**Pembayaran:** satu halaman dengan satu tagihan, berisi semua nomor pesanannya.

**Daftar pesanan:** satu baris per pesanan. **Halaman pesanan:** cabang pengirim, tautan ke pesanan lain dari checkout yang sama, dan alamat cabang untuk pesanan yang diambil sendiri.

## 3. Checkout

### Memilih cabang pengirim

1. Ambil cabang aktif yang gudang onlinenya punya **semua** barang di keranjang. Kalau ada, yang terdekat dari alamat dipakai dan hasilnya satu pesanan.
2. Kalau tidak ada, pilih cabang yang memenuhi baris barang **terbanyak**. Ulangi untuk sisa barangnya. Dengan begitu barang yang ada di beberapa cabang ikut ke kelompok yang sudah terbentuk, dan paketnya sesedikit mungkin.
3. Jarak dihitung garis lurus dari titik peta alamat ke titik cabang. Kalau sama, cabang utama lebih dulu. Tanpa alamat, cabang utama lebih dulu.
4. Cabang yang tidak punya satu pun pilihan kirim ke alamat itu dilewati.
5. Satu baris barang tidak dipecah ke dua cabang (C4).

Pembagiannya dikirim balik bersama ongkirnya. Saat pesanan dibuat, stok dicek lagi. Kalau pembagiannya berubah, checkout ditolak dengan `BRANCH_CHANGED` dan ongkir dihitung ulang. Ongkir tidak pernah berubah diam-diam.

### Satu pembayaran, beberapa pesanan

Contoh: A Rp 100.000 hanya ada di Jakarta, B Rp 50.000 hanya ada di Bandung. Voucher potongan Rp 30.000 dengan minimal belanja Rp 150.000.

| | Pesanan 1 · Jakarta | Pesanan 2 · Bandung | Tagihan |
|---|---|---|---|
| Barang | 100.000 | 50.000 | 150.000 |
| Bagian promo | −20.000 | −10.000 | −30.000 |
| Ongkir | 18.000 | 10.000 | 28.000 |
| **Total** | **98.000** | **50.000** | **148.000** |

| Milik checkout | Milik setiap pesanan |
|---|---|
| Pembayaran, batas waktu, kunci idempotensi | Nomor pesanan, invoice |
| Pemakaian kuota promo dan voucher | Bagian potongan barang dan ongkir |
| | Cabang, kurir, ongkir, resi, status |
| | Pembatalan, refund, poin, jurnal penjualan |

- Semua pesanan dibuat dalam satu transaksi database: semuanya jadi, atau tidak ada yang jadi.
- Total tagihan = jumlah total pesanannya. Bagian setiap pesanan disimpan di `payment_orders`.
- **Batas waktu** satu untuk semua. Kalau ada barang flash sale di salah satu pesanan, batas 30 menit berlaku untuk semuanya. Kalau lewat, semua pesanan kedaluwarsa bersama.
- **Lunas:** semua pesanan menjadi `PAID` dalam satu transaksi, lalu berjalan sendiri-sendiri. Pesanan yang totalnya nol karena promo ikut menunggu tagihannya lunas.
- **Bayar terlambat:** stok dicari lagi hanya di cabang masing-masing, karena ongkirnya sudah dibayar dari sana. Pesanan yang stoknya habis ditandai perlu refund sebesar bagiannya, dan yang lain tetap jalan.
- **COD** hanya bisa dipilih kalau **semua** kelompok mendukungnya. Setiap kurir menagih total pesanannya sendiri, jadi pembayarannya tercatat per pesanan. Kalau tidak semua mendukung, checkout dibayar di muka.

### Promo

| Jenis | Perlakuan |
|---|---|
| Persen & nominal | Syarat dan potongan dihitung dari gabungan, lalu dibagi prorate ke barang seperti RFC 0018 |
| Gratis ongkir | Batas maksimalnya berlaku untuk jumlah semua ongkir, lalu dibagi prorate menurut ongkir setiap pesanan |
| Beli X gratis Y | Dihitung **per kelompok cabang**: barang yang dibeli dan yang gratis harus di pesanan yang sama |

Aturan terakhir menutup celah: tanpa itu, pembeli bisa membatalkan pesanan berisi barang yang dibayar dan tetap menerima yang gratis. Saat ini belum ada promo jenis itu, tetapi bisa dibuat dari dashboard.

**Kuota:** satu checkout dihitung satu kali pakai, berapa pun jumlah pesanannya. Ini berlaku untuk kuota promosi, kode, dan batas per pelanggan.

### Pembatalan

| Keadaan | Akibat |
|---|---|
| Belum dibayar | Tagihannya satu, jadi membatalkan berarti membatalkan **semua** pesanan. Stok dan kuota kembali. Pembeli dan admin diberi tahu sebelum mengonfirmasi. |
| Sudah dibayar, batal satu | Refund = total pesanan itu, yaitu setelah bagian promonya. Pesanan lain dan potongannya tetap. Kuota **belum** kembali. |
| Sudah dibayar, batal semua | Refund per pesanan. Kuota kembali saat pesanan terakhir batal. |
| COD, batal atau gagal antar satu | Tidak ada uang yang dikembalikan. Kuota mengikuti aturan yang sama. |

Pada contoh di atas, kalau pesanan 1 batal setelah dibayar:

- Refund Rp 98.000.
- Bagian promo Rp 20.000 hangus. Tidak pindah ke pesanan 2 dan tidak bisa dipakai lagi.
- Pesanan 2 tetap Rp 50.000 dengan potongan Rp 10.000, walaupun sisa belanjanya di bawah minimal.

Aturan ini sama untuk pembatalan oleh pembeli maupun toko.

## 4. Pengantaran toko

| Bagian | Sekarang | Menjadi |
|---|---|---|
| Alamat asal & titik peta | Satu, di pengaturan pengiriman | Per cabang |
| Wilayah & tarif kurir toko | Satu daftar | Per cabang |
| Batas berat, COD, batas nilai COD | Satu | Per cabang |
| Ambil di toko: alamat, jam, petunjuk | Satu | Per cabang |
| Kurir (Budi, Amrul) | Milik toko | Milik satu cabang, bisa dipindah |
| Perjalanan | Pesanan mana saja | Hanya pesanan cabang yang sama dengan kurirnya |
| Titik awal rute & gambar toko di peta | Alamat toko | Alamat cabang perjalanan itu |
| Setoran COD | Kas mana saja | Kas cabang itu |
| Gagal antar lalu dibatalkan | Stok kembali ke gudang asal | Sama, jadi kembali ke cabang pengirim |

- **Tugaskan kurir** di halaman pesanan hanya menampilkan kurir dan perjalanan cabang pesanan itu. Server menolak yang lain dengan `BRANCH_MISMATCH`.
- Kurir tidak bisa dipindah cabang selama perjalanannya belum selesai atau uang COD-nya belum disetor.
- **Kurir toko hanya ditawarkan dari cabang pengirim.** Pembeli di Bandung yang barangnya hanya ada di Jakarta melihat kurir ekspedisi, tanpa kurir toko dan tanpa COD.
- Alamat pengirim, kurir toko, dan ambil di toko diatur di **Cabang → Atur pengiriman**. Pengaturan → Pengiriman hanya berisi yang berlaku untuk semua cabang: akun layanan kurir, pembagian layanan, dan kurir ekspedisi.
- Kurir ekspedisi yang aktif tetap satu daftar untuk semua cabang (`/v1/admin/settings/couriers`). Alamat jemputnya memakai alamat cabang pesanan.
- Aplikasi driver tidak berubah tampilannya. Nama cabang tampil di beranda kurir.

## 5. Data

```
checkouts         id, customer_id NULL, idempotency_key, total, expires_at, created_at
payment_orders    payment_id → payments, order_id → orders, amount > 0, PK (payment_id, order_id)

branches          id, code UNIQUE, name, city, phone, is_hq (tepat satu), is_active, created_at, updated_at
branch_shipping   branch_id PK → branches, origin jsonb, store_courier jsonb, pickup jsonb
admin_branches    admin_id → admins, branch_id → branches NULL (NULL = semua cabang)

warehouses        + branch_id NOT NULL      -- is_online unik per cabang, bukan per toko
orders            + branch_id NOT NULL, checkout_id NOT NULL    -- idempotency_key pindah ke checkouts
payments          + checkout_id NOT NULL, order_id dihapus       -- diganti payment_orders
delivery_drivers  + branch_id NOT NULL
delivery_trips    + branch_id NOT NULL
cash_accounts     + branch_id NULL          -- NULL = milik perusahaan, misalnya rekening bank bersama
purchases, purchase_returns, supplier_payments, cash_transactions,
stock_adjustments, stock_opnames, stock_movements   + branch_id NOT NULL
stock_transfers   + source_branch_id, dest_branch_id
ledger_lines, ledger_daily   + branch_id
```

- Setiap pesanan punya checkout, termasuk yang tunggal, supaya hanya ada satu alur.
- `sum(payment_orders.amount)` = `payments.amount`, dicek saat pembayaran dibuat. Batas refund sebuah pesanan memakai bagiannya di `payment_orders`, bukan jumlah pembayaran.
- `order_promotions` tetap per pesanan. `promotions.used` naik sekali per checkout, dan turun saat baris terakhir promosi itu di checkout tersebut dilepas. `discount_total` turun sebesar bagian pesanan yang batal.
- **Urutan kunci:** checkout, lalu pesanan menurut `id`, lalu stok, lalu promosi. Baris checkout harus dikunci saat membatalkan, supaya dua pembatalan bersamaan tidak sama-sama mengira dirinya bukan yang terakhir.
- Worker kedaluwarsa memproses satu checkout per transaksi, dan yang gagal dilewati seperti sekarang (RFC 0004).
- View `variant_online_stock` diganti `variant_branch_stock (variant_id, branch_id, on_hand, reserved, available)`. Katalog, keranjang, dan flash sale mengambil baris dengan `available` terbanyak (C4).
- Keterangan cabang dibaca untuk produk di halaman itu saja, dalam satu query. Tidak ada `count(*)`.
- Alamat asal, kurir toko, dan ambil di toko pindah dari pengaturan pengiriman ke `branch_shipping`.
- **Migrasi:** file `create_*` diubah di tempat, tanpa `ALTER`. Data yang sudah ada menjadi milik cabang utama. Database dev disesuaikan lewat skrip yang diuji dulu di salinannya.

### Aturan cabang

- Cabang baru belum aktif sampai punya alamat, titik peta, dan gudang online.
- Setiap cabang baru otomatis punya satu akun kas tunai **Sistem**, misalnya `KAS-JKT` "Kas Jakarta". Akun ini tidak bisa dinonaktifkan, dan kode, jenis, serta cabangnya terkunci; namanya boleh diubah.
- Cabang tidak bisa dinonaktifkan selama masih punya stok, pesanan yang belum selesai, atau perjalanan terbuka. Cabang utama tidak bisa dinonaktifkan.
- Gudang yang sudah punya mutasi tidak bisa pindah cabang.

## 6. Hak akses

- Setiap pengguna tetap punya satu role (RFC 0021 R1), ditambah daftar cabangnya. Owner selalu semua cabang.
- Admin cabang hanya melihat dan mengubah pesanan, stok, pembelian, kas, dan perjalanan cabangnya. Dokumen cabang lain dijawab `404`.
- Tidak ada pemilih cabang di navbar: satu pilihan yang diam-diam menyaring semua halaman membingungkan.
- Setiap daftar dan laporan yang datanya milik cabang punya **filter cabang** sendiri, juga beranda dashboard. Awalnya **Semua cabang**. Pengguna dengan satu cabang melihat cabangnya terkunci di sana.
- Filter cabang di jurnal menampilkan jurnal yang punya minimal satu baris cabang itu. Di daftar pengguna, yang punya akses semua cabang ikut tampil.
- **Buku besar** bisa per cabang: baris, saldo awal, dan saldo akhirnya hanya milik cabang itu. Bila akunnya juga berisi baris tanpa cabang (misalnya saldo awal bank bersama), halaman memberi keterangan bahwa saldonya bukan seluruh uang cabang.
- Neraca saldo, neraca, arus kas, pencairan, dan rekonsiliasi tidak punya filter cabang karena milik perusahaan.
- Produk, promo, pengaturan perusahaan, dan akuntansi hanya untuk pengguna dengan akses semua cabang.
- Pengguna tanpa cabang tidak melihat apa pun. Kosong tidak pernah berarti semua.
- Izin baru: `branch.manage`.
- **Setiap form dokumen punya pilihan Cabang** sebagai isian pertama: pembelian, retur, bayar hutang, penyesuaian, opname, transfer (asal dan tujuan), impor CSV stok, transaksi kas, dan perjalanan kurir. Awalnya cabang yang sedang disaring di daftarnya, atau cabang pertama. Cabang menyaring gudang, kas, kurir, atau hutang yang bisa dipilih. Pengguna satu cabang melihat cabangnya terkunci. Di jurnal manual cabang dipilih per baris.
- Pembayaran hutang dengan `branch_id` hanya melunasi pembelian cabang itu, juga saat dibagi otomatis dari yang tertua.

## 7. Akuntansi & laporan

- Setiap baris jurnal membawa cabang. Akun yang sama dipakai semua cabang, tidak ada COA per cabang.
- **Laba rugi** bisa per cabang atau gabungan. Filternya hanya berisi cabang. Baris "Perusahaan" di tabel per cabang hanya muncul bila masih ada biaya tanpa cabang.
- **Biaya payment gateway (MDR)** dibagi ke cabang sesuai nilai pesanannya di pencairan itu, dalam rupiah utuh (view `clearing_fees`). Jurnal, laba rugi, dan laporan laba memakai pembagian yang sama.
- **Jurnal manual dan transaksi kas** selalu memilih cabang; tidak ada pilihan "Perusahaan".
- **Neraca hanya gabungan.** Neraca per cabang butuh akun hubungan antar cabang.
- Tutup bulan dan tutup tahun tetap satu untuk perusahaan.
- **Pembayaran** dijurnal satu kali: sisi uang satu baris per cabang (dana gateway atau kas) dan sisi lawannya satu baris per pesanan. Pencairan membagi uang masuk bank, biaya, dan dana gateway ke cabang yang sama (view `clearing_shares`), jadi buku besar bank per cabang tidak minus karena uang masuknya tidak bercabang. Kliring dan rekonsiliasi tetap per pembayaran.
- Penjualan, potongan, HPP, dan refund dijurnal per pesanan, jadi otomatis masuk ke cabangnya.
- Transfer antar cabang memindahkan persediaan sebesar HPP, tanpa laba.
- Laporan penjualan, stok, pembelian, dan kas mendapat filter cabang.
- Daftar stok punya kolom **Cabang** yang merinci stok tersedia per cabang. Daftar dokumen lain (pesanan, refund, perjalanan, mutasi, penyesuaian, opname, transfer, pembelian, retur, hutang, pembayaran, kas, jurnal, buku besar) juga menyebut cabang setiap barisnya.

Jurnal tidak bisa diubah setelah ditulis. Karena itu kolom cabang di jurnal dibuat di tahap A, walaupun laporannya baru dibuat di tahap D.

## 8. Tahapan

| Tahap | Isi | Selesai bila |
|---|---|---|
| **A. Fondasi** | Master cabang, kolom `branch_id`, hak akses, pemilih cabang | Dengan satu cabang, semua tes lama lulus dan tampilan tidak berubah |
| **B1. Satu bayar, banyak pesanan** | `checkouts`, `payment_orders`, kuota per checkout, kedaluwarsa, batal, refund, dan jurnal | Dengan satu cabang, semua tes lama lulus. Tes dengan dua pesanan: jumlah bagian = tagihan, batal satu tidak mengubah yang lain |
| **B2. Toko online** | Keterangan cabang, pemilihan cabang pengirim, keranjang per cabang, ongkir, ambil di toko | Pesanan dari alamat Bandung keluar dari stok Bandung, dan keranjang campuran menjadi dua pesanan dengan satu tagihan |
| **C. Pengantaran toko** | Wilayah, tarif, kurir, perjalanan, peta, setoran per cabang | Kurir Jakarta tidak bisa diberi pesanan Bandung |
| **D. Laporan** | Laba rugi per cabang, filter cabang di laporan | Jumlah semua cabang + Pusat = angka gabungan |

Cabang kedua baru bisa diaktifkan setelah A sampai C selesai, supaya tidak ada pesanan yang diantar dari alamat yang salah.

## 9. Risiko

| Risiko | Pencegahan |
|---|---|
| Query lupa menyaring cabang, data cabang lain terlihat | Satu fungsi penyaring untuk semua repository, dan tes isolasi untuk setiap route admin |
| Dua pembeli mengambil unit terakhir di cabang yang sama | Kunci stok yang sekarang tetap dipakai, cabang ditentukan sebelum stok dikunci |
| Bagian promo atau ongkir tidak pas karena pembulatan | Rupiah bulat, sisa pembulatan masuk ke baris yang masih punya ruang, dan jumlahnya dicek sebelum disimpan |
| Pembayaran masuk bersamaan dengan pembatalan | Keduanya mengunci checkout lebih dulu |
| Pembeli menambah barang demi promo, lalu membatalkannya | Diterima (C9): kerugian paling besar bagian prorate pesanan yang tersisa |
| Stok total banyak, tetapi terbagi kecil-kecil di tiap cabang | Transfer antar cabang; pembeli hanya bisa membeli sebanyak stok satu cabang |

## 10. Pertanyaan yang sudah dijawab

| Pertanyaan | Jawaban |
|---|---|
| Keranjang dari beberapa cabang | Satu kali bayar, satu pesanan per cabang (C7) |
| Promo saat satu pesanan dibatalkan | Pesanan lain tetap memakai bagian prorate-nya (C9) |
| Harga per cabang | Sama di semua cabang (C10) |
| Rekening bank | Satu rekening bersama, kas tunai per cabang (C10) |

## Belum termasuk

- Harga, promo, dan flash sale per cabang.
- Transfer antar cabang dengan status "dalam perjalanan".
- Kode cabang di nomor dokumen.
- Pembatalan atau refund sebagian barang di dalam satu pesanan.
- Memilih sendiri cabang pengirim, selain untuk ambil di toko.
