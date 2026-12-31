# RFC 0027: Multi Cabang

- **Status:** Draft, menunggu jawaban di §10
- **Tanggal:** 2026-12-31
- **Terkait:** [RFC 0010](0010-inventory.md) (gudang), [RFC 0004](0004-core-commerce-flow.md) (checkout), [RFC 0023](0023-store-delivery-cod.md) (pengantaran toko), [RFC 0021](0021-users-roles-audit.md) (hak akses), [RFC 0017](0017-general-ledger.md) (jurnal), SA-POS RFC-006 (konsep cabang)

## Ringkasan

Satu perusahaan bisa punya beberapa cabang, misalnya Jakarta dan Bandung. **Toko online tetap satu**: satu alamat web, satu katalog, satu keranjang. Setiap barang diberi keterangan cabang yang punya stoknya. Pesanan dikirim dari **satu cabang**, dan pengantaran toko memakai alamat, wilayah, tarif, dan kurir cabang itu.

Selama hanya ada satu cabang, tidak ada yang berubah: pilihan dan keterangan cabang tidak ditampilkan.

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

## 2. Yang dilihat pembeli

**Kartu produk** (beranda, pencarian, kategori): baris paling bawah berisi ikon lokasi dan kota cabang.

| Stok | Keterangan |
|---|---|
| Hanya di Jakarta | Jakarta |
| Di Jakarta dan Bandung | Jakarta +1 |
| Habis di semua cabang | tidak ada, kartu menampilkan "Habis" |

Kota yang ditulis pertama adalah cabang terdekat dari alamat utama pembeli. Tanpa alamat, cabang utama lebih dulu.

**Halaman produk:** daftar cabang yang punya stok varian terpilih, misalnya "Tersedia di Jakarta, Bandung". Jumlah stok per cabang tidak ditampilkan.

**Checkout:** "Dikirim dari Bandung" tertulis di atas pilihan pengiriman. Untuk **Ambil di toko**, pembeli memilih cabang yang stoknya lengkap.

**Halaman pesanan:** cabang pengirim, dan alamat cabang untuk pesanan yang diambil sendiri.

## 3. Memilih cabang pengirim

1. Ambil cabang aktif yang gudang onlinenya punya **semua** barang di keranjang.
2. Urutkan menurut jarak garis lurus dari titik peta alamat ke titik cabang. Jarak sama: cabang utama dulu.
3. Ongkir dihitung dari alamat cabang pertama. Kalau cabang itu tidak punya satu pun pilihan kirim ke alamat tersebut, coba cabang berikutnya.
4. Cabang yang dipakai dikirim balik bersama ongkirnya. Saat pesanan dibuat, stok dicek lagi. Kalau cabangnya berubah, checkout ditolak dengan `BRANCH_CHANGED` dan ongkir dihitung ulang. Ongkir tidak pernah berubah diam-diam.

**Bayar terlambat:** stok hanya dicari lagi di cabang pesanan itu, karena ongkirnya sudah dibayar dari sana.

### Keranjang dari beberapa cabang

Bisa terjadi A hanya ada di Jakarta dan B hanya ada di Bandung. Keranjang mengelompokkan barang per cabang pengirim, dan pembeli melakukan **checkout satu kelompok dalam satu waktu**. Barang lain tetap di keranjang. Akibatnya ada dua pesanan, dua ongkir, dan dua pembayaran.

Satu pembayaran untuk beberapa pesanan tidak dikerjakan di tahap ini: `payments` menempel ke satu pesanan, sehingga refund, kliring, promo, dan jurnal ikut berubah.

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
- Kurir ekspedisi yang aktif tetap satu daftar untuk semua cabang. Alamat jemputnya memakai alamat cabang pesanan.
- Aplikasi driver tidak berubah tampilannya. Nama cabang tampil di beranda kurir.

## 5. Data

```
branches          id, code UNIQUE, name, city, phone, is_hq (tepat satu), is_active, created_at, updated_at
branch_shipping   branch_id PK → branches, origin jsonb, store_courier jsonb, pickup jsonb
admin_branches    admin_id → admins, branch_id → branches NULL (NULL = semua cabang)

warehouses        + branch_id NOT NULL      -- is_online unik per cabang, bukan per toko
orders            + branch_id NOT NULL
delivery_drivers  + branch_id NOT NULL
delivery_trips    + branch_id NOT NULL
cash_accounts     + branch_id NULL          -- NULL = milik perusahaan, misalnya rekening bank bersama
purchases, purchase_returns, supplier_payments, cash_transactions,
stock_adjustments, stock_opnames, stock_movements   + branch_id NOT NULL
stock_transfers   + source_branch_id, dest_branch_id
ledger_lines, ledger_daily   + branch_id
```

- View `variant_online_stock` diganti `variant_branch_stock (variant_id, branch_id, on_hand, reserved, available)`. Katalog, keranjang, dan flash sale mengambil baris dengan `available` terbanyak (C4).
- Keterangan cabang dibaca untuk produk di halaman itu saja, dalam satu query. Tidak ada `count(*)`.
- Alamat asal, kurir toko, dan ambil di toko pindah dari pengaturan pengiriman ke `branch_shipping`.
- **Migrasi:** file `create_*` diubah di tempat, tanpa `ALTER`. Data yang sudah ada menjadi milik cabang utama. Database dev disesuaikan lewat skrip yang diuji dulu di salinannya.

### Aturan cabang

- Cabang baru belum aktif sampai punya alamat, titik peta, dan gudang online.
- Cabang tidak bisa dinonaktifkan selama masih punya stok, pesanan yang belum selesai, atau perjalanan terbuka. Cabang utama tidak bisa dinonaktifkan.
- Gudang yang sudah punya mutasi tidak bisa pindah cabang.

## 6. Hak akses

- Setiap pengguna tetap punya satu role (RFC 0021 R1), ditambah daftar cabangnya. Owner selalu semua cabang.
- Admin cabang hanya melihat dan mengubah pesanan, stok, pembelian, kas, dan perjalanan cabangnya. Dokumen cabang lain dijawab `404`.
- Pemilih cabang ada di atas dashboard. **Semua cabang** hanya muncul bagi yang memegang lebih dari satu cabang.
- Produk, promo, pengaturan perusahaan, dan akuntansi hanya untuk pengguna dengan akses semua cabang.
- Pengguna tanpa cabang tidak melihat apa pun. Kosong tidak pernah berarti semua.
- Izin baru: `branches.manage`.

## 7. Akuntansi & laporan

- Setiap baris jurnal membawa cabang. Akun yang sama dipakai semua cabang, tidak ada COA per cabang.
- **Laba rugi** bisa per cabang atau gabungan. Biaya milik perusahaan masuk kolom "Pusat".
- **Neraca hanya gabungan.** Neraca per cabang butuh akun hubungan antar cabang.
- Tutup bulan dan tutup tahun tetap satu untuk perusahaan.
- Transfer antar cabang memindahkan persediaan sebesar HPP, tanpa laba.
- Laporan penjualan, stok, pembelian, dan kas mendapat filter cabang.

Jurnal tidak bisa diubah setelah ditulis. Karena itu kolom cabang di jurnal dibuat di tahap A, walaupun laporannya baru dibuat di tahap D.

## 8. Tahapan

| Tahap | Isi | Selesai bila |
|---|---|---|
| **A. Fondasi** | Master cabang, kolom `branch_id`, hak akses, pemilih cabang | Dengan satu cabang, semua tes lama lulus dan tampilan tidak berubah |
| **B. Toko online** | Keterangan cabang, pemilihan cabang pengirim, keranjang per cabang, ongkir, ambil di toko | Pesanan dari alamat Bandung keluar dari stok Bandung |
| **C. Pengantaran toko** | Wilayah, tarif, kurir, perjalanan, peta, setoran per cabang | Kurir Jakarta tidak bisa diberi pesanan Bandung |
| **D. Laporan** | Laba rugi per cabang, filter cabang di laporan | Jumlah semua cabang + Pusat = angka gabungan |

Cabang kedua baru bisa diaktifkan setelah A sampai C selesai, supaya tidak ada pesanan yang diantar dari alamat yang salah.

## 9. Risiko

| Risiko | Pencegahan |
|---|---|
| Query lupa menyaring cabang, data cabang lain terlihat | Satu fungsi penyaring untuk semua repository, dan tes isolasi untuk setiap route admin |
| Dua pembeli mengambil unit terakhir di cabang yang sama | Kunci stok yang sekarang tetap dipakai, cabang ditentukan sebelum stok dikunci |
| Stok total banyak, tetapi terbagi kecil-kecil di tiap cabang | Transfer antar cabang; pembeli hanya bisa membeli sebanyak stok satu cabang |

## 10. Pertanyaan terbuka

1. **Keranjang dari beberapa cabang:** checkout per cabang (usulan, §3), atau satu kali bayar untuk beberapa pesanan? Yang kedua lebih nyaman untuk pembeli, tetapi mengubah pembayaran, refund, promo, dan jurnal.
2. **Harga:** sama di semua cabang (usulan), atau boleh berbeda per cabang? Kalau berbeda, harga di kartu produk bergantung pada cabang pengirim.
3. **Rekening bank:** satu rekening bersama (usulan), atau setiap cabang punya rekening sendiri? Uang dari payment gateway tetap masuk ke satu rekening.

## Belum termasuk

- Harga, promo, dan flash sale per cabang.
- Filter lokasi di pencarian.
- Transfer antar cabang dengan status "dalam perjalanan".
- Kode cabang di nomor dokumen.
