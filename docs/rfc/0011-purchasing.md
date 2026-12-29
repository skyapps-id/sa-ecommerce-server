# RFC 0011: Pembelian & Supplier (mengikuti SA-POS)

- **Status:** Accepted
- **Penulis:** Tim SA E-commerce
- **Tanggal:** 2026-12-29
- **Terkait:** RFC 0010 (Inventori), RFC 0012 (Kas, Bank & Kliring), SA-POS RFC-003 Bagian 14 (pembelian & supplier), Bagian 21 (PPN masukan per baris)

## Ringkasan

Barang masuk dari supplier dicatat lewat dokumen **Pembelian**. Saat diposting, pembelian langsung menambah stok dan menghitung HPP, tanpa pesanan pembelian (PO) dan tanpa dokumen penerimaan terpisah, sama dengan SA-POS.

Pembelian bisa **tunai** atau **tempo**:
- Pembelian tempo menjadi **hutang supplier**, yang dilunasi lewat dokumen **Pembayaran Hutang**.
- Barang yang dikembalikan dicatat lewat **Retur Pembelian**, yang mengurangi stok sekaligus hutang (atau dikembalikan dalam bentuk uang).

Semua uang yang keluar atau masuk memilih **akun kas/bank** dari RFC 0012.

## Latar Belakang & Motivasi

RFC 0010 menyiapkan stok berbiaya, tapi stok hanya bisa bertambah lewat penyesuaian. Toko butuh:

- **HPP yang benar** dari nota supplier. HPP harus memperhitungkan diskon, bonus, ongkos kirim, dan PPN.
- **Catatan hutang** ke supplier, dengan jatuh tempo.
- **Harga beli terakhir** per varian, untuk mengisi form pembelian berikutnya dan menampilkan margin.

## Keputusan (2026-12-29)

- Tanpa purchase order: pembelian langsung berarti barang masuk, sama dengan SA-POS.
- Tanpa lampiran foto nota untuk tahap ini.
- Void pembelian cukup izin admin, tanpa alur persetujuan.
- Akun kas/bank dibuat versi minimal lebih dulu (RFC 0012 §1–2: `cash_accounts`, `cash_account_entries`, mesin kas). Transaksi kas, kliring, dan rekonsiliasi tetap di RFC 0012.

## Tujuan

- Master supplier.
- Dokumen pembelian `draft → posted` (atau `cancelled`), dan `voided` bila dibatalkan setelah posting. Nomor dokumen: `PB-2026-00001`.
- Perhitungan nilai & HPP per baris yang sama dengan SA-POS §129.
- Hutang supplier dan pembayaran hutang (`BH-…`), dengan alokasi ke satu atau beberapa nota.
- Retur pembelian (`RB-…`).
- Status PKP toko (toggle) yang menentukan apakah PPN masukan masuk HPP.

## Bukan Tujuan

- Purchase order dan penerimaan parsial. SA-POS pun langsung "pembelian = barang masuk". PO bisa menyusul sebagai RFC sendiri.
- Bayar dari laci kasir dan shift (khusus SA-POS).
- Faktur pajak elektronik (e-Faktur) dan laporan SPT.
- Harga beli per supplier dan katalog supplier.

## Desain yang Diusulkan

### 1. Supplier (SA-POS §127)

| Field | Wajib | Keterangan |
|---|---|---|
| `code` | ya | Unik; kosong → otomatis `SUP-0001` |
| `name` | ya | ≤ 128 karakter |
| `contact_name`, `phone`, `email`, `address` | tidak | |
| `tax_id` | tidak | NPWP supplier |
| `payment_term_days` | tidak | Tempo bawaan (mis. 30); mengisi jatuh tempo pembelian tempo |
| `bank_name`, `bank_account_no`, `bank_account_name` | tidak | Rekening tujuan saat membayar hutang |
| `notes` | tidak | |
| `is_active` | ya | Supplier nonaktif tidak muncul di pembelian baru |

- Supplier yang sudah dipakai tidak bisa dihapus (`SUPPLIER_IN_USE`), hanya dinonaktifkan.
- Supplier baru bisa didaftarkan cepat (nama + no. HP) langsung dari form pembelian.
- Supplier **opsional** di pembelian tunai, untuk belanja di pasar atau grosir tanpa nama supplier. Supplier **wajib** untuk pembelian tempo dan retur.

### 2. Dokumen pembelian (SA-POS §128)

**Header**

| Field | Keterangan |
|---|---|
| `supplier_id` | Opsional untuk tunai, wajib untuk tempo |
| `supplier_invoice_no` | No. nota supplier. Ada peringatan bila nomor yang sama sudah dipakai pembelian lain dari supplier itu. |
| `business_date` | Tanggal pembelian, tidak boleh di masa depan |
| `warehouse_id` | Gudang tujuan. Bawaan: gudang online (RFC 0010 §2). |
| `discount_kind`, `discount_value` | Diskon nota, nominal atau persen |
| `shipping_amount` | Ongkos kirim / biaya lain yang ditanggung toko |
| `tax_mode` | PPN di nota supplier: `none` (tidak ada) \| `included` (sudah termasuk harga) \| `excluded` (ditambahkan) |
| `tax_invoice_amount` | PPN sesuai faktur supplier, opsional; selisihnya dengan Σ PPN baris disimpan di `tax_adjustment` |
| `tax_enabled` | Status PKP toko saat posting, disalin supaya laporan lama tidak berubah |
| `payment_type` | `cash` (lunas saat posting) \| `credit` (tempo) |
| `cash_account_id` | Akun kas/bank pembayar, bila `cash` (RFC 0012) |
| `due_date` | Jatuh tempo, bila `credit`. Bawaan: `business_date + payment_term_days`. |
| `notes` | Catatan bebas |

**Baris**

| Field | Keterangan |
|---|---|
| `variant_id`, `uom_id`, `factor` | Barang dan satuan beli: satuan dasar atau satuan tambahan varian (RFC 0010 §1) |
| `qty` | Qty dibeli (> 0) |
| `bonus_qty` | Qty gratis dari supplier, dalam satuan yang sama (≥ 0). Menambah stok tanpa menambah nilai beli. |
| `unit_price` | Harga beli per satuan baris. Terisi otomatis dari harga beli terakhir × faktor. |
| `discount_kind`, `discount_value` | Diskon baris |
| `tax_rate` | Tarif PPN baris. Bawaan dari `store_settings.purchase_tax_rate` (11). |
| `batch_code`, `expiry_date` | Wajib untuk produk ber-batch. Satu barang dengan dua batch ditulis sebagai dua baris. |

### 3. Perhitungan nilai & HPP (SA-POS §129)

Untuk setiap baris, berurutan:

1. **Nilai baris** = `round(qty × unit_price)` − diskon baris.
2. **Diskon nota** dialokasikan ke baris secara proporsional terhadap nilai baris. Sisa pembulatan masuk ke baris bernilai terbesar.
3. **PPN baris:**
   - `excluded`: `round(nilai × tarif / 100)`, ditambahkan ke total.
   - `included`: `round(nilai × tarif / (100 + tarif))`, sudah di dalam nilai.
   - `none`: 0.

   Bila `tax_invoice_amount` diisi, selisihnya dialokasikan ke baris seperti diskon nota.
4. **Ongkos kirim** dialokasikan proporsional terhadap nilai baris setelah diskon.
5. **Biaya baris** (masuk HPP) = nilai setelah diskon − PPN (untuk `included`) + ongkos kirim teralokasi + **PPN teralokasi, hanya bila toko bukan PKP**.
6. **Biaya per satuan dasar** = biaya baris ÷ ((`qty` + `bonus_qty`) × `factor`), presisi `numeric(18,4)`. Nilai ini dipakai `Receive` (RFC 0010 §5). Barang bonus menurunkan HPP rata-rata, sesuai kenyataan.

**Total pembelian** = Σ nilai setelah diskon + PPN (bila `excluded`) + ongkos kirim + selisih faktur. Inilah yang dibayar atau menjadi hutang.

Perhitungan ada di satu fungsi Go yang juga dipakai endpoint `POST /purchases/calculate`. Dengan begitu, form admin menampilkan angka yang sama persis dengan hasil posting.

### 4. PKP & PPN masukan

- Toggle `store_settings.tax_enabled` (PKP), bawaan **mati**. `purchase_tax_rate` bawaan 11.
- PPN masukan **selalu dicatat** di pembelian (`tax_amount`), apa pun status PKP toko. Bedanya hanya apakah PPN itu juga dihitung ke HPP:

| Status toko | PPN masukan |
|---|---|
| **PKP** | Dikreditkan, sehingga **tidak** masuk HPP |
| **Non-PKP** | Tidak dapat dikreditkan, sehingga **masuk** HPP (biaya nyata toko) |

- Harga jual online tetap termasuk pajak (RFC 0004 A7). PPN keluaran dan laporan PPN masukan vs keluaran menyusul di laporan (RFC 0010 tahap 4).
- Tabel ini menjelaskan perilaku sistem, bukan nasihat pajak.

### 5. Posting & pembatalan (SA-POS §130)

**Posting** berjalan dalam satu transaksi database, dengan header dikunci `FOR UPDATE`:

1. Validasi: gudang aktif, qty > 0, batch untuk produk ber-batch, supplier wajib bila `credit`.
2. Hitung ulang nilai (§3) dari data tersimpan. Angka dari klien tidak dipercaya.
3. `Receive` per baris ke gudang tujuan, dengan mutasi `receipt` (`reference_type = purchase`).
4. Perbarui `product_variants.last_purchase_cost` (per satuan dasar, sebelum PPN) dan `last_purchase_at`.
5. Untuk `cash`: buat pembayaran hutang lunas otomatis dari `cash_account_id` (§6). Untuk `credit`: total menjadi hutang.
6. Ambil nomor `PB-…`, paling akhir.

Setelah posting, admin melihat daftar barang yang **harga jualnya di bawah HPP baru** atau **marginnya turun**, dengan tautan ke form produk. Harga jual tidak diubah otomatis.

**Void** (pembatalan pembelian yang sudah diposting):
- Hanya bisa bila **belum ada pembayaran** selain pelunasan otomatis (yang ikut dibatalkan), dan **stoknya masih utuh**:
  - rata-rata: `qty_on_hand` sel ≥ qty pembelian;
  - FIFO: layer pembelian itu belum terpakai sama sekali.
- `Reverse` semua mutasi pembelian. Untuk rata-rata, `avg_cost` dihitung mundur.
- Bila stok sudah terjual, void ditolak (`PURCHASE_STOCK_USED`). Koreksinya lewat retur pembelian atau penyesuaian.

### 6. Hutang & pembayaran (SA-POS §131)

- Pembelian `credit` punya `paid_amount`, dengan status turunan `unpaid → partial → paid`.
- **Pembayaran Hutang** (`supplier_payments`, nomor `BH-…`) adalah dokumen tersendiri, langsung terposting saat disimpan. Isinya:
  - supplier dan tanggal;
  - metode: `cash`, `transfer`, `other`, atau `return` (`return` hanya dibuat oleh retur pembelian);
  - **akun kas/bank** asal uang (RFC 0012), referensi, dan jumlah;
  - **alokasi** ke satu atau beberapa nota. Bawaan: jatuh tempo paling awal dulu.
- Total alokasi ≤ jumlah bayar ≤ total hutang supplier itu (`PAYMENT_EXCEEDS_DEBT`).
- Setiap pembayaran membawa `client_id` (idempotency). Kirim ulang tidak membuat pembayaran kedua.
- Pembayaran tidak bisa diubah. Salah input → **batalkan** dengan alasan. Alokasinya dilepas, dan saldo akun dikembalikan dengan entri `reversal` (RFC 0012).
- **Daftar hutang** per supplier: total hutang, sudah jatuh tempo, dan akan jatuh tempo dalam 7 hari. Dashboard admin menampilkan hutang yang jatuh tempo.

### 7. Retur pembelian (SA-POS §132)

**Header:**
- supplier (wajib), gudang, tanggal;
- pembelian asal (opsional);
- cara penyelesaian (`settlement`):
  - `reduce_debt`: memotong hutang;
  - `cash_refund`: supplier mengembalikan uang ke akun kas/bank;
  - `replacement`: diganti barang. Barang penggantinya masuk lewat pembelian baru berharga 0 atau sebagai bonus.

Nomor dokumen: `RB-…`.

**Baris:** barang, batch (wajib untuk produk ber-batch), satuan, qty, dan **nilai retur per satuan**. Bawaan nilai retur: harga beli di pembelian asal, atau harga beli terakhir.

**Posting:**
- Membuat mutasi `return_out`. Stok keluar sesuai metode HPP, dan tidak boleh minus.
- Selisih antara nilai retur dan HPP stok yang keluar dicatat di dokumen (`cogs_amount`), untuk laporan laba kotor.
- `reduce_debt`: dibuat Pembayaran Hutang bermetode `return` (tanpa uang keluar) senilai retur, dialokasikan ke hutang supplier itu.
- `cash_refund`: entri `supplier_refund` ke akun kas/bank yang dipilih (RFC 0012).

### 8. Skema database

Sama dengan SA-POS §133, dengan tiga perubahan:
- tanpa `shift_id` / `from_drawer`;
- PPN per baris (`tax_rate`, `tax_amount` di baris);
- kolom rekening di supplier.

```
suppliers                      id, code UK, name, contact_name, phone, email, address, tax_id,
                               payment_term_days, bank_name, bank_account_no, bank_account_name,
                               notes, is_active, created_at, updated_at
purchases                      id, number UK (saat posting), supplier_id, supplier_invoice_no, warehouse_id,
                               business_date, status (draft|posted|cancelled|voided), discount_kind,
                               discount_value, shipping_amount, tax_mode, tax_enabled, tax_invoice_amount,
                               tax_adjustment, subtotal_amount, tax_amount, total_amount, payment_type,
                               cash_account_id, due_date, paid_amount, notes, created_by, posted_by/at,
                               voided_by/at, void_reason, created_at, updated_at
purchase_lines                 id, purchase_id, line_number, variant_id, uom_id, factor, qty, bonus_qty,
                               unit_price, discount_kind, discount_value, tax_rate, line_amount, tax_amount,
                               shipping_amount, batch_code, expiry_date, batch_id, unit_cost_base
supplier_payments              id, client_id UK, number UK, supplier_id, business_date, method, reference,
                               amount, cash_account_id, status (posted|voided), void_reason, created_by, created_at
supplier_payment_allocations   supplier_payment_id, purchase_id, amount
purchase_returns               id, number UK, supplier_id, warehouse_id, purchase_id, business_date, settlement,
                               refund_cash_account_id, total_amount, cogs_amount, status, notes, ...
purchase_return_lines          id, purchase_return_id, line_number, variant_id, batch_id, uom_id, factor, qty,
                               unit_value, line_amount, unit_cost_base
product_variants               + last_purchase_cost numeric(18,4), last_purchase_at date
store_settings                 + tax_enabled boolean, purchase_tax_rate numeric(5,2)
```

### 9. API

| Method & path | Isi |
|---|---|
| `GET/POST /v1/admin/suppliers` · `GET/PUT/DELETE /{id}` · `POST /{id}/deactivate` | §1 |
| `GET/POST /v1/admin/purchases` · `GET/PUT/DELETE /{id}` · `POST /{id}/post` · `/cancel` · `/void` | §2, §5 |
| `POST /v1/admin/purchases/calculate` | Hitung total & biaya per baris tanpa menyimpan (pratinjau form) |
| `GET /v1/admin/payables` | Hutang per supplier & jatuh tempo |
| `GET/POST /v1/admin/supplier-payments` · `GET /{id}` · `POST /{id}/void` | §6 |
| `GET/POST /v1/admin/purchase-returns` · `GET/PUT/DELETE /{id}` · `POST /{id}/post` · `/cancel` | §7 |

Kode error baru:
- `SUPPLIER_IN_USE` (409);
- `PURCHASE_STOCK_USED` (409), `PURCHASE_HAS_PAYMENTS` (409);
- `PAYMENT_EXCEEDS_DEBT` (400).

Nomor nota supplier yang sama bukan error. Peringatannya dikirim sebagai `warnings` di respons sukses.

### 10. Admin UI

Menu **Pembelian**:
- **Pembelian**:
  - daftar dengan filter supplier, status, dan status bayar (keduanya boleh beberapa: `status=draft,posted`);
  - form dengan tabel baris (cari varian, satuan, qty, bonus, harga, diskon, PPN, batch);
  - ringkasan total di samping.
- **Retur Pembelian**.
- **Hutang**: daftar per supplier, lalu bayar dengan alokasi.
- **Supplier**.

Form produk menampilkan **harga beli terakhir dan margin**.

## Alternatif yang Dipertimbangkan

- **PO → penerimaan → faktur** (modul `goods` di `erp-be`). Ditolak untuk tahap ini: terlalu berat untuk toko kecil, dan SA-POS pun tidak memakainya.
- **PPN per nota, bukan per baris.** Ditolak: barang bebas PPN dan barang kena PPN sering ada di satu nota. SA-POS juga sudah pindah ke PPN per baris (Bagian 21).
- **Hutang sebagai kolom di pembelian saja, tanpa dokumen pembayaran.** Ditolak: tidak ada bukti pembayaran, dan tidak bisa membayar beberapa nota sekaligus.

## Dampak

- **Bergantung pada RFC 0012:** pembayaran memilih akun kas/bank. Tabel `cash_accounts` dan mesin posting kas dibuat lebih dulu (tahap awal RFC 0012), atau bersamaan dengan RFC ini.
- **Penomoran:** jenis dokumen `PURCHASE`, `PURCHASE_RETURN`, dan `SUPPLIER_PAYMENT` ditambahkan ke seed penomoran (RFC 0010 §10).
- **Laporan:** pembelian per supplier, umur hutang, dan laba kotor memakai HPP dari RFC ini.

## Catatan implementasi

- Pembayaran dengan alokasi manual harus berjumlah sama dengan nominal bayar. Tanpa alokasi, pembayaran dialokasikan ke nota dengan jatuh tempo paling awal.
- `product_variants.barcode` (opsional, unik, 8/12/13/14 angka) dipakai untuk scan. Pencarian barang yang berformat barcode hanya mencocokkan barcode atau SKU yang persis sama, bukan nama. Scan pertama menambah baris dengan jumlah 1; scan ulang menambah 1 ke baris yang sama. Barcode kemasan besar (dus) belum ada: barcode selalu berarti satuan dasar.
- `last_purchase_cost` adalah harga beli per satuan dasar sebelum PPN (harga nota ÷ faktor), untuk mengisi form berikutnya. HPP per baris tetap di `purchase_lines.unit_cost_base`.
- Peringatan setelah posting (`price_alerts`): harga jual di bawah HPP baru, atau harga beli naik dibanding pembelian terakhir.
- Pembelian tunai membuat pembayaran `BH-…` otomatis (`client_id = purchase:<id>`). Pembayaran itu hanya batal lewat void pembelian.
- Retur `reduce_debt` gagal dengan `PAYMENT_EXCEEDS_DEBT` bila hutang supplier lebih kecil dari nilai retur; pilih `cash_refund`.

## Rencana Implementasi

1. Supplier, pembelian `draft → posted` dengan perhitungan §3, harga beli terakhir, dan pratinjau `calculate`.
2. Hutang dan pembayaran hutang. Membutuhkan `cash_accounts` dari RFC 0012.
3. Void pembelian dan retur pembelian.
4. Admin UI menu Pembelian, ditambah margin di form produk.
