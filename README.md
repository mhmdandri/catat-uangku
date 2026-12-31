# NataKas Backend

Layanan REST API pencatat keuangan pribadi dan grup berbasis Go (`1.26`), Gin, GORM, dan PostgreSQL.

## Menjalankan Development Lokal

### Opsi A — Go Lokal (`go run .`)
1. Salin template environment:
   ```bash
   cp .env.example .env.local
   ```
2. Pastikan `APP_ENV=development` dan `DB_AUTO_MIGRATE=true` secara eksplisit di `.env.local`, lalu sesuaikan kredensial PostgreSQL lokal.
3. Jalankan backend:
   ```bash
   go run .
   ```
   API aktif di `http://localhost:8080` dan Swagger UI di `http://localhost:8080/swagger/index.html`.

### Opsi B — Docker Compose Development (dengan PostgreSQL Lokal)
```bash
cp .env.example .env
docker compose -f docker-compose.yml -f docker-compose.dev.yml up -d --build
```
Overlay `docker-compose.dev.yml` membuat service `db` PostgreSQL lokal (`postgres_dev_data`) dan volume upload terpisah (`natakas_uploads_dev_data`) dengan `DB_AUTO_MIGRATE=true`.

## Menjalankan Production (PostgreSQL Standalone)

Production **tidak** membuat container database baru dan terhubung ke PostgreSQL standalone (`postgres-db`) melalui external network `db_network` serta shared upload volume `backend_uploads_data` dengan `DB_AUTO_MIGRATE=false`:

```bash
cp .env.example .env
chmod 600 .env
# Isi DB_ENV_FILE, JWT_SECRET, FRONTEND_URL, CORS_ALLOWED_ORIGINS, dll.
docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d --build
```

Panduan lengkap konfigurasi production, migrasi database terencana, parallel deployment, dan rollback tersedia di [DEPLOY.md](./DEPLOY.md).

## Pengujian & Verifikasi

```bash
# Unit & regression tests
go test -v ./...

# Static analysis
go vet ./...

# Integration test opsional terhadap PostgreSQL pengujian terisolasi (JANGAN arahkan ke DB production!)
# TEST_DATABASE_DSN="host=127.0.0.1 user=natakas_dev password=... dbname=natakas_test port=15432 sslmode=disable" go test -v ./database/...
```
