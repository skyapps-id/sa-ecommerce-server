# RFC 0012: Kas, Bank & Kliring Payment Gateway (mengikuti SA-POS)

- **Status:** Accepted
- **Penulis:** Tim SA E-commerce
- **Tanggal:** 2026-12-29
- **Terkait:** RFC 0004 §5 (pembayaran), RFC 0010 (Inventori), RFC 0011 (Pembelian & Supplier), SA-POS RFC-003 Bagian 7 (kas, bank & biaya)

## Ringkasan

RFC ini mencatat uang toko di luar sistem pembayaran pesanan: rekening bank, kas tunai, dan saldo dompet digital. Yang dicatat:

- saldo setiap akun;
- perpindahan uang antar akun;
- **biaya operasional**;
- **pencairan dana payment gateway** ke rekening (dipotong MDR).

Bersama HPP dari RFC 0010 dan pembelian dari RFC 0011, laporan bisa menghitung laba bersih.

Seperti SA-POS, ini **buku kas sederhana**. Jurnal, bagan akun, dan neraca dibuat terpisah dari dokumen di sini oleh [RFC 0017](0017-general-ledger.md). Bedanya dengan SA-POS:
- Tidak ada laci kasir dan shift.
- Uang penjualan selalu datang lewat payment gateway. Karena itu **kliring** (dana cair belakangan, dipotong MDR) menjadi jalur utama uang masuk.

## Latar Belakang & Motivasi

Saat ini pesanan berstatus "dibayar" begitu gateway mengirim notifikasi. Tetapi:

- Dana baru masuk rekening **T+1 sampai T+3**, **dipotong MDR** (mis. QRIS 0,7%, VA Rp 4.000 per transaksi). Toko tidak tahu berapa yang sudah cair, berapa yang belum, dan berapa total potongannya.
- Refund pesanan batal (`needs_refund`) ditandai "selesai" tanpa catatan dari akun mana uangnya keluar.
- Pembayaran supplier (RFC 0011) butuh akun asal uang.
- Biaya seperti ongkir yang dibayar ke kurir, iklan, gaji, dan sewa gudang tidak tercatat. Akibatnya laba bersih tidak bisa dihitung.

## Tujuan

- **Akun kas & bank** dengan saldo, dirawat dari buku besar kas yang *append-only* (pola yang sama dengan saldo & mutasi stok).
- **Transaksi kas:** biaya, pendapatan lain, modal pemilik, prive, mutasi antar akun, dan penyesuaian saldo.
- **Kategori biaya**, termasuk biaya khas toko online: MDR, ongkir ke kurir, dan iklan marketplace/media sosial.
- **Kliring payment gateway:**
  - setiap pembayaran pesanan yang lunas menjadi item **belum cair**;
  - dokumen **Pencairan** mencatat dana masuk ke rekening, dengan nilai bruto, MDR, dan neto.
- **Refund** pesanan tercatat sebagai uang keluar dari akun, atau sebagai potongan di pencairan berikutnya.
- **Rekonsiliasi bank** terhadap rekening koran.

## Bukan Tujuan

- Laci kasir, shift, modal awal shift, dan setoran (khusus SA-POS).
- Jurnal umum, bagan akun (COA), neraca, dan laporan arus kas format akuntansi (lihat [RFC 0017](0017-general-ledger.md)).
- Impor otomatis mutasi rekening / API bank. Rekonsiliasi dilakukan dengan mencentang secara manual, seperti SA-POS v1.
- Tarik otomatis laporan settlement dari API gateway. Bisa menyusul per adapter (DOKU, Midtrans), karena model datanya sudah mendukung.

## Desain yang Diusulkan

### 1. Akun kas & bank (SA-POS §66)

| Field | Keterangan |
|---|---|
| `code`, `name` | Unik; mis. `KAS` "Kas Toko", `BCA` "Rekening BCA" |
| `type` | `cash` (uang fisik) \| `bank` (rekening) \| `ewallet` (saldo dompet digital / saldo merchant) |
| `bank_name`, `account_number`, `account_holder` | Untuk `bank` / `ewallet` |
| `balance` | Saldo berjalan. Dirawat mesin posting, tidak diisi manual. |
| `is_active`, `is_system` | Akun `KAS` "Kas Toko" adalah data bawaan |

- Saldo awal diisi saat akun dibuat, dan menjadi entri `opening`.
- Akun `cash` **tidak boleh minus** (`CASH_ACCOUNT_INSUFFICIENT`). Akun `bank`/`ewallet` boleh minus, dengan peringatan.
- Akun tidak pernah dihapus. Akun hanya bisa dinonaktifkan bila saldonya 0 (`CASH_ACCOUNT_IN_USE`). Akun nonaktif tidak menerima transaksi baru (`CASH_ACCOUNT_INACTIVE`).
- Jenis akun tidak bisa diubah setelah akun punya entri.
- `store_settings.default_cash_account_id`: akun bawaan di form pembayaran supplier dan refund.

### 2. Buku besar kas (SA-POS §67)

Setiap perubahan saldo adalah satu baris `cash_account_entries`. Baris tidak pernah diubah atau dihapus; koreksi selalu dengan entri baru. Kolomnya:
- akun dan `amount` (bertanda);
- `entry_type`;
- dokumen sumber (`reference_*`);
- `balance_after`;
- `occurred_at`, `business_date`, `user_id`, `notes`.

| `entry_type` | Arah | Sumber |
|---|:-:|---|
| `opening` | + | Saldo awal akun |
| `sales_settlement` | + | Pencairan dana gateway (neto), atau pembayaran pesanan ke metode tanpa kliring (§5) |
| `customer_refund` | − | Refund pesanan dari akun (§6) |
| `supplier_payment` | − | Bayar hutang atau pembelian tunai (RFC 0011 §6) |
| `supplier_refund` | + | Retur pembelian dengan uang kembali (RFC 0011 §7) |
| `expense`, `other_income`, `capital_in`, `owner_draw`, `account_out`, `account_in`, `transfer_out`, `transfer_in`, `adjustment` | ± | Transaksi kas (§3) |
| `reversal` | ± | Pembatalan dokumen: kebalikan entri asal |

**Posting** sama dengan stok:
- Berjalan di dalam transaksi database dokumen sumbernya.
- Akun dikunci `SELECT … FOR NO KEY UPDATE`, berurutan menurut `id` (penting untuk mutasi antar dua akun). Entri ditulis, lalu saldo diperbarui. Bukan `FOR UPDATE`: dokumen yang menunjuk akun sudah memegang `KEY SHARE` lewat foreign key, sehingga dua dokumen akan saling menunggu (deadlock).
- Akun dikunci **paling akhir**, setelah stok, hutang, dan nomor dokumen, supaya kuncinya hanya dipegang sebentar sampai commit. Tidak ada panggilan ke luar (gateway, kurir) selama akun terkunci.
- Paket `internal/usecase/cashengine` diport dari `cash_engine` SA-POS.
- Test memeriksa bahwa saldo sama dengan Σ entri.

### 3. Transaksi kas (SA-POS §68)

Satu dokumen bernomor `KB-2026-00001` yang **langsung terposting**. Aturannya:
- Membawa `client_id` (idempotency).
- Tanggal bisnis tidak boleh di masa depan.
- Tidak bisa diubah. Salah input → **batalkan** (alasan wajib) → entri `reversal`.

| Jenis | Isi | Efek saldo |
|---|---|---|
| `expense` (biaya) | Kategori biaya, akun, jumlah, dibayar ke, keterangan | akun − |
| `other_income` (pendapatan lain) | Mis. cashback marketplace, jual kardus | akun + |
| `transfer` (mutasi antar akun) | Akun asal → akun tujuan (mis. tarik saldo e-wallet ke BCA) | asal −, tujuan + |
| `capital_in` (modal pemilik) | Pemilik menambah uang ke toko | akun + |
| `owner_draw` (prive) | Pemilik mengambil uang toko | akun − |
| `account_out` (bayar aset, pinjaman, PPN) | Uang keluar yang bukan biaya; memilih akun tujuan di bagan akun | akun − |
| `account_in` (terima pinjaman, jual aset) | Uang masuk yang bukan pendapatan; memilih akun asalnya | akun + |
| `adjustment` (penyesuaian saldo) | Isi saldo sebenarnya; selisihnya dicatat dengan alasan | ± selisih |

Modal, prive, `account_out`, dan `account_in` bukan biaya atau pendapatan, sehingga tidak memengaruhi laba.

`account_out` dan `account_in` hanya menerima akun aset atau kewajiban yang aktif dan tidak dijaga buku lain (RFC 0017 A5); akunnya disimpan di `cash_transaction_accounts`. Hutang ongkir kurir dibayar lewat biaya **Ongkos Kirim ke Kurir**. Bunga pinjaman adalah biaya: buat kategorinya, lalu arahkan ke akun Beban Bunga di Pengaturan → Akuntansi. Menjual aset di atas atau di bawah nilai bukunya memerlukan jurnal manual untuk laba atau ruginya.

### 4. Kategori biaya (SA-POS §69)

Kategori bisa ditambah, diganti nama, atau dinonaktifkan, tapi tidak dihapus. Kategori bawaan (`is_system`):
- Biaya Payment Gateway (MDR)
- Ongkos Kirim ke Kurir
- Iklan & Promosi
- Gaji & Upah
- Sewa
- Listrik, Air & Internet
- Kemasan (kardus, bubble wrap, lakban)
- Transportasi
- Biaya Bank & Admin
- Pajak & Retribusi
- Lain-lain

**Ongkir:** ongkir yang dibayar pembeli adalah uang titipan untuk kurir. Uang itu masuk bersama pembayaran pesanan, lalu keluar saat toko membayar kurir atau aggregator (mis. tagihan Biteship). Pembayaran ke kurir dicatat sebagai biaya kategori "Ongkos Kirim ke Kurir". Laporan laba menampilkan **ongkir diterima vs ongkir dibayar**, sehingga selisih ongkir (subsidi atau untung) terlihat.

### 5. Kliring payment gateway (SA-POS §70)

**Kanal pembayaran** (`payment_channels`) mengatur cara uang setiap metode masuk ke buku kas. Satu baris per `provider + method` (mis. `doku + VIRTUAL_ACCOUNT_BCA`, `sandbox + SANDBOX_QRIS`). Kanal baru dibuat otomatis saat pertama kali dipakai, lalu bisa diatur admin.

| Field | Keterangan |
|---|---|
| `provider`, `method`, `label` | Identitas kanal, mis. "QRIS (DOKU)" |
| `requires_clearing` | Dana cair belakangan lewat pencairan. Bawaan **ya** untuk semua metode gateway. |
| `mdr_percent`, `mdr_flat` | Perkiraan potongan: persen dari bruto **dan/atau** nominal tetap per transaksi (VA biasanya nominal tetap) |
| `cash_account_id` | Akun tujuan dana (mis. Rekening BCA) |

**Alur:**

1. **Pembayaran lunas** (`payments.status = paid`):
   - Kanal `requires_clearing`: pembayaran menjadi **item belum cair** (`payments.clearing_settlement_id` kosong).
   - Kanal tanpa kliring: langsung diposting sebagai entri `sales_settlement` ke akunnya.
2. **Pencairan** (`clearing_settlements`, nomor `PC-…`), di menu Kas & Bank → Pencairan:
   - Pilih kanal (atau semua kanal satu provider, karena gateway biasanya mencairkan sekaligus per hari).
   - Item belum cair ditampilkan per **tanggal bayar**. Admin mencentang per tanggal atau per pesanan.
   - Isi tanggal dana masuk, akun tujuan, no. referensi mutasi bank, dan **potongan**. Potongan terisi otomatis `Σ round(bruto × mdr_percent / 100) + mdr_flat` per item, dan bisa diubah sesuai laporan gateway (`fee_expected` menyimpan perkiraannya).
   - **Posting** → entri `sales_settlement` sebesar **neto** ke akun, dan item ditandai cair. Potongan dilaporkan sebagai biaya "Biaya Payment Gateway (MDR)", tanpa entri kas (uang itu tidak pernah masuk rekening).
   - **Batalkan** (alasan wajib) → entri `reversal`, dan item kembali belum cair. Ditolak bila entrinya sudah direkonsiliasi.
3. **Outstanding** per kanal: jumlah dan nilai belum cair, tanggal tertua, dan yang lewat **3 hari** (perlu ditanyakan ke gateway). Tampil di halaman Pencairan dan dashboard.

**Aturan:**
- Bruto harus > 0 dan potongan ≤ bruto (`CLEARING_INVALID_AMOUNT`).
- Item yang sudah cair atau sudah dipilih dokumen lain ditolak (`CLEARING_ITEM_TAKEN`). Item dikunci `FOR UPDATE`.
- Mengubah `requires_clearing` hanya berlaku untuk pembayaran berikutnya. Penandanya disalin ke pembayaran saat lunas.
- Pembayaran dobel atau terlambat yang berujung `needs_refund` tetap menjadi item belum cair, karena uangnya memang masuk. Refundnya dicatat terpisah (§6).

### 6. Refund pesanan

Rekening tujuan pembeli dan status refund diatur di [RFC 0019](0019-refunds.md).

Saat admin menandai refund selesai (`POST /admin/orders/{no}/refund-done`), admin memilih cara refund:

| Cara | Efek |
|---|---|
| **Dari akun** (transfer manual ke pembeli) | Entri `customer_refund` dari akun yang dipilih |
| **Lewat gateway** (refund di dashboard gateway) | Item **negatif** belum cair, yang dipotong dari pencairan berikutnya kanal itu (seperti `sale_return_refunds` di SA-POS) |

Jumlah refund bawaan sama dengan jumlah yang dibayar, dan bisa diubah untuk refund sebagian. Refund tercatat di riwayat pesanan.

### 7. Rekonsiliasi bank (SA-POS §67.1)

Untuk akun `bank` / `ewallet`:

1. **Buat** rekonsiliasi (`draft`): akun, tanggal rekening koran, saldo akhir rekening koran. Saldo awalnya = saldo akhir rekonsiliasi terakhir yang sudah selesai. Hanya boleh satu draft per akun.
2. **Centang** entri buku kas yang muncul di rekening koran. Satu entri hanya bisa masuk satu rekonsiliasi.
3. **Selisih** = saldo rekening koran − (saldo awal + Σ entri dicentang). Biaya admin atau bunga bank yang belum tercatat dibuat dari layar ini sebagai transaksi kas, lalu langsung dicentang.
4. **Selesaikan** hanya bila selisih 0 (`RECONCILIATION_UNBALANCED`). Entri yang dicentang menjadi terkunci.
5. **Buka kembali** hanya untuk rekonsiliasi terakhir akun itu (`RECONCILIATION_NOT_LATEST`).

Dokumen sumber yang entrinya sudah direkonsiliasi tidak bisa dibatalkan (`ENTRY_RECONCILED`). Nomor dokumen: `REK-…`.

### 8. Skema database

Sama dengan SA-POS §71. Perbedaannya:
- tanpa entri laci dan shift;
- tabel kanal pembayaran;
- pencairan merujuk `payments` pesanan.

```
cash_accounts                 id, code UK, name, type, bank_name, account_number, account_holder,
                              balance numeric(18,2), is_active, is_system, created_at, updated_at,
                              CHECK (type <> 'cash' OR balance >= 0)
cash_account_entries          id, cash_account_id, entry_type, amount (bertanda, ≠ 0), balance_after,
                              reference_type, reference_id, reference_number, occurred_at, business_date,
                              user_id, notes
expense_categories            id, name (unik tanpa huruf besar/kecil), is_active, is_system, ...
cash_transactions             id, client_id UK, number UK, type, business_date, cash_account_id,
                              to_cash_account_id, expense_category_id, amount, counted_balance, payee,
                              description, status (posted|voided), void_reason, created_by, voided_by/at, created_at
payment_channels              id, provider, method, label, requires_clearing, mdr_percent numeric(5,2),
                              mdr_flat numeric(18,2), cash_account_id, is_active, UNIQUE (provider, method)
payments                      + requires_clearing boolean, clearing_settlement_id, fee_expected
order_refunds                 id, order_id, amount, via (account|gateway), cash_account_id, payment_id,
                              clearing_settlement_id, note, created_by, created_at
clearing_settlements          id, client_id UK, number UK, provider, received_date, cash_account_id,
                              gross_amount, fee_amount, fee_expected, net_amount, reference_no, notes,
                              status (posted|cancelled), cancelled_reason/by/at, created_by, created_at,
                              CHECK (fee_amount <= gross_amount AND net_amount = gross_amount - fee_amount)
clearing_settlement_lines     id, settlement_id, payment_id | order_refund_id, order_no, paid_date, amount (bertanda)
bank_reconciliations          seperti SA-POS
bank_reconciliation_lines     seperti SA-POS
store_settings                + default_cash_account_id
```

Data bawaan dibuat lewat seed:
- akun `KAS`;
- kategori biaya;
- penomoran `CASH_TX` (`KB`), `CLEARING_SETTLEMENT` (`PC`), `BANK_RECONCILIATION` (`REK`).

### 9. API

| Method & path | Isi |
|---|---|
| `GET/POST /v1/admin/cash-accounts` · `PUT /{id}` · `POST /{id}/activate` · `/deactivate` | §1 |
| `GET /v1/admin/cash-accounts/{id}/entries?from=&to=&page=` | Buku kas dengan saldo berjalan |
| `GET/POST /v1/admin/cash-transactions` · `GET /{id}` · `POST /{id}/void` | §3 |
| `GET/POST /v1/admin/expense-categories` · `PUT /{id}` | §4 |
| `GET /v1/admin/payment-channels` · `PUT /{id}` | §5 |
| `GET /v1/admin/clearing/outstanding` · `GET /v1/admin/clearing/pending?provider=&channel_id=` | §5: ringkasan belum cair, item per tanggal |
| `GET/POST /v1/admin/clearing-settlements` · `GET /{id}` · `POST /{id}/cancel` | §5 |
| `POST /v1/admin/orders/{no}/refund-done` (diperluas: `via`, `amount`, `cash_account_id`) | §6 |
| `GET/POST /v1/admin/bank-reconciliations` · `GET/PUT/DELETE /{id}` · `GET /{id}/candidates` · `POST /{id}/tick` · `/complete` · `/reopen` | §7 |

Kode error baru:
- `CASH_ACCOUNT_INSUFFICIENT`, `CASH_ACCOUNT_INACTIVE`, `CASH_ACCOUNT_IN_USE`;
- `EXPENSE_CATEGORY_REQUIRED`;
- `CLEARING_INVALID_AMOUNT`, `CLEARING_ITEM_TAKEN`;
- `RECONCILIATION_UNBALANCED`, `RECONCILIATION_NOT_LATEST`, `RECONCILIATION_DRAFT_EXISTS`;
- `ENTRY_RECONCILED`.

### 10. Admin UI

Menu **Kas & Bank**:
- **Akun**: saldo semua akun, tambah/ubah/nonaktifkan, dan buku kas per akun dengan saldo berjalan.
- **Transaksi Kas**: daftar dengan filter jenis/akun/status (status boleh beberapa; begitu juga pembayaran supplier, pencairan, dan rekonsiliasi). Tombol **Catat** per jenis; modal, prive, dan penyesuaian saldo hanya untuk pemilik.
- **Pencairan**: outstanding per kanal → pilih item per tanggal → posting, beserta riwayatnya.
- **Rekonsiliasi Bank**.
- **Kategori Biaya**.

**Pengaturan → Pembayaran** menambah daftar kanal dengan MDR dan akun tujuan. Dialog refund pesanan menambah pilihan cara refund dan akun.

Dashboard menampilkan:
- saldo kas & bank;
- dana belum cair;
- hutang jatuh tempo (RFC 0011).

### 11. Laporan (tahap 4 RFC 0010)

- **Laba kotor** = penjualan (tanpa ongkir) − diskon − HPP (`order_items.cogs_amount`) − HPP retur.
- **Laba bersih** = laba kotor + pendapatan lain − biaya (termasuk MDR dan ongkir ke kurir) + ongkir diterima.
- **Buku kas** per akun dan per periode, **biaya per kategori**, **MDR per kanal**, dan **dana belum cair**.

## Alternatif yang Dipertimbangkan

- **Pembayaran pesanan langsung menambah saldo rekening saat lunas.** Ditolak: saldo di sistem akan lebih besar dari rekening sebenarnya sampai dana cair, dan MDR tidak pernah tercatat.
- **Akun "saldo gateway" (ewallet) yang menerima bruto, lalu mutasi ke bank.** Ditolak sebagai bawaan: gateway seperti DOKU mencairkan langsung ke rekening, sehingga akun perantara hanya menambah langkah. Toko yang menahan saldo di gateway tetap bisa membuat akun `ewallet` sebagai tujuan kanal.
- **Akuntansi penuh (jurnal & COA) sebagai pengganti buku kas.** Ditolak: buku kas tetap sumbernya. Akuntansi menyusul di atasnya lewat [RFC 0017](0017-general-ledger.md).

## Dampak

- **Pembayaran pesanan:** saat lunas, kolom `requires_clearing` dan `fee_expected` diisi dari kanal. Tidak ada perubahan alur bagi pembeli.
- **Refund:** dialog refund admin bertambah dua isian (cara dan akun).
- **RFC 0011:** pembayaran supplier dan pembelian tunai memakai `cash_accounts` dan mesin kas dari RFC ini. Karena itu tabel akun dan mesin kas dibuat lebih dulu atau bersamaan dengan pembelian.

## Pertanyaan Terbuka

1. Gateway yang akan dipakai klien pertama (DOKU) mencairkan **per transaksi atau per hari**? Ini menentukan pengelompokan bawaan di layar pencairan.
2. Perlu **impor laporan settlement** (CSV dari dashboard gateway) untuk mencocokkan item secara otomatis?
3. Siapa yang boleh mencatat modal, prive, dan penyesuaian saldo? Admin saat ini hanya punya satu peran. Perlu peran "pemilik" terpisah (RFC 0006)?

## Catatan implementasi

- **Rekonsiliasi:** centang disimpan di kolom `cash_account_entries.reconciliation_id`, bukan tabel `bank_reconciliation_lines`. Satu entri otomatis hanya bisa masuk satu rekonsiliasi. Daftar entrinya di `GET /{id}/entries` (bukan `/candidates`), dan biaya atau bunga bank dicatat lewat `POST /{id}/adjust`.
- **Entri yang sudah dicentang**, juga di rekonsiliasi yang masih draf, mengunci dokumen sumbernya (`ENTRY_RECONCILED`). Aturan ini ada di mesin kas, sehingga berlaku juga untuk pembayaran supplier dan pembelian tunai.
- **Perkiraan potongan** dihitung dari pengaturan kanal saat ini, tidak disalin ke pembayaran. Mengubah MDR ikut mengubah perkiraan item yang belum cair. `clearing_settlements.fee_expected` menyimpan perkiraan saat pencairan diposting.
- **Kanal tanpa kliring** memposting bruto ke akunnya saat pesanan lunas. Bila akun itu nonaktif, pembayaran kembali menunggu pencairan, supaya pembayaran pembeli tidak pernah ditolak.
- **Pencairan** untuk satu provider, boleh mencakup beberapa kanal, paling banyak 2.000 item.
- **Pembayaran lama** yang sudah lunas sebelum migrasi ditandai belum cair.
- `store_settings.default_cash_account_id` tidak dibuat. Form memilih akun kas lebih dulu, dan pencairan memakai akun tujuan kanal.
- Modal, prive, dan penyesuaian saldo terbuka untuk semua admin sampai pertanyaan terbuka no. 3 diputuskan.
- Di menu admin, kategori biaya ada di **Master Data**.

## Rencana Implementasi

Tahap 1–5 selesai. Laporan (§11) ada di RFC 0014.


1. `cash_accounts`, buku besar kas, mesin posting kas, dan seed akun `KAS`. Dibuat bersama RFC 0011 tahap 2.
2. Transaksi kas dan kategori biaya.
3. Kanal pembayaran, item belum cair, pencairan, dan refund lewat akun atau gateway.
4. Rekonsiliasi bank.
5. Admin UI menu Kas & Bank, dan widget dashboard.
