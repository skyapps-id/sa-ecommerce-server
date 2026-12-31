# RFC 0026: Penyimpanan File (Object Storage)

- **Status:** Implemented
- **Tanggal:** 2026-12-31
- **Terkait:** [RFC 0004](0004-core-commerce-flow.md) (gambar), [RFC 0022](0022-provider-adapters.md) (penyedia), [RFC 0025](0025-backup-reset-data.md) (backup)

## Ringkasan

Owner bisa menyimpan gambar toko dan salinan backup di cloud, diatur dari dashboard. Owner memilih **satu** tempat untuk keduanya: server ini atau satu penyedia. Tanpa pengaturan apa pun, file tetap di disk server seperti sebelumnya.

## 1. Penyedia

Semua memakai satu adapter dengan API S3 (`internal/gateway/storage/s3`). Bedanya hanya alamat dan isian.

| ID | Penyedia | Isian khusus |
|---|---|---|
| `s3` | Amazon S3 | `region` |
| `gcs` | Google Cloud Storage | tidak ada; kuncinya HMAC key (menu Interoperability) |
| `wasabi` | Wasabi | `region` |
| `r2` | Cloudflare R2 | `account_id` |
| `s3compatible` | Lainnya, misalnya MinIO | `endpoint`, `region` |

Isian umum: `access_key_id`, `secret_access_key`, `image_bucket`, `image_url` (alamat publik gambar), `backup_bucket`. Kedua bucket wajib diisi, hanya `image_url` yang opsional. Secret dienkripsi dengan `SETTINGS_SECRET`, sama seperti kunci pembayaran.

Endpoint dan alamat publik harus `https`. `http` hanya diterima di development.

## 2. API

Semua khusus Owner. Rute ini sengaja terpisah dari `/settings/providers`: siapa pun yang bisa mengubah tujuan backup bisa mengambil data seluruh pelanggan.

| Rute | Isi |
|---|---|
| `GET /v1/admin/storage/providers` | Daftar akun, tanpa secret |
| `PUT`, `DELETE /v1/admin/storage/providers/:provider` | Simpan dan langsung pakai (menggantikan yang sebelumnya), putuskan |
| `POST /v1/admin/storage/providers/:provider/test` | Tes tanpa menyimpan |
| `DELETE /v1/admin/storage/active` | Kembali memakai server ini |
| `POST /v1/admin/data/images/move` | Pindahkan gambar yang sudah ada |

Penyedia yang dipakai adalah yang `used_for`-nya terisi. Akun sebelumnya tetap terhubung sampai diputus, supaya gambar yang masih di sana tetap bisa dibuka dan dipindahkan. Akun yang sedang dipakai tidak bisa diputus.

### Pemeriksaan

Akun hanya bisa disimpan kalau lolos pemeriksaan. Server menulis, mendaftar, membaca, dan menghapus file kecil di tiap bucket, lalu membukanya sebagai pengunjung:

- Gambar **harus** bisa dibuka di `image_url`.
- Backup **tidak boleh** bisa dibuka tanpa kunci.

Bucket gambar dan bucket backup di satu akun tidak boleh sama. Kalau ditolak, jawabannya `STORAGE_REFUSED` dengan alasan di `details.connection`. Bucket yang dibuka lewat domain sendiri tidak terdeteksi, karena server tidak tahu alamatnya.

## 3. Gambar

- Gambar baru ditulis ke tujuan yang aktif. Kalau penyimpanan gagal, upload gagal. Tidak ada pengalihan diam-diam ke disk.
- Dengan `image_url`, link gambar langsung ke cloud. Tanpa `image_url`, link tetap `/uploads/...` dan server mengambilkan gambarnya. Ini untuk bucket privat, misalnya di Wasabi yang membatasi akses publik. Hanya nama file gambar buatan server yang dilayani.
- **Memindahkan gambar lama:** semua gambar yang dipakai toko disalin ke tujuan aktif, dari mana pun asalnya. Link di produk, banner, pengaturan, pesanan, versi produk yang dibeli, dan bukti antar baru diubah setelah semua file ada. File lama tidak dihapus. Berlaku ke segala arah, termasuk kembali ke disk server.

## 4. Salinan backup

- Setiap backup disalin ke `backups/<nama file>` begitu selesai. Setiap 10 menit server memeriksa lagi dan mengirim yang belum ada.
- Status salinan ditanyakan ke cloud, bukan disimpan di database yang ikut berganti saat pemulihan.
- Backup harian di cloud mengikuti aturan simpan yang sama (RFC 0025 §2). `BACKUP_KEEP_DAILY=0` berarti tidak ada yang dihapus otomatis di cloud.
- Menghapus backup dari dashboard menghapus salinannya dulu. Kalau itu gagal, file di server juga tidak dihapus.
- Saat toko dikosongkan, backup terakhir dikirim ke cloud sebelum kuncinya dilupakan.
- **Pemulihan di server baru:** unduh file dari dashboard penyedia ke `BACKUP_DIR`, lalu `make restore FILE=<nama file>`.

## 5. Yang perlu diperhatikan

- **Gambar di cloud tidak ikut di file backup**, dan tidak dihapus saat toko dikosongkan.
- **Satu bucket backup untuk satu toko.** Salinan database yang dijalankan di komputer lain dengan `SETTINGS_SECRET` yang sama akan ikut menulis ke bucket itu dan bisa menghapus backup harian lama.
- Pemindahan gambar memakai tempat pekerjaan yang sama dengan backup, jadi butuh `BACKUP_DIR`.

## 6. Pengujian

`TEST_S3_ENDPOINT`, `TEST_S3_KEY`, dan `TEST_S3_SECRET` menyalakan tes ke server S3 mana pun, misalnya `ghcr.io/versity/versitygw`. Akun asli S3, Google, Wasabi, dan R2 belum pernah dicoba.

## 7. Belum termasuk

- Enkripsi file backup sebelum dikirim.
- Menghapus gambar yang tidak dipakai lagi.
- Gambar beberapa ukuran.
