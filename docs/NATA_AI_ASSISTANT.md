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
- **OCR Struk Panjang:** pesan berawalan `[HASIL OCR STRUK]` memiliki batas khusus hingga **10000 karakter** (chat biasa tetap 1500 karakter). Jika melebihi batas OCR, backend mengembalikan HTTP 400 dengan pesan ramah `ErrOCRMessageTooLong`. Di frontend, `compactOcrText` hanya merapikan spasi/tab berlebih menjadi satu spasi dan membuang baris kosong — isi pembelian tidak dipotong.
- **Prompt lebih ringkas:** `systemPromptTemplate` dipadatkan ±34% (16.953 → ±11.200 karakter) tanpa menghapus aturan penting; addendum voice ±1.300 karakter. Test `TestSystemPromptStaysCompact` menjaga batas panjang.
- **Mode Suara / Panggilan (`voice_mode`):** request `POST /assistant/chat` menerima field opsional `voice_mode: true`. Saat aktif, `BuildSystemPromptForMode` menambahkan addendum “MODE PANGGILAN SUARA” (balasan maks 2 kalimat pendek, tanpa markdown/bullet/emoji/URL, satu pertanyaan per giliran, tanya ulang bila kemungkinan salah dengar STT, konfirmasi draf singkat dan minta tekan Setujui/Batal, nominal rupiah tetap format `Rp3.002.500`). Mode chat biasa tidak berubah.
- **OCR Struk (`[HASIL OCR STRUK]`):** instruksi prompt mentoleransi typo kecil OCR, mengambil **total akhir** untuk struk belanja, dan **melarang menebak nominal** jika teks OCR tidak jelas (menawarkan catat manual dengan emosi `confused`).
- **OCR Bukti Transfer + biaya admin:** `transfer_proof.go` membaca teks OCR bukti transfer secara deterministik (`Nominal Transfer`/`Jumlah Transfer`, `Biaya Transaksi`/`Biaya Admin`/`Biaya Layanan`, `Total Transaksi`, metode `BI Fast`/`RTGS`/`SKN`). Angka nominal & biaya diverifikasi backend lalu ditempel sebagai `[CATATAN SISTEM — ANGKA BUKTI TRANSFER]` ke pesan LLM. Setelah LLM menjawab, pengaman `applyTransferProofGuard` mengoreksi draf `create_transfer` yang memakai Total Transaksi menjadi Nominal Transfer, dan menambahkan draf `create_transaction` expense terpisah untuk biaya transfer (rekening asal sama, judul `Biaya Transfer <metode>`, kategori biaya/admin bila ada lewat `TransferFeeCategoryID`). Contoh: transfer Rp3.000.000 + biaya BI Fast Rp2.500 (total Rp3.002.500) menghasilkan dua draf, bukan satu transfer Rp3.002.500.
- **Observability tanpa PII:** log backend hanya mencatat `steps`/`step`, `duration_ms`, `tools`, `drafts`, `emotion`, dan `err` — tidak pernah mencatat isi pesan user.

### Read Tools Analitik (baru)

Semua tool analitik menghitung angka di backend (bukan oleh LLM), memakai `period_start_day` user/grup dan zona WIB, mengecualikan transfer (`is_transfer = false`), serta memvalidasi scope/keanggotaan grup.

6. `compare_periods(scope?, group_id?, period_offset?, include_categories?)` — membandingkan periode berjalan dengan periode sebelumnya. Untuk periode berjalan, perbandingan utama memakai `previous_same_span` (porsi hari yang sama) dan menyertakan `previous_full` sebagai konteks. Output: total pemasukan/pengeluaran/arus kas, `change` (nominal + persen, `percent=null` bila pembanding 0), kategori `top_increases`, `top_decreases`, `new_categories`.
7. `get_spending_trend(months?, scope?, group_id?)` — seri 2–12 periode, periode berjalan ditandai `is_partial` dan tidak masuk rata-rata; output `expense_stats` (average/min/max/latest/direction/change_from_previous).
8. `forecast_month_end(scope?, group_id?)` — estimasi pengeluaran akhir periode: `daily_average`, `projected_expense`, `projected_remaining`, `historical_reference`, `reliability` (low/medium/high), `is_estimate`, dan `disclaimer`.
9. `get_category_daily_average(category_ids[], period_offset?, scope?, group_id?)` — total & rata-rata per hari **hanya untuk kategori yang dipilih** (1–10 UUID kategori pengeluaran milik user/global/grup yang boleh diakses). Output per kategori + `combined`. Validasi kategori; kategori lain tidak ikut dihitung.

`search_transactions` kini menerima parameter tambahan:
- `sort_by`: `date_desc` (default) | `date_asc` | `amount_desc` | `amount_asc` (amount memakai `ABS(total_amount)`)
- `min_amount`, `max_amount`: filter nominal absolut.

### Aturan Kategori Buatan User

- Nata tidak boleh menebak pengelompokan kategori (mis. "kebutuhan pokok") dari nama kategori bebas.
- Jika user menyebut nama kategori yang ada, pakai `category_id` itu. Jika memakai istilah umum dan ada kategori dengan nama persis sama, pakai kategori tersebut.
- Jika ambigu/tidak ada yang cocok: Nata **bertanya dulu** sambil menampilkan daftar kategori user; tidak memanggil `get_category_daily_average` sebelum user memilih.
- Jawaban wajib menyebut kategori yang dihitung, periode, dan jumlah hari berjalan.

### Saran Pertanyaan (Suggestions)

- `GET /api/v1/assistant/suggestions` (protected) — mengembalikan `{ "data": { "prompts": [...] } }` berisi maksimal 4 starter prompt berdasarkan kondisi user (punya rekening aktif/transaksi/grup). Tidak memanggil LLM; jika error memakai fallback statis.
- `POST /api/v1/assistant/chat` — response `data` kini dapat berisi `suggested_prompts` (maks 3) yang dibentuk deterministik dari `used_tools` dan jumlah draf; bukan karangan LLM. Klien wajib menampilkan sebagai chip yang **hanya mengisi input** (tidak auto-send); user tetap menekan tombol kirim.


### Simulasi Pembelian & Quick Link Kontekstual

10. `simulate_purchase(item?, price, payment_type, down_payment?, tenor_months?, annual_interest_rate_percent?)` — read-only, tidak menyimpan data. Untuk `cash`: menghitung saldo setelah pembelian & dana darurat tersisa. Untuk `installment`: bunga flat dari pokok pembiayaan (harga − uang muka), total bunga, total pembayaran, cicilan bulanan, rasio cicilan terhadap pemasukan, surplus bulanan setelah cicilan. Rata-rata pemasukan/pengeluaran memakai periode selesai dari ringkasan 3 periode; jika belum ada riwayat → assessment `data_belum_cukup`. Nilai `assessment`: `aman` | `perlu_hati_hati` | `belum_disarankan` | `data_belum_cukup`, disertai `assumptions`.

**Quick Links kontekstual:** response chat kini juga dapat berisi `quick_links` (maks 3) yang dibentuk deterministik dari hasil tool, mis.:
- `compare_periods` → "Lihat transaksi periode ini" dan "Lihat transaksi <kategori naik teratas>"
- `get_spending_trend` / `forecast_month_end` → "Lihat transaksi <periode>"
- `get_category_daily_average` → "Lihat transaksi <kategori terbesar yang dipilih>"
- `search_transactions` → link sesuai filter pencarian
- `simulate_purchase` → "Lihat ringkasan keuangan" / "Cek saldo rekening"

Href mengarah ke `/dashboard/transactions` dengan query `q`, `type`, `scope`, `start_date`, `end_date`; halaman transaksi membaca query tersebut saat render awal sehingga filter langsung aktif. `quick_link` lama (redirect hapus) tetap dipertahankan.

## Pengujian

```bash
go test -v ./modules/assistant/...
go build ./...
```
