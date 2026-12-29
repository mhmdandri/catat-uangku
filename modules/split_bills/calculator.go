package splitbills

import (
	"errors"
	"math"
	"strings"
)

// CalculateEqualShares divides totalAmount equally (rounded to whole Rupiah),
// assigning any rounding remainder to the payerIndex so SUM(shares) == totalAmount.
func CalculateEqualShares(totalAmount float64, count, payerIndex int) ([]float64, error) {
	if count < 2 {
		return nil, errors.New("minimal 2 peserta untuk split bill")
	}
	if totalAmount <= 0 || math.IsNaN(totalAmount) || math.IsInf(totalAmount, 0) {
		return nil, errors.New("total_amount harus lebih besar dari 0")
	}
	if payerIndex < 0 || payerIndex >= count {
		payerIndex = 0
	}

	totalRounded := math.Round(totalAmount)
	base := math.Floor(totalRounded / float64(count))
	shares := make([]float64, count)
	var assigned float64
	for i := 0; i < count; i++ {
		shares[i] = base
		assigned += base
	}
	remainder := totalRounded - assigned
	shares[payerIndex] += remainder
	return shares, nil
}

// CalculateItemizedShares computes each participant's final owed amount:
// 1. Each item's line total (unit_price * qty) is split equally among assigned participant keys.
// 2. Tax, service charge, and discount are allocated proportionally to each participant's item subtotal.
// 3. Any rounding remainder (Rp1-Rp2) is absorbed by payerKey so SUM(shares) == grandTotal.
func CalculateItemizedShares(
	participants []ParticipantInput,
	items []ItemInput,
	taxAmount, serviceAmount, discountAmount float64,
	payerKey string,
) (shares []float64, grandTotal float64, err error) {
	if len(participants) < 2 {
		return nil, 0, errors.New("minimal 2 peserta untuk split bill")
	}
	if len(items) == 0 {
		return nil, 0, errors.New("minimal 1 item untuk mode per item")
	}
	if taxAmount < 0 || serviceAmount < 0 || discountAmount < 0 {
		return nil, 0, errors.New("pajak, service charge, dan diskon tidak boleh negatif")
	}

	keyToIdx := make(map[string]int, len(participants))
	payerIdx := 0
	for i, p := range participants {
		k := strings.TrimSpace(p.Key)
		if k == "" {
			return nil, 0, errors.New("key peserta tidak boleh kosong")
		}
		if _, dup := keyToIdx[k]; dup {
			return nil, 0, errors.New("key peserta tidak boleh duplikat")
		}
		keyToIdx[k] = i
		if k == payerKey || p.IsPayer {
			payerIdx = i
		}
	}

	subtotals := make([]float64, len(participants))
	var itemsSubtotal float64

	for _, item := range items {
		if strings.TrimSpace(item.Name) == "" {
			return nil, 0, errors.New("nama item tidak boleh kosong")
		}
		qty := item.Quantity
		if qty <= 0 {
			qty = 1
		}
		if item.UnitPrice <= 0 {
			return nil, 0, errors.New("harga item harus lebih besar dari 0")
		}
		if len(item.ParticipantKeys) == 0 {
			return nil, 0, errors.New("setiap item harus dipilih minimal 1 peserta")
		}

		// Deduplicate assigned participants on this item
		seen := map[int]bool{}
		idxs := make([]int, 0, len(item.ParticipantKeys))
		for _, pk := range item.ParticipantKeys {
			idx, ok := keyToIdx[strings.TrimSpace(pk)]
			if !ok {
				return nil, 0, errors.New("peserta pada item tidak ditemukan")
			}
			if !seen[idx] {
				seen[idx] = true
				idxs = append(idxs, idx)
			}
		}

		lineTotal := item.UnitPrice * float64(qty)
		itemsSubtotal += lineTotal
		perPerson := lineTotal / float64(len(idxs))
		for _, idx := range idxs {
			subtotals[idx] += perPerson
		}
	}

	if itemsSubtotal <= 0 {
		return nil, 0, errors.New("subtotal item harus lebih besar dari 0")
	}

	adjustment := taxAmount + serviceAmount - discountAmount
	rawTotal := itemsSubtotal + adjustment
	if rawTotal <= 0 {
		return nil, 0, errors.New("total akhir setelah diskon harus lebih besar dari 0")
	}
	grandTotal = math.Round(rawTotal)

	shares = make([]float64, len(participants))
	var sumShares float64
	for i, sub := range subtotals {
		ratio := sub / itemsSubtotal
		val := math.Round(sub + adjustment*ratio)
		if val < 0 {
			val = 0
		}
		shares[i] = val
		sumShares += val
	}

	// Absorb rounding difference into payer so total always matches grandTotal exactly
	diff := grandTotal - sumShares
	shares[payerIdx] += diff
	if shares[payerIdx] < 0 {
		shares[payerIdx] = 0
	}

	return shares, grandTotal, nil
}
