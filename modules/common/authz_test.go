package common

import (
	"testing"

	"github.com/google/uuid"
)

func TestAuthorizeAccountPolicyMatrix(t *testing.T) {
	ownerID := uuid.New()
	otherID := uuid.New()
	groupID := uuid.New()

	cases := []struct {
		name        string
		scope       string
		ownerUserID uuid.UUID
		groupID     *uuid.UUID
		isShared    bool
		requesterID uuid.UUID
		role        string // "", "member", "admin", "owner"
		wantRead    bool
		wantManage  bool
	}{
		{"personal: owner", "personal", ownerID, nil, false, ownerID, "", true, true},
		{"personal: non-owner", "personal", ownerID, nil, false, otherID, "", false, false},
		{"group shared: account owner (member)", "group", ownerID, &groupID, true, ownerID, "member", true, true},
		{"group shared: group owner (not acc owner)", "group", ownerID, &groupID, true, otherID, "owner", true, true},
		{"group shared: group admin (not acc owner)", "group", ownerID, &groupID, true, otherID, "admin", true, true},
		{"group shared: group member (not acc owner)", "group", ownerID, &groupID, true, otherID, "member", true, false},
		{"group shared: former/non-member", "group", ownerID, &groupID, true, ownerID, "", false, false},
		{"group private: account owner (active)", "group", ownerID, &groupID, false, ownerID, "member", true, true},
		{"group private: group owner (not acc owner)", "group", ownerID, &groupID, false, otherID, "owner", false, false},
		{"group private: group admin (not acc owner)", "group", ownerID, &groupID, false, otherID, "admin", false, false},
		{"group private: group member (not acc owner)", "group", ownerID, &groupID, false, otherID, "member", false, false},
		{"group private: former member (acc owner)", "group", ownerID, &groupID, false, ownerID, "", false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotRead := EvaluateAccountRead(tc.scope, tc.ownerUserID, tc.groupID, tc.isShared, tc.requesterID, tc.role)
			if gotRead != tc.wantRead {
				t.Fatalf("EvaluateAccountRead = %v, want %v", gotRead, tc.wantRead)
			}
			gotManage := EvaluateAccountManage(tc.scope, tc.ownerUserID, tc.groupID, tc.isShared, tc.requesterID, tc.role)
			if gotManage != tc.wantManage {
				t.Fatalf("EvaluateAccountManage = %v, want %v", gotManage, tc.wantManage)
			}
		})
	}
}
