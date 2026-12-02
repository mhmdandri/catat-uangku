package groups

import (
	"catatan-keuangan/modules/common"
	"errors"
	"testing"
)

func TestCanRemoveMember(t *testing.T) {
	cases := []struct {
		name          string
		requesterRole string
		targetRole    string
		isSelf        bool
		wantErr       bool
		wantForbidden bool
	}{
		{"member self leave", "member", "member", true, false, false},
		{"admin self leave", "admin", "admin", true, false, false},
		{"owner self leave denied", "owner", "owner", true, true, false},
		{"owner removes member", "owner", "member", false, false, false},
		{"owner removes admin", "owner", "admin", false, false, false},
		{"admin removes member", "admin", "member", false, false, false},
		{"admin cannot remove admin", "admin", "admin", false, true, true},
		{"admin cannot remove owner", "admin", "owner", false, true, true},
		{"member cannot remove member", "member", "member", false, true, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := canRemoveMember(tc.requesterRole, tc.targetRole, tc.isSelf)
			if tc.wantErr && err == nil {
				t.Fatalf("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("expected nil error, got %v", err)
			}
			if tc.wantForbidden && !errors.Is(err, common.ErrForbidden) {
				t.Fatalf("expected ErrForbidden, got %v", err)
			}
		})
	}
}
