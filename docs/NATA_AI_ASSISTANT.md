# Nata AI Assistant (Backend)

Modul **`modules/assistant/`** menyediakan asisten keuangan pribadi (**Nata AI**) berbasis **OpenAI-compatible Tool Calling** dengan prinsip **Read + Write via Approval Card, tanpa kemampuan Delete**.

## Konfigurasi Environment

Semua variabel bersifat *provider-agnostic* (kompatibel dengan OpenRouter, OpenAI, DeepSeek, Groq, atau router self-hosted seperti 9router/Ollama):

| Variabel | Wajib | Default | Keterangan |
|---|---|---|---|
| `NATA_AI_API_KEY` | Ya | - | API Key rahasia (hanya di server) |
| `NATA_AI_BASE_URL` | Ya | - | Base URL OpenAI-compatible tanpa `/chat/completions` |
| `NATA_AI_MODEL` | Ya | - | Nama model yang mendukung *tool calling* |
| `NATA_AI_MAX_TOKENS` | Tidak | `2048` | Batas atas output token per respons LLM |
| `NATA_AI_RATE_LIMIT_PER_MIN` | Tidak | `20` | Batas pesan per `userID` per menit (in-memory) |

## Endpoint

### `POST /api/v1/assistant/chat`
Terproteksi `middleware.AuthMiddleware()` (`userID` selalu diambil dari JWT, tidak pernah dari parameter LLM).

**Request:**
```json
{
  "message": "catat kopi 15rb dan parkir 5rb pakai GoPay",
  "history": [
    { "role": "user", "content": "..." },
    { "role": "assistant", "content": "..." }
  ]
}
```
- Maksimal panjang `message`: `1500` karakter.
- *Sliding window* `history`: `8` pesan terakhir.

**Response:**
```json
{
  "data": {
    "reply": "Siap, Nata sudah siapkan dua drafnya ya...",
    "emotion": "happy",
    "action": { "...": "draf pertama (kompatibilitas)" },
    "actions": [
      {
        "type": "create_transaction",
        "tx_type": "expense",
        "title": "Kopi",
        "amount": 15000,
        "category_id": "<uuid>",
        "account_id": "<uuid>",
        "description": "",
        "date": "2026-12-28"
      }
    ],
    "quick_link": null,
    "used_tools": ["list_categories", "list_accounts", "propose_transaction"]
  }
}
```

## Tool Calling

Seluruh query tool selalu terisolasi ke `userID` JWT.

### Read Tools (auto-execute di server)
1. `get_financial_summary(months?)` — pemasukan, pengeluaran, arus kas bersih, saldo per mata uang, serta **rasio presisi di server** (`expense_ratio_pct`, `savings_rate_pct`, `avg_monthly_expense`, `emergency_fund_months`).
2. `get_category_breakdown(start_date?, end_date?, type?)` — total & persentase per kategori (`is_transfer = false`).
3. `search_transactions(query?, category_id?, account_id?, type?, start_date?, end_date?, limit?, include_transfers?)` — pencarian transaksi termasuk `description` dan riwayat transfer (default `include_transfers = true`).
4. `list_accounts()` — daftar rekening aktif beserta saldo.
5. `list_categories(type?)` — daftar kategori pribadi milik user.

### Draft / Write Tools (tidak menulis ke DB langsung)
1. `propose_transaction(...)` — menyiapkan draf pemasukan/pengeluaran untuk dirender sebagai Approval Card.
2. `propose_transfer(...)` — menyiapkan draf transfer antar rekening (`from_account_id != to_account_id`).

## Guardrails & Keamanan
- **Tanpa Delete Tool:** tidak ada tool hapus/ubah transaksi atau rekening. Permintaan hapus mengembalikan `quick_link` ke `/dashboard/transactions` atau `/dashboard/accounts`.
- **Tanggal hari ini (hardcoded):** `propose_transaction` dan `propose_transfer` selalu memaksa `date` ke tanggal hari ini (WIB) agar AI tidak pernah melakukan *backdate*.
- **Validasi kepemilikan ID:** `category_id`, `account_id`, `from_account_id`, dan `to_account_id` yang tidak valid/bukan milik user otomatis diset `null`.
- **Loop & retry:** batas iterasi `max_steps = 4`, timeout tool `5s`, timeout HTTP `30s`, dan **retry 1× otomatis** (`400ms`) pada error transien/body kosong/429/5xx.
- **Dukungan JSON & SSE:** `client.go` mengirim `"stream": false` dan tetap mendukung respons `text/event-stream` (`parseSSEResponse`).
- **Sanitasi output & emosi:** `extractEmotionAndClean()` menghapus tag `[[emotion:...]]` serta tag HTML nyasar (`<i>`, `<b>`, dll.) dan memvalidasi nilai `emotion` ke whitelist `happy | balanced | empathetic | cautious | confused`.
- **OCR Struk (`[HASIL OCR STRUK]`):** instruksi prompt mentoleransi typo kecil OCR, mengambil **total akhir**, dan **melarang menebak nominal** jika teks OCR tidak jelas (menawarkan catat manual dengan emosi `confused`).
- **Observability tanpa PII:** log backend hanya mencatat `steps`/`step`, `duration_ms`, `tools`, `drafts`, `emotion`, dan `err` — tidak pernah mencatat isi pesan user.

## Pengujian

```bash
go test -v ./modules/assistant/...
go build ./...
```
