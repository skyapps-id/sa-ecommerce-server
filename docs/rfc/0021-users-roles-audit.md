# RFC 0021: Pengguna, Role & Audit Log

- **Status:** Implemented
- **Tanggal:** 2026-12-30
- **Terkait:** [RFC 0006](0006-auth.md) (login admin), konsep role SA-POS

## Ringkasan

Dashboard bisa dipakai banyak orang dengan hak berbeda. Setiap pengguna punya satu **role**, dan role berisi daftar **izin**. Izin diperiksa server di setiap endpoint; dashboard hanya menyembunyikan yang tidak boleh dibuka. Setiap perubahan lewat dashboard dicatat di **audit log**: siapa, kapan, apa, dan nilai sebelum serta sesudahnya.

RFC 0006 menetapkan semua admin setara dan dibuat lewat CLI. RFC ini menggantikan bagian itu.

## Keputusan

### Role & izin

| # | Keputusan | Alasan |
|---|---|---|
| R1 | Satu pengguna, satu role. Tidak ada pengecualian izin per orang. | Hak seseorang terbaca dari satu tempat. Kebutuhan khusus dibuat sebagai role baru. |
| R2 | Daftar izin ada di kode (`entity.Permissions`), role menyimpan kodenya. | Izin baru hanya berarti bila ada endpoint yang memeriksanya. |
| R3 | Role bawaan: **Owner**, **Manajer**, **Staf Pesanan**, **Staf Gudang**, **Staf Keuangan**, **Staf Marketing**. Owner selalu punya semua izin dan tidak bisa diubah. Role bawaan lain boleh diubah izinnya, tapi tidak namanya, dan tidak bisa dihapus. Toko boleh menambah role sendiri. | Langsung bisa dipakai, tetap bisa disesuaikan. |
| R4 | Izin mengelola selalu membawa izin melihatnya (`needs`), dilengkapi server saat disimpan. | Mencegah role yang boleh mengubah tapi tidak bisa membuka halamannya. |
| R5 | Semua route admin tercantum di satu tabel (`internal/router/access.go`) beserta izinnya. Route yang tidak tercantum **ditolak**, dan test gagal bila ada yang terlewat. | Endpoint baru tidak bisa terbuka karena lupa. |
| R6 | Data pilihan yang dipakai lintas halaman (kategori, satuan, gudang, golongan, status PKP, tanggal tutup buku) boleh dibaca semua yang login. Daftar akun kas tanpa saldo boleh dibaca yang membayar atau merefund. | Form pembelian butuh daftar gudang, bukan hak mengelola gudang. |
| R7 | Izin dibaca ulang di setiap request. | Perubahan role langsung berlaku tanpa login ulang. |

### Pengguna

| # | Keputusan |
|---|---|
| P1 | Pengguna tidak dihapus, hanya dinonaktifkan. Riwayatnya tetap menunjuk ke orang yang sama. |
| P2 | Menonaktifkan atau mengganti password seseorang mengeluarkannya dari semua perangkat. |
| P3 | Tidak ada yang bisa mengubah role atau menonaktifkan dirinya sendiri, sehingga toko selalu punya Owner aktif. Perubahan pengguna dan role berjalan satu per satu (kunci di role Owner), dan hak pelakunya dibaca ulang di dalam kunci. |
| P4 | Selain Owner, seseorang hanya bisa memberi atau mengubah hak yang ia sendiri punya. |
| P5 | Setiap orang bisa mengganti passwordnya sendiri dari menu akun. |
| P6 | Admin yang sudah ada sebelum RFC ini, dan yang dibuat lewat CLI, menjadi Owner. |

### Audit log

| # | Keputusan | Alasan |
|---|---|---|
| A1 | Dicatat oleh middleware di sekitar setiap route tulis, bukan di tiap usecase. Nama aksi tercantum di tabel yang sama dengan izin. | Semua modul tercatat dengan cara sama, dan test menolak route tulis tanpa nama aksi. |
| A2 | Nilai lama dan baru didapat dari GET dokumen yang sama, sebelum dan sesudah perubahan, lalu disimpan hanya yang berbeda (paling banyak 80). | Yang tercatat adalah data yang juga dilihat di layar. |
| A3 | Hanya perubahan yang berhasil dicatat, ditambah login berhasil, login gagal, dan ganti password. | Percobaan yang ditolak tidak mengubah apa pun. |
| A4 | Password dan token tidak pernah disimpan. Nomor rekening hanya 4 angka terakhir. | Log dibaca lebih banyak orang daripada datanya. |
| A5 | Tabelnya hanya bisa ditambah: trigger menolak `UPDATE`, `DELETE`, dan `TRUNCATE`. | Log yang bisa diubah tidak membuktikan apa-apa. |
| A6 | Tidak dicatat: hitungan opname per baris, centang rekonsiliasi, hitung total pembelian, dan upload gambar. Dokumen yang memakainya tetap tercatat. | Terlalu sering dan bukan keputusan. |
| A7 | Perubahan oleh sistem (pesanan kedaluwarsa, webhook pembayaran dan kurir) tidak masuk log ini. | Sudah ada di riwayat pesanan. |

**Batas yang diterima:** baris log ditulis sesudah transaksinya selesai. Bila server mati tepat di antaranya, perubahan itu tidak tercatat. Bila dua orang mengubah dokumen yang sama pada saat bersamaan, nilai lama yang tercatat bisa milik perubahan satunya. Kegagalan menulis log masuk ke log server dan tidak membatalkan perubahan.

### Akun demo

Role bawaan `demo` untuk orang luar yang ingin mencoba. Ia melihat semua yang dilihat Owner, kecuali backup dan penyimpanan file. Perubahan ditolak dengan `DEMO_ACCOUNT`, kecuali yang terdaftar di `demoWrites` (`router/access.go`): menambah dan memposting transaksi, serta memproses pesanan dan pengantaran. Ganti password, pengguna, pengaturan, katalog, upload, impor, hapus, dan pembatalan tidak termasuk. Salah password tidak mengunci akunnya, hanya alamat IP yang mencoba.

Role ini tidak dibuat oleh migrasi, hanya oleh `admin create --demo --email … --name …`.

## Data

```
roles         id, code (role bawaan, unik) NULL, name (unik), permissions jsonb, created_at, updated_at
admin_roles   admin_id PK → admins, role_id → roles
audit_logs    id (UUIDv7, urut waktu), occurred_at, admin_id NULL → admins, actor (nama saat itu),
              action, entity, entity_id, label, changes jsonb [{field, old, new}], ip, user_agent
```

`admin_roles` tabel sendiri karena migrasi tidak memakai `ALTER`. Admin tanpa baris di sana tidak punya izin apa pun.

## API

| Endpoint | Izin | Untuk |
|---|---|---|
| `GET /v1/admin/auth/me` | login | Profil, role, dan daftar izin |
| `PUT /v1/admin/auth/password` | login | Ganti password sendiri, mengeluarkan perangkat lain |
| `GET`/`POST /v1/admin/users`, `GET`/`PUT /v1/admin/users/:id` | `user.manage` | Kelola pengguna |
| `PUT /v1/admin/users/:id/password` | `user.manage` | Password baru untuk orang lain |
| `GET /v1/admin/roles`, `GET /v1/admin/roles/:id` | `role.manage` atau `user.manage` | Daftar role, izin, dan jumlah pengguna |
| `POST`/`PUT`/`DELETE /v1/admin/roles[/:id]` | `role.manage` | Kelola role |
| `GET /v1/admin/permissions` | `role.manage` | Daftar izin menurut kelompok |
| `GET /v1/admin/audit-logs?q=&user=&entity=&from=&to=` | `audit.view` | Log, terbaru dulu |

Kode error baru: `USER_NOT_FOUND`, `ROLE_NOT_FOUND`, `ROLE_NAME_TAKEN`, `ROLE_IN_USE`, `ROLE_LOCKED` (role bawaan), `OWN_ACCOUNT` (mengubah hak sendiri), `PRIVILEGE_TOO_HIGH` (memberi hak yang tidak dipunyai).

## Belum dikerjakan

- 2FA dan undangan lewat email
- Menyembunyikan HPP dan laba kotor dari role yang boleh melihat stok atau laporan penjualan
- Batas umur audit log (sekarang disimpan selamanya)
- Aliran pesanan langsung (SSE) memeriksa hak saat tersambung, jadi orang yang dinonaktifkan masih bisa menerima nomor pesanan baru paling lama 30 menit
