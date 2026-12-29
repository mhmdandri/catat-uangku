package splitbills

import (
	"math"
	"testing"
)

func TestCalculateEqualSharesWithRemainder(t *testing.T) {
	shares, err := CalculateEqualShares(100000, 3, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if shares[0] != 33334 || shares[1] != 33333 || shares[2] != 33333 {
		t.Fatalf("unexpected shares: %+v", shares)
	}
	sum := shares[0] + shares[1] + shares[2]
	if sum != 100000 {
		t.Fatalf("expected sum 100000, got %v", sum)
	}
}

func TestCalculateItemizedSharesProportionalAndShared(t *testing.T) {
	participants := []ParticipantInput{
		{Key: "thoriq", Name: "Thoriq", IsPayer: true},
		{Key: "andri", Name: "Andri"},
	}
	items := []ItemInput{
		{Name: "Kopi A", UnitPrice: 20000, Quantity: 1, ParticipantKeys: []string{"andri"}},
		{Name: "Kopi B", UnitPrice: 30000, Quantity: 1, ParticipantKeys: []string{"thoriq"}},
		{Name: "Kentang Goreng", UnitPrice: 20000, Quantity: 1, ParticipantKeys: []string{"thoriq", "andri"}},
	}
	// Subtotals: Andri = 30000 (42.857%), Thoriq = 40000 (57.143%), total items = 70000
	// Tax 7000, Service 0, Discount 0 -> grandTotal = 77000
	shares, grandTotal, err := CalculateItemizedShares(participants, items, 7000, 0, 0, "thoriq")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if grandTotal != 77000 {
		t.Fatalf("expected grandTotal 77000, got %v", grandTotal)
	}
	if math.Abs((shares[0]+shares[1])-grandTotal) > 0.001 {
		t.Fatalf("shares do not sum to grandTotal: %+v vs %v", shares, grandTotal)
	}
	if shares[0] != 44000 || shares[1] != 33000 {
		t.Fatalf("expected Thoriq=44000 Andri=33000, got %+v", shares)
	}
}

func TestCalculateItemizedSharesValidation(t *testing.T) {
	participants := []ParticipantInput{
		{Key: "a", Name: "A", IsPayer: true},
		{Key: "b", Name: "B"},
	}
	_, _, err := CalculateItemizedShares(participants, nil, 0, 0, 0, "a")
	if err == nil {
		t.Fatal("expected error when items empty")
	}

	_, _, err = CalculateItemizedShares(participants, []ItemInput{
		{Name: "Item", UnitPrice: 10000, Quantity: 1, ParticipantKeys: nil},
	}, 0, 0, 0, "a")
	if err == nil {
		t.Fatal("expected error when item has no assigned participants")
	}
}
