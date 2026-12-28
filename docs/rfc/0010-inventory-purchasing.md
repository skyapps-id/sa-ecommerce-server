# RFC 0010: Inventori & Pembelian (mengikuti SA-POS)

- **Status:** Draft
- **Penulis:** Tim SA E-commerce
- **Tanggal:** 2026-12-28
- **Terkait:** RFC 0004 §2 (stok saat ini), SA-POS RFC-003 Bagian 3 (penomoran), 5 (stok), 7 (kas, bank & kliring), 13 (retur), 14 (pembelian & supplier), 16 (laporan), 19 (kode pajak)

## Ringkasan

Back-office sa-ecommerce mengikuti konsep SA-POS. Bedanya hanya cara barang terjual: SA-POS lewat kasir, sa-ecommerce lewat pesanan online. Karena itu stok, pembelian, supplier, HPP, dan laporan memakai model yang sama dengan SA-POS: saldo stok per gudang, mutasi dengan nilai biaya, dokumen draft lalu posted, penomoran dokumen, dan pembelian yang menambah stok sekaligus menghitung HPP. Pesanan online menjadi satu jenis dokumen keluar (`issue`) di ledger yang sama.

## Latar Belakang & Motivasi

Saat ini stok hanya dua kolom di varian (`stock_on_hand`, `stock_reserved`), ditambah ledger `stock_movements` tanpa nilai uang. Akibatnya:

- Tidak ada cara mencatat **barang masuk dari supplier** selain penyesuaian manual.
- Tidak ada **HPP**, sehingga laba kotor per pesanan tidak bisa dihitung.
- Tidak ada **supplier, hutang, retur**, maupun **opname**.
- Model data berbeda dari SA-POS, sehingga toko yang memakai keduanya akan punya dua cara berpikir. Integrasi kelak juga jadi sulit.

## Tujuan

- Model stok yang sama dengan SA-POS: `warehouses`, `stock_balances` (varian × gudang), `stock_movements` bertipe (`receipt`, `issue`, `adjustment`, `return_in`, `return_out`, `transfer_in`, `transfer_out`, `reversal`) dengan `unit_cost`, `total_cost`, dan `balance_after`.
- HPP rata-rata bergerak per varian per gudang, seperti mode bawaan SA-POS. Pesanan menyimpan HPP per baris saat dibayar.
- Dokumen back-office berstatus `draft → posted` (atau `cancelled`), bernomor dari modul penomoran: **Pembelian**, **Retur Pembelian**, **Penyesuaian Stok**, **Stok Opname**, dan nanti **Transfer Gudang**.
- Master **supplier**, **hutang** dari pembelian kredit, dan **pembayaran supplier**.
- Laporan: kartu stok, nilai persediaan, pembelian, hutang, dan laba kotor per pesanan/produk.

## Bukan Tujuan

- Shift, laci kas, struk, dan printer (khusus kasir SA-POS).
- Purchase order sebelum barang datang. SA-POS pun langsung "pembelian = barang masuk". PO bisa menyusul.
- Akuntansi lengkap (jurnal, COA). Cukup kas/bank dan hutang seperti SA-POS Bagian 7 & 14.
- Sinkronisasi data dengan SA-POS. Model dibuat sama supaya integrasi nanti mudah, tapi integrasinya dibahas di RFC sendiri.

## Desain yang Diusulkan

### 1. Gudang & saldo stok (SA-POS Bagian 5)

```
warehouses       id, code, name, is_active, is_default, ships_online bool
stock_balances   id, variant_id, warehouse_id, on_hand numeric, reserved numeric, avg_cost numeric(18,4)
                 UNIQUE (variant_id, warehouse_id)
stock_movements  + movement_type, warehouse_id, unit_cost, total_cost, balance_after,
                   reference_type/id/number, reference_line_id, reversal_of_id, user_id, business_date
```

- Migrasi membuat satu gudang default, lalu memindahkan `product_variants.stock_on_hand/stock_reserved` ke `stock_balances`. Ledger lama dipetakan: `initial` → `adjustment (opening)`, `order_commit` → `issue`.
- **Reservasi pesanan tetap** seperti RFC 0004: update bersyarat pada `stock_balances` gudang pengirim pesanan online (`ships_online`, satu gudang di tahap awal).
- Saat pesanan dibayar (`issue`), HPP = `avg_cost` saat itu. Nilainya disimpan di `order_items.cogs` dan di mutasi.
- **Stok minus tidak diizinkan** untuk penjualan online; berbeda dengan SA-POS yang bisa mengizinkannya per toko.
- **Batch & kedaluwarsa (FEFO)** tidak dibuat di tahap awal. Kolom `batch_id` disiapkan nullable supaya bisa ditambahkan tanpa memecah data (pertanyaan terbuka no. 3).

### 2. Penomoran dokumen (SA-POS Bagian 3)

`document_number_configs` (format per jenis dokumen, mis. `PB/{YYYY}{MM}/{SEQ:4}`) dan `document_sequences` (penghitung per periode). Nomor diambil paling akhir di dalam transaksi posting, sehingga draft tidak menghabiskan nomor. Nomor pesanan online tetap acak (RFC 0004), karena nomor itu dilihat pembeli dan tidak boleh mudah ditebak.

### 3. Pembelian & supplier (SA-POS Bagian 14)

```
suppliers        id, code, name, tax_id, is_pkp, payment_terms_days, address, city,
                 contact_name/email/phone, bank_name/account_no/account_name, notes, is_active
purchases        id, number, supplier_id, supplier_invoice, warehouse_id, business_date, status,
                 discount, shipping, tax_mode (none|included|excluded), subtotal, discount_amount,
                 tax, total, payment_type (cash|credit), due_date, paid, notes, created_by, posted_by/at
purchase_lines   id, purchase_id, line_number, variant_id, qty, bonus_qty, unit_price, discount,
                 line_total, tax, shipping (bagian ongkir), unit_cost (saat posting)
purchase_returns, purchase_return_lines
supplier_payments, supplier_payment_allocations
```

- **Posting pembelian** menambah stok (`receipt`) dan menghitung ulang `avg_cost`. Biaya per unit = (harga − diskon baris − bagian diskon nota + bagian ongkir) ÷ (qty + bonus). PPN masuk ke HPP hanya bila toko tidak PKP, sama seperti SA-POS.
- Pembelian **tunai** langsung lunas dari akun kas/bank. Pembelian **kredit** menjadi hutang dengan jatuh tempo.
- Bila biaya baru membuat harga jual di bawah HPP, admin mendapat peringatan saat posting.
- **Retur pembelian** mengeluarkan stok dengan biaya rata-rata saat itu dan mengurangi hutang atau menjadi kas masuk.
- **Void** dokumen yang sudah posted membuat mutasi `reversal`, tidak menghapus. Void ditolak bila stoknya sudah terpakai sehingga saldo akan minus.

### 4. Penyesuaian & opname

- **Penyesuaian stok** menjadi dokumen bernomor dengan alasan per baris (`opening`, `found`, `loss`, `damage`, `scrap`, `expiry`). Fitur "atur stok" yang sekarang menjadi jalan pintas pembuat dokumen satu baris.
- **Stok opname**: pilih cakupan (semua, kategori, atau produk tertentu), qty sistem dibekukan saat mulai, hitung fisik diinput, lalu posting membuat penyesuaian sebesar selisih. Reservasi pesanan online yang sedang berjalan tidak ikut dihitung sebagai selisih.

### 5. Kas, bank & kliring payment gateway (SA-POS Bagian 7)

- `cash_accounts` (kas, bank, payment gateway) dengan buku kas, dipakai untuk pembayaran supplier dan pembelian tunai.
- **Kliring:** uang pesanan online yang dibayar lewat payment gateway tidak langsung masuk rekening. Uang itu dicairkan kemudian, dipotong MDR. Ini sama dengan kliring EDC/QRIS di SA-POS. Setiap pembayaran pesanan mencatat piutang ke akun gateway; pencairan dicatat sebagai dokumen kliring (total kotor, MDR, bersih ke bank).

### 6. Laporan (SA-POS Bagian 16)

Kartu stok per varian/gudang, nilai persediaan per tanggal, pembelian per supplier, umur hutang, laba kotor (penjualan − HPP − diskon) per pesanan, produk, dan kategori, serta biaya MDR.

### 7. Admin UI

Menu baru **Inventori** (Stok, Penyesuaian, Opname, Gudang) dan **Pembelian** (Pembelian, Retur, Supplier, Hutang). Tata letak form dokumen mengikuti back-office SA-POS: header dokumen, tabel baris dengan pencarian varian, ringkasan total, lalu Simpan draft atau Posting.

## Alternatif yang Dipertimbangkan

- **Tetap kolom stok di varian + ledger sederhana.** Ditolak karena tidak bisa memberi HPP, multi gudang, atau dokumen pembelian.
- **Langsung memakai SA-POS sebagai back-office** (e-commerce hanya kanal). Ditunda: SA-POS dirancang untuk toko fisik (station, shift), dan tidak semua klien e-commerce punya toko fisik. Dengan model yang sama, integrasi dua arah tetap terbuka.
- **HPP FIFO.** SA-POS mendukung FIFO, tapi rata-rata bergerak lebih sederhana dan cukup untuk retail online. FIFO bisa ditambahkan per toko seperti di SA-POS (`cost_layers`).

## Dampak

- **Migrasi data:** stok varian pindah ke `stock_balances`. Query katalog dan keranjang membaca saldo gudang online. Reservasi checkout (RFC 0004) berpindah tabel, tapi caranya tetap sama.
- **Kinerja:** satu join tambahan di daftar produk (saldo gudang online), dengan indeks `(variant_id, warehouse_id)`.
- **Konsistensi:** semua perubahan stok lewat dokumen atau pesanan, dan semuanya tercatat di ledger. Ledger bisa direkonsiliasi dengan saldo (pemeriksaan otomatis di test).

## Pertanyaan Terbuka

1. Perlu **multi gudang** sejak awal (mis. gudang Jakarta & Surabaya, ongkir dari gudang terdekat), atau satu gudang dulu?
2. Toko **PKP** (PPN masukan/keluaran per kode pajak seperti SA-POS Bagian 19 & 21) perlu sekarang, atau harga tetap termasuk pajak (RFC 0004 A7)?
3. Perlu **batch & tanggal kedaluwarsa** (makanan, kosmetik, obat)?
4. **Satuan beli berbeda** dari satuan jual (beli per dus isi 12, jual per pcs) seperti satuan & faktor SA-POS Bagian 4?
5. Nantinya SA-POS dan sa-ecommerce **berbagi stok** untuk toko yang punya keduanya? Jika ya, siapa pemilik stoknya?

## Rencana Implementasi

1. **Tahap 1:** gudang tunggal, `stock_balances`, mutasi bertipe dengan biaya, HPP rata-rata, HPP di `order_items`, dokumen penyesuaian, dan modul penomoran.
2. **Tahap 2:** supplier, pembelian (tunai/kredit), retur pembelian, hutang & pembayaran supplier, akun kas/bank.
3. **Tahap 3:** stok opname, laporan stok, pembelian, dan laba kotor.
4. **Tahap 4 (sesuai jawaban pertanyaan terbuka):** multi gudang & transfer, batch/kedaluwarsa, satuan beli, PPN, dan kliring payment gateway.
