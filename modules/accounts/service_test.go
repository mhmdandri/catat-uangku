package accounts

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type stubAccountRepo struct {
	created   []Account
	createErr error
	findByID  map[uuid.UUID]Account
	updateErr error
}

func (r *stubAccountRepo) Create(account Account) (Account, error) {
	if r.createErr != nil {
		return Account{}, r.createErr
	}
	if account.ID == uuid.Nil {
		account.ID = uuid.New()
	}
	r.created = append(r.created, account)
	return account, nil
}

func (r *stubAccountRepo) Update(account Account) (Account, error) {
	if r.updateErr != nil {
		return Account{}, r.updateErr
	}
	if r.findByID != nil {
		r.findByID[account.ID] = account
	}
	return account, nil
}

func (r *stubAccountRepo) FindByID(id uuid.UUID) (Account, error) {
	if r.findByID != nil {
		if acc, ok := r.findByID[id]; ok {
			return acc, nil
		}
	}
	return Account{}, gorm.ErrRecordNotFound
}

func (r *stubAccountRepo) Delete(account Account) (Account, error) {
	return account, nil
}

func (r *stubAccountRepo) FindByUserID(uuid.UUID) ([]Account, error) {
	return r.created, nil
}

type fakePGDuplicateErr struct {
	msg string
}

func (e fakePGDuplicateErr) Error() string    { return e.msg }
func (e fakePGDuplicateErr) SQLState() string { return "23505" }

func ptrString(v string) *string    { return &v }
func ptrFloat64(v float64) *float64 { return &v }

func TestCreateAllowsDuplicateEWalletNumberAcrossUsersAndSameUser(t *testing.T) {
	repo := &stubAccountRepo{}
	svc := NewService(repo, nil)

	userA := uuid.New()
	userB := uuid.New()
	phone := "0812-3456-7890"

	first, err := svc.Create(userA, AccountRequest{
		Name:         "GoPay",
		Type:         "e-wallet",
		Number:       ptrString("  " + phone + "  "),
		FirstBalance: ptrFloat64(50000),
		Currency:     "IDR",
		Scope:        "personal",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("expected user A GoPay creation to succeed, got %v", err)
	}
	if first.Number == nil || *first.Number != phone {
		t.Fatalf("expected trimmed number %q, got %v", phone, first.Number)
	}

	// User A membuat e-wallet lain dengan nomor HP yang sama
	second, err := svc.Create(userA, AccountRequest{
		Name:         "OVO",
		Type:         "e-wallet",
		Number:       ptrString(phone),
		FirstBalance: ptrFloat64(25000),
		Currency:     "IDR",
		Scope:        "personal",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("expected user A OVO with same number to succeed, got %v", err)
	}
	if second.Number == nil || *second.Number != phone {
		t.Fatalf("expected number %q, got %v", phone, second.Number)
	}

	// User B membuat e-wallet dengan nomor HP yang sama
	third, err := svc.Create(userB, AccountRequest{
		Name:         "DANA",
		Type:         "e-wallet",
		Number:       ptrString(phone),
		FirstBalance: ptrFloat64(10000),
		Currency:     "IDR",
		Scope:        "personal",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("expected user B DANA with same number to succeed, got %v", err)
	}
	if third.Number == nil || *third.Number != phone {
		t.Fatalf("expected number %q, got %v", phone, third.Number)
	}
}

func TestCreateNormalizesCashAndBlankNumbers(t *testing.T) {
	repo := &stubAccountRepo{}
	svc := NewService(repo, nil)
	userID := uuid.New()

	cashAcc, err := svc.Create(userID, AccountRequest{
		Name:         "Dompet",
		Type:         "cash",
		Number:       ptrString("123456"),
		FirstBalance: ptrFloat64(100000),
		Currency:     "IDR",
		Scope:        "personal",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("expected cash account creation to succeed, got %v", err)
	}
	if cashAcc.Number != nil {
		t.Fatalf("expected cash account number to be nil, got %q", *cashAcc.Number)
	}

	bankBlank, err := svc.Create(userID, AccountRequest{
		Name:         "BCA",
		Type:         "bank",
		Number:       ptrString("   "),
		FirstBalance: ptrFloat64(0),
		Currency:     "IDR",
		Scope:        "personal",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("expected bank account with blank number to succeed, got %v", err)
	}
	if bankBlank.Number != nil {
		t.Fatalf("expected blank bank number to normalize to nil, got %q", *bankBlank.Number)
	}
}

func TestCreateValidationAndDuplicateKeyMapping(t *testing.T) {
	userID := uuid.New()

	t.Run("rejects invalid account type", func(t *testing.T) {
		svc := NewService(&stubAccountRepo{}, nil)
		_, err := svc.Create(userID, AccountRequest{
			Name:         "Crypto",
			Type:         "crypto",
			FirstBalance: ptrFloat64(0),
			Currency:     "IDR",
			Scope:        "personal",
		})
		if !errors.Is(err, ErrInvalidAccountType) {
			t.Fatalf("expected ErrInvalidAccountType, got %v", err)
		}
	})

	t.Run("rejects overlong account number", func(t *testing.T) {
		svc := NewService(&stubAccountRepo{}, nil)
		tooLong := strings.Repeat("9", maxAccountNumberLength+1)
		_, err := svc.Create(userID, AccountRequest{
			Name:         "BCA",
			Type:         "bank",
			Number:       &tooLong,
			FirstBalance: ptrFloat64(0),
			Currency:     "IDR",
			Scope:        "personal",
		})
		if !errors.Is(err, ErrInvalidAccountNumber) {
			t.Fatalf("expected ErrInvalidAccountNumber, got %v", err)
		}
	})

	t.Run("maps postgres 23505 to ErrDuplicateAccountNumber", func(t *testing.T) {
		repo := &stubAccountRepo{
			createErr: fakePGDuplicateErr{
				msg: `ERROR: duplicate key value violates unique constraint "idx_accounts_number" (SQLSTATE 23505)`,
			},
		}
		svc := NewService(repo, nil)
		_, err := svc.Create(userID, AccountRequest{
			Name:         "GoPay",
			Type:         "e-wallet",
			Number:       ptrString("081234567890"),
			FirstBalance: ptrFloat64(0),
			Currency:     "IDR",
			Scope:        "personal",
		})
		if !errors.Is(err, ErrDuplicateAccountNumber) {
			t.Fatalf("expected ErrDuplicateAccountNumber, got %v", err)
		}
	})
}
