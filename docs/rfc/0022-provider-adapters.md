# RFC 0022: Adapter DOKU, Biteship & KiriminAja

- **Status:** Implemented. Diuji dengan server tiruan yang meniru dokumentasi resmi, **belum dengan akun asli** (lihat §6)
- **Tanggal:** 2026-12-30
- **Terkait:** [RFC 0004](0004-core-commerce-flow.md) (checkout, pembayaran, pengiriman), [RFC 0012](0012-cash-bank.md) (pencairan)

## Ringkasan

Toko bisa menerima pembayaran lewat **DOKU**, serta menghitung ongkir dan memanggil kurir lewat **Biteship** dan **KiriminAja**. Ketiganya dipasang di belakang port yang sudah ada, jadi alur pesanan tidak mengenal nama provider. Adapter `sandbox` bawaan tetap menjadi pilihan untuk development.

| | Port | Dibagi per | Adapter |
|---|---|---|---|
| Pembayaran | `payment.Gateway`, opsional `payment.StatusChecker` | jenis pembayaran: QRIS, VA, e-wallet, kartu, gerai ritel | `sandbox`, `doku` |
| Pengiriman | `shipping.Carrier`, opsional `shipping.Booker` | jenis layanan: instan, same day, next day, reguler, kargo | `sandbox`, `biteship`, `kiriminaja` |

Beberapa provider bisa terhubung bersamaan, dan **setiap jenis dilayani tepat satu provider**, misalnya same day lewat KiriminAja dan reguler lewat Biteship. Key, pembagian, dan metode diatur dari dashboard dan langsung berlaku tanpa menyalakan ulang server (§5).

## 1. Aturan bersama

- **Provider tidak pernah dipanggil saat baris database terkunci.** Niatnya disimpan dulu, provider dipanggil, lalu jawabannya disimpan.
- Setiap panggilan punya batas waktu, tidak mengikuti redirect, dan jawabannya dibatasi 4 MB.
- **Ditolak dan tidak menjawab dibedakan.** Penolakan (`shipping.Refusal`) ditampilkan ke admin dengan kalimat provider. Tidak ada jawaban berarti hasilnya belum diketahui dan perlu ditanyakan lagi.
- Webhook memakai jalur generik `/v1/webhooks/payments/:provider` dan `/v1/webhooks/shipping/:provider`. Keasliannya diperiksa adapter, dan laporan yang berulang tidak mengubah apa pun.

## 2. DOKU

Memakai **DOKU Checkout**, halaman bayar milik DOKU.

- `POST /checkout/v1/payment` dengan nomor invoice `<order_no>-P<n>`. Batas bayar dibulatkan ke bawah per menit, supaya DOKU berhenti menerima uang sebelum pesanan kedaluwarsa.
- Permintaan dan webhook ditandatangani HMAC-SHA256 atas Client-Id, Request-Id, Request-Timestamp, path, dan digest isi.
- Pembeli memilih metode di toko, dari yang dicentang admin, atau di halaman DOKU (pilihan "Di halaman DOKU").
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
| Jemput | `pickup` atau `drop_off` (diatur di dashboard) | Jadwal jemput terdekat yang masih buka |
| Bayar | Saldo Biteship | Saldo KiriminAja (`credit`) atau tunai (`cash`) |
| Resi | Bisa menyusul lewat webhook | Bisa menyusul lewat webhook |
| Batalkan | Kapan saja sebelum diambil | Hanya setelah resi terbit |
| Keaslian webhook | Header rahasia yang ditentukan toko | `Authorization: Bearer <API key>` |

- Tarif disimpan 5 menit untuk tujuan, berat, dan nilai yang sama, dengan batas tunggu 12 detik. Provider yang gagal tidak memblokir kurir toko dan ambil di toko.
- **Pembagian per jenis layanan.** Semua provider yang dipakai ditanya bersamaan. Dari tiap jawaban hanya diambil jenis layanan yang diarahkan ke provider itu, jadi kurir yang sama tidak muncul dua kali. Satu provider yang mati tidak menyembunyikan tarif provider lain.
- Jenis layanan dibaca dari kategori provider: `service_type` Biteship dan `group` KiriminAja. Yang tidak dikenal masuk reguler.
- Kurir dipilih per provider dan disimpan sebagai `provider:kode`. Tanpa pilihan, semua kurir provider itu ditawarkan. Kode lama tanpa nama provider tetap dikenali.
- **Pesanan mengingat provider asal ongkirnya** (`order_shipping_providers`). Kurirnya dipanggil lewat provider itu walau pembagian sudah berubah. Pembayaran juga tetap di gateway tempat ia dibuat.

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

## 5. Pengaturan di dashboard

Tempatnya di Pengaturan → Pembayaran dan Pengaturan → Pengiriman. Perlu izin **`integration.manage`**, terpisah dari `settings.manage`, karena pemegangnya bisa mengalihkan uang toko ke akun lain. Role Owner memilikinya, role lain harus diberi.

- **Key disimpan terenkripsi** di `store_settings` (AES-256-GCM). Kunci enkripsinya diturunkan dari `SETTINGS_SECRET` di `.env`, jadi salinan database saja tidak cukup untuk membacanya. Nama kolom ikut diikat, sehingga isi satu kolom tidak bisa dipindah ke kolom lain.
- Key tidak pernah dikirim balik ke browser, hanya empat karakter terakhirnya. Audit log mencatat siapa dan kapan, dengan key ditulis `***`.
- **Mengganti mode atau Client ID mewajibkan key diisi ulang**, supaya key lama tidak terkirim ke akun yang berbeda.
- **Tes koneksi** bertanya ke provider tanpa menyimpan apa pun. DOKU: status invoice yang tidak ada. Biteship dan KiriminAja: daftar kurir.
- Provider yang masih dipakai tidak bisa diputus (`PROVIDER_IN_USE`). Provider yang tidak dipakai tetapi masih terhubung tetap menerima webhook untuk transaksi lamanya.
- Bila `SETTINGS_SECRET` berubah, key lama tidak terbaca dan dashboard memintanya lagi. Bila kosong, key tidak bisa disimpan (`SETTINGS_SECRET_MISSING`).
- Bila ada beberapa server, perubahan sampai ke server lain dalam satu menit.
- Tanpa penyedia pembayaran, checkout ditolak dengan `PAYMENT_UNAVAILABLE` sebelum pesanan dibuat.
- Sandbox hanya ada di development (`COOKIE_SECURE=false`).

Endpoint: `GET /v1/admin/settings/providers`, `PUT` dan `DELETE …/providers/:provider`, `POST …/providers/:provider/test`, serta `GET` dan `PUT` untuk `/v1/admin/settings/payment-routes` dan `/shipping-routes`.

**Gateway pembayaran kedua** cukup satu paket adapter dan satu entri di `internal/container/providers.go`. Dashboard membaca kolom dan jenisnya dari sana.

### Cara memasang

1. Isi `SETTINGS_SECRET` (`openssl rand -hex 32`) dan `PUBLIC_API_URL` (alamat HTTPS yang bisa dibuka dari internet) di `.env`, lalu nyalakan ulang server. Simpan cadangan `SETTINGS_SECRET` terpisah dari cadangan database.
2. **DOKU**: isi mode, Client ID, dan Secret Key dari dashboard DOKU. Daftarkan URL webhook-nya sebagai Notification URL untuk setiap kanal. Centang hanya metode yang sudah aktif di akun.
3. **Biteship**: isi API key; key uji memakai mode uji. Buat webhook untuk status pesanan dan nomor resi, dengan *signature key* dan *signature secret* yang sama dengan di dashboard toko.
4. **KiriminAja**: isi mode dan API key, lalu daftarkan URL webhook-nya sebagai callback.
5. Tekan **Tes koneksi**, simpan, lalu atur pembagiannya. Lengkapi juga alamat asal, kontak, dan nomor HP.

Variabel `PAYMENT_PROVIDER`, `DOKU_*`, `SHIPPING_PROVIDER`, `BITESHIP_*`, dan `KIRIMINAJA_*` masih dibaca, tetapi hanya untuk provider yang belum pernah disimpan dari dashboard.

## 6. Yang belum

- [ ] **Uji dengan akun sandbox asli** ketiga provider. Yang paling perlu dicek: `package_type_id` KiriminAja (dipakai `7`, sesuai contoh dokumentasi) dan pencocokan nama wilayahnya.
- [ ] Kode VA/QRIS DOKU tampil di toko (API langsung, §2).
- [ ] Ukuran paket. Produk belum punya panjang, lebar, dan tinggi, jadi KiriminAja selalu dikirimi 10 × 10 × 10 cm. Kurir bisa menagih selisih untuk barang besar.
- [ ] Kurir instan KiriminAja (endpoint terpisah). Layanan instan sementara hanya lewat Biteship.
- [ ] Gateway pembayaran kedua. Pembagiannya sudah siap, adapternya baru DOKU.
- [ ] Biaya kurir otomatis masuk Transaksi Kas. Sekarang hanya tampil di pesanan.

## Alternatif yang ditolak

- **Menampilkan tarif semua provider untuk layanan yang sama.** Kurir yang sama akan muncul dua kali di checkout dengan harga berbeda. Karena itu satu jenis layanan dilayani satu provider.
- **Key hanya di `.env`** (rancangan awal). Mengganti metode bayar jadi butuh orang teknis dan server menyala ulang.
- **Mendaftarkan resi manual ke pelacakan provider.** Webhook-nya tidak mencakup resi seperti itu, sehingga harus ditanyakan terus-menerus.
- **Mengubah pesanan menjadi Dikirim saat kurir dipanggil.** Paketnya masih di toko, dan kurir bisa batal datang.

## Sumber

- DOKU: [Checkout](https://developers.doku.com/accept-payments/doku-checkout/integration-guide/backend-integration), [notifikasi](https://developers.doku.com/get-started-with-doku-api/notification/best-practice), [cek status](https://developers.doku.com/get-started-with-doku-api/check-status-api/non-snap)
- Biteship: [tarif](https://biteship.com/docs/api/rates/retrieve), [order](https://biteship.com/docs/api/orders/create), [webhook](https://biteship.com/docs/api/webhook/overview)
- KiriminAja: [dokumentasi](https://developer.kiriminaja.com/docs), [OpenAPI](https://developer.kiriminaja.com/openapi.yaml)
