# Roadmap — SA E-commerce

Ringkasan progres pekerjaan untuk server dan UI. Detail desain ada di RFC masing-masing; dokumen ini hanya melacak apa yang sudah dan belum dikerjakan.

**Cara pakai:** centang `[x]` saat item selesai dan sudah diverifikasi (test lulus, dicoba end-to-end). Tambahkan item baru di milestone yang sesuai. Item yang masih menunggu keputusan diberi tanda ❓.

Terakhir diperbarui: 2026-12-31

## Ringkasan

| Milestone | Isi | RFC | Progres |
|---|---|---|---|
| M0 | Setup proyek | 0001, 0002, 0003 | 🟡 tinggal CI & Dockerfile UI |
| M1 | Katalog produk & banner | 0004 §1–2, 0008, 0026 | ✅ selesai |
| ML | Multi bahasa (id & en) | 0005 | 🟢 selesai |
| M2 | Auth admin & customer, alamat | 0006, 0007 | 🟡 inti selesai, tinggal Google |
| MU | Pengguna, role & audit log | 0021 | ✅ role & izin, kelola pengguna, audit log |
| MP | Promo, flash sale & voucher | 0009, 0018 | ✅ harga coret, flash sale, promosi & voucher |
| MI | Inventori, pembelian, kas & bank (konsep SA-POS) | 0010, 0011, 0012, 0014 | ✅ Stok, pembelian, kas & bank, laporan |
| MA | Akuntansi (konsep SA-ERP) | 0017 | ✅ Bagan akun, jurnal otomatis, buku besar, laporan, tutup bulan |
| MC | Pelanggan & loyalty | 0015 | 🟢 selesai |
| M3 | Keranjang & checkout | 0004 §3–4 | 🟡 inti selesai, tinggal hapus keranjang guest kedaluwarsa |
| M4 | Pembayaran | 0004 §5, 0022 | 🟡 alur, sandbox & adapter DOKU selesai, tinggal uji dengan akun asli |
| M5 | Pengelolaan pesanan & pengiriman | 0004 §4, §6, 0022 | 🟡 alur admin, panggil kurir & pelacakan selesai, tinggal uji dengan akun asli |
| M6 | Hardening & deploy | 0001, 0025, 0026 | 🟡 berjalan |
| MB | Multi cabang | 0027 | 🟢 selesai |

## Keputusan yang Masih Terbuka

- [x] Stack server: Go + Echo + GORM + PostgreSQL (RFC 0001, 0002)
- [x] Stack UI: SvelteKit 3, tiga app front + admin + driver (RFC 0003)
- [x] Kontrak API: swagger.json → tipe TypeScript (RFC 0003)
- [x] Tipe uang: `shopspring/decimal` + `numeric(18,2)`, JSON string (RFC 0004 A2, diputuskan 2026-12-28)
- [x] Multi bahasa: id di root, en di `/en`, terjemahan di kolom `translations jsonb` (RFC 0005, diputuskan 2026-12-28)
- [ ] ❓ Terjemahan nilai opsi varian & alt gambar (RFC 0005)
- [x] Auth: sesi opaque di DB, cookie `httpOnly` (RFC 0006, diputuskan 2026-12-28)
- [x] Guest checkout boleh (RFC 0004 A4, diputuskan 2026-12-28)
- [x] Payment gateway tidak terikat merek, adapter per klien; DOKU atau sandbox bawaan (RFC 0004, 0022, diputuskan 2026-12-28)
- [x] Ongkir tidak terikat merek: provider (Biteship, KiriminAja, atau sandbox) + kurir toko + ambil di toko (RFC 0004, diputuskan 2026-12-28)
- [ ] ❓ Key sandbox DOKU, Biteship & KiriminAja untuk menguji adapter dengan akun asli (RFC 0022 §5)
- [x] Inventori mengikuti SA-POS: multi gudang + transfer, HPP rata-rata/FIFO per produk, batch & kedaluwarsa, satuan beli, toggle PKP (RFC 0010, diputuskan 2026-12-29)
- [x] Pembelian tanpa PO, tanpa foto nota, void cukup izin admin (RFC 0011, diputuskan 2026-12-29)
- [ ] ❓ Kas & bank: pola pencairan DOKU, impor settlement, peran pemilik (RFC 0012)
- [ ] ❓ Berbagi stok dengan SA-POS untuk toko yang punya keduanya (RFC 0010 no. 5)
- [ ] ❓ Penyedia tile peta untuk produksi (RFC 0007 no. 1) — sementara OpenStreetMap, hanya untuk dev
- [x] Object storage: S3, Google, Wasabi, R2, atau disk server, dipilih Owner di dashboard (RFC 0026)
- [x] Layanan email: Mailjet atau SMTP, sandbox untuk development (RFC 0020)
- [ ] ❓ Nama & brand toko (RFC 0003 no. 1)
- [ ] ❓ Hosting server, front, dan admin (RFC 0001 no. 6, RFC 0003 no. 3)

## M0 — Setup

### Server
- [x] Struktur proyek Go sesuai RFC 0002 (handler → usecase → repository)
- [x] Config dari env, logger slog JSON, trace id, access log, error handler
- [x] Format respons & error seragam, kode error di `apperror`
- [x] Migrasi Go (up/down/status)
- [x] TransactionManager
- [x] Healthcheck `/health` dan Swagger `/swagger/*`
- [x] Slice kategori: CRUD, slug otomatis, cek siklus parent, test usecase
- [x] Dockerfile + docker-compose (Postgres, migrate, server) — Postgres via compose sudah dipakai untuk dev; image server belum dicoba
- [ ] CI: build, vet, test, lint

### UI
- [x] pnpm workspace: `front`, `admin`, `packages/api`
- [x] Design system front & admin (kontras WCAG AA terverifikasi)
- [x] `@sa-ecommerce/api`: client, error Indonesia, tipe dari swagger (`pnpm gen:api`)
- [x] Front: SSR, komponen SEO (meta, OG, JSON-LD), `robots.txt`, `sitemap.xml`, beranda dengan kategori
- [x] Admin: layout sidebar + mobile nav, mode gelap, halaman kategori (list, cari, tambah, ubah, hapus)
- [ ] Dockerfile front (Node) & admin (static)
- [ ] CI: check, test, lint, build
- [x] Uji interaksi admin di browser (form produk & stok, headless Chrome)

### Repo
- [x] Repo `sa-ecommerce-server` dan `sa-ecommerce-ui` di GitHub

## M1 — Katalog Produk

### Server
- [x] Migrasi `products`, `product_variants`, `product_images`, `stock_movements`
- [x] Pindahkan route tulis kategori ke `/v1/admin/categories`
- [x] `GET /v1/categories/slug/:slug`
- [x] Admin: CRUD produk (draft/active/archived)
- [x] Admin: varian disimpan bersama produk (SKU unik, harga, harga coret, berat)
- [x] Admin: penyesuaian stok + ledger
- [x] Upload gambar ke disk lokal
- [x] Object storage S3/Google/Wasabi/R2 dan pemindahan gambar lama (RFC 0026)
- [ ] Coba dengan akun penyedia asli
- [x] Publik: `GET /v1/products` (filter kategori, cari, urutan, pagination)
- [x] Publik: `GET /v1/products/slug/:slug`
- [x] Test usecase produk, varian, stok
- [x] Banner beranda (RFC 0008): CRUD admin, urutan, jadwal tayang, terjemahan en, `GET /v1/banners`
- [x] Riwayat stok per varian: `GET /v1/admin/variants/:id/stock-movements` (terbaru dulu, saldo stok setelah tiap mutasi) + panel riwayat di admin
- [x] Modul stok admin: `GET /v1/admin/stock` (cari, filter menipis/habis, urut stok tersedia) dan `GET /v1/admin/stock-movements` (mutasi semua varian, filter jenis)
- [x] Publik: filter `on_sale` dan urutan `discount` di `GET /v1/products`

### UI
- [x] Admin: daftar produk, form produk + varian + gambar
- [x] Admin: penyesuaian stok
- [x] Front: halaman kategori `/categories/[slug]` (termasuk sub-kategori)
- [x] Front: daftar & pencarian produk (`/search`, noindex)
- [x] Front: halaman produk `/products/[slug]` + JSON-LD `Product` & `BreadcrumbList`
- [x] Front: sitemap berisi kategori & produk
- [x] Admin: kelola banner (unggah gambar desktop/HP, jadwal, urutan naik/turun)
- [x] Front: carousel banner di beranda (swipe, autoplay + jeda, reduced motion), fallback sambutan biasa
- [x] Front: bagian "Lagi promo" di beranda + halaman `/promo` (urutan diskon terbesar, masuk sitemap)

## MP — Flash Sale (RFC 0009)

- [x] Keputusan RFC 0009 diterima semua (2026-12-28)
- [x] Tahap 1: migrasi `flash_sales` & `flash_sale_items`, CRUD admin, harga efektif di katalog & keranjang
- [x] Tahap 1: `GET /v1/flash-sales/current`, bagian Flash Sale + hitung mundur di beranda, pita di halaman produk, badge di kartu produk & keranjang
- [x] Tahap 2 (bersama checkout): klaim kuota atomik, batas per pembeli, kuota kembali saat EXPIRED/CANCELLED, batas bayar 30 menit
- [x] Admin: menu Flash sale (daftar + status + terjual, form sesi dengan cari varian, kunci saat berjalan)
- [x] Tahap 3: laporan per sesi

### Promosi & Voucher (RFC 0018)

- [x] Server: engine promosi (persen, nominal, beli X gratis Y, gratis ongkir), pilih kombinasi terbaik, klaim & pengembalian kuota, pesanan Rp 0
- [x] Admin: menu Promosi (aturan, kode voucher satuan & massal, pemakaian), laporan Promosi & Voucher
- [x] Front: potongan otomatis di keranjang, voucher di checkout, Voucher Saya, promo di halaman produk & Promo, rincian di pesanan & invoice
- [ ] Hadiah barang gratis, potongan bertingkat, batas pakai harian
- [ ] Tukar poin dengan voucher

## MI — Inventori, Pembelian, Kas & Bank (RFC 0010–0012, konsep SA-POS)

- [x] RFC 0010 diputuskan; RFC 0011 (Pembelian) dan RFC 0012 (Kas & Bank) ditulis
- [x] Tahap 1 server: satuan, gudang, saldo & mutasi berbiaya, mesin posting (rata-rata, FIFO, batch), penomoran
- [x] Tahap 1 server: pesanan online lewat mesin posting (reserve, issue + HPP, unreserve, reverse)
- [x] Tahap 1 server: dokumen penyesuaian, opname, transfer
- [x] Tahap 1 UI: menu Inventori (stok per gudang, kartu stok, batch, penyesuaian, opname, transfer, gudang, satuan), field stok di form produk
- [x] Impor CSV (RFC 0024): kategori, produk, supplier, penyesuaian stok, dan opname, dengan pemeriksaan tiap baris sebelum disimpan
- [ ] Ekspor data master untuk diubah lalu diimpor lagi
- [x] Tahap 2 server (RFC 0011): akun kas minimal + buku kas (RFC 0012 §1–2), supplier, pembelian + HPP & pratinjau, toggle PKP, hutang & pembayaran, void, retur pembelian
- [x] Tahap 2 UI: menu Pembelian (pembelian, retur, hutang, supplier), akun kas, toggle PKP, harga beli terakhir di form produk
- [x] Pengaturan → Penomoran: format nomor per jenis dokumen (awalan, token tanggal, digit, nomor awal, reset)
- [x] Nomor pesanan online: awalan, format, dan panjang kode acak bisa diubah
- [x] Barcode varian: field opsional di produk, scan barang di pembelian & dokumen stok
- [x] Tahap 3 server (RFC 0012): transaksi kas & kategori biaya, kanal pembayaran & pencairan, refund lewat akun/gateway, rekonsiliasi bank
- [x] Tahap 3 UI: transaksi kas, pencairan, rekonsiliasi bank, kategori biaya, pengaturan metode pembayaran, dialog refund, ringkasan keuangan di dashboard
- [x] Tahap 4 (RFC 0014): menu Laporan: 50 laporan penjualan, keuangan, stok, pembelian, dan pelanggan

## MA — Akuntansi (RFC 0017, konsep SA-ERP)

- [x] Server: bagan akun, jurnal otomatis dari dokumen & jurnal manual, buku besar, tutup bulan
- [x] Admin: menu Akuntansi: bagan akun, jurnal, buku besar, neraca saldo, laba rugi, neraca, arus kas; Pengaturan → Akuntansi
- [x] Uang masuk/keluar yang bukan biaya (aset, pinjaman, PPN) lewat Transaksi Kas, memilih akunnya
- [x] Ongkir kurir jadi beban saat pesanan selesai (akun Hutang Ongkir Kurir)
- [x] Laporan Laba Rugi lama diganti nama Laba Penjualan, menautkan Laba Rugi resmi
- [ ] Aset tetap dengan penyusutan otomatis
- [x] Ekspor laporan ke Excel dan CSV

## MC — Pelanggan & Loyalty (RFC 0015)

- [x] Admin: daftar pelanggan (cari, filter golongan) dan detail (profil, alamat, total belanja, pesanan)
- [x] Poin dari pesanan selesai, reset tiap tahun (WIB), golongan dari poin tahun berjalan
- [x] Pengaturan → Loyalty: aktif/nonaktif, belanja per poin, golongan dan batasnya
- [x] Front: kartu poin & golongan di akun
- [x] Voucher per golongan (RFC 0018)

## ML — Multi Bahasa (RFC 0005)

### Server
- [x] Paket `locale` (id default, en)
- [x] Migrasi kolom `translations jsonb` di `products` & `categories` + unique index slug en
- [x] Admin: baca & simpan `translations`, validasi `translations.en.*`, slug unik lintas bahasa
- [x] Publik: `?locale=id|en`, `slugs: {id, en}`, cari slug & nama di semua bahasa, fallback per field ke id
- [x] Nama opsi varian ikut diterjemahkan (key opsi varian di-remap)
- [x] Test usecase & entity terjemahan

### UI
- [x] `@sa-ecommerce/api`: tipe locale & terjemahan, pesan error id/en
- [x] Front: rute `[[lang=lang]]` (id di root, en di `/en`), kamus teks id/en
- [x] Front: hreflang + x-default, `og:locale`, `<html lang>`, sitemap dengan alternate
- [x] Front: redirect 301 bila slug milik bahasa lain
- [x] Admin: toggle bahasa (disimpan di localStorage), seluruh teks id/en
- [x] Admin: isian bahasa Inggris di form produk & kategori
- [x] Bahasa email transaksi mengikuti bahasa saat memesan atau mendaftar (RFC 0020)

## M2 — Auth (RFC 0006)

### Server
- [x] Tulis RFC auth (RFC 0006, menjawab RFC 0002 no. 1)
- [x] Sesi opaque di DB (hash SHA-256), masa berlaku bergeser: admin 12 jam, customer 30 hari
- [x] Login admin (cookie `httpOnly`) + middleware untuk `/v1/admin/*` + cek Origin (CSRF)
- [x] CLI buat admin: `make admin-create EMAIL=… NAME=…`
- [x] Registrasi, login, logout customer (Bearer token lewat server front)
- [x] Profil, ganti password (mencabut sesi lain), alamat tersimpan (satu utama)
- [x] Alamat seperti marketplace (RFC 0007): tabel `regions` Kemendagri (±91 ribu wilayah, kode pos kelurahan), `GET /v1/regions`, alamat pakai kode kelurahan + titik peta opsional, maks. 20
- [x] Rate limit login (5/email, 20/IP per 15 menit) & daftar (10/IP per jam)
- [x] Skema siap login Google: `password_hash` boleh kosong, `customer_identities`, `email_verified_at`, `avatar_url`
- [x] Test usecase auth & akun, middleware
- [ ] ❓ Login/daftar dengan Google (RFC sendiri; aturan menautkan akun)
- [x] Verifikasi email & lupa password (RFC 0020)
- [x] Tolak email sekali pakai saat mendaftar (RFC 0020 E15)
- [ ] Rate limit di Redis saat server lebih dari satu instance

### UI
- [x] `@sa-ecommerce/api`: endpoint auth & akun, opsi `credentials`/`headers`/`onUnauthorized`
- [x] Admin: halaman login, guard route (kembali ke halaman asal), menu akun + logout
- [x] Front: login, daftar, akun (profil, password), alamat tersimpan — id & en, `noindex`
- [x] Front: halaman katalog jadi `private` saat login (`Vary: Cookie`)
- [x] Front alamat (RFC 0007): daftar + dialog Tambah Alamat Baru, label cepat, pilih wilayah bertingkat, kode pos otomatis, peta MapLibre (OSM) dengan pin wajib; layar penuh di HP
- [x] Uji di browser: admin & front (headless Chrome), alamat di HP 390px & desktop

## MU — Pengguna, Role & Audit Log (RFC 0021)

- [x] Server: 36 izin, 6 role bawaan, role buatan toko, izin diperiksa di setiap endpoint (route yang tidak terdaftar ditolak)
- [x] Server: kelola pengguna (tambah, ubah, nonaktifkan, password baru) dan ganti password sendiri
- [x] Server: audit log semua perubahan dari dashboard beserta nilai sebelum dan sesudahnya, tabel hanya bisa ditambah
- [x] Dashboard: halaman Pengguna, Role, dan Audit Log; menu, halaman, dan tombol mengikuti izin
- [ ] 2FA dan undangan lewat email
- [ ] ❓ Sembunyikan HPP dan laba kotor dari role tertentu

## M3 — Keranjang & Checkout

### Server
- [x] Migrasi `carts`, `cart_items`
- [x] Migrasi `orders`, `order_items`, `order_status_histories`, `payments`, `payment_notifications`, `store_settings`
- [x] Keranjang guest (token, hash di DB) + gabung otomatis saat login, cek stok saat menambah, masalah per baris dihitung saat dibaca
- [x] Test usecase keranjang (stok, batas, kedaluwarsa, penggabungan)
- [ ] Hapus keranjang guest yang kedaluwarsa (worker, bersama M4)
- [x] Port `shipping.Carrier` + adapter sandbox (kurir fiktif, tarif per zona & berat)
- [x] Adapter ongkir Biteship & KiriminAja (RFC 0022)
- [x] Beberapa provider pengiriman sekaligus, dibagi per jenis layanan (RFC 0022 §3)
- [x] Pengaturan pengiriman: alamat asal, kurir provider yang ditawarkan, kurir toko per area, ambil di toko
- [x] `POST /v1/checkout/quote` & `POST /v1/checkout/orders`: hitung ulang harga, reservasi stok, idempotency key, guest token HMAC
- [x] Aturan transisi status sebagai fungsi murni + test
- [x] Test konkurensi reservasi stok (4 checkout serentak, 1 berhasil, tidak oversell)

### UI
- [x] Front: Masukkan Keranjang & Beli Sekarang (bar bawah di HP), badge jumlah di header, halaman keranjang (stepper, hapus, tanda stok kurang/habis), cookie httpOnly — id & en, diuji di HP 390px & desktop
- [x] Front: checkout (kontak, alamat, kurir, review)
- [x] Admin: pengaturan pengiriman (alamat asal, kurir, kurir toko, ambil di toko)
- [x] Pengaturan toko & SEO (RFC 0013): nama, logo, ikon, kontak, media sosial, judul & deskripsi pencarian; satu menu Pengaturan bertab

## M4 — Pembayaran

- [x] Migrasi `payments`, `payment_notifications`
- [x] Port `payment.Gateway` + adapter sandbox dengan halaman bayar tiruan
- [x] Pilih metode bayar di checkout; nomor VA / QRIS tampil di halaman pesanan, dibayar lewat simulator sandbox
- [x] Adapter DOKU Checkout + cek status berkala (RFC 0022)
- [x] Provider, key terenkripsi, metode & pembagian per jenis pembayaran diatur dari dashboard (RFC 0022 §5)
- [ ] Gateway pembayaran kedua (adapter baru; pembagiannya sudah siap)
- [ ] Uji DOKU dengan key sandbox asli (webhook butuh URL publik)
- [ ] Kode VA/QRIS DOKU tampil di toko (API langsung, RFC 0022 §2)
- [x] Webhook generik `/v1/webhooks/payments/:provider`: verifikasi signature, catat mentah, idempoten, cek nominal
- [x] Penanganan bayar terlambat & bayar dobel (`needs_refund`)
- [x] Worker kedaluwarsa pesanan (24 jam) + lepas reservasi
- [x] Satu pesanan yang gagal tidak menahan pesanan lain di worker kedaluwarsa & penyelesaian otomatis
- [x] Front: halaman bayar & halaman status pesanan (guest via token)
- [x] Front: bayar ulang dan batalkan pesanan
- [x] Invoice bernomor urut saat pesanan dibayar + halaman cetak / PDF
- [x] Snapshot produk saat dipesan: halaman dari detail pesanan, harga sekarang, dan tombol ke produk live

## M5 — Pengelolaan Pesanan & Pengiriman

- [x] Migrasi `shipments` + waktu tiap langkah di `orders`
- [x] Admin API: daftar & detail pesanan, proses, kirim (resi), koreksi resi, diterima/diambil, batal (alasan, kembalikan stok), refund selesai
- [x] Worker otomatis COMPLETED setelah 3 hari
- [x] Batal setelah diproses butuh persetujuan penjual (ajukan, setujui, tolak); sebelum diproses pembeli batal sendiri
- [x] Halaman pesanan berubah langsung lewat SSE (PostgreSQL LISTEN/NOTIFY)
- [x] Webhook kurir `/v1/webhooks/shipping/:provider` + simulator kurir sandbox (`/v1/sandbox/shipments`)
- [x] Pembeli: "Sudah saya terima" (`POST /v1/orders/:order_no/complete`)
- [x] Admin UI: daftar pesanan (filter status + jumlah, cari, tanggal; kartu di HP), detail, aksi status, daftar "perlu refund"
- [x] Refund ke rekening pembeli (RFC 0019): rekening tersimpan di akun, wajib saat batal setelah dibayar, status refund di halaman pesanan, daftar refund & tolak rekening di admin
- [x] Admin: pesanan masuk dan berubah langsung tanpa refresh (`GET /v1/admin/orders/events`), notifikasi pesanan baru dibayar
- [x] Admin: cetak invoice (A4) & label pengiriman 100 × 150 mm dengan barcode resi
- [x] Email pesanan (RFC 0020): menunggu bayar, dibayar, dikirim, batal, refund; antrean dengan percobaan ulang
- [x] Pengaturan → Email: status pengirim, email uji, riwayat & kirim ulang
- [x] Front: riwayat pesanan customer
- [x] Front: detail pesanan dengan tampilan sendiri: kartu status, progres berikon, riwayat, ringkasan di kolom samping
- [x] Front: no. resi di detail pesanan + tombol "Sudah saya terima"
- [x] Ulasan produk (RFC 0016): bintang & komentar dari pesanan selesai, balas & sembunyikan di admin, saklar tampil di Pengaturan
- [x] Produk terkait di halaman produk (kategori, lalu harga terdekat)
- [x] Perjalanan paket (pickup, dalam perjalanan, diantar, gagal) dari webhook kurir, atau dari admin untuk kurir toko (RFC 0004 §6)
- [x] Panggil kurir, batalkan & pelacakan otomatis lewat Biteship / KiriminAja (RFC 0022 §4)
- [x] Pengantaran toko (RFC 0023): kurir (akun, HP, kendaraan), perjalanan berisi beberapa pesanan berurutan, serah terima, gagal antar & antar lagi
- [x] Pembeli yang menunggu giliran melihat posisi dan rute kurir, titik antaran lain, dan nomor urutnya; jalan yang sudah dilewati memudar di peta
- [x] Aplikasi kurir terpisah dari dashboard (`ui/driver`), komponen bersama di `ui/packages/ui` (RFC 0003)
- [x] Tampilan kurir di HP: tujuan berikutnya, telepon / WhatsApp / peta, bagikan lokasi, foto bukti
- [x] COD: tunai atau QRIS di tempat (bisa diuji lewat simulator sandbox), batas nilai & izin tanpa akun di Pengaturan, setoran tunai kurir ke kas dengan selisih tercatat
- [x] Front: pilih COD di checkout, kartu kurir & posisinya di peta selama menuju alamat pembeli
- [x] Riwayat pesanan mencatat "Sedang diantar" saat kurir menekan "Menuju ke sini"
- [x] Tugaskan kurir dari halaman pesanan lewat modal: gabung ke perjalanan yang belum berangkat atau buat baru (RFC 0023 §2)
- [x] Tampilan kurir: kartu tujuan berikutnya, angka hari ini (sampai, sisa, akan ditagih, uang di tangan), grafik 7 hari, ringkasan perjalanan
- [x] Desain ulang aplikasi kurir: tab Beranda / Riwayat / Akun, peta dengan panel, satu tombol utama di bawah, nominal uang cepat, tampilan desktop (RFC 0023 §4)
- [x] Rute di peta mengikuti jalan OpenStreetMap lewat OSRM sendiri, dengan jarak dan perkiraan waktu (RFC 0023 §8)
- [x] Mode demo: posisi kurir disimulasikan mengikuti rute lewat flag `PUBLIC_DEMO_GPS`; bawaannya mati, produksi memakai GPS asli (RFC 0023 §4)
- [ ] Data jalan OSRM untuk seluruh area kurir di server produksi
- [ ] Aplikasi kurir (Tauri): lokasi tetap terkirim saat layar mati, login token (menyusul)
- [ ] Uji Biteship & KiriminAja dengan akun asli
- [ ] Ukuran paket (panjang, lebar, tinggi) per produk untuk ongkir
- [x] Admin: dashboard angka penjualan (`GET /v1/admin/reports/sales?days=7|30|90`): penjualan hari ini, pesanan baru & siap dikirim, grafik harian + tabel, perbandingan periode sebelumnya, 5 produk terlaris. Penjualan = pesanan dibayar & tidak dibatalkan, per tanggal bayar WIB, termasuk ongkir

## MB — Multi Cabang (RFC 0027, konsep SA-POS)

- [x] A. Fondasi: master cabang, `branch_id` di gudang, dokumen, kas, dan jurnal, hak akses per cabang
- [x] A. Tes isolasi: admin satu cabang tidak bisa membuka data cabang lain, untuk setiap route
- [x] B1. Satu checkout berisi beberapa pesanan dengan satu pembayaran: batas waktu, lunas, kedaluwarsa, refund, dan jurnal per pesanan
- [x] B1. Promo lintas cabang dibagi prorate, kuota sekali per checkout, batal satu tidak mengubah yang lain
- [x] B2. Toko online: keterangan cabang di kartu & halaman produk, stok per cabang
- [x] B2. Pilih cabang pengirim otomatis, keranjang per cabang, ongkir dan ambil di toko per cabang
- [x] C. Pengantaran toko: alamat, wilayah, tarif, COD, kurir, perjalanan, peta, dan setoran per cabang
- [x] D. Laba rugi per cabang dan filter cabang di laporan
- [x] Filter cabang di beranda dan setiap daftar, tanpa pemilih di navbar: penjualan, stok, pembelian, kas, jurnal, dan pengguna
- [x] Biaya payment gateway dibagi ke cabang menurut nilai pesanannya
- [x] Pilihan cabang di setiap form dokumen; bayar hutang hanya melunasi cabang yang dipilih

## MT — Penjualan Toko (RFC 0029, konsep grosir SA-POS)

- [x] Penjualan langsung di toko, bayar lunas: cari/scan barang, harga bisa diubah atau didiskon, tunai ke kas, transfer/QRIS ke bank
- [x] Posting mengurangi stok yang sama dengan toko online, mencatat uang dan jurnalnya; barang yang dipesan online tidak bisa dijual
- [x] Void dan retur sebagian, dengan pilihan masuk stok lagi atau dicatat rugi
- [x] Cetak nota 72 mm
- [x] Laporan dan grafik beranda menggabungkan online dan toko, dengan pilihan kanal
- [x] Demo harian mengisi penjualan toko
- [x] Satu daftar pelanggan untuk online dan toko: belanja di toko dapat poin, dan akunnya dilanjutkan saat mendaftar online (RFC 0015)
- [x] Kredit: penjualan tempo dengan uang muka dan batas per pelanggan, pelunasan dicicil, dan laporan umur piutang

## M6 — Hardening & Deploy

- [ ] CORS dibatasi ke origin admin & front di produksi
- [ ] Rate limit checkout & webhook, batas stream SSE per pengunjung
- [ ] Monitoring & alert (error rate, webhook gagal, worker macet)
- [x] Backup database & gambar: harian, manual, dan pemulihan lewat terminal (RFC 0025)
- [x] Hapus semua transaksi atau kosongkan toko, khusus Owner, dengan backup otomatis (RFC 0025)
- [ ] Hapus data lama sampai tanggal tertentu (RFC 0025 §5)
- [x] Kirim backup otomatis ke penyimpanan di luar server (RFC 0026 §4)
- [ ] Deploy server, front, admin
- [ ] Uji beban checkout
- [x] Perbaiki deadlock stok saat checkout & kedaluwarsa bersamaan, plus test konkurensinya (RFC 0010 §4)
- [ ] Audit SEO front (Core Web Vitals, structured data)
