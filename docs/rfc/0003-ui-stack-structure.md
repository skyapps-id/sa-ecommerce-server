# RFC 0003: Stack & Struktur UI

- **Status:** Accepted
- **Penulis:**
- **Tanggal:** 2026-12-28
- **Terkait:** RFC 0001 (pertanyaan terbuka no. 2), RFC 0002; `license-manager-fe`, `sa-center/ui`

## Ringkasan

UI memakai **SvelteKit 3** (Svelte 5, Tailwind 4, shadcn-svelte) dalam satu pnpm workspace `ui/`, berisi dua aplikasi:

- **front**: toko untuk pembeli, dirender di server (SSR) demi SEO.
- **admin**: dashboard pengelola, berupa SPA statis.

Keduanya berbagi package `@sa-ecommerce/api`.

## Latar Belakang

Toko butuh SEO (halaman produk dan kategori harus terindeks dengan HTML lengkap), sedangkan pengelola butuh dashboard. Pilihan yang dipertimbangkan: Astro atau SvelteKit.

## Keputusan

### SvelteKit, bukan Astro

- SvelteKit merender di server, jadi SEO setara Astro. Halaman statis bisa di-prerender.
- Toko online sangat interaktif (keranjang, login, stok, checkout). Di Astro bagian itu jadi "islands" Svelte plus SSR yang diurus sendiri, ujungnya dua framework.
- Dashboard tetap butuh framework aplikasi. Dengan SvelteKit, toko dan admin memakai satu bahasa dan satu set komponen.
- Tim sudah memakai SvelteKit + shadcn-svelte + TanStack Query di `license-manager-fe` dan `sa-center/ui`. Astro dipakai tim untuk situs konten (`sa-pos-landing`), dan untuk blog toko nanti Astro tetap pilihan yang tepat sebagai situs terpisah.

### Dua aplikasi, bukan satu

| Hal | front | admin |
|---|---|---|
| Render | SSR (`adapter-node`) | SPA (`adapter-static`, fallback `index.html`) |
| Data | `+page.server.ts`, API dipanggil dari server | TanStack Query dari browser |
| Env | `API_BASE_URL` (private, runtime), `PUBLIC_SITE_URL` | `PUBLIC_API_BASE_URL` (public, static) |
| Indeks | `robots.txt` dinamis + `sitemap.xml` | `noindex` + `Disallow: /` |
| Deploy | Node server | File statis (nginx/CDN) |

Alasannya: kode admin tidak terkirim ke pengunjung toko, bundle toko tetap kecil (penting untuk Core Web Vitals/SEO), dan keduanya bisa di-deploy terpisah.

### Struktur

```
ui/
├── front/        # SvelteKit SSR
├── admin/             # SvelteKit SPA
├── packages/api/      # @sa-ecommerce/api: createApi(), ApiError, ERROR_MESSAGES, tipe dari swagger
└── design-system/     # front.md, admin.md
```

### Kontrak API

- Server menghasilkan `docs/swagger.json` (`make swag`, pakai `--useStructName`).
- `pnpm gen:api` mengubahnya ke OpenAPI 3 dan menghasilkan `packages/api/src/schema.d.ts` (openapi-typescript).
- `packages/api/src/types.ts` merapikan tipe hasil generate. Swagger 2 tidak bisa menandai field wajib/nullable, jadi tipe respons dikencangkan di sini.
- Pesan untuk pengguna diambil dari `code` error (`ERROR_MESSAGES`, bahasa Indonesia), bukan dari `message` server (RFC 0002).

Ini menjawab pertanyaan terbuka no. 3 di RFC 0002: cukup `swagger.json`, tanpa `openapi.yaml` tulisan tangan.

### Design system

Dibuat dengan skill ui-ux-pro-max lalu diverifikasi (kontras WCAG AA dihitung untuk setiap pasangan warna). Detail dan alasan penyesuaiannya di `ui/design-system/`. Ringkasnya:

- **front:** retail bersih, emerald `#047857` + oranye promo `#C2410C`, Rubik / Nunito Sans, tombol minimal 44px.
- **admin:** Minimalism & Swiss, padat, slate, terang + gelap, Fira Sans / Fira Code.

### Konvensi kode

- SvelteKit 3: import `#lib/...` dengan ekstensi, env lewat `src/env.ts`.
- Prettier (tab, kutip tunggal, 100 kolom, plugin Svelte + Tailwind). Vitest untuk fungsi murni, wajib untuk perhitungan uang.
- Load data di `+page.server.ts` (front) atau TanStack Query (admin), bukan `onMount`.

## Dampak

- Front perlu proses Node di produksi, sedangkan admin cukup file statis.
- CORS server harus mengizinkan origin admin. Saat ini default `*`; perketat lewat `CORS_ALLOW_ORIGINS` di produksi.

## Pertanyaan Terbuka

1. Nama dan brand toko. `SITE` di `front/src/lib/config.ts` masih placeholder "SA Store".
2. Login admin (menunggu keputusan auth di RFC 0002). Saat ini endpoint dan halaman admin belum dilindungi.
3. Hosting front (Node): container di VPS yang sama dengan server, atau platform terpisah?
4. Endpoint server untuk halaman kategori berdasarkan slug (`GET /v1/categories/slug/:slug`), dibutuhkan halaman `/categories/[slug]`.
