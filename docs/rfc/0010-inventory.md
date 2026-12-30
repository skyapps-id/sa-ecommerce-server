# RFC 0010: Inventori (mengikuti SA-POS)

- **Status:** Accepted
- **Penulis:** Tim SA E-commerce
- **Tanggal:** 2026-12-28, direvisi 2026-12-29 (pertanyaan terbuka no. 1–4 diputuskan)
- **Terkait:** RFC 0004 §2 (reservasi stok checkout), RFC 0011 (Pembelian & Supplier), RFC 0012 (Kas, Bank & Kliring), SA-POS RFC-003 Bagian 3 (penomoran), 4 §37 (satuan), 5 (stok)

## Ringkasan

Back-office sa-ecommerce memakai model stok SA-POS. Bedanya hanya cara barang terjual: SA-POS lewat kasir, sa-ecommerce lewat pesanan online. Karena itu modelnya sama:

- gudang;
- saldo per sel stok (varian × gudang × batch);
- buku besar mutasi dengan nilai HPP, ditulis oleh satu mesin posting;
- HPP rata-rata atau FIFO per produk;
- batch & kedaluwarsa dengan FEFO;
- satuan per varian;
- dokumen stok bernomor `draft → posted`.

Pesanan online memakai mesin posting yang sama: checkout memesan stok, pembayaran mengeluarkannya, dan batal membalik mutasinya.

Pembelian dan supplier dibahas di **RFC 0011**. Kas, bank, dan pencairan payment gateway dibahas di **RFC 0012**.

## Latar Belakang & Motivasi

Sebelum RFC ini, stok hanya dua kolom di varian (`stock_on_hand`, `stock_reserved`), ditambah ledger `stock_movements` tanpa nilai uang. Akibatnya:

- Tidak ada cara mencatat barang masuk dari supplier selain penyesuaian manual.
- Tidak ada HPP, sehingga laba kotor per pesanan tidak bisa dihitung.
- Tidak ada gudang, batch, opname, atau transfer.
- Model data berbeda dari SA-POS, sehingga toko yang memakai keduanya punya dua cara berpikir, dan integrasi kelak sulit.

## Keputusan (2026-12-29)

| No | Pertanyaan | Keputusan |
|---|---|---|
| 1 | Multi gudang? | **Ya**, dengan dokumen transfer antar gudang. Pesanan online mengambil stok dari **satu gudang pengirim** (`warehouses.is_online`, dijamin tepat satu oleh indeks unik parsial). |
| 2 | PKP? | **Toggle PKP** di pengaturan toko, seperti SA-POS. Rinciannya di RFC 0011 §4. |
| 3 | Batch & kedaluwarsa? | **Ya**, per produk (`is_lot_tracked`). Pesanan online memakai FEFO. |
| 4 | Satuan beli berbeda? | **Ya**, satuan tambahan per varian dengan faktor isi, seperti SA-POS. Pesanan online selalu dalam satuan dasar. |
| — | Metode HPP? | **Rata-rata atau FIFO, dipilih per produk**, seperti SA-POS. |

## Tujuan

- Model stok yang sama dengan SA-POS Bagian 5, termasuk nama tabel dan kolom, supaya integrasi nanti mudah.
- Semua perubahan stok lewat satu mesin posting, di dalam transaksi database dokumen sumbernya, dan semuanya tercatat di ledger.
- HPP tersimpan per baris pesanan saat dibayar, untuk laporan laba kotor.
- Admin punya:
  - daftar stok per gudang dengan nilai persediaan;
  - kartu stok dan daftar batch;
  - dokumen penyesuaian, opname, dan transfer;
  - pengaturan gudang dan satuan.

## Bukan Tujuan

- Shift, laci kas, struk, dan printer (khusus kasir SA-POS).
- Menjual dalam satuan selain satuan dasar di toko online (mis. jual per dus). Kalau perlu, buat varian tersendiri.
- Stok minus. Toko online tidak boleh menjual barang yang tidak ada, dan dokumen stok tidak pernah membuat saldo minus.
- Memilih gudang pengirim per pesanan (gudang terdekat ke pembeli). Ini bisa menyusul setelah ongkir per gudang didukung.
- Sinkronisasi dengan SA-POS (pertanyaan terbuka no. 5).

## Desain yang Diusulkan

### 1. Satuan (SA-POS Bagian 4 §37)

```
units_of_measure       id, code (UNIQUE, huruf besar), name, allow_decimal, is_active, is_system
product_variants       + uom_id (satuan dasar, NOT NULL)
product_variant_units  id, variant_id, uom_id, factor numeric(18,6) > 0, UNIQUE (variant_id, uom_id)
```

- Satuan bawaan dari seed: `PCS`, `PAK`, `DUS`, `LUSIN`, `BTL`, `SACHET`, `BOX`, `KG`, `G`, `L`, `ML`, `M`. Varian lama mendapat `PCS`.
- **Stok selalu dalam satuan dasar.** Dokumen stok dan pembelian boleh memakai satuan tambahan (mis. `DUS` isi 12).
- Baris dokumen menyimpan satuan dan `factor` saat itu, sehingga perubahan isi dus tidak mengubah dokumen lama.
- Faktor dicari dari satuan dasar (faktor 1), lalu dari `product_variant_units`. Satuan lain ditolak (`VALIDATION_FAILED`).
- Qty desimal hanya diterima untuk satuan `allow_decimal`.

### 2. Gudang

```
warehouses      id, code UNIQUE, name, address, is_active, is_system, created_at, updated_at
warehouses      + is_online             -- gudang pengirim pesanan online (tepat satu)
```

- Migrasi membuat gudang bawaan `UTAMA` "Gudang Utama" (`is_system`) dan menjadikannya gudang online.
- Gudang hanya bisa dinonaktifkan bila stoknya 0 (`WAREHOUSE_NOT_EMPTY`). Gudang dihapus hanya bila belum pernah punya mutasi. Gudang online tidak bisa dinonaktifkan.
- Mengganti gudang online ditolak selama masih ada pesanan yang memesan stok di gudang lama (`WAREHOUSE_HAS_RESERVATIONS`).

### 3. Saldo & mutasi (SA-POS §49)

Tabel berikut sama persis dengan SA-POS §56, tanpa `station_id`: `stock_batches`, `stock_balances`, `stock_movements`, `stock_cost_layers`, `stock_layer_consumptions`.

**`stock_balances`** punya satu baris per varian × gudang × batch:
- `qty_on_hand`, `qty_reserved`;
- `qty_available` (kolom `GENERATED`) = `qty_on_hand − qty_reserved`: stok yang masih bisa dijual;
- `avg_cost numeric(18,4)`.

**`stock_movements`** berisi:
- `movement_type`: `receipt`, `issue`, `adjustment`, `return_in`, `return_out`, `transfer_in`, `transfer_out`, `reversal`;
- dokumen sumber: `reference_type`, `reference_id`, `reference_number`, `reference_line_id`;
- jumlah: `qty`, `uom_id`, `factor`, `qty_base`;
- nilai: `unit_cost`, `total_cost`;
- `balance_after`, `reversal_of_id`;
- `occurred_at`, `business_date`, `user_id`, `notes`.

**Kolom baru di produk:**
- `cost_method` (`average` | `fifo`), terkunci setelah ada mutasi;
- `is_lot_tracked`, terkunci setelah ada mutasi;
- `min_stock_qty`: batas stok menipis di admin. Opsional; kosong berarti memakai batas bawaan 5.

**Lain-lain:**
- Kolom `product_variants.stock_on_hand` dan `stock_reserved` dihapus. Katalog membaca view `variant_online_stock` (§8).
- Tipe data: qty `numeric(14,3)`, biaya per satuan dasar `numeric(18,4)`, nilai rupiah `numeric(18,2)` (RFC 0004 A2).
- **Tanggal bisnis** = tanggal Asia/Jakarta saat posting. Toko online tidak punya buka/tutup hari.

### 4. Mesin posting (SA-POS §49.3)

Paket `internal/usecase/stockengine`, diport dari `stock_engine` SA-POS. Semua operasi menerima `tx` dari pemanggil.

| Operasi | Dipakai oleh |
|---|---|
| `Receive` | Pembelian (RFC 0011), penyesuaian +, surplus opname |
| `Issue` | Pesanan dibayar, penyesuaian −, kurang opname, retur ke supplier |
| `Adjust` | Dokumen penyesuaian & opname |
| `Transfer` | Dokumen transfer: keluar dan masuk dengan biaya & batch yang sama |
| `Reverse` | Batal pesanan dengan restock, void pembelian: mutasi `reversal` dengan biaya mutasi asal |
| `Reserve` / `Unreserve` | Checkout / batal atau kedaluwarsa sebelum bayar |

Penguncian:
- Sel yang belum ada dibuat dengan `INSERT … ON CONFLICT DO NOTHING`.
- Semua sel yang disentuh dikunci dengan `SELECT … FOR UPDATE`, **berurutan menurut (varian, gudang)**, supaya dua transaksi tidak saling menunggu di sel yang sama.
- `CHECK` di database menolak stok negatif, jadi stok tidak bisa terjual melebihi yang ada.
- **Satu urutan kunci untuk semua**, supaya tidak ada transaksi yang saling menunggu:
  1. gudang (dokumen stok cukup `FOR SHARE`; hanya pengaturan gudang yang `FOR UPDATE`);
  2. pesanan, lalu pembayarannya;
  3. pasangan varian × gudang (produk ber-batch juga memakai advisory lock per pasangan, karena batch baru belum punya sel untuk dikunci), lalu sel stok;
  4. kuota flash sale menurut varian;
  5. promosi, akun kas, nomor invoice: dipakai bersama semua pesanan, jadi paling akhir.
- Mesin stok menyimpan sel di akhir posting, sekali per sel dan berurutan, karena `stock_variant_totals` dipakai bersama semua gudang.
- `order_status_counts` baru diperbarui saat commit (`DEFERRABLE INITIALLY DEFERRED`), status lama sebelum status baru.
- Pesanan kedaluwarsa dan pesanan yang selesai otomatis diproses satu transaksi per pesanan.
- Transaksi pesanan diulang sampai 3 kali bila PostgreSQL tetap memutus deadlock. Ini hanya pengaman.
- **Tes:** `internal/container/busy_db_test.go` menjalankan checkout, pembayaran, kedaluwarsa, pembatalan, penyesuaian, dan transfer bersamaan, lalu menuntut `pg_stat_database.deadlocks = 0` dan stok, total, serta penghitung yang cocok. Sebelum perbaikan ada 31 deadlock dalam satu putaran.
- Hitungan memakai `decimal` di Go.

### 5. HPP (SA-POS §50)

- **Rata-rata:**
  - Masuk: `avg = (qty_lama × avg_lama + qty_masuk × biaya) / (qty_lama + qty_masuk)`. Bila stok lama ≤ 0, `avg = biaya`.
  - Keluar: dinilai pada `avg` saat itu.
- **FIFO:**
  - Masuk membuat *cost layer*.
  - Keluar menghabiskan layer tertua dulu, dan pemakaiannya dicatat di `stock_layer_consumptions`.
  - Pembalikan mengembalikan qty ke layer asalnya.
- Masuk tanpa biaya (penyesuaian `found`, surplus opname) memakai `avg_cost` sel. Bila sel belum pernah punya biaya, biaya wajib diisi (`COST_REQUIRED`).
- Pesanan menyimpan HPP per baris (`order_items.cogs_amount`) saat dibayar.

### 6. Batch & kedaluwarsa (SA-POS §51)

- Untuk produk `is_lot_tracked`, barang masuk wajib membawa kode batch + tanggal kedaluwarsa. Kode batch unik per varian, dan tanggal kedaluwarsanya harus sama (`BATCH_EXPIRY_MISMATCH`).
- **Pesanan online memakai FEFO:** reservasi mengambil batch dengan kedaluwarsa terdekat yang belum lewat. Batch yang dipakai dicatat per baris pesanan.
- Batch kedaluwarsa tidak dihitung sebagai stok tersedia di toko online. Batch itu dikeluarkan lewat penyesuaian `expiry`.
- Batch yang kedaluwarsa dalam 90 hari (`entity.ExpiryWarningDays`, konstanta; bisa jadi pengaturan nanti) ditandai di admin.

### 7. Stok & pesanan online (mengganti RFC 0004 §2)

| Kejadian | Mesin posting |
|---|---|
| Checkout | `Reserve` di gudang online. Batch dipilih FEFO dan dicatat di `order_item_allocations` (baris pesanan, gudang, batch, qty). Stok kurang → `INSUFFICIENT_STOCK` seperti sekarang. |
| Batal / kedaluwarsa sebelum dibayar | `Unreserve` alokasi pesanan itu |
| Dibayar | `Issue` tipe `issue` yang sekaligus melepas alokasi, dalam satu kunci. HPP baris disimpan di `order_items.cogs_amount`. |
| Bayar terlambat (pesanan sudah EXPIRED) | `Reserve` ulang. Bila berhasil, langsung `Issue`. Bila tidak, `needs_refund` seperti sekarang. |
| Batal setelah dibayar, dengan restock | `Reverse` semua mutasi `issue` pesanan itu: stok kembali ke batch dan layer asalnya dengan biaya asal |
| Batal setelah dibayar, tanpa restock | Tidak ada mutasi (barang dianggap hilang atau rusak; catat penyesuaian bila perlu) |

Keranjang tidak menahan stok. Saat item ditambah atau diubah, jumlahnya hanya dicek terhadap `available` (RFC 0004 §3), dan tidak ada yang ditulis ke `stock_balances`. Stok baru ditahan saat checkout, sehingga keranjang yang ditinggal tidak mengunci stok. Akibatnya, dua pembeli bisa sama-sama memasukkan unit terakhir ke keranjang, dan pembeli yang checkout lebih dulu yang mendapatkannya.

| Kejadian | on_hand | reserved | available |
|---|---|---|---|
| Masuk keranjang | 0 | 0 | 0 |
| Checkout | 0 | + qty | − qty |
| Dibayar | − qty | − qty | 0 |
| Batal / kedaluwarsa sebelum dibayar | 0 | − qty | + qty |

### 8. Stok yang dilihat toko online

View `variant_online_stock (variant_id, on_hand, reserved, available)` menjumlahkan sel di gudang online, tanpa batch yang sudah kedaluwarsa. Katalog, keranjang, dan flash sale membaca view ini, sehingga logika "sisa sedikit" dan "habis" tetap sama.

### 9. Dokumen stok (SA-POS §54)

**Aturan bersama:**
- Pola header + baris, `draft → posted` atau `draft → cancelled`.
- Hanya draft yang bisa diubah atau dihapus.
- Posting mengunci header (`FOR UPDATE`), sehingga tidak bisa diposting dua kali.
- Baris menyimpan `variant_id`, `batch_id` (atau kode batch baru), `uom_id`, `factor`, dan qty dalam satuan yang diinput.

**Penyesuaian** (`stock_adjustments`, nomor `ADJ-2026-00001`):
- Alasan per baris: `opening` (+), `found` (+), `loss` (−), `damage` (−), `scrap` (−), `expiry` (−).
- Biaya wajib untuk `opening`/`found` bila sel belum punya biaya.
- Tombol "Atur stok" di produk tetap ada sebagai jalan pintas: membuat dan memposting dokumen satu baris.

**Stok opname** (`stock_opnames`, nomor `OPN-…`):
- Satu gudang, dengan cakupan semua barang, satu kategori, atau barang tertentu.
- Qty sistem diambil **per baris saat qty hitung diisi**. Pesanan yang dibayar sebelum barang itu dihitung tidak dianggap selisih.
- Qty sistem dan qty hitung memakai `qty_on_hand`. Barang yang sedang dipesan tetap ikut dihitung, karena masih ada di rak.
- Posting membuat penyesuaian sebesar selisih. Barang yang tidak dihitung tidak diubah.

**Transfer** (`stock_transfers`, nomor `TRF-…`):
- Gudang asal harus berbeda dari gudang tujuan.
- Posting = `transfer_out` + `transfer_in` dalam satu transaksi, dengan biaya dan batch yang sama.
- Stok gudang asal tidak boleh minus.

### 10. Penomoran dokumen (SA-POS Bagian 3)

Dua tabel: `document_number_configs` (format per jenis dokumen) dan `document_sequences` (penghitung per periode).

- Nomor diambil dengan `INSERT … ON CONFLICT DO UPDATE … RETURNING` di dalam transaksi dokumen, **paling akhir**, sehingga tanpa lompatan dan tanpa duplikat.
- Draft tidak bernomor.
- Token: `{PREFIX}`, `{YYYY}`, `{YY}`, `{MM}`, `{DD}`, `{SEQ}`. Reset: `daily | monthly | yearly | never`.

| `doc_type` | Format | Contoh |
|---|---|---|
| `STOCK_ADJUSTMENT` | `ADJ-{YYYY}-{SEQ}` | `ADJ-2026-00001` |
| `STOCK_OPNAME` | `OPN-{YYYY}-{SEQ}` | `OPN-2026-00001` |
| `STOCK_TRANSFER` | `TRF-{YYYY}-{SEQ}` | `TRF-2026-00001` |
| `PURCHASE`, `PURCHASE_RETURN`, `SUPPLIER_PAYMENT` | RFC 0011 | `PB-…`, `RB-…`, `BH-…` |
| `SALES_INVOICE` | `INV-{YYYY}-{SEQ}` (RFC 0004 §5) | `INV-2026-00001` |
| `CASH_TX`, `CLEARING_SETTLEMENT`, `BANK_RECONCILIATION` | RFC 0012 | `KB-…`, `PC-…`, `REK-…` |

**Nomor pesanan online** (RFC 0004) juga bisa diubah di halaman yang sama, tapi memakai kode acak `{RAND}` dan bukan nomor urut, karena nomor itu dilihat pembeli dan tidak boleh membocorkan jumlah pesanan toko.

- Bawaan: `{PREFIX}-{YY}{MM}{DD}-{RAND}` dengan awalan `SA` dan 5 karakter acak, misalnya `SA-261229-7KQ2M`.
- Yang bisa diubah: awalan, format (`{RAND}` wajib tepat satu kali, `{SEQ}` tidak dikenal), dan panjang kode acak (5–10).
- Hanya huruf besar, angka, dan `-`, maks. 30 karakter, karena nomor ini menjadi bagian URL halaman pesanan dan nomor tagihan ke payment gateway (`<order_no>-P<n>`).
- Tanpa penghitung, jadi checkout yang bersamaan tidak saling menunggu. Index unik `orders_order_no_key` menolak nomor kembar, lalu checkout mencoba nomor lain.
- Disimpan di `store_settings.order_number`, bukan di `document_number_configs`.

**Pengaturan → Penomoran** (`/settings/numbering`, ditambahkan 2026-12-29) mengubah format tiap jenis dokumen: awalan, format, jumlah digit, nomor awal, kenaikan, dan kapan nomor mulai ulang. Kode supplier otomatis (`SUPPLIER`) ikut diatur di sini.

- Dokumen lama tetap memakai nomornya. Format baru berlaku untuk dokumen berikutnya, dan hitungan diteruskan.
- Format wajib berisi `{SEQ}` tepat satu kali dan memuat periode reset-nya: tahunan butuh tahun, bulanan butuh tahun + `{MM}`, harian butuh tahun + `{MM}` + `{DD}`. Tanpa itu, nomor dari dua periode bisa sama.
- Nomor awal yang diubah memindahkan hitungan periode berjalan, dan dipakai lagi tiap periode baru. Hitungan hanya bisa maju.
- Perubahan yang akan mengulang nomor terpakai ditolak dengan `409 START_NUMBER_USED`; `details.last_used` berisi nomor tertinggi yang sudah dipakai. Berbeda dari SA-POS yang hanya memeriksa nomor berikutnya, di sini diperiksa nomor tertinggi, supaya posting tidak gagal belakangan.
- Dokumen yang sedang diposting mengunci formatnya (`FOR SHARE`), dan penyimpanan format menunggunya (`FOR UPDATE`), jadi keduanya aman bersamaan.

### 11. Migrasi data

1. Buat tabel di atas, lalu isi satuan bawaan, gudang `UTAMA`, dan konfigurasi penomoran.
2. Semua varian mendapat `uom_id = PCS`.
3. Setiap varian dengan stok > 0 mendapat saldo di gudang `UTAMA` dan satu mutasi `adjustment` (stok awal) dengan biaya 0. Harga pokok asli belum diketahui; admin bisa mengisinya lewat penyesuaian atau pembelian pertama.
4. Reservasi pesanan yang masih `PENDING_PAYMENT` dipindah ke `qty_reserved` gudang `UTAMA` dan `order_item_allocations`.
5. Ledger lama disimpan sebagai `stock_movements_legacy` (hanya baca, untuk riwayat). Setelah itu kolom stok di varian dihapus.

Pemindahan ini sudah dijalankan (2026-12-29). File migrasi sekarang hanya berisi bentuk akhir (`CREATE`), jadi database baru tidak punya `stock_movements_legacy`.

### 12. API

| Method & path | Isi |
|---|---|
| `GET/POST /v1/admin/warehouses` · `PUT /{id}` · `POST /{id}/activate` · `/deactivate` | §2 |
| `GET/POST /v1/admin/units` · `PUT /{id}` | §1 |
| `GET /v1/admin/stock` | Daftar stok per varian. Filter: gudang (satu, beberapa, atau semua), kategori, `level` (`in`, `low`, `out`; boleh beberapa), hampir kedaluwarsa. Beberapa nilai dipisah koma. Berisi HPP & nilai persediaan. |
| `GET /v1/admin/stock/batches?variant_id=` | Batch per varian, dengan stok & status kedaluwarsa |
| `GET /v1/admin/settings/numbering` · `PUT /{doc_type}` | Format nomor dokumen (§10) |
| `GET/PUT /v1/admin/settings/order-number` | Format nomor pesanan online (§10) |
| `GET /v1/admin/stock-movements` | Kartu stok & semua mutasi. Filter: varian, gudang, jenis, tanggal, cari. |
| `GET/POST /v1/admin/stock-adjustments` · `GET/PUT/DELETE /{id}` · `POST /{id}/post` · `/cancel` | §9 |
| `GET/POST /v1/admin/stock-opnames` · `GET/PUT/DELETE /{id}` · `PUT /{id}/counts` · `POST /{id}/post` · `/cancel` | §9 |
| `GET/POST /v1/admin/stock-transfers` · `GET/PUT/DELETE /{id}` · `POST /{id}/post` · `/cancel` | §9 |

Kode error baru:
- `INSUFFICIENT_STOCK` (409, dengan `details.lines`);
- `BATCH_REQUIRED`, `BATCH_EXPIRED`, `BATCH_EXPIRY_MISMATCH`;
- `COST_REQUIRED`, `COST_METHOD_LOCKED`;
- `DOCUMENT_NOT_DRAFT`;
- `WAREHOUSE_NOT_EMPTY`, `WAREHOUSE_INACTIVE`;
- `UNIT_IN_USE`.

### 13. Admin UI

Menu **Inventori**:
- **Stok**: daftar per gudang (atau semua gudang) dengan kolom Di gudang (`on_hand`), Dipesan (`reserved`, pesanan belum dibayar), Tersedia (`on_hand − reserved`), HPP, dan Nilai, plus kartu stok dan batch. Filter level: Ada stok (`on_hand > 0`), Menipis (tersedia di bawah stok minimum), dan Habis (tersedia ≤ 0). Barang yang seluruhnya sedang dipesan masuk Ada stok sekaligus Habis. Status dan gudang bisa dipilih lebih dari satu; jumlah per status tidak ditampilkan;
- **Mutasi Stok** (Inggris: Stock Movements, `/stock-movements`): semua barang masuk dan keluar dari semua varian, menu sendiri sejak 2026-12-29. Kartu stok satu varian tetap dibuka dari daftar Stok;
- **Penyesuaian**, **Stok Opname**, **Transfer**.

Menu **Master Data** (ditambahkan 2026-12-29, menggantikan Katalog): Kategori, Produk, **Gudang**, dan **Satuan (UoM)**.

Form produk menambah:
- metode HPP;
- lacak batch & kedaluwarsa (terkunci setelah ada mutasi);
- stok minimum;
- satuan dasar dan satuan tambahan per varian.

Form dokumen mengikuti back-office SA-POS: header dokumen, tabel baris dengan pencarian varian, ringkasan, lalu Simpan draft atau Posting.

### 14. Penghitung daftar (ditambahkan 2026-12-29)

Stok per varian dan jumlah pesanan per status tidak boleh menghitung tabel penuh di setiap request, karena biayanya ikut membesar bersama katalog dan pesanan. Uji 200 ribu varian: hitung langsung 1,3 detik, lewat penghitung 1,2 ms.

- `stock_variant_totals`: stok, dipesan, dan nilai per varian × gudang, plus satu baris "semua gudang" (scope = uuid nol). Diisi trigger dari `stock_balances`. Daftar stok membaca agregat dari sini, bukan menjumlah `stock_balances`.
- Halaman stok tidak menampilkan jumlah varian per status (`stock_level_counts`, sudah dihapus) maupun total nilai persediaan (`stock_values`, sudah dihapus): trigger-nya ikut jalan di setiap perubahan stok. Total nilai ada di laporan Nilai Persediaan, dijumlah dari `stock_variant_totals` saat laporan dibuka.
- `order_status_counts`: pesanan per status dan yang perlu refund. Diisi trigger dari `orders`.
- Status menipis dihitung saat daftar dibaca, dari `min_stock_qty` produk (default `stock_low_threshold()` = 5).
- Trigger berjalan per statement dengan transition table. Satu statement massal hanya melakukan satu upsert per baris penghitung yang tersentuh, bukan per baris data.
- `order_status_counts` dibagi ke 16 shard (`counter_shard(id)`), supaya pesanan yang bersamaan tidak antre mengunci satu baris. Pembaca menjumlahkan semua shard. Upsert berjalan berurutan menurut kunci supaya tidak terjadi deadlock.
- Beberapa gudang dibaca dengan `scope_id IN (…)` lalu dijumlah per varian. Status digabung dengan `OR`, bukan `IN`, karena satu barang bisa masuk dua status.
- `stock_counters_rebuild()` dan `order_counters_rebuild()` menghitung ulang dari nol kalau penghitung perlu diperbaiki.

## Alternatif yang Dipertimbangkan

- **Tetap kolom stok di varian + ledger sederhana.** Ditolak: tidak bisa memberi HPP, gudang, batch, atau dokumen pembelian.
- **Kolom stok di varian sebagai cache total gudang online.** Ditolak: dua tempat yang menulis stok bisa tidak sinkron. View di §8 memberi hasil yang sama tanpa cache.
- **Langsung memakai SA-POS sebagai back-office** (e-commerce hanya kanal). Ditunda: SA-POS dirancang untuk toko fisik, dan tidak semua klien e-commerce punya toko fisik. Dengan model yang sama, integrasi tetap terbuka.

## Dampak

- **Kinerja:** katalog membaca view berisi `SUM` per varian di gudang online, dengan indeks sel `(variant_id, warehouse_id, batch)`. Jumlah sel per varian kecil (satu, atau satu per batch).
- **Konsistensi:** saldo selalu bisa direkonsiliasi dengan ledger. Test memeriksa bahwa `Σ qty_base` sama dengan `qty_on_hand` per sel.
- **Kompatibilitas API:** field `stock_on_hand`, `stock_reserved`, dan `available` di respons produk tetap ada (diisi dari gudang online), sehingga storefront tidak berubah.

## Pertanyaan Terbuka

5. Nantinya SA-POS dan sa-ecommerce **berbagi stok** untuk toko yang punya keduanya? Jika ya, siapa pemilik stoknya? Dibahas di RFC integrasi tersendiri.

## Rencana Implementasi

1. **Tahap 1 (RFC ini):**
   - satuan dan gudang;
   - saldo & mutasi berbiaya;
   - mesin posting (rata-rata, FIFO, batch);
   - pesanan online lewat mesin posting;
   - penomoran;
   - penyesuaian, opname, transfer;
   - menu admin Inventori.
2. **Tahap 2 (RFC 0011):** supplier, pembelian, retur pembelian, hutang & pembayaran supplier.
3. **Tahap 3 (RFC 0012):** akun kas & bank, transaksi kas & biaya, pencairan payment gateway, rekonsiliasi bank.
4. **Tahap 4:** laporan nilai persediaan, laba kotor, pembelian, hutang, dan laba bersih.
