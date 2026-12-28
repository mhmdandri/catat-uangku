# Split Bill (Backend)

Modul mandiri **`modules/split_bills/`** untuk membagi tagihan (**Bagi Rata** maupun **Per Item**) bersama teman di luar sistem (`guest`) maupun pengguna Natakas terdaftar, terpisah dari fitur **Grup**, dilengkapi **parser struk OCR berbasis AI** dan **link verifikasi pembayaran sekali pakai**.

## Skema Database (GORM `AutoMigrate`)

1. **`split_bills`** — header tagihan (`title`, `total_amount`, `tax_amount`, `service_amount`, `discount_amount`, `split_type`, `date`, `status`, `expense_transaction_id`).
2. **`split_bill_shares`** — jatah tiap peserta (`user_id` nullable, `guest_name`, `is_payer`, `amount_owed`, `is_paid`, `paid_at`, `receiver_transaction_id`, serta field link mandiri `payment_token`, `payment_token_expires_at`, `payment_token_used_at`, `payment_method`, `verification_status`, `verification_note`).
3. **`split_bill_items`** — rincian item untuk mode `itemized` (`name`, `unit_price`, `quantity`, `assigned_indices`).

Seeder (`database/seeder.go`) otomatis menambahkan kategori global **`Split Bill`** (`type: "income"`) melalui `FirstOrCreate`.

## Endpoint API

### Terproteksi (`AuthMiddleware`)
- `POST /api/v1/split-bills` — buat tagihan (`equal` / `itemized`) + opsional catat pengeluaran ke rekening pembayar.
- `POST /api/v1/split-bills/parse-receipt` — merapikan teks mentah OCR struk via `assistant.LLMClient` menjadi JSON `title`, `items[]`, `tax_amount`, `service_amount`, `discount_amount`, `total_amount` (anti dobel pajak bila struk tertulis *"termasuk PAJAK"*).
- `GET /api/v1/split-bills` — daftar split bill user (`?status=open|settled`).
- `GET /api/v1/split-bills/summary` — total belum terkumpul, sudah lunas, & ringkasan belum bayar teratas.
- `GET /api/v1/split-bills/:id` — detail lengkap beserta shares & items.
- `PUT /api/v1/split-bills/shares/:share_id/settle` — **Tandai Lunas** (conditional update `WHERE is_paid = false` anti *double-click* + opsional catat pemasukan pelunasan ke rekening penerima).
- `POST /api/v1/split-bills/shares/:share_id/link` — mengambil/membuat ulang link konfirmasi 1× pakai (7 hari, otomatis reset status verifikasi jika sebelumnya gagal/mismatch).
- `DELETE /api/v1/split-bills/:id` — hapus split bill milik pembuat.

### Publik (Tanpa Login)
- `GET /api/v1/public/split-bills/pay/:token` — detail tagihan & item khusus peserta terkait.
- `POST /api/v1/public/split-bills/pay/:token/confirm` — konfirmasi pembayaran mandiri (`transfer` dengan verifikasi nominal OCR via AI toleransi `Rp100`, atau `cash` menunggu verifikasi manual). Token langsung expired setelah dipakai (`payment_token_used_at`).

## Pengujian

```bash
go test -v ./modules/split_bills/...
go build ./...
```
