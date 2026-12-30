# RFC 0007: Alamat & Data Wilayah

- **Status:** Accepted
- **Penulis:** Tim SA E-commerce
- **Tanggal:** 2026-12-28
- **Terkait:** RFC 0004 §6 (ongkir), RFC 0006 (alamat tersimpan)

## Ringkasan

Alamat customer dibuat seperti di Shopee dan Tokopedia:

- Wilayah dipilih bertingkat: Provinsi → Kota/Kabupaten → Kecamatan → Kelurahan/Desa. Data wilayah resmi Kemendagri disimpan di tabel `regions`.
- Kode pos terisi otomatis dari kelurahan dan masih bisa diubah.
- Titik lokasi di peta boleh diisi, boleh tidak.
- Satu akun bisa menyimpan sampai 20 alamat.
- Di front, daftar alamat punya tombol "Tambah Alamat Baru" yang membuka form di dialog.

## Latar Belakang & Motivasi

Di RFC 0006, alamat diketik bebas: kecamatan, kota, provinsi, dan kode pos. Akibatnya ada salah ketik, nama wilayah tidak seragam, dan kode pos tidak cocok dengan wilayahnya, padahal kode pos dan koordinat dipakai untuk menghitung ongkir. Pembeli Indonesia juga sudah terbiasa memilih wilayah dari daftar dan menandai lokasi di peta.

## Tujuan

- Tabel `regions` berisi semua wilayah administrasi beserta kode pos kelurahan dan koordinat pusat provinsi dan kota/kabupaten.
- Endpoint publik untuk membaca wilayah per tingkat.
- Alamat menyimpan kode kelurahan. Nama wilayah diisi server dari kode itu, bukan dari input pembeli.
- Titik lokasi berupa latitude dan longitude, wajib untuk alamat kirim (lihat W10).
- Batas alamat naik dari 10 menjadi 20.

## Bukan Tujuan

- Mengisi alamat otomatis dari titik peta (reverse geocoding). Ini butuh layanan geocoding berbayar atau yang punya batas pemakaian.
- Kotak pencarian kecamatan seperti di Tokopedia. Untuk sekarang pembeli cukup menyaring daftar di tiap tingkat.
- Peta di admin.

## Desain yang Diusulkan

### Keputusan

| # | Keputusan |
|---|---|
| W1 | Sumber data adalah [cahyadsn/wilayah](https://github.com/cahyadsn/wilayah) dan [cahyadsn/wilayah_kodepos](https://github.com/cahyadsn/wilayah_kodepos). Lisensinya MIT dan isinya mengikuti kode wilayah Kepmendagri 2025: ±38 provinsi, ±514 kota/kabupaten, ±7.300 kecamatan, dan ±84.000 kelurahan. |
| W2 | `cmd/regiondata` mengubah SQL sumber menjadi `internal/migration/data/regions.tsv.gz`, yang ditanam di binary migrasi. Migrasi mengisi tabel `regions` dari file itu. Pembaruan data ke depan: jalankan generator lagi, lalu buat migrasi baru yang melakukan upsert. |
| W3 | Tingkat dan induk wilayah terbaca dari kodenya: `11` provinsi, `11.01` kota/kabupaten, `11.01.01` kecamatan, `11.01.01.2001` kelurahan. Kolom `level` dan `parent_code` tetap disimpan agar query sederhana. |
| W4 | Alamat menyimpan `region_code` (kode kelurahan) dan salinan nama `province`, `city`, `district`, `village`. Kalau nanti data wilayah diperbarui, alamat lama tetap terbaca. Karena itu `region_code` sengaja tidak memakai FK. |
| W5 | Kode pos boleh dikosongkan. Kalau kosong, server memakai kode pos kelurahan. Pembeli boleh mengubahnya karena satu kelurahan kadang punya lebih dari satu kode pos. |
| W6 | Titik lokasi `latitude` dan `longitude` bertipe `numeric(9,6)`. Keduanya diisi atau keduanya kosong, dan harus berada di dalam kotak batas Indonesia (lintang −11,5 sampai 6,5; bujur 94,5 sampai 141,5). |
| W7 | Peta memakai MapLibre GL dengan data OpenStreetMap. Gaya peta diatur lewat `PUBLIC_MAP_STYLE_URL`; nilai bawaannya OpenFreeMap (`https://tiles.openfreemap.org/styles/liberty`), yang gratis tanpa kunci API. Kalau perlu, nilainya bisa diganti ke penyedia lain (MapTiler, Stadia, atau server tile sendiri). Peta dimuat hanya saat dibuka, lalu diarahkan ke koordinat kota/kabupaten yang dipilih. |
| W8 | Untuk ongkir (RFC 0004), API tarif Biteship menerima kode pos tujuan, dan koordinat untuk kurir instan. Jadi tujuan pengiriman cukup diambil dari alamat, dan endpoint `/v1/shipping/areas` kemungkinan tidak perlu. Kolom `area_id` tetap ada untuk berjaga-jaga. KiriminAja memakai ID wilayahnya sendiri, yang dicari dari nama (RFC 0022 §3). |
| W9 | Batas 20 alamat per akun. |
| W10 | Pin peta wajib. Membuat atau mengubah alamat tanpa pin dijawab `VALIDATION_FAILED` (detail `latitude`). Alamat lama tanpa pin tetap tersimpan, tetapi checkout yang memakainya dijawab `ADDRESS_PIN_REQUIRED` (422, detail `address_id`) sampai pembeli menandainya. Hitung ongkir tetap jalan tanpa pin. Alamat asal toko juga wajib punya pin begitu wilayahnya diisi. |

### Model data

```
regions
  code varchar(13) PK, parent_code varchar(13) NULL, level smallint (1..4),
  name text, postal_code char(5) NULL (kelurahan),
  latitude numeric(9,6) NULL, longitude numeric(9,6) NULL (provinsi, kota/kab)
  INDEX (parent_code, name)

customer_addresses (tambahan)
  region_code varchar(13) NULL     -- kode kelurahan; NULL hanya untuk alamat lama
  village text NOT NULL DEFAULT ''
  latitude numeric(9,6) NULL, longitude numeric(9,6) NULL
  CHECK ((latitude IS NULL) = (longitude IS NULL))
```

### Endpoint

| Method | Path | Keterangan |
|---|---|---|
| GET | `/v1/regions` | Daftar provinsi |
| GET | `/v1/regions/:code/children` | Wilayah satu tingkat di bawah `:code`. `404 REGION_NOT_FOUND` kalau kodenya tidak ada. |

Isi respons: `{list: [{code, name, level, postal_code?, latitude?, longitude?}]}`, diurutkan menurut nama. Header `Cache-Control: public, max-age=86400`.

Body alamat (`POST`/`PUT /v1/account/addresses`) sekarang berisi `region_code`, `postal_code?`, `latitude?`, dan `longitude?`. Field `district`, `city`, dan `province` tidak dikirim lagi; nama-nama itu muncul di respons. Kode error baru: `REGION_NOT_FOUND` (404). Kode kelurahan yang tidak dikenal di body alamat dijawab `VALIDATION_FAILED` dengan detail `region_code`.

### UI front

- `/account/addresses` menampilkan kartu alamat (label, badge Utama, penerima, alamat, tanda "Lokasi ditandai") dan tombol **Tambah Alamat Baru**.
- Form dibuka di dialog dengan `?new` atau `?edit=<id>` di URL, jadi tombol back dan refresh tetap bekerja.
- Di form ada tombol label cepat (Rumah, Kantor, Apartemen, Kos) dan pemilih wilayah bertingkat dengan tab per tingkat serta saringan nama.
- Peta untuk menandai lokasi dibuka lewat tombol. Pembeli bisa menggeser penanda atau memakai lokasi perangkat.
- Browser mengambil data wilayah lewat endpoint front `/api/regions`, sehingga alamat API tetap privat.

## Alternatif yang Dipertimbangkan

- **API area Biteship sebagai satu-satunya sumber wilayah.** Ini membuat alamat bergantung pada akun Biteship dan kuotanya. Selain itu, area Biteship tidak berjenjang sampai kelurahan.
- **API wilayah pihak ketiga yang dipanggil langsung dari browser.** Ada risiko layanannya mati atau terkena batas pemakaian. Data statis ±4 MB di DB lebih andal.
- **Google Maps.** Butuh API key berbayar. MapLibre GL dengan gaya peta yang bisa diganti tidak mengikat ke vendor tertentu. Leaflet juga sempat dipakai, lalu diganti MapLibre (vektor, lebih tajam, dan rotasi/zoom halus di HP).

## Dampak

- **Migrasi:** sekitar 92 ribu baris dimasukkan per 1.000 baris, beberapa detik di lokal. Binary migrasi bertambah sekitar 1 MB.
- **Alamat lama** tidak punya `region_code`. Alamat itu tetap tampil, tetapi saat diubah pembeli wajib memilih wilayah.
- **Privasi:** koordinat rumah termasuk data pribadi. Koordinat hanya dikirim ke pemiliknya dan, nanti, ke kurir.

## Pertanyaan Terbuka

1. Penyedia tile peta untuk produksi.
2. Apakah perlu kotak pencarian kecamatan dan reverse geocoding nanti.

## Rencana Implementasi

1. Server: generator, migrasi `regions`, kolom baru di alamat, endpoint wilayah, validasi alamat.
2. Front: endpoint `/api/regions`, pemilih wilayah, peta, dialog, label cepat.
