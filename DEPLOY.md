# Panduan Environment, Deploy & Migrasi — NataKas Backend

Dokumen ini menjadi panduan operasional **NataKas Backend** untuk **Development Mode**, **Production Mode (PostgreSQL Standalone)**, **Migrasi Database Terencana**, **Parallel Deployment**, dan **Rollback**.

---

## 1. Prioritas File Environment (`config/config.go`)

Backend otomatis memilih file `.env` berdasarkan `APP_ENV` (prioritas tertinggi → terendah):

- **Development Mode (`APP_ENV=development` atau kosong):**
  1. Environment variable proses / shell
  2. `.env.development.local`
  3. `.env.local`
  4. `.env.development`
  5. `.env`
- **Production Mode (`APP_ENV=production`):**
  1. Environment variable proses / Docker Compose (`environment` > `env_file`)
  2. `.env.production.local`
  3. `.env.production`
  4. `.env`
  *(File `.env.local` sengaja **tidak** dimuat saat `APP_ENV=production`.)*

> File `.env`, `.env.local`, `.env.development`, dan `.env.production` di-ignore oleh Git. Jangan pernah memasukkan kredensial atau secret ke repository.

---

## 2. Pengendalian Auto-Migration (`DB_AUTO_MIGRATE`)

`DB_AUTO_MIGRATE` menggunakan validasi **strict boolean (`"true"` | `"false"`)** dan prinsip **fail-closed**:

- Jika **tidak diset / kosong**: default **`false`** di semua environment.
- Jika bernilai **tidak valid** (mis. `"yes"`, `"1"`, `"flase"`): startup langsung gagal dengan error validasi (tidak pernah menjalankan migrasi secara tidak sengaja).
- Ketika **`DB_AUTO_MIGRATE=false`** (wajib di production & parallel deployment):
  - Backend tetap melakukan koneksi PostgreSQL dengan retry readiness check (`DB_CONNECT_MAX_RETRIES`, `DB_CONNECT_RETRY_DELAY`).
  - Backend **tidak** menjalankan `CREATE EXTENSION`, `GORM AutoMigrate`, `ensureInvitationUniqueIndex`, `ensureNotificationSchema`, `ensurePeriodStartDayDefaults`, `ensureRefreshTokenSchema`, `seedCategories`, maupun operasi DDL/seeding startup lainnya.
  - Seluruh operasi CRUD & fitur bisnis berjalan normal terhadap schema existing.
- Ketika **`DB_AUTO_MIGRATE=true`** (eksplisit di development lokal):
  - Seluruh inisialisasi ekstensi, migrasi schema, index/constraint, default backfill, dan seeding kategori dijalankan seperti perilaku existing.

---

## 3. Daftar Environment Variables Utama

| Variable | Contoh Development | Contoh Production (Standalone DB) | Keterangan |
| :--- | :--- | :--- | :--- |
| `APP_ENV` | `development` | `production` | Mode aplikasi & default `COOKIE_SECURE` / `ENABLE_SWAGGER` |
| `APP_PORT` | `:8080` | `:8080` | Port listen internal server Go |
| `DB_HOST` | `127.0.0.1` / `db` | `postgres-db` | Host PostgreSQL standalone di `db_network` |
| `DB_PORT` | `5432` | `5432` | Port PostgreSQL |
| `DB_USER` | `natakas_dev` | `natakas` | User PostgreSQL |
| `DB_NAME` | `natakas_dev` | `natakas` | Nama database PostgreSQL |
| `DB_SSLMODE` | `disable` | `disable` / `require` | `disable` di `db_network` internal |
| `DB_AUTO_MIGRATE` | `true` *(eksplisit)* | `false` *(wajib)* | Mencegah konflik DDL/seed di production & parallel deployment |
| `DB_CONNECT_MAX_RETRIES` | `10` | `15` | Jumlah percobaan koneksi saat PostgreSQL belum siap |
| `DB_CONNECT_RETRY_DELAY` | `2s` | `2s` | Jeda antar percobaan koneksi |
| `DB_ENV_FILE` | *(tidak dipakai)* | Path file env DB standalone | Dipakai `docker-compose.prod.yml` untuk memuat `DB_PASSWORD` |
| `UPLOADS_VOLUME_NAME` | *(lokal dev)* | `backend_uploads_data` | External volume upload bersama (mount `/app/uploads`) |
| `BACKEND_CONTAINER_NAME` | `natakas-backend-dev` | `catat-backend` / `natakas-backend` | Wajib berbeda antar instance saat parallel deployment |
| `JWT_SECRET` | secret dev ≥32 char | *(pertahankan existing!)* | **Jangan ubah** secret existing di production |
| `JWT_ISSUER` | `catat-uangku` | `catat-uangku` | Pertahankan konsisten agar sesi/token tetap valid |
| `JWT_AUDIENCE` | `catat-uangku` | `catat-uangku` | Pertahankan konsisten agar sesi/token tetap valid |
| `COOKIE_DOMAIN` | *(kosong)* | *(kosong)* | Kosongkan untuk **host-only cookies** (wajib saat paralel!) |
| `COOKIE_SECURE` | `false` | `true` | Wajib `true` di HTTPS |
| `COOKIE_SAMESITE` | `lax` | `lax` | Gunakan `none` hanya jika cross-site + `COOKIE_SECURE=true` |
| `CORS_ALLOWED_ORIGINS` | `http://localhost:3000` | `https://natakas.my.id` | Origin frontend yang diizinkan (pisahkan koma) |
| `FRONTEND_URL` | `http://localhost:3000` | `https://natakas.my.id` | Base URL tautan email verifikasi, reset password, ubah email, & undangan grup |
| `FRONTEND_REDIRECT_URL` | `http://localhost:3000/auth/callback` | `https://natakas.my.id/auth/callback` | Redirect akhir Google OAuth web |
| `GOOGLE_REDIRECT_URL` | `http://localhost:8080/api/v1/auth/google/callback` | `https://natakas.my.id/api/v1/auth/google/callback` | Wajib terdaftar di Google Cloud Console |
| `TURNSTILE_HOSTNAMES` | `localhost` | `natakas.my.id` | Allowlist hostname Cloudflare Turnstile |
| `ENABLE_SWAGGER` | `true` | `false` | Nonaktifkan Swagger di production |

---

## 4. Menjalankan Development Mode (Lokal)

### A. Menggunakan Docker Compose Development (PostgreSQL Lokal)
```bash
cp .env.example .env
# Pastikan JWT_SECRET terisi (minimal 32 karakter) dan DB_AUTO_MIGRATE=true
docker compose -f docker-compose.yml -f docker-compose.dev.yml up -d --build
```
Overlay `docker-compose.dev.yml` membuat:
- Container PostgreSQL lokal (`natakas-db-dev`) dengan volume terpisah `postgres_dev_data`
- Volume upload lokal terpisah `natakas_uploads_dev_data` (di-mount ke `/app/uploads`)
- Network bridge lokal `natakas_dev_net` (tidak memerlukan `moha_network` / `db_network`)

### B. Menggunakan `go run .`
```bash
cp .env.example .env.local
# Pastikan DB_AUTO_MIGRATE=true dan kredensial PostgreSQL lokal sudah benar
go run .
```

---

## 5. Deploy Production Mode (PostgreSQL Standalone + Shared Uploads)

### Prasyarat VPS
1. External Docker network `moha_network` dan `db_network` sudah tersedia.
2. Container PostgreSQL standalone (`postgres-db`) berjalan di `db_network`.
3. External Docker volume `backend_uploads_data` sudah tersedia.
4. File env secret PostgreSQL standalone tersedia di path yang dikonfigurasi pada `DB_ENV_FILE`.

### Langkah Deploy
```bash
cp .env.example .env
chmod 600 .env
```
Sesuaikan `.env` production (minimal cek checklist berikut):
- `APP_ENV=production`
- `DB_AUTO_MIGRATE=false`
- `DB_ENV_FILE=/path/to/postgresDB/secrets/natakas.env` *(path aktual di VPS)*
- `DB_HOST=postgres-db`, `DB_PORT=5432`, `DB_USER=natakas`, `DB_NAME=natakas`, `DB_SSLMODE=disable`
- `UPLOADS_VOLUME_NAME=backend_uploads_data`
- `BACKEND_CONTAINER_NAME=natakas-backend` *(atau `catat-backend` untuk instance lama)*
- `JWT_SECRET`, `JWT_ISSUER=catat-uangku`, `JWT_AUDIENCE=catat-uangku` *(sama dengan existing)*
- `COOKIE_DOMAIN=` *(kosong — host-only cookie)*, `COOKIE_SECURE=true`
- `FRONTEND_URL`, `CORS_ALLOWED_ORIGINS`, `FRONTEND_REDIRECT_URL`, `GOOGLE_REDIRECT_URL`, `TURNSTILE_HOSTNAMES` sesuai domain instance

Validasi dan jalankan container:
```bash
docker compose -f docker-compose.yml -f docker-compose.prod.yml config --quiet
docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d --build
```

Verifikasi pasca-deploy:
```bash
docker compose -f docker-compose.yml -f docker-compose.prod.yml ps
docker compose -f docker-compose.yml -f docker-compose.prod.yml logs --tail=50 backend
# Pastikan log menampilkan:
#   [database] DB_AUTO_MIGRATE=false: melewati seluruh operasi migrasi schema dan seeding startup
# Pastikan volume existing ter-mount ke /app/uploads:
docker inspect "${BACKEND_CONTAINER_NAME:-natakas-backend}" --format '{{range .Mounts}}{{.Name}} -> {{.Destination}}{{println}}{{end}}'
```

---

## 6. Panduan Migrasi Database Terencana

Karena `DB_AUTO_MIGRATE=false` di production, setiap perubahan schema database di masa depan dilakukan **secara terencana**:

1. **Backup Wajib Sebelum Migrasi:**
   ```bash
   docker exec postgres-db pg_dump -U natakas -d natakas -F c -f /tmp/natakas_pre_migrate.dump
   docker cp postgres-db:/tmp/natakas_pre_migrate.dump "./natakas_pre_migrate_$(date +%Y%m%d_%H%M).dump"
   docker exec postgres-db rm -f /tmp/natakas_pre_migrate.dump
   ```
2. **Utamakan SQL Migration Additive & Backward-Compatible:**
   Jalankan script SQL versi terkontrol (`backend/migrations/*.sql`) menggunakan `psql -v ON_ERROR_STOP=1` pada `postgres-db` sehingga kedua instance paralel tetap kompatibel.
3. **Jika Membutuhkan One-Off GORM AutoMigrate:**
   - Lakukan saat window maintenance / traffic rendah.
   - Jalankan hanya **satu** proses sementara dengan `DB_AUTO_MIGRATE=true` (JANGAN pernah menyalakan `DB_AUTO_MIGRATE=true` secara permanen pada service production atau pada dua instance bersamaan).
   - Verifikasi hasil schema di `postgres-db`, lalu pastikan seluruh service production berjalan kembali dengan `DB_AUTO_MIGRATE=false`.

---

## 7. Parallel Deployment Safety & Rollback

Ringkasan audit keamanan parallel deployment:
- **Tidak ada** cron job, scheduler, recurring transaction worker, atau background worker pengirim email/notifikasi di backend (semua request-driven).
- **File upload** menggunakan nama UUIDv4 + `O_CREATE|O_EXCL` sehingga bebas tabrakan pada volume bersama `backend_uploads_data`.
- **In-memory state** (`refreshGraceCache` 10s, mobile OAuth `grants` 1m, rate limiter) bersifat per-instance — **jangan** melakukan load-balancing round-robin antar 2 backend untuk sesi yang sama; pertahankan pemetaan 1 domain → 1 pasangan frontend+backend.

### Rollback Cepat (Zero Data Loss)
- **Aturan mutlak:** Jangan pernah jalankan `docker compose down -v`, `DROP TABLE`, atau `TRUNCATE`.
- Untuk menonaktifkan instance baru tanpa mengganggu `uangku.mohaproject.tech`:
  ```bash
  docker compose -f docker-compose.yml -f docker-compose.prod.yml down
  ```
- Untuk mengembalikan versi kode:
  ```bash
  git checkout <commit-sebelumnya>
  docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d --build
  ```

Lihat runbook migrasi lengkap (termasuk Google OAuth, Cloudflare Turnstile, Reverse Proxy, dan verifikasi lintas domain) di [../docs/MIGRATION_AND_PARALLEL_DEPLOYMENT.md](../docs/MIGRATION_AND_PARALLEL_DEPLOYMENT.md).
