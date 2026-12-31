# RFC 0024: Impor CSV

- **Status:** Implemented
- **Tanggal:** 2026-12-31
- **Terkait:** [RFC 0010](0010-inventory.md) (stok), [RFC 0021](0021-users-roles-audit.md) (izin & audit)

## Ringkasan

Kategori, produk, supplier, penyesuaian stok, dan stok opname bisa diisi dari file CSV. Alurnya mengikuti SA-POS: unduh template → pilih file → **periksa** tiap baris (baru, diubah, bermasalah) → impor.

## 1. Alur & API

| Rute (di bawah `/v1/admin/<jenis>`) | Isi |
|---|---|
| `GET …/import` | Kolom template dan baris contoh |
| `POST …/import/preview` | Hasil tiap baris, tanpa menyimpan apa pun |
| `POST …/import` | Impor sungguhan, bentuk jawabannya sama |

`<jenis>`: `categories`, `products`, `suppliers`, `stock-adjustments`, `stock-opnames`. Opname yang masih draf juga punya `/:id/import` dengan tiga rute yang sama.

- File dikirim dua kali, sebagai field multipart `file`. Server tidak menyimpan file sementara, jadi tidak ada yang perlu dibersihkan.
- Pemeriksaan menjalankan kode yang sama dengan impor, lalu transaksinya dibatalkan. Karena itu hasilnya sama, kecuali datanya berubah di antaranya.
- Izin sama dengan mengisi lewat form: `product.manage`, `supplier.manage`, `stock.adjust`, `stock.opname`.
- Audit log mencatat nama file dan jumlah baris baru, diubah, dan gagal. Pemeriksaan tidak dicatat.

## 2. File

- Maksimal 2 MB dan 2.000 baris. Isi diperiksa dari byte-nya, bukan dari ekstensi atau MIME.
- Pemisah koma, titik koma, atau tab. UTF-8 (dengan atau tanpa BOM) atau Windows-1252.
- Urutan kolom bebas. Kolom yang tidak dikenal dilewati dan disebutkan.
- Uang: `10000`, `10.000`, dan `Rp 10.000` sama. Jumlah: `1.000` **ditolak** karena bisa berarti seribu atau satu.
- Tanggal: `2026-12-31` atau `31/12/2026`.
- Angka panjang yang sudah diubah Excel (`8,99E+12`) dilaporkan sebagai masalah, tidak ditebak.
- Tanda petik di depan angka atau simbol rumus (`'0812`, `'-A1`) dibuang. Template memakainya supaya spreadsheet tidak menjalankan isi sel sebagai rumus.
- Template memakai titik koma kalau bahasa browser memakai koma desimal, karena begitulah Excel memisahkan kolomnya.

File yang rusak sebagai satu kesatuan dijawab `IMPORT_INVALID` dengan `details.reason`.

## 3. Data master

Baris yang benar disimpan dan baris yang bermasalah dilaporkan. Setiap data memakai transaksi pendeknya sendiri. Sel kosong tidak mengubah data lama, dan impor tidak pernah menghapus.

| Jenis | Dicocokkan dengan | Catatan |
|---|---|---|
| Kategori | slug, lalu nama | Induk boleh kategori yang sudah ada atau baris di atasnya |
| Supplier | kode | Tanpa kode mendapat nomor otomatis. Nama yang sudah ada tanpa kode ditolak supaya tidak dobel |
| Produk | SKU, lalu nama | Satu baris satu varian. Baris tanpa nama ikut produk di atasnya. Satu varian bermasalah menahan seluruh produknya |

Produk baru menjadi draf kecuali `status` diisi. Kategori dan satuan yang belum ada tidak dibuat otomatis, supaya salah ketik tidak menjadi data baru. Stok awal hanya untuk varian baru. Foto tidak ikut CSV.

## 4. Dokumen stok

Semua atau tidak sama sekali: satu baris bermasalah berarti tidak ada yang disimpan. Hasilnya **draf**, dan stok baru berubah saat diposting. Kolom `sku` juga menerima barcode.

- **Penyesuaian:** satu draf, maksimal 500 baris. `reason` menentukan arah: `opening` dan `found` menambah, `loss`, `damage`, `scrap`, dan `expiry` mengurangi. Kata Indonesia (`rusak`, `hilang`, …) juga diterima. Jumlah minus boleh untuk alasan yang mengurangi dan ditolak untuk yang menambah.
- **Opname:** ke draf baru, atau ke draf yang sedang dihitung. Di draf itu `GET` memberi **lembar hitung** berisi barang yang belum dihitung. Jumlah kosong berarti belum dihitung, `0` berarti habis. Menghitung ulang mengganti angka lama. Stok sistem diambil **saat impor**, sama seperti menghitung lewat form, jadi impor sebaiknya segera setelah menghitung.

## 5. Belum termasuk

Ekspor data master untuk diubah lalu diimpor lagi, foto lewat URL, satuan tambahan per produk, dan file Excel (`.xlsx`).
