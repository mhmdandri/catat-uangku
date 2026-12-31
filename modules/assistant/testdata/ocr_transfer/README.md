# Contoh teks OCR asli bukti transfer

File `.txt` di folder ini adalah keluaran OCR asli dari `tesseract.js` 7.0.0
(bahasa `ind` + `eng`, parameter `preserve_interword_spaces=1`, sama seperti
pemakaian di frontend `lib/receiptOcr.ts`) atas screenshot bukti transfer
yang beredar publik. Dipakai oleh `TestParseTransferProofRealOCR`.

| File | Sumber gambar | Isi |
|---|---|---|
| `mandiri_livin_bifast.txt` | mediakonsumen.com (screenshot Livin' by Mandiri) | Nominal Transfer Rp14.600.000, Metode BI Fast, Biaya Transaksi Rp2.500, Total Transaksi Rp14.602.500 |
| `mandiri_livin_lama.txt` | img.idxchannel.com (screenshot Livin' by Mandiri format lama) | Jumlah IDR 305,000.00, Biaya IDR 6,500.00, Jumlah yang di Debit IDR 311,500.00, Jenis Transfer Online |
| `gopay_ke_bca.txt` | kacateknologi.com (screenshot bukti transfer GoPay ke BCA) | Jumlah transfer Rp255.000, Biaya admin Rp2.500, Total pengurangan Rp257.500 |

Test ini memastikan parser tahan terhadap noise OCR nyata (simbol nyasar,
baris terpotong, format angka Indonesia vs Inggris) dan tetap memisahkan
nominal transfer dari biaya admin.
