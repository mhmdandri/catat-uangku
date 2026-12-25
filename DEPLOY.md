# Panduan Environment & Deploy — Natakas Backend

Dokumen ini menjadi checklist lengkap saat menjalankan **Natakas Backend** di **Developer Mode** maupun saat **deploy dari awal (Production Mode)** supaya tidak ada secret atau environment variable yang terlewat.

---

## 1. Prioritas File Environment (`config/config.go`)

Backend otomatis memilih file `.env` berdasarkan `APP_ENV` (prioritas dari tertinggi ke terendah):

- **Developer Mode (`APP_ENV=development` atau kosong):**
  1. Environment variable proses / shell
  2. `.env.development.local`
  3. `.env.local`
  4. `.env.development`
  5. `.env`
- **Production Mode (`APP_ENV=production`):**
  1. Environment variable proses / Docker Compose
  2. `.env.production.local`
  3. `.env.production`
  4. `.env`
  *(File `.env.local` sengaja **tidak** dimuat saat `APP_ENV=production` agar konfigurasi lokal developer tidak membocori production.)*

> File `.env`, `.env.local`, `.env.development`, dan `.env.production` di-ignore oleh Git. Hanya file `*.example` yang masuk ke repository.

---

## 2. Daftar Lengkap Secret & Environment Variables

### A. Secret Wajib (Simpan di Password Manager / Vault)

| Variable | Wajib di Prod? | Fungsi | Cara Mendapatkan / Generate |
| :--- | :---: | :--- | :--- |
| `DB_PASSWORD` | **Wajib** | Password user PostgreSQL | Generate: `openssl rand -base64 32` |
| `JWT_SECRET` | **Wajib** | Signing key token akses & refresh (min. 32 karakter) | Generate: `openssl rand -base64 48` |
| `GOOGLE_CLIENT_ID` | Opsional* | OAuth2 Client ID untuk Login Google | Google Cloud Console → APIs & Services → Credentials |
| `GOOGLE_CLIENT_SECRET` | Opsional* | OAuth2 Client Secret untuk Login Google | Google Cloud Console → APIs & Services → Credentials |
| `MAIL_API_KEY` | Opsional** | API Key untuk `mail-api` (verifikasi email, reset password, undangan grup) | Dari konfigurasi service `mail-api` Anda |
| `TURNSTILE_SECRET_KEY` | Opsional*** | Secret key anti-bot Cloudflare Turnstile (login/register) | Cloudflare Dashboard → Turnstile → Widget → Secret Key |

- \* Jika dikosongkan, fitur Login dengan Google nonaktif.
- \** Jika `MAIL_API_URL` dikosongkan, token tetap dibuat tetapi email tidak dikirim (aman untuk dev lokal).
- \*** Jika dikosongkan, verifikasi Turnstile dilewati otomatis (cocok untuk dev lokal). Di production **sangat disarankan diisi** dan harus sepasang dengan `NEXT_PUBLIC_TURNSTILE_SITE_KEY` di frontend.

### B. Konfigurasi Non-Secret

| Variable | Contoh Developer | Contoh Production | Keterangan |
| :--- | :--- | :--- | :--- |
| `APP_ENV` | `development` | `production` | Mengatur default `COOKIE_SECURE`, perilaku OAuth redirect, dan prioritas file `.env` |
| `APP_PORT` | `:8080` | `:8080` | Port listen server Go |
| `DB_HOST` | `127.0.0.1` | `catat-db` | Di `docker-compose.yml`, otomatis memakai container `catat-db` |
| `DB_PORT` | `5432` | `5432` | Port PostgreSQL |
| `DB_USER` | `postgres` | `natakas` | User PostgreSQL |
| `DB_NAME` | `catatuangku` | `natakas` | Nama database PostgreSQL |
| `DB_SSLMODE` | `disable` | `disable` / `require` | `disable` untuk container internal Docker, `require` untuk managed DB eksternal |
| `JWT_ISSUER` | `catatuangku-api` | `natakas-api` | Klaim `iss` JWT *(jangan ubah saat app sudah live jika tidak ingin me-logout semua sesi)* |
| `JWT_AUDIENCE` | `catatuangku-client` | `natakas-client` | Klaim `aud` JWT |
| `COOKIE_DOMAIN` | *(kosong)* | *(kosong)* atau `.domainanda.com` | Isi dengan titik di depan hanya jika frontend & backend beda subdomain |
| `COOKIE_SECURE` | `false` | `true` | Wajib `true` di HTTPS production |
| `COOKIE_SAMESITE` | `lax` | `lax` / `none` | Gunakan `none` hanya jika cross-site dengan `COOKIE_SECURE=true` |
| `CORS_ALLOWED_ORIGINS` | `http://localhost:3000` | `https://app.domainanda.com` | Origin frontend yang diizinkan (pisahkan koma, tanpa trailing `/`) |
| `FRONTEND_URL` | `http://localhost:3000` | `https://app.domainanda.com` | Base URL untuk tautan di email verifikasi, reset password, & undangan grup |
| `FRONTEND_REDIRECT_URL` | `http://localhost:3000/auth/callback` | `https://app.domainanda.com/auth/callback` | Tujuan redirect setelah login Google berhasil |
| `BACKEND_URL` | `http://localhost:8080` | `https://api.domainanda.com` | Fallback untuk membentuk `GOOGLE_REDIRECT_URL` |
| `GOOGLE_REDIRECT_URL` | `http://localhost:8080/api/v1/auth/google/callback` | `https://api.domainanda.com/api/v1/auth/google/callback` | Harus **persis sama** dengan Authorized Redirect URI di Google Cloud Console |
| `MAIL_API_URL` | *(kosong)* | `http://mail-api:8082/api/send-email` | Endpoint service pengirim email |
| `MAIL_FROM_EMAIL` | `no-reply@localhost` | `no-reply@domainanda.com` | Alamat pengirim email |
| `MAIL_FROM_NAME` | `Natakas` | `Natakas` | Nama pengirim email |
| `TURNSTILE_HOSTNAMES` | `localhost` | `app.domainanda.com` | Allowlist hostname Turnstile (tanpa `https://`, pisahkan koma jika lebih dari satu) |

---

## 3. Menjalankan Developer Mode (Lokal)

1. Salin template developer:
   ```bash
   cp .env.development.example .env.local
   ```
2. Sesuaikan `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASSWORD`, dan `DB_NAME` dengan PostgreSQL lokal Anda.
3. Jalankan backend:
   ```bash
   go run .
   ```
   Server berjalan di `http://localhost:8080` (Swagger UI di `http://localhost:8080/swagger/index.html`).

---

## 4. Deploy dari Awal — Production Mode (VPS + Docker Compose)

### Langkah 1: Pastikan Docker Network Tersedia
`docker-compose.yml` menggunakan external network `moha_network` (supaya backend, frontend, reverse proxy, dan `mail-api` bisa saling terhubung):
```bash
docker network create moha_network || true
```

### Langkah 2: Buat File `.env` Production
```bash
cp .env.production.example .env
chmod 600 .env
```

### Langkah 3: Generate & Isi Semua Secret di `.env`
Generate secret acak yang kuat di server:
```bash
# Untuk DB_PASSWORD
openssl rand -base64 32

# Untuk JWT_SECRET
openssl rand -base64 48
```
Lalu buka `.env` dan pastikan semua bagian berikut sudah terisi benar:
- `APP_ENV=production`
- `DB_USER`, `DB_PASSWORD`, `DB_NAME`
- `JWT_SECRET`, `JWT_ISSUER`, `JWT_AUDIENCE`
- `COOKIE_SECURE=true`
- `CORS_ALLOWED_ORIGINS`, `FRONTEND_URL`, `FRONTEND_REDIRECT_URL`, `BACKEND_URL`
- `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GOOGLE_REDIRECT_URL` *(pastikan `GOOGLE_REDIRECT_URL` terdaftar di Google Cloud Console)*
- `MAIL_API_URL`, `MAIL_API_KEY`, `MAIL_FROM_EMAIL`, `MAIL_FROM_NAME=Natakas`
- `TURNSTILE_SECRET_KEY`, `TURNSTILE_HOSTNAMES` *(hostname harus cocok dengan domain frontend)*

### Langkah 4: Build & Jalankan Container
```bash
docker compose up -d --build
```

### Langkah 5: Verifikasi Pasca-Deploy
```bash
# Cek status container & healthcheck database
docker compose ps

# Cek log backend (pastikan koneksi DB & auto-migrate sukses tanpa error)
docker compose logs -f backend
```

### Catatan Saat Reset / Ganti `DB_PASSWORD` atau `DB_USER`
Volume `postgres_data` hanya membaca `POSTGRES_USER` dan `POSTGRES_PASSWORD` saat database pertama kali dibuat. Jika Anda mengubah `DB_PASSWORD` setelah volume sudah ada, ubah juga password di dalam PostgreSQL atau hapus volume (hanya jika ingin reset total data).
