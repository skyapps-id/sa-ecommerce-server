# RFC 0030: Transfer Bank Manual

- **Status:** Implemented
- **Tanggal:** 2027-01-02
- **Terkait:** [RFC 0004](0004-core-commerce-flow.md) (checkout & pesanan), [RFC 0012](0012-cash-bank.md) (kas & bank), [RFC 0017](0017-general-ledger.md) (jurnal), [RFC 0021](0021-users-roles-audit.md) (hak akses), [RFC 0022](0022-provider-adapters.md) (gateway)

## Ringkasan

Pembeli mentransfer langsung ke rekening toko, tanpa payment gateway. Totalnya dikurangi **kode unik 3 digit** sehingga pesanannya bisa dicari di mutasi lewat jumlahnya saja. Pembeli mengirim foto bukti, lalu staf memastikan uangnya masuk.

## Bukan Tujuan

- Membaca mutasi bank otomatis.
- Menggabungkan beberapa transfer untuk satu pesanan.

## Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| B1 | Kode unik **selalu 100–999**, berapa pun akhir totalnya. | Satu aturan untuk semua pesanan. |
| B2 | Kode **mengurangi** total. Dicatat di `orders.unique_code`, bagian dari `discount`. | Pembeli tidak membayar lebih, dan jurnalnya tidak butuh akun baru. |
| B3 | Jumlah akhir tidak berakhiran 00 dan tidak sama dengan transfer lain ke rekening itu yang masih menunggu atau berakhir kurang dari 7 hari lalu. | Transfer yang terlambat tidak tertukar dengan pesanan lain. |
| B4 | Tagihan minimal Rp10.000. | Batas transfer di kebanyakan bank. |
| B5 | Satu sampai sepuluh rekening dari Kas & Bank. Metodenya `TRANSFER_<id akun>`. | Uang dicatat di rekening yang dipilih pembeli. |
| B6 | Selama bukti dicek, pesanan **tidak kedaluwarsa**, tidak bisa dibatalkan, dan tidak bisa ganti metode (`TRANSFER_UNDER_REVIEW`). | Uangnya mungkin sudah masuk. |
| B7 | Penolakan wajib beralasan, dikirim lewat email, dan memberi waktu bayar baru. | Pembeli perlu kesempatan memperbaiki. |
| B8 | Foto bukti disimpan di database, bukan di penyimpanan file publik. | Isinya data rekening pembeli. |

## Alur

`waiting → submitted → received`, atau `submitted → rejected → submitted`.

- Staf boleh mencatat uang masuk walau belum ada bukti.
- Pesanan yang sudah kedaluwarsa atau batal juga bisa dicatat. Pesanan dilanjutkan bila stoknya masih ada; kalau tidak, masuk daftar refund.
- Ganti ke metode lain mengembalikan kode uniknya ke total.
- Satu checkout dari beberapa cabang dibayar dengan satu transfer. Kodenya ada di salah satu pesanannya.

## Jumlah yang Berbeda

| Yang masuk | Akibat |
|---|---|
| Kurang dari tagihan | Kekurangannya menambah diskon |
| Lebih, sampai total tanpa kode | Kode unik berkurang atau hilang |
| Di atas total tanpa kode | Sisanya menjadi **Pendapatan Lain** |

## Jurnal

Uang langsung masuk rekening bank tanpa pencairan. Kode unik masuk **Diskon Penjualan** bersama pengakuan penjualannya. Kode unik tidak mengurangi poin pembeli.

## Hak Akses

`order.payment` untuk melihat bukti, mencatat, dan menolak transfer. Peran bawaan tidak diubah: awalnya hanya Owner yang punya. Pengaturannya memakai `integration.manage`.

## API

| Endpoint | Kegunaan |
|---|---|
| `POST /v1/orders/:no/transfer` | Mengirim bukti (`proof`, `sender_name`) |
| `GET /v1/admin/orders/:no/transfer/proof` | Foto bukti |
| `POST /v1/admin/orders/:no/transfer/receive` | Uang masuk; `amount` bila berbeda |
| `POST /v1/admin/orders/:no/transfer/reject` | Menolak dengan `reason` |
| `GET`, `PUT /v1/admin/settings/bank-transfer` | Nyala/mati dan rekeningnya |

`GET /v1/admin/orders` menerima `transfer_review=true`, dan pencariannya menemukan jumlah transfer (`149877` atau `149.877`).
