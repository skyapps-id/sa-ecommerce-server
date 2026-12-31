# RFC 0023: Pengantaran Toko & Bayar di Tempat (COD)

- **Status:** Implemented
- **Tanggal:** 2026-12-30
- **Terkait:** [RFC 0004](0004-core-commerce-flow.md) (alur pesanan), [RFC 0012](0012-cash-bank.md) (kliring), [RFC 0021](0021-users-roles-audit.md) (role), [RFC 0022](0022-provider-adapters.md) (kurir provider)

## Ringkasan

Toko mengantar sendiri lewat kurirnya, misalnya Budi dan Amrul. Admin menyusun beberapa pesanan menjadi **satu perjalanan** untuk satu kurir. Kurir memakai aplikasi sendiri di HP (`ui/driver`, RFC 0003) untuk mulai jalan, menuju tujuan, dan mencatat apakah pesanan sampai. Pembeli melihat kurirnya di peta selama ia menuju ke alamatnya.

Pesanan kurir toko bisa **dibayar di tempat (COD)**. Di depan pintu, kurir memilih **tunai** atau **QRIS**. Uang tunai yang dibawa kurir dicatat sampai disetor ke toko.

Hanya untuk kurir toko (`courier_code = store`). Kurir provider tetap memakai RFC 0022.

## 1. Pesanan COD

```
CONFIRMED ──► PROCESSING ──► SHIPPED ──► DELIVERED ──► COMPLETED
    │              │             └► CANCELLED (gagal antar, sudah kembali ke toko)
    └► CANCELLED   └► CANCELLED
```

- **`CONFIRMED`** adalah status baru: pesanan jadi, uang belum ada. Untuk pesanan yang dibayar di muka, tempatnya diisi `PAID`.
- Stok langsung dikeluarkan saat pesanan dibuat, sama seperti pesanan yang sudah dibayar. Tidak ada batas waktu bayar.
- `paid_at` kosong sampai uangnya diterima. Nomor invoice terbit saat itu juga, dan laporan penjualan menghitungnya pada tanggal uang diterima.
- Pesanan COD **tidak bisa menjadi `DELIVERED` sebelum dibayar**, dan tidak bisa dikirim manual. Keduanya hanya lewat perjalanan kurir, supaya selalu jelas siapa yang memegang uangnya.
- Membatalkan pesanan COD yang belum dibayar tidak meminta rekening refund. Pembeli boleh membatalkan sendiri selama belum diproses. Setelah itu ia mengajukan permintaan batal, seperti biasa.
- Penandanya baris di tabel `order_cods`.

**Pengaturan** (Pengaturan → Pengiriman → Kurir toko):

| Isi | Default | Arti |
|---|---|---|
| COD aktif | mati | Muncul sebagai metode bayar saat pembeli memilih kurir toko |
| Batas nilai | 0 | Total pesanan paling tinggi, 0 = tanpa batas |
| Izinkan tamu | mati | Tanpa akun tidak bisa memakai COD, untuk mengurangi pesanan iseng |

## 2. Perjalanan

| Tabel | Isi |
|---|---|
| `delivery_drivers` | Kurir: pengguna dashboard dengan nomor HP, kendaraan, plat |
| `delivery_trips` | Perjalanan bernomor (`JLN-…`, format bisa diubah), satu kurir |
| `delivery_stops` | Satu pesanan dalam perjalanan, dengan urutannya |
| `delivery_positions` | Posisi terakhir kurir, satu baris per perjalanan |

```
Perjalanan:  assigned ──► on_road ──► done
                 └► cancelled
Tujuan:      pending ──► heading ──► delivered
                 ▲           └─────► failed
                 └── antar lagi ───────┘
```

1. Admin memilih kurir dan mencentang pesanan yang siap: `PROCESSING`, atau `SHIPPED` yang sebelumnya gagal diantar. Urutannya bisa diatur.
2. **Mulai jalan**: semua pesanan menjadi `SHIPPED` dan pembeli mendapat email. Ditolak bila ada pesanan yang permintaan batalnya belum dijawab, dengan menyebut nomornya.
3. **Menuju ke sini**: satu tujuan dalam satu waktu.
4. **Sudah sampai**: nama penerima, foto bila perlu, dan pembayaran bila COD. Pesanan menjadi `DELIVERED`.
5. **Gagal**: alasan (tidak ada orang, alamat salah, ditolak, tidak bisa dihubungi, lainnya). Pesanan tetap `SHIPPED`. Kurir masih bisa mencoba lagi dalam perjalanan yang sama.
6. **Selesai**: otomatis bila semua sampai, atau ditekan kurir bila ada yang gagal. Pesanan yang gagal bisa masuk perjalanan lain, atau dibatalkan admin dengan stok kembali.

- Sebuah pesanan hanya ada di satu perjalanan yang belum selesai.
- Dari halaman pesanan, **Tugaskan kurir** membuka modal: gabung ke perjalanan yang belum berangkat (menjadi tujuan terakhir), atau langsung membuat perjalanan baru untuk satu kurir. Perjalanan yang sudah jalan tidak bisa ditambah, karena barangnya masih di toko.
- Selama belum jalan, isi perjalanan bisa diubah. Pesanan yang dibatalkan otomatis keluar dari perjalanan.
- Admin bisa menekan tombol yang sama atas nama kurir, misalnya bila HP kurir mati.

## 3. Uang COD

**Tunai.** Tercatat sebagai pembayaran provider `cod` metode `CASH` dan berstatus *menunggu pencairan*, sama seperti uang di payment gateway: sudah milik toko, tetapi belum masuk kas.

**QRIS.** Memakai gateway yang melayani QRIS di toko. Kodenya tampil di HP kurir, atau berupa QR yang membuka halaman bayar bila gateway tidak memberi kode. Begitu gateway melapor lunas, layar kurir berubah sendiri. Selama toko memakai sandbox, di bawah kode ada tombol yang membuka simulator dengan kode itu sudah terisi. Kode yang gagal dibayar bisa dimuat ulang dan diganti kode baru. Uangnya cair lewat gateway, tidak ikut setoran.

- QRIS yang dibayar setelah kurir telanjur mencatat tunai ditandai perlu refund, sama seperti pembayaran ganda lainnya.

**Setoran.** Halaman perjalanan menunjukkan uang tunai yang dibawa kurir. Admin menekan **Terima Setoran**, memilih kas, dan mengisi jumlah yang benar-benar diterima. Dalam satu transaksi database tercatat:

- pencairan sebesar seluruh uang COD perjalanan itu (`clearing_settlements`, provider `cod`, tanpa biaya), dan
- bila jumlahnya berbeda, penyesuaian kas sebesar selisihnya.

Jurnalnya mengikuti aturan yang sudah ada. Membatalkan pencairan di halaman Pencairan membuka lagi setoran itu, sedangkan penyesuaian selisihnya dibatalkan terpisah di Transaksi Kas.

## 4. Lokasi kurir

- HP kurir mengirim posisi tiap ±10 detik selama perjalanan berjalan. Hanya posisi terakhir yang disimpan, tanpa riwayat.
- Pembeli melihat posisinya sejak kurir berangkat sampai pesanannya selesai, dan hanya bila umurnya di bawah 15 menit. Selama belum gilirannya, ia melihat nomor urutnya, berapa antaran lagi sebelum alamatnya, dan rute kurir melewati antaran-antaran itu. Nama, nomor HP, dan plat terlihat selama pesanannya di jalan.
- Petanya ada di modal **Lacak paket**, di atas riwayat paket. Halaman pesanan sendiri hanya menampilkan perkiraan menit dan jaraknya.
- Begitu kurir **menuju ke alamatnya**, garisnya langsung ke sana, dengan jarak dan perkiraan menitnya. Jalan yang sudah dilewati tampil pudar sejak dari toko, sama seperti di peta kurir (§8). Titik antaran lain tampil bernomor di petanya (diputuskan 2026-12-31), tetapi nama, alamat, nomor pesanan, dan isinya tidak pernah ikut terkirim.
- Tulisan utamanya mengikuti jarak: "N menit lagi", lalu "Sebentar lagi" (≤ 300 m), lalu "{nama kurir} sampai" (≤ 50 m). Posisi yang lebih tua dari 2 menit tidak lagi dipakai untuk menyebut menit.
- **Batasan browser:** posisi hanya terkirim selama halaman kurir terbuka dan layar menyala. Halaman menjaga layar tetap menyala, tetapi pindah ke aplikasi lain menghentikannya. Pelacakan di latar belakang butuh aplikasi Android/iOS. Browser juga hanya mengizinkan lokasi di HTTPS (atau localhost).
- Tanpa izin lokasi, semua langkah lain tetap berjalan.
- **Mode demo:** `PUBLIC_DEMO_GPS=true` di `ui/driver/.env` mengganti GPS dengan posisi simulasi. Kurir menyusuri rute (§8) ±90 km/jam ke tujuan yang ia tekan **Menuju ke sini**, lalu diam di sana. Sesudah satu antaran selesai ia tidak bergerak sampai tujuan berikutnya ditekan. Posisinya dikirim lewat API yang sama, jadi dashboard dan halaman pembeli ikut bergerak. Layar kurir menampilkan keterangan "Mode demo". Bawaannya mati; nilainya ikut terpasang saat build, jadi build produksi harus tanpa flag ini. Butuh OSRM menyala.

### Layar kurir

- **Tiga tab di bawah layar:** Beranda (tugas sekarang, angka hari ini, uang di tangan), Riwayat (grafik 7 hari, perjalanan selesai), dan Akun (kendaraan, bahasa, tema, password, keluar). Di desktop tabnya pindah ke sisi kiri.
- **Halaman perjalanan:** peta di atas, dan panel naik menutupinya saat digulir. Tujuan sekarang memuat menit, alamat, tombol telepon / WhatsApp / petunjuk jalan, dan tagihannya. Tujuan lain diringkas satu baris dan dibuka dengan ketukan. Tombol utamanya selalu satu, di bawah layar. Di desktop peta di kiri dan daftarnya di kanan.
- **Terima tunai:** ada tombol uang pas dan dua nominal bulat terdekat, jadi kembalian muncul tanpa mengetik.
- Di HP semua dialog muncul sebagai lembar dari bawah layar.

## 5. Izin

| Izin | Untuk |
|---|---|
| `delivery.manage` | Kelola kurir dan perjalanan, bertindak atas nama kurir |
| `delivery.drive` | Tampilan kurir, hanya perjalanan miliknya |
| `delivery.deposit` | Terima setoran |

Role bawaan **Kurir** berisi `delivery.drive` saja. Kurir masuk di aplikasi kurir. Bila ia masuk di dashboard, ia langsung diarahkan ke sana (`PUBLIC_DRIVER_URL`). Aplikasi kurir menolak akun tanpa `delivery.drive`. Role lain tidak diubah: Owner otomatis memiliki semuanya, selebihnya diberi lewat halaman Role.

## 6. API

Admin dan kurir, di bawah `/v1/admin`:

| Endpoint | Izin |
|---|---|
| `GET`, `POST /drivers`, `PUT /drivers/:id`, `GET /drivers/candidates` | manage |
| `GET`, `POST /delivery-trips`, `PUT /delivery-trips/:id`, `POST …/:id/cancel` | manage |
| `POST /delivery-trips/:id/orders`: tambah satu pesanan di urutan terakhir, aman diulang | manage |
| `GET /delivery-trips/ready-orders` | manage |
| `GET /delivery-trips/:id` | manage, deposit, drive |
| `GET /delivery-trips/:id/route` | manage, deposit, drive |
| `POST …/:id/start`, `…/:id/finish` | manage, drive |
| `POST …/:id/stops/:stop_id/heading`, `…/arrive`, `…/fail`, `…/qris` | manage, drive |
| `PUT …/:id/stops/:stop_id/pin` | manage, drive |
| `PUT …/:id/position` | drive |
| `POST …/:id/deposit` | deposit |
| `GET /my-trips` | drive |
| `GET /my-trips/summary`: sisa antaran, COD yang akan ditagih, uang yang belum disetor, hasil 7 hari terakhir | drive |

Pembeli: `GET /v1/orders/:order_no/driver`, dengan akses yang sama seperti halaman pesanannya.

Kode error: `COD_UNAVAILABLE`, `COD_UNPAID`, `COD_PAID`, `ORDER_IN_TRIP`, `ORDER_NOT_DELIVERABLE`, `TRIP_INVALID_STATE`, `DRIVER_EXISTS`, `DRIVER_INACTIVE` (409), `TRIP_NOT_FOUND`, `DRIVER_NOT_FOUND` (404).

## 7. Urutan kunci

perjalanan → pesanan (urut id) → tujuan → stok → pembayaran → kas → nomor invoice. Gateway QRIS dipanggil di luar transaksi. Posisi kurir punya tabel sendiri, jadi tidak pernah menunggu perjalanannya.

## 8. Rute di peta

Garis rute mengikuti jalan OpenStreetMap, dari posisi kurir (atau alamat toko sebelum berangkat) melewati tujuan yang belum dikunjungi sesuai urutannya, dengan jarak dan perkiraan waktu.

- Rute dihitung server lewat port `routing.Router`. Adapter yang ada: **OSRM**, dijalankan sendiri, supaya alamat pembeli tidak dikirim ke pihak luar.
- `ROUTING_URL` kosong, OSRM mati, atau tidak ada jalan: peta tetap tampil tanpa garis. Pengantaran tidak pernah menunggu rute.
- Jalan yang sudah dilewati digambar pudar: dari toko, melewati tujuan yang sudah selesai sesuai waktunya, sampai posisi kurir. Karena riwayat posisi tidak disimpan, ini jalan yang paling mungkin dilewati, bukan rekaman.
- Kurir berada lebih dari 2 km dari jalan yang dikenal server (misalnya di kota lain): rute digambar dari toko, dan halaman menyebutkannya.
- Peta selalu tampil di halaman perjalanan (kurir dan admin) selama perjalanan belum selesai, dengan penanda toko. Selama ada tujuan tanpa titik, tombol untuk menandainya ada di atas peta.
- Admin atau kurir bisa menandai tujuan tanpa titik peta langsung dari perjalanannya (`PUT …/stops/:stop_id/pin`). Yang berubah hanya alamat di pesanan itu, bukan buku alamat pembeli.
- Tujuan tanpa titik peta dilewati, dan halaman menyebutkan jumlahnya.
- Waktu dihitung untuk mobil tanpa macet dan tanpa serah terima.
- Data jalan hanya untuk satu wilayah (`make routing-data BBOX=…`), bawaannya Kota Bandung. Perbarui bila area kurir toko meluas.

## 9. Belum termasuk

- Pengurutan rute otomatis.
- COD lewat kurir provider.
- Pembayaran sebagian, atau menolak sebagian barang di depan pintu.
- Pelacakan saat aplikasi tertutup.
