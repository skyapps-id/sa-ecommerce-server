# RFC 0019: Pengembalian Dana (Refund)

- **Status:** Implemented
- **Tanggal:** 2026-12-30
- **Terkait:** [RFC 0004](0004-core-commerce-flow.md) (pembatalan), [RFC 0006](0006-auth.md) (akun pembeli), [RFC 0012](0012-cash-bank.md) §6 (uang keluar), [RFC 0017](0017-general-ledger.md) (jurnal)

## Ringkasan

Setiap refund punya **rekening tujuan** yang diberikan pembeli. Pembeli menyimpan rekening di akunnya, memilihnya saat membatalkan pesanan yang sudah dibayar, dan bisa memantau refund sampai dananya terkirim. Admin bekerja dari satu daftar: mana yang menunggu rekening, mana yang siap ditransfer, dan mana yang sudah terkirim.

## Masalah

Pesanan batal ditandai `needs_refund`, tetapi toko tidak tahu ke mana uangnya harus dikirim. Admin harus menghubungi pembeli satu per satu, dan pembeli tidak tahu sampai di mana prosesnya.

## Alur

```
batal setelah dibayar ──► menunggu rekening ──► siap ditransfer ──► terkirim
                                 ▲                    │
                                 └── rekening ditolak ┘
```

Status dihitung, tidak disimpan:

| Status | Syarat |
|---|---|
| `waiting_account` | `needs_refund`, dan belum ada rekening atau rekeningnya ditolak |
| `ready` | `needs_refund`, dan rekeningnya ada |
| `done` | tidak lagi `needs_refund`, dan ada baris `order_refunds` |

| Penyebab | Rekening tujuan |
|---|---|
| Pembeli membatalkan (PAID) atau meminta batal (PROCESSING) | **Wajib** dipilih atau diisi saat itu juga |
| Toko membatalkan, pembayaran dobel, atau pembayaran terlambat | Rekening utama pembeli dipakai otomatis. Bila tidak ada, halaman pesanan memintanya |
| Tamu (tanpa akun) | Diisi di dialog batal atau di halaman pesanan |

## Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| R1 | Rekening **disalin** ke pesanan (`order_refund_accounts`). | Mengubah atau menghapus rekening di akun tidak boleh mengubah tujuan refund yang sudah disepakati. |
| R2 | Maksimal 5 rekening per pelanggan, dengan satu rekening utama. Rekening pertama otomatis menjadi utama, dan bila yang utama dihapus, yang terbaru menggantikannya. | Sama dengan pola alamat (RFC 0007). |
| R3 | Halaman pesanan hanya menampilkan 4 angka terakhir. Admin melihat nomor lengkap. | Halaman pesanan tamu bisa dibuka oleh siapa pun yang memegang tautannya. |
| R4 | Tautan pesanan tidak bisa memakai rekening tersimpan. Hanya pemilik pesanan yang sedang masuk yang bisa. | Rekening adalah data akun, bukan data pesanan. |
| R5 | Rekening bisa diganti sampai dananya dikirim. | Setelah itu tidak ada gunanya. |
| R6 | Menolak rekening wajib menyertakan alasan, dan pembeli membacanya. | Transfer gagal biasanya karena nomor atau nama yang salah. |
| R7 | `refund-done` lewat **akun** ditolak bila rekening tujuannya belum siap. Lewat **gateway** tidak butuh rekening. | Gateway mengembalikan uang lewat jalur pembayarannya sendiri. |
| R8 | Pesanan gratis (total 0) tidak meminta rekening. | Tidak ada uang yang kembali. |
| R9 | Daftar bank adalah konstanta di server (kode kliring). | Jarang berubah, dan tidak ada yang perlu mengaturnya. |

Transfer tetap dilakukan manual oleh toko. API pencairan (disbursement) dari payment gateway belum termasuk.

## Skema

```sql
customer_bank_accounts  id, customer_id, bank_code, bank_name, account_number, account_holder, is_default
                        UNIQUE (customer_id, bank_code, account_number); satu is_default per pelanggan
order_refund_accounts   order_id PK, bank_code, bank_name, account_number, account_holder, reject_reason
```

Daftar refund membaca pesanan `needs_refund` lewat index parsial dan `order_refunds` lewat index waktu. Keduanya dipotong sesuai halaman sebelum digabung, tanpa `count(*)`.

## API

| Method | Path | Keterangan |
|---|---|---|
| GET | `/v1/banks` | Daftar bank |
| GET, POST | `/v1/account/bank-accounts` | Rekening saya |
| PUT, DELETE | `/v1/account/bank-accounts/:id` | |
| POST | `/v1/orders/:order_no/cancel` | `{reason, refund_account}`; wajib setelah dibayar |
| PUT | `/v1/orders/:order_no/refund-account` | Isi atau ganti rekening tujuan |
| GET | `/v1/admin/refunds?status=&q=&page=` | Daftar refund; `status` boleh beberapa |
| PUT | `/v1/admin/orders/:order_no/refund-account` | Diisi admin (pembeli memberi tahu lewat telepon) |
| POST | `/v1/admin/orders/:order_no/refund-account/reject` | `{reason}` |

`refund_account` berisi `bank_account_id`, atau `bank_code` + `account_number` + `account_holder` (dengan `save: true` rekening baru ikut disimpan di akun).

Kode error: `REFUND_ACCOUNT_REQUIRED`, `BANK_ACCOUNT_NOT_FOUND`, `BANK_ACCOUNT_LIMIT_REACHED`, `BANK_ACCOUNT_EXISTS`.

## Balapan

- Pesanan dibayar tepat saat pembeli membatalkannya sebagai pesanan belum dibayar: pembatalan dijawab `REFUND_ACCOUNT_REQUIRED`, halaman dimuat ulang, dan pembeli melihat form yang meminta rekening.
- Rekening disimpan di dalam transaksi pesanan yang terkunci, jadi tidak bisa berubah saat refund sedang ditandai terkirim.
