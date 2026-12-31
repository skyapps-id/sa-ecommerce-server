# RFC 0025: Backup & Reset Data

- **Status:** Implemented
- **Tanggal:** 2026-12-31
- **Terkait:** [RFC 0010](0010-inventory.md) (stok), [RFC 0017](0017-general-ledger.md) (akuntansi), [RFC 0021](0021-users-roles-audit.md) (izin & audit)

## Ringkasan

Owner bisa mem-backup toko, menghapus semua transaksi (misalnya setelah masa uji coba), atau mengosongkan toko sepenuhnya. Setiap penghapusan didahului backup otomatis. Kalau backup gagal, tidak ada yang dihapus.

## 1. API

Semua rute di bawah `/v1/admin/data`, hanya untuk role Owner. Izin ini tidak bisa diberikan ke role lain.

| Rute | Isi |
|---|---|
| `GET /backups` | Daftar backup dan pekerjaan terakhir (`job`) |
| `POST /backups` | Buat backup, dijawab `202` |
| `GET /backups/:name/file` | Unduh, tercatat di audit log |
| `DELETE /backups/:name` | Hapus satu file |
| `GET /purge` | Jumlah data yang akan dihapus |
| `POST /purge` | Hapus data, dijawab `202` |

Backup dan penghapusan berjalan setelah jawaban dikirim, karena bisa lebih lama dari batas waktu proxy. UI membaca `GET /backups` selama `job.status` masih `running`. Hanya satu pekerjaan berjalan pada satu waktu. Status pekerjaan ada di memori: kalau server mati di tengah jalan, transaksi database batal dan tidak ada yang terhapus.

## 2. Backup

- Satu file `.sabackup` (tar): `manifest.json`, `database.dump` (format custom `pg_dump`), dan folder gambar `uploads/`.
- Nama: `<toko>-yyyyMMdd-HHmmss-<jenis>.sabackup` dalam WIB. Jenis: `daily`, `manual`, `pre-wipe`, `pre-restore`.
- File baru mendapat namanya setelah checksum dan daftar isinya diperiksa, jadi file yang terlihat selalu utuh.
- Harian mulai pukul 02.00 WIB, dan disusulkan kalau server sedang mati. Yang disimpan: `BACKUP_KEEP_DAILY` harian terbaru (bawaan 14) ditambah harian pertama tiap bulan selama 12 bulan. Jenis lain tidak pernah dihapus otomatis.
- Folder `BACKUP_DIR` tidak boleh di dalam `UPLOAD_DIR`, karena folder itu bisa dibuka publik. Hak akses file 0600.

Yang perlu diperhatikan:

- **File berisi seluruh data pelanggan dan tidak dienkripsi.** Simpan di tempat yang aman.
- **Backup ada di disk server.** Salin juga ke komputer lain, supaya tidak hilang bersama servernya.
- **`SETTINGS_SECRET` tidak ikut.** Tanpa nilai yang sama, kunci penyedia pembayaran dan pengiriman harus diisi ulang setelah pemulihan.

### Pemulihan

Hanya lewat terminal, dengan API dimatikan:

```bash
make restore FILE=toko-20261231-020000-daily.sabackup
```

Perintah ini menolak kalau masih ada koneksi lain ke database, file rusak, atau skemanya lebih baru dari program. Nama database harus diketik. Data yang sekarang di-backup dulu (`pre-restore`), lalu isi database diganti dalam satu transaksi, semua sesi login dihapus, gambar dikembalikan, dan migrasi yang belum ada dijalankan.

## 3. Penghapusan

| | Hapus semua transaksi | Kosongkan toko |
|---|---|---|
| Pesanan, pembayaran, pengiriman, invoice | dihapus | dihapus |
| Pembelian, stok, kas, jurnal, tutup buku | dihapus | dihapus |
| Ulasan, poin, keranjang, riwayat email | dihapus | dihapus |
| Produk, kategori, supplier, pelanggan, promosi, kurir | tetap | dihapus |
| Pengaturan, kunci penyedia, gambar | tetap | dihapus |
| Pengguna & role | tetap | hanya Owner dan role bawaan |
| Audit log | tetap | dihapus, lalu dimulai dengan satu baris penghapusan ini |
| Wilayah, akun & satuan bawaan, format nomor dokumen | tetap | tetap |

Pilihan untuk "Hapus semua transaksi":

- **Bawa stok:** stok sekarang diposting sebagai penyesuaian stok awal. Batch dan lapisan FIFO dipertahankan. Tanpa pilihan ini stok menjadi nol.
- **Bawa saldo kas:** saldo tiap akun menjadi saldo awal. Tanpa pilihan ini saldo menjadi nol.
- **Mulai nomor dokumen dari awal:** kecuali kode supplier, karena suppliernya tetap ada.

Pemakaian promosi, voucher, dan flash sale kembali ke nol. Kalau pembukuan sudah berjalan, pembukuan dimulai lagi hari ini dengan jurnal saldo awal. Hutang supplier dan uang yang belum cair dari payment gateway **ikut hilang**, jadi UI memperingatkan kalau masih ada.

### Pengaman

1. Password Owner diminta lagi, dan salah berkali-kali diblokir seperti di halaman login.
2. Nama toko harus diketik.
3. Tabel dikunci (`EXCLUSIVE`: masih bisa dibaca), lalu backup dibuat **selama terkunci**. Isinya persis sama dengan yang dihapus. Ini pengecualian sengaja dari aturan "kunci dipegang sebentar". Selama itu toko tidak bisa menerima pesanan.
4. Semua terjadi dalam satu transaksi: seluruhnya atau tidak sama sekali.
5. `TRUNCATE` tanpa `CASCADE`, dan semua tabel punya kategori di `internal/usecase/maintenance/tables.go`. Tabel baru yang belum diberi kategori membuat penghapusan ditolak.

Kalau tabel tidak bisa dikunci dalam 10 detik sebanyak tiga kali, jawabannya `DATA_BUSY`.

## 4. Konfigurasi

| Env | Isi |
|---|---|
| `BACKUP_DIR` | Folder backup. Kosong berarti fitur ini mati |
| `BACKUP_KEEP_DAILY` | Jumlah backup harian yang disimpan. `0` mematikan backup harian |
| `BACKUP_PG_CONTAINER` | Hanya untuk development: pakai `pg_dump` di dalam container ini |

`pg_dump` harus versi yang sama atau lebih baru dari server PostgreSQL. Image Docker sudah membawanya.

## 5. Belum termasuk

- Menghapus data lama sampai tanggal tertentu. Perlu saldo awal per tanggal itu dan bulan yang sudah ditutup.
- Pengiriman backup otomatis ke penyimpanan lain (S3 dan sejenisnya).
- Enkripsi file backup.
