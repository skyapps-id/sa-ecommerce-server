# RFC 0017: Akuntansi (Bagan Akun & Buku Besar)

- **Status:** Implemented
- **Tanggal:** 2026-12-30
- **Terkait:** [RFC 0010](0010-inventory.md), [RFC 0011](0011-purchasing.md), [RFC 0012](0012-cash-bank.md), [RFC 0014](0014-reports.md); kode dan nama akun mengikuti SA-ERP

## Ringkasan

Toko punya bagan akun (COA), jurnal, buku besar, neraca saldo, laba rugi, neraca, dan arus kas. Jurnal untuk pesanan, pembelian, kas, dan stok dibuat **otomatis** dari dokumennya. Admin hanya menulis jurnal manual untuk hal yang tidak punya dokumen, misalnya penyusutan.

## Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| A1 | Pembukuan mulai pada **tanggal yang dipilih admin** (nanti, hari ini, atau sampai 366 hari ke belakang). Pada tanggal itu saldo kas, dana gateway, stok, hutang (juga ke kurir), dan uang muka pembeli menjadi saldo awal; selisihnya masuk **Ekuitas Saldo Awal**. | Dokumen sebelum tanggal itu tidak perlu dijurnal ulang. |
| A2 | Penjualan diakui saat pesanan **diterima pembeli** (`DELIVERED`), bukan saat dibayar atau saat pesanan selesai. Sebelum itu uangnya adalah uang muka pelanggan. | Barang sudah berpindah ke pembeli (PSAK 115). Pesanan selesai bisa 3 hari kemudian dan jatuh di bulan lain. |
| A3 | Jurnal ditulis worker dari **antrean**, bukan di transaksi dokumennya. | Pembayaran pembeli tidak pernah menunggu atau gagal karena pembukuan. |
| A4 | Jurnal tidak bisa diubah atau dihapus. Koreksi = jurnal kebalikan. | Jejaknya utuh. |
| A5 | Akun yang nilainya dijaga buku lain (kas & bank, dana gateway, persediaan, barang dalam proses, hutang usaha, uang muka) menolak jurnal manual. | Buku besar selalu sama dengan buku kas, stok, dan hutang. |
| A6 | Laporan membaca **total per akun per hari** (`ledger_daily`), dijaga trigger. | Tidak menjumlah seluruh baris jurnal. |
| A7 | Tahun ditutup dengan **jurnal penutup** ke Laba Ditahan. Selama belum ditutup, akun laba rugi tetap dihitung dari awal tahun buku dan laba tahun lalu tampil di baris sendiri. | Laporan tetap benar walau tutup tahun terlambat. |
| A8 | Ongkir kurir menjadi beban saat pesanannya **diterima**, bukan saat tagihannya dibayar. | Pendapatan ongkir dan bebannya jatuh di bulan yang sama. |

**Tidak dikerjakan:** cabang, pusat biaya, anggaran, giro, aset tetap dengan penyusutan otomatis, dan ekspor.

## 1. Bagan akun

Kode `1-xxxx` aset, `2-` kewajiban, `3-` ekuitas, `4-` pendapatan, `5-` HPP, `6-` beban, `7-` pendapatan lain, `8-` beban lain. Akun bawaan diisi migrasi. Akun yang dipakai jurnal otomatis punya `system_key`: nama dan kodenya boleh diubah, jenisnya tidak, dan tidak bisa dimatikan.

- Setiap akun kas & bank otomatis mendapat akun `1-11xx` sendiri; akun jenis kas & bank hanya dibuat lewat menu Kas & Bank.
- Setiap kategori biaya otomatis mendapat akun `6-20xx`, dan bisa dipindah ke akun lain (Pengaturan → Akuntansi). Kategori yang dipindah hanya mengubah jurnal berikutnya.
- Akun yang sudah punya jurnal tidak bisa dihapus atau diganti jenisnya.

## 2. Jurnal

`ledger_journals` + `ledger_lines`. Total debit = kredit diperiksa database per perintah. Nomor `JU-…` bisa diatur di Pengaturan → Penomoran. Nilai boleh bersen karena HPP rata-rata.

## 3. Antrean & worker

**Satu pintu:** setiap dokumen yang menggerakkan uang, stok, atau hutang memanggil `usecase.JournalPosting` (`internal/ports/usecase/journal.go`) saat diposting (`Post`) atau dibatalkan (`Reverse`), seperti `gl_posting.Service` di SA-ERP. Panggilan itu memasukkan baris ke `ledger_queue` **dalam transaksi dokumen itu**. Tidak ada trigger yang melakukannya, jadi dokumen baru tanpa panggilan ini tidak punya jurnal, begitu juga perubahan lewat SQL langsung.

| Dipanggil di | Untuk |
|---|---|
| `stockengine` (`save`) | semua gerakan stok pesanan, penyesuaian, dan opname |
| `cashengine` (`post`) | saldo awal kas |
| `order` (`advance`, satu-satunya jalan ganti status) | pesanan diterima, pesanan batal |
| `finance` | pembayaran, refund, pencairan, transaksi kas |
| `purchasing` | pembelian, retur, bayar supplier |
| `stockdoc` (`PostTransfer`) | transfer antar cabang |

**Dokumen baru** butuh: sumber di `entity.LedgerSources`, isi di `facts` dan `documents` (`repository/ledger/queue.go`), aturan di `ledger/rules.go`, dan panggilan `Post`. `TestEveryDocumentHasItsJournal` gagal sampai dokumennya ikut diuji.

**Yang terlewat:** dokumen tanpa jurnal yang juga tidak antre tampil di Pengaturan → Akuntansi dan menahan tutup bulan. Dokumen yang dikirim dua kali tetap dijurnal sekali.

Worker berjalan tiap 5 detik. Dokumen yang gagal dicoba lagi dengan jeda makin panjang dan tampil di Pengaturan → Akuntansi; dokumen lain tetap jalan. Satu baris `ledger_state` dikunci selama menulis, sehingga dua server tidak menjurnal dokumen yang sama.

Saldo awal dibaca dalam satu snapshot (`REPEATABLE READ`): dokumen sebelum snapshot masuk saldo awal, sesudahnya mendapat jurnal sendiri.

**Mulai mundur:** dokumen sejak tanggal mulai dimasukkan lagi ke antrean dan dijurnal dengan tanggal aslinya, dalam satu transaksi. Saldo awal = isi buku sekarang dikurangi mutasi jurnal-jurnal itu, sehingga hasilnya sama dengan pembukuan yang berjalan sejak tanggal tersebut.

## 4. Aturan jurnal

| Dokumen | Debit | Kredit |
|---|---|---|
| Pesanan dibayar | Dana gateway belum cair (atau kas) | Uang muka pelanggan |
| Stok keluar untuk pesanan | Barang dalam proses | Persediaan |
| Pesanan diterima | Uang muka pelanggan, Diskon penjualan, HPP, Ongkos kirim ke kurir | Penjualan, Pendapatan ongkir, PPN keluaran (PKP), Barang dalam proses, Hutang ongkir kurir |
| Pesanan batal, stok tidak kembali | Penghapusan persediaan | Barang dalam proses |
| Refund | Uang muka pelanggan; Penjualan dan PPN keluaran untuk bagian yang sudah jadi penjualan (pesanan sudah diterima) | Kas, atau dana gateway |
| Pencairan | Kas (neto), Biaya gateway | Dana gateway (bruto) |
| Transfer stok antar cabang | Persediaan (cabang tujuan) | Persediaan (cabang asal) |
| Pembelian | Persediaan, PPN masukan (PKP) | Hutang usaha |
| Retur pembelian | Hutang usaha, atau kas | Persediaan |
| Bayar supplier | Hutang usaha | Kas |
| Biaya / pendapatan lain / modal / prive / mutasi | sesuai jenisnya | |
| Bayar tagihan kurir (biaya Ongkos Kirim ke Kurir) | Hutang ongkir kurir | Kas |
| Bayar aset, pinjaman, PPN / terima pinjaman, jual aset | akun yang dipilih, atau kas | kas, atau akun yang dipilih |
| Penyesuaian saldo kas | Selisih kas ↔ kas | |
| Penyesuaian stok & opname | Persediaan ↔ surplus, selisih kurang, penghapusan, atau Ekuitas Saldo Awal (stok awal) | |

- **Biaya kurir** satu pesanan = harga pengiriman yang dipesan ke provider; bila tidak ada, ongkir sebelum promo gratis ongkir, karena potongannya ditanggung toko. Kurir toko dan ambil di toko tidak punya tagihan.
- Selisih pembulatan harga beli masuk **Selisih Pembelian**.
- Transfer antar gudang di satu cabang dan hutang yang lunas oleh retur tidak membuat jurnal, karena nilainya tidak berubah.
- **Void** membalik jurnal aslinya, bertanggal hari void.
- Tanggal sebelum pembukuan dimulai atau di bulan tertutup dipindah ke hari terbuka pertama.

## 5. Laporan

Neraca saldo, laba rugi, neraca, dan arus kas (metode langsung, menurut akun lawan kas). **Laba rugi di sini adalah laba resmi.** Laporan Laba Penjualan (RFC 0014) menghitung penjualan pada tanggal bayar dan tanpa penyusutan, jadi angkanya berbeda.

## 6. Tutup bulan

Bulan ditutup berurutan, setelah bulannya lewat, bila semua dokumen sudah dijurnal dan setiap rekening bank sudah direkonsiliasi sampai akhir bulan. Dana gateway yang belum cair hanya peringatan. Setelah tutup, kas, pembelian, stok, dan jurnal bertanggal di bulan itu ditolak (`LEDGER_PERIOD_CLOSED`). Bulan terakhir bisa dibuka lagi.

## 7. Tutup tahun

Tahun buku boleh mulai di bulan apa pun (Pengaturan → Akuntansi, bawaan Januari) dan dinamai menurut tahun mulainya: April 2026–Maret 2027 adalah tahun 2026. Bulannya bisa diganti selama belum ada tahun yang ditutup. SQL memakai satu definisi, `ledger_year_start(date)`.

Tahun ditutup berurutan, setelah bulan terakhirnya ditutup. Jurnal penutup bertanggal hari terakhir tahun itu menolkan semua akun pendapatan, HPP, dan beban; selisihnya masuk **Laba Ditahan** (`3-1002`). Laporan laba rugi mengabaikan jurnal penutup, jadi laba tahun itu tetap tampil. Tahun terakhir bisa dibuka lagi: jurnal penutupnya dibalik. Bulan terakhirnya tidak bisa dibuka selama tahunnya tertutup.

## API

Semua di `/v1/admin/ledger`:

| Endpoint | Untuk |
|---|---|
| `GET /state`, `PUT /start`, `GET /close-check`, `POST /close`, `POST /reopen` | Mulai pembukuan, tutup/buka bulan |
| `PUT /fiscal-year` | Bulan awal tahun buku |
| `GET /years`, `POST /years/:year/close`, `POST /years/:year/reopen` | Tutup/buka tahun |
| `GET`/`POST /accounts`, `PUT`/`DELETE /accounts/:id`, `GET /accounts/:id/entries` | Bagan akun, buku besar satu akun |
| `GET`/`PUT /links` | Akun tiap kategori biaya |
| `GET`/`POST /journals`, `GET /journals/:id`, `POST /journals/:id/reverse` | Jurnal |
| `GET /trial-balance`, `/income-statement`, `/cash-flow` (`from`, `to`), `/balance-sheet` (`date`) | Laporan |
| `GET /months` | Pendapatan dan biaya per bulan, 12 bulan terakhir (grafik di Ringkasan) |

## Alternatif

- **Jurnal di dalam transaksi dokumen.** Ditolak: semua pembayaran akan antre di kunci yang sama, dan satu akun yang salah diatur bisa menggagalkan checkout.
- **Laporan dihitung langsung dari dokumen, tanpa jurnal.** Ditolak: tidak bisa mencatat penyusutan atau koreksi, dan angka bulan lalu bisa berubah.

## Batasan

- Status PKP dibaca saat jurnal ditulis, bukan disimpan per pesanan (sama dengan RFC 0014).
- Tagihan kurir biasanya datang sebelum semua pesanannya diterima, jadi Hutang Ongkir Kurir bisa bersaldo debit untuk sementara. Bila tagihan aslinya beda dari tarif, sisanya tinggal di akun itu dan dirapikan dengan jurnal manual.
- Barang tanpa HPP dijurnal bernilai 0, sehingga laba tampak terlalu besar.
