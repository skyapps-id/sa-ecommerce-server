# RFC 0020: Email Transaksi

- **Status:** Implemented
- **Tanggal:** 2026-12-30
- **Terkait:** [RFC 0004](0004-core-commerce-flow.md) (pesanan), [RFC 0006](0006-auth.md) (akun pembeli), [RFC 0013](0013-store-settings.md) (profil toko), [RFC 0019](0019-refunds.md) (refund)

## Ringkasan

Toko mengirim email sendiri di setiap langkah pesanan, memverifikasi alamat email pembeli, dan menyediakan ganti password lewat tautan. Pengiriman memakai **Mailjet** atau **SMTP** biasa, dipilih lewat `MAIL_PROVIDER`. Untuk development ada **sandbox** yang menyimpan email tanpa mengirimnya.

## Masalah

Tamu tidak punya cara kembali ke halaman pesanannya setelah tab ditutup, pembeli tidak tahu saat pesanannya dikirim, dan akun yang lupa password tidak bisa dibuka lagi.

## Email yang dikirim

| Jenis | Kapan |
|---|---|
| `verify_email` | Daftar akun, atau diminta dari halaman akun |
| `reset_password` | Diminta dari halaman "Lupa Password" |
| `order_placed` | Pesanan dibuat dan belum dibayar, berisi nomor VA dan batas waktunya |
| `order_paid` | Pembayaran diterima, berisi nomor invoice |
| `order_shipped` | Diserahkan ke kurir, berisi nomor resi |
| `order_cancelled` | Batal, berisi alasan dan rekening tujuan bila ada refund |
| `cancel_refused` | Toko menolak permintaan batal |
| `refund_due` | Rekening refund perlu diisi ulang, atau ada pembayaran yang harus dikembalikan |
| `refund_sent` | Dana refund sudah dikirim |

## Alur

```
perubahan pesanan/akun ─┐ satu transaksi
baris di `emails` ──────┘
        │
worker (tiap 5 detik) ──► pending ──► sent
                             │  └──► skipped  (sudah tidak relevan)
                             └─────► failed   (percobaan habis / ditolak provider)
```

## Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| E1 | Email masuk **antrean di database**, dalam transaksi yang sama dengan perubahannya. | Email tidak hilang saat server mati, tidak terkirim untuk perubahan yang batal, dan checkout tidak menunggu provider. |
| E2 | Worker mengambil baris dengan `FOR UPDATE SKIP LOCKED` dan masa sewa 10 menit. | Beberapa instance API bisa berjalan tanpa mengirim dobel. Bila instance mati tepat setelah mengirim, email itu bisa terkirim dua kali. Itu lebih baik daripada tidak terkirim. |
| E3 | Isi disusun **saat dikirim**, dari data terbaru. Yang sudah tidak relevan ditandai `skipped`. | Tagihan untuk pesanan yang sudah dibayar hanya membingungkan. |
| E4 | Gagal dicoba lagi setelah 1 menit, 5 menit, 30 menit, 2 jam, 6 jam, dan 12 jam. Bila emailnya sendiri ditolak (Mailjet 400, SMTP 550/551/553 untuk penerima), langsung `failed`. | Gangguan sementara pulih sendiri, sedangkan alamat yang salah tidak akan pernah berhasil. |
| E5 | Tautan berisi id dan HMAC-nya. Rahasianya hanya di server (`ORDER_TOKEN_SECRET`). | Isi database saja tidak cukup untuk membuka akun siapa pun. |
| E6 | Tautan sekali pakai: ganti password 1 jam, verifikasi 3 hari. | Email lama yang bocor tidak bisa dipakai. |
| E7 | Ganti password mengakhiri semua sesi, membatalkan tautan ganti password lain, dan menandai email terverifikasi. | Pemilik akun mungkin sedang mengusir orang lain. Membuka tautan itu juga membuktikan emailnya miliknya. |
| E8 | "Lupa Password" menjawab sama untuk email yang tidak terdaftar. Batasnya 3/jam per alamat dan 10/jam per IP. | Form ini tidak boleh dipakai untuk menebak pelanggan atau membanjiri kotak masuk orang. |
| E9 | Bahasa email mengikuti bahasa yang dipakai saat memesan atau mendaftar (`order_locales`). | Pembeli membaca email dalam bahasa yang mereka pilih. |
| E10 | Nama hanya dipakai di sapaan bila berisi huruf, spasi, `'`, atau `-`. | Form daftar tidak boleh menjadi alat mengirim iklan ke orang lain. |
| E11 | Pelacakan klik dan buka milik Mailjet dimatikan. | Tautan yang ditulis ulang membuat token pesanan melewati server pihak ketiga. |
| E12 | Domain cadangan (`.test`, `example.com`, …) tidak pernah dikirim ke provider. Pengecualian: SMTP di komputer sendiri (Mailpit). | Data contoh hanya akan memantul dan merusak reputasi pengirim. |
| E13 | SMTP di luar komputer sendiri wajib terenkripsi (TLS langsung di port 465, atau STARTTLS). | Email berisi tautan yang membuka pesanan dan akun. |
| E14 | Belum terverifikasi tetap boleh belanja. | Memblokir checkout merugikan toko, dan tamu pun boleh memesan. |
| E15 | Akun tidak bisa didaftarkan dengan **email sekali pakai** (YOPmail, Mailinator, temp-mail, …), termasuk subdomainnya. Daftarnya konstanta Go (`internal/pkg/disposable/domains.go`, 12 ribu domain), jadi tidak ada file tambahan saat deploy, dan diperbarui dengan `make disposable-domains`. | Kotak masuknya bisa dibuka siapa saja tanpa login. Domain yang baru muncul bisa lolos sampai daftarnya diperbarui. |

## Skema

```sql
emails          id, kind, to_email, order/customer/link terkait, status, attempts, next attempt, error, sent_at
customer_links  id, customer_id, purpose (verify_email | reset_password), expires_at, used_at
order_locales   order_id PK, locale
```

Riwayat email memakai paging `has_more` tanpa `count(*)`. Pencarian mencocokkan awal alamat email atau nomor pesanan, jadi bisa memakai index.

## API

| Method | Path | Keterangan |
|---|---|---|
| POST | `/v1/auth/forgot-password` | `{email}`, `?locale` |
| POST | `/v1/auth/reset-password` | `{token, password}` |
| POST | `/v1/auth/verify-email` | `{token}` |
| POST | `/v1/account/verify-email` | Kirim ulang verifikasi, `?locale` |
| GET | `/v1/admin/settings/email` | Provider dan pengirim |
| POST | `/v1/admin/settings/email/test` | `{to}`, dikirim saat itu juga |
| GET | `/v1/admin/emails` | `status` (boleh beberapa, dipisah koma), `q`, `page`, `limit` |
| POST | `/v1/admin/emails/:id/retry` | Hanya untuk `failed` |
| GET | `/v1/sandbox/emails` | Kotak email sandbox (hanya development) |

Kode error baru: `LINK_INVALID` (422), `MAIL_FAILED` (502), `EMAIL_NOT_FAILED` (409).

## Mengaktifkan Mailjet

```
MAIL_PROVIDER=mailjet
MAILJET_API_KEY_PUBLIC=…
MAILJET_API_KEY_PRIVATE=…
MAIL_FROM_EMAIL=…   # alamat atau domain yang sudah divalidasi di Mailjet
```

## Mengaktifkan SMTP

```
MAIL_PROVIDER=smtp
MAIL_DSN=smtp://no-reply%40toko.id:PASSWORD@smtp.hostinger.com:465
MAIL_FROM_EMAIL=no-reply@toko.id
```

Tanda khusus di user dan password ditulis dalam bentuk URL (`@` menjadi `%40`). Untuk mencoba di development: `docker compose --profile mail up -d mailpit`, lalu `MAIL_DSN=smtp://localhost:1026` dan baca emailnya di `http://localhost:8026`.

## Pengirim

Nama pengirim dan alamat balasan diambil dari profil toko. Domain pengirim perlu SPF dan DKIM agar email tidak masuk spam. Provider `sandbox` ditolak saat `COOKIE_SECURE=true`.

## Belum termasuk

- Ganti password admin lewat email. Admin dibuat lewat CLI (RFC 0006 S9).
- Webhook Mailjet untuk email yang memantul.
- Email promosi. Itu butuh persetujuan dan tautan berhenti berlangganan.
