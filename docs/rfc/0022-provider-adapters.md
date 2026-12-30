# RFC 0022: Adapter DOKU, Biteship & KiriminAja

- **Status:** Implemented. Diuji dengan server tiruan yang meniru dokumentasi resmi, **belum dengan akun asli** (lihat §6)
- **Tanggal:** 2026-12-30
- **Terkait:** [RFC 0004](0004-core-commerce-flow.md) (checkout, pembayaran, pengiriman), [RFC 0012](0012-cash-bank.md) (pencairan)

## Ringkasan

Toko bisa menerima pembayaran lewat **DOKU**, serta menghitung ongkir dan memanggil kurir lewat **Biteship** atau **KiriminAja**. Ketiganya dipasang di belakang port yang sudah ada, jadi alur pesanan tidak mengenal nama provider. Adapter `sandbox` bawaan tetap menjadi pilihan untuk development.

| | Port | Dipilih dengan | Adapter |
|---|---|---|---|
| Pembayaran | `payment.Gateway`, opsional `payment.StatusChecker` | `PAYMENT_PROVIDER` | `sandbox`, `doku` |
| Pengiriman | `shipping.Carrier`, opsional `shipping.Booker` | `SHIPPING_PROVIDER` | `sandbox`, `biteship`, `kiriminaja` |

Satu provider aktif untuk setiap jenis. Server menolak menyala bila key provider yang dipilih masih kosong.

## 1. Aturan bersama

- **Provider tidak pernah dipanggil saat baris database terkunci.** Niatnya disimpan dulu, provider dipanggil, lalu jawabannya disimpan.
- Setiap panggilan punya batas waktu, tidak mengikuti redirect, dan jawabannya dibatasi 4 MB.
- **Ditolak dan tidak menjawab dibedakan.** Penolakan (`shipping.Refusal`) ditampilkan ke admin dengan kalimat provider. Tidak ada jawaban berarti hasilnya belum diketahui dan perlu ditanyakan lagi.
- Webhook memakai jalur generik `/v1/webhooks/payments/:provider` dan `/v1/webhooks/shipping/:provider`. Keasliannya diperiksa adapter, dan laporan yang berulang tidak mengubah apa pun.

## 2. DOKU

Memakai **DOKU Checkout**, halaman bayar milik DOKU.

- `POST /checkout/v1/payment` dengan nomor invoice `<order_no>-P<n>`. Batas bayar dibulatkan ke bawah per menit, supaya DOKU berhenti menerima uang sebelum pesanan kedaluwarsa.
- Permintaan dan webhook ditandatangani HMAC-SHA256 atas Client-Id, Request-Id, Request-Timestamp, path, dan digest isi.
- `DOKU_METHODS` menentukan metode yang dipilih pembeli di toko. Kalau kosong, pembeli memilih di halaman DOKU.
- Rincian barang harus berjumlah sama dengan total. Pesanan yang memakai potongan dikirim sebagai satu baris.
- Status `FAILED` diperlakukan sebagai **masih menunggu**: di halaman DOKU pembeli masih bisa mencoba lagi. Pesanan ditutup oleh batas waktunya sendiri.
- Umur timestamp webhook tidak diperiksa, karena dokumentasi tidak menyebut apakah kiriman ulang ditandatangani ulang. Kiriman berulang tidak berbahaya.

**Cek status pembayaran.** Webhook bisa hilang, dan server lokal tidak punya alamat publik. Worker bertanya ke `GET /orders/v1/status/:invoice` untuk pembayaran yang belum selesai: mulai menit pertama, tiap 2 menit selama 15 menit, lalu tiap 15 menit sampai 48 jam, atau 1 jam setelah kedaluwarsa. Jawabannya disimpan di `payment_notifications` dan diproses sama seperti webhook.

**Kode VA dan QRIS tampil di halaman DOKU, bukan di halaman pesanan toko.** DOKU Checkout tidak memberikan kodenya ke toko. Menampilkannya sendiri butuh API langsung DOKU (SNAP) dengan aktivasi per kanal. Port-nya sudah mendukung (`Checkout.Code`), jadi yang berubah nanti hanya adapter.

## 3. Biteship & KiriminAja

| | Biteship | KiriminAja |
|---|---|---|
| Lokasi | Kode pos, plus koordinat bila ada | ID kecamatan & kelurahan, dicari dari nama lalu disimpan di memori |
| Kode kurir | `idexpress`, `pos`, … | `idx`, `posindonesia`, … |
| Harga | Tarif apa adanya | Tarif + asuransi bila layanan mewajibkannya |
| Jemput | `pickup` atau `drop_off` (`BITESHIP_COLLECTION`) | Jadwal jemput terdekat yang masih buka |
| Bayar | Saldo Biteship | Saldo KiriminAja (`credit`) atau tunai (`cash`) |
| Resi | Bisa menyusul lewat webhook | Bisa menyusul lewat webhook |
| Batalkan | Kapan saja sebelum diambil | Hanya setelah resi terbit |
| Keaslian webhook | Header rahasia yang ditentukan toko | `Authorization: Bearer <API key>` |

- Tarif disimpan 5 menit untuk tujuan, berat, dan nilai yang sama, dengan batas tunggu 12 detik. Provider yang gagal tidak memblokir kurir toko dan ambil di toko.
- Kode kurir berbeda antar provider. Setelah berganti provider, pilih ulang kurir di Pengaturan → Pengiriman; kode yang tidak dikenal diabaikan.

## 4. Panggil kurir

Webhook kedua provider hanya melaporkan paket yang **dipesan lewat API mereka**. Karena itu admin bisa menekan **Panggil kurir** pada pesanan Dikemas. Tanpa itu, resi tetap bisa diinput manual dan admin menandai sampai sendiri.

Tabel `shipment_bookings`, satu baris per pemanggilan:

```
requested ──► booked ──► picked_up ──► delivered
    │            │            └──────► returned
    └► failed    └► cancelled
```

- **requested** disimpan sebelum provider dipanggil. Bila jawabannya hilang, status tetap di sini. Admin bisa memanggil lagi setelah 1 menit dengan **referensi yang sama**, dan adapter mengenali pesanan yang ternyata sudah masuk, sehingga kurir tidak terpanggil dua kali.
- **failed**: provider menolak, dan alasannya ditampilkan.
- Laporan pertama bahwa paket diambil mengubah pesanan **Dikemas → Dikirim** dan mengirim email ke pembeli. Laporan sampai mengubahnya menjadi **Sampai**. Riwayat mencatat "Sistem".
- Pesanan yang kurirnya sudah dipanggil tidak bisa dibatalkan sebelum kurirnya dibatalkan. Permintaan batal dari pembeli yang belum dijawab otomatis ditolak begitu paket diambil.
- Paket yang dikembalikan hanya dicatat di riwayat. Stok dan refund tetap diputuskan admin.
- Worker menanyakan paket yang masih berjalan tiap 30 menit (10 per putaran, sampai 45 hari) untuk menutup webhook yang hilang.

Endpoint admin (izin `order.process`, tercatat di audit log): `POST /v1/admin/orders/:order_no/courier`, `…/courier/cancel` (`{reason}`), `…/courier/refresh`.

Kode error: `COURIER_UNAVAILABLE` (503), `COURIER_REFUSED`, `COURIER_BOOKED`, `COURIER_NOT_BOOKABLE` (409).

## 5. Cara memasang

`PUBLIC_API_URL` harus alamat HTTPS yang bisa dibuka dari internet. Isi `.env`, lalu nyalakan ulang server.

**DOKU**
1. Ambil Client ID dan Secret Key di dashboard DOKU. Sandbox dan produksi punya key berbeda.
2. Isi `PAYMENT_PROVIDER=doku`, `DOKU_CLIENT_ID`, `DOKU_SECRET_KEY`. Isi `DOKU_METHODS` hanya dengan kanal yang sudah aktif. Produksi: `DOKU_PRODUCTION=true`.
3. Daftarkan Notification URL `PUBLIC_API_URL/v1/webhooks/payments/doku` untuk setiap kanal.

**Biteship**
1. Buat API key, lalu isi `SHIPPING_PROVIDER=biteship` dan `BITESHIP_API_KEY`. Key uji memakai mode uji.
2. Buat webhook ke `PUBLIC_API_URL/v1/webhooks/shipping/biteship` untuk status pesanan dan nomor resi. *Signature key* = `BITESHIP_WEBHOOK_HEADER`, *signature secret* = `BITESHIP_WEBHOOK_SECRET` (teks acak yang panjang).

**KiriminAja**
1. Minta API key, lalu isi `SHIPPING_PROVIDER=kiriminaja` dan `KIRIMINAJA_API_KEY`. Produksi: `KIRIMINAJA_PRODUCTION=true`.
2. Daftarkan callback `PUBLIC_API_URL/v1/webhooks/shipping/kiriminaja`.

Setelah itu lengkapi alamat asal, kontak, dan nomor HP, lalu pilih kurir di Pengaturan → Pengiriman.

## 6. Yang belum

- [ ] **Uji dengan akun sandbox asli** ketiga provider. Yang paling perlu dicek: `package_type_id` KiriminAja (dipakai `7`, sesuai contoh dokumentasi) dan pencocokan nama wilayahnya.
- [ ] Kode VA/QRIS DOKU tampil di toko (API langsung, §2).
- [ ] Ukuran paket. Produk belum punya panjang, lebar, dan tinggi, jadi KiriminAja selalu dikirimi 10 × 10 × 10 cm. Kurir bisa menagih selisih untuk barang besar.
- [ ] Kurir instan KiriminAja (endpoint terpisah).
- [ ] Biaya kurir otomatis masuk Transaksi Kas. Sekarang hanya tampil di pesanan.

## Alternatif yang ditolak

- **Dua provider pengiriman sekaligus.** Kurir yang sama akan muncul dua kali di checkout dengan harga berbeda.
- **Mendaftarkan resi manual ke pelacakan provider.** Webhook-nya tidak mencakup resi seperti itu, sehingga harus ditanyakan terus-menerus.
- **Mengubah pesanan menjadi Dikirim saat kurir dipanggil.** Paketnya masih di toko, dan kurir bisa batal datang.

## Sumber

- DOKU: [Checkout](https://developers.doku.com/accept-payments/doku-checkout/integration-guide/backend-integration), [notifikasi](https://developers.doku.com/get-started-with-doku-api/notification/best-practice), [cek status](https://developers.doku.com/get-started-with-doku-api/check-status-api/non-snap)
- Biteship: [tarif](https://biteship.com/docs/api/rates/retrieve), [order](https://biteship.com/docs/api/orders/create), [webhook](https://biteship.com/docs/api/webhook/overview)
- KiriminAja: [dokumentasi](https://developer.kiriminaja.com/docs), [OpenAPI](https://developer.kiriminaja.com/openapi.yaml)
