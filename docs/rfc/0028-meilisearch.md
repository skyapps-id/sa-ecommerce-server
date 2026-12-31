# RFC 0028: Pencarian Produk dengan Meilisearch

- **Status:** Draft
- **Tanggal:** 2027-01-01
- **Terkait:** [RFC 0004](0004-core-commerce-flow.md) (katalog), [RFC 0005](0005-multi-language.md) (bahasa), [RFC 0009](0009-flash-sale.md) (harga flash), [RFC 0025](0025-backup-reset-data.md) (backup & reset), [RFC 0027](0027-multi-branch.md) (lokasi)

## Ringkasan

Pencarian produk di toko online (`GET /v1/products?q=`) memakai Meilisearch supaya tahan salah ketik dan urut menurut kecocokan. Meilisearch hanya menjawab **produk mana yang cocok dengan kata kuncinya**. Harga, stok, flash sale, dan semua filter tetap dihitung PostgreSQL. Tanpa `MEILI_URL`, atau saat Meilisearch mati, pencarian memakai cara yang sekarang.

## Latar Belakang & Motivasi

Pencarian sekarang adalah `name ILIKE '%kata%'` di semua bahasa (`repository/product/list.go`). Kekurangannya:

- **Salah ketik tidak ketemu.** "sepattu" tidak menemukan "Sepatu".
- **Urutan kata harus persis.** "lari sepatu" tidak menemukan "Sepatu Lari".
- **Tidak ada urutan kecocokan.** Hasil bawaan diurutkan dari yang terbaru.
- **Tidak bisa memakai index.** Pola yang diawali `%` tidak terbantu index biasa, jadi biayanya naik seiring jumlah produk.

Alasan utamanya kualitas hasil, bukan kecepatan. Di data development (43 produk) daftar produk selesai dalam beberapa milidetik.

## Tujuan

- Pencarian toko online tahan salah ketik dan tidak bergantung pada urutan kata, dalam bahasa Indonesia dan Inggris.
- Hasil terurut menurut kecocokan, dan tetap bisa diurutkan menurut harga, diskon, atau terbaru.
- Harga dan stok di hasil pencarian selalu yang terbaru.
- Toko tetap berjalan penuh tanpa Meilisearch.

## Bukan Tujuan

- **Mempercepat daftar tanpa kata kunci** (beranda, kategori, promo). Urutan harga dan diskon menghitung semua produk yang lolos filter. Kalau itu mulai lambat, jawabannya tabel ringkasan di PostgreSQL, lewat RFC tersendiri.
- Pencarian di dashboard admin. Admin tetap memakai `ILIKE`.
- Saran saat mengetik, sinonim, pencarian semantik, dan personalisasi.

## Desain yang Diusulkan

### 1. Alur

```
Mencari
  front ──► GET /v1/products?q= ──► Meilisearch: maks. 500 id, urut kecocokan
                                        │
                                        ▼
                                PostgreSQL: status, kategori, lokasi, promo,
                                harga, stok, urutan, halaman ──► kartu produk

Sinkronisasi
  simpan produk/kategori ─┐ satu transaksi
  baris di search_queue ──┘
          │
  worker (tiap 5 detik) ──► Meilisearch
```

### 2. Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| M1 | Meilisearch hanya menyimpan **teks**. Harga, stok, dan lokasi tidak ikut. | Stok berubah di setiap pesanan. Harga flash dan batch kedaluwarsa berubah karena waktu, tanpa ada data yang diedit. Menyalinnya berarti sinkronisasi terus-menerus dan risiko harga basi. |
| M2 | Meilisearch menjawab paling banyak **500 id**, lalu PostgreSQL menyaring dan mengurutkannya. | Biaya PostgreSQL punya batas, berapa pun isi katalog. |
| M3 | Perubahan masuk **antrean di database**, dalam transaksi yang sama. | Tidak ada perubahan yang hilang saat Meilisearch mati, dan menyimpan produk tidak menunggu Meilisearch. Polanya sama dengan email (RFC 0020). |
| M4 | Antrean diisi **dari usecase**, bukan trigger. | Sama dengan jurnal: jalurnya terlihat di kode. Yang terlewat diperbaiki oleh penyusunan ulang harian (§5). |
| M5 | Meilisearch gagal → **kembali ke `ILIKE`**, bukan error. | Hasil yang kurang bagus lebih baik daripada pencarian yang mati. |
| M6 | Browser tidak pernah memanggil Meilisearch. Semua lewat API. | Kunci tidak keluar dari server, dan harga serta stok tetap dari satu sumber. |

### 3. Isi index

Satu index `products`, satu dokumen per produk. Isinya hanya produk `active` di kategori aktif, supaya produk lain tidak memakan jatah 500 id.

```json
{
  "id": "0193f0c2-…",
  "name_id": "Sepatu Lari",
  "name_en": "Running Shoes",
  "category_id": "Sepatu",
  "category_en": "Shoes"
}
```

`_id` dan `_en` adalah kode bahasa (RFC 0005). Bahasa baru di `locale.Translated` otomatis menambah field-nya.

| Pengaturan | Nilai | Alasan |
|---|---|---|
| `searchableAttributes` | nama dulu, lalu kategori | Cocok di nama lebih penting daripada di kategori |
| `displayedAttributes` | `id` | Hanya id yang dipakai |
| `rankingRules` | bawaan | Urutan harga dan tanggal dikerjakan PostgreSQL |
| `typoTolerance` | bawaan: 1 salah ketik mulai 5 huruf, 2 mulai 9 huruf | Cukup untuk awal |
| `pagination.maxTotalHits` | 500 | Sama dengan M2 |

Pengaturan ditulis di kode dan dikirim setiap index disusun ulang. Tidak ada yang diatur manual di server Meilisearch.

### 4. Pencarian

1. API meminta 500 id ke Meilisearch dengan `matchingStrategy: all`: semua kata harus cocok. Tanpa ini, mencari "sepatu lari" lalu mengurutkan dari yang termurah bisa menaruh sepatu lain di atas.
2. `ProductFilter` mendapat `IDs`. Kalau terisi, `FindAll` memakai `p.id = ANY(...)` sebagai pengganti `ILIKE`. Filter lain dan syarat tampil di toko tidak berubah.
3. Kalau Meilisearch menjawab kosong, hasilnya kosong. Ini bukan kegagalan dan tidak memicu `ILIKE`.

**Urutan.** `sort` mendapat nilai baru `relevance`, yaitu urutan id dari Meilisearch. Ini bawaan kalau ada `q` dan `sort` tidak dikirim. Tanpa `q`, atau saat memakai `ILIKE`, `relevance` berarti `newest`.

**Batas 500.** Kata kunci umum bisa cocok dengan lebih dari 500 produk. Filter dan urutan harga lalu hanya berlaku pada 500 yang paling cocok, sehingga produk termurah bisa tidak ikut. Ini diterima untuk pencarian. Yang ingin melihat semuanya memakai halaman kategori.

**Kegagalan.** Batas waktu ke Meilisearch 500 ms. Setelah gagal, API langsung memakai `ILIKE` selama 30 detik sebelum mencoba lagi, supaya pencarian tidak menunggu 500 ms setiap kali. Perpindahan ini dicatat di log.

### 5. Sinkronisasi

```sql
CREATE SEQUENCE search_queue_version;
CREATE TABLE search_queue (
    product_id uuid        PRIMARY KEY, -- tanpa foreign key: produk yang dihapus juga antre
    version    bigint      NOT NULL DEFAULT nextval('search_queue_version'),
    retry_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_search_queue_retry ON search_queue (retry_at);
```

Produk yang sudah antre tidak ditambah lagi, hanya `version`-nya yang naik dan `retry_at`-nya kembali ke sekarang.

**Yang mengisi antrean:**

| Perubahan | Yang antre |
|---|---|
| Produk dibuat, diubah, dihapus, atau diimpor | Produk itu |
| Kategori diubah atau diimpor (nama, terjemahan, aktif/nonaktif) | Semua produk langsung di kategori itu |

Pesanan, stok, flash sale, dan cabang tidak mengisi antrean, karena datanya tidak ada di index (M1).

**Worker** (`runSearchWorker` di `internal/server/rest.go`), tiap 5 detik:

1. Ambil advisory lock. Kalau dipegang instance lain, lewati giliran ini. Hanya satu yang mengirim, supaya data lama tidak menimpa yang baru.
2. Baca maksimal 500 baris yang jatuh tempo, lalu baca produknya dari PostgreSQL saat itu juga.
3. Produk yang boleh tampil dikirim utuh. Yang lain dihapus dari index.
4. Tunggu task Meilisearch selesai. Penulisan di Meilisearch asinkron, jadi jawaban "diterima" belum berarti berhasil.
5. Hapus baris antrean yang `version`-nya masih sama. Yang berubah selama proses tetap antre.
6. Kalau gagal, `retry_at` mundur 1 menit.

**Penyusunan ulang** membuat index baru dari seluruh katalog, lalu menukarnya dengan yang lama. Pencarian tetap jalan selama proses. Penyusunan ulang memegang lock yang sama dengan worker. Perubahan yang masuk selama itu tetap antre dan dikirim ke index baru sesudahnya. Ini berjalan:

- saat server mulai, yang sekaligus menangani pemulihan backup dan perubahan pengaturan index;
- sekali sehari, untuk memperbaiki yang terlewat;
- setelah toko dikosongkan;
- lewat `make search-rebuild`.

### 6. API & UI

| Perubahan | Isi |
|---|---|
| `GET /v1/products` | `sort` menerima `relevance`. Bentuk jawaban tidak berubah. |
| Front `/search` | Pilihan urutan baru **Paling sesuai**, menjadi bawaan. Sekarang `parseListParams` selalu mengirim `newest`, jadi halaman ini perlu bawaan `relevance`. |

### 7. Struktur kode

- `internal/gateway/search/meilisearch`: klien HTTP kecil. Hanya butuh beberapa endpoint, jadi tidak memakai SDK.
- `internal/usecase/search`: antrean, penyusunan ulang, dan peralihan ke `ILIKE`.
- `internal/repository/search`: `search_queue` dan pembacaan dokumen.
- `search_queue` didaftarkan di `usecase/maintenance/tables.go` sebagai `master`. Tanpa itu, reset data menolak berjalan.

### 8. Konfigurasi

```
MEILI_URL=http://localhost:7700   # kosong = pencarian PostgreSQL
MEILI_API_KEY=…                   # kunci khusus, bukan master key
MEILI_INDEX=products              # bedakan bila satu Meilisearch dipakai beberapa toko
```

Di development, Meilisearch ada di profil `search` pada `docker-compose.yml`, seperti `mail` dan `routing`. Port hanya dibuka untuk `127.0.0.1`. Versinya dikunci, tidak memakai `latest`.

## Alternatif yang Dipertimbangkan

- **Semua data di Meilisearch, termasuk harga, stok, dan lokasi.** Filter dan urutan jadi cepat di katalog sangat besar, tanpa batas 500. Ditolak untuk sekarang karena setiap pesanan, awal dan akhir flash sale, dan pergantian tanggal kedaluwarsa harus ikut dikirim. Desain ini bisa dikembangkan ke sana tanpa mengubah API.
- **`pg_trgm` di PostgreSQL.** Tidak menambah layanan dan bisa mempercepat `ILIKE`. Kemiripan trigram juga menangkap sebagian salah ketik, tapi urutan kecocokannya harus diracik sendiri. **Ini pilihan yang lebih murah kalau menambah layanan dirasa berlebihan.**
- **Full-text search PostgreSQL.** Tidak menangani salah ketik.
- **Elasticsearch / OpenSearch.** Lebih lengkap, tapi lebih berat dioperasikan daripada kebutuhan satu toko.
- **Menulis ke Meilisearch langsung saat produk disimpan.** Perubahan hilang kalau Meilisearch mati atau transaksinya batal.

## Dampak

- **Operasional:** satu layanan tambahan untuk dijalankan, dipantau, dan diperbarui. Versi baru butuh migrasi data index. Karena index bisa disusun ulang, cara termudah adalah mulai dari index kosong.
- **Ketersediaan:** satu instance cukup, karena ada `ILIKE` sebagai cadangan. Replikasi hanya tersedia di Enterprise Edition.
- **Lisensi:** Community Edition berlisensi MIT dan cukup untuk desain ini.
- **Keamanan:** Meilisearch tidak boleh terbuka ke internet. Production wajib memakai master key minimal 16 byte. API memakai kunci terbatas pada index-nya. Isi index hanya nama produk dan kategori yang memang publik, tanpa data pelanggan.
- **Kesegaran:** nama produk baru bisa dicari beberapa detik setelah disimpan. Harga dan stok selalu terbaru.
- **Backup:** index tidak ikut di backup. Ia disusun ulang saat server mulai.
- **Perubahan perilaku:** potongan di tengah kata tidak lagi cocok. "patu" sekarang menemukan "Sepatu", nanti tidak. Awalan seperti "sepa" tetap cocok.

## Pengujian

- **Unit:** peralihan ke `ILIKE` saat timeout dan error, jeda 30 detik, jawaban kosong tidak memicu `ILIKE`, serta arti `relevance` dengan dan tanpa `q`.
- **Database** (`TEST_DATABASE_URL`): antrean ikut batal bersama transaksinya, perubahan saat pengiriman tidak hilang, dan `FindAll` dengan `IDs` menjaga urutan dan semua filter.
- **Meilisearch asli** (`TEST_MEILI_URL`): salah ketik, urutan kata, dua bahasa, produk nonaktif, dan penyusunan ulang saat pencarian berjalan.

Belum dipastikan dari dokumentasi, jadi dibuktikan lebih dulu di tahap 1: penukaran index berlangsung atomik dan membawa pengaturannya.

## Pertanyaan Terbuka

1. **Apakah kualitas pencarian sepadan dengan satu layanan tambahan?** Kalau tidak, pakai `pg_trgm`.
2. Apakah SKU, merek, atau spesifikasi ikut bisa dicari? Sekarang hanya nama. Usulan: mulai dari nama dan kategori.
3. Apakah batas 500 cukup? Perlu diukur dengan katalog sebesar perkiraan produksi.
4. Apakah perlu daftar sinonim, misalnya "hp" dan "handphone"? Usulan: menyusul, setelah kata kunci tanpa hasil bisa dilihat.

## Rencana Implementasi

1. **Fondasi:** klien Meilisearch, konfigurasi, profil Docker, penyusunan ulang, dan `make search-rebuild`. Pencarian belum berubah.
2. **Sinkronisasi:** tabel antrean, pengisian dari usecase, worker, dan penyusunan ulang harian.
3. **Pencarian:** `IDs` dan `relevance` di `FindAll`, cadangan `ILIKE`, dan pilihan **Paling sesuai** di front.
4. **Pengukuran:** uji dengan 10 ribu produk contoh, lalu tetapkan batas id dan toleransi salah ketik.

Untuk mematikannya kapan saja, kosongkan `MEILI_URL` lalu mulai ulang server.
