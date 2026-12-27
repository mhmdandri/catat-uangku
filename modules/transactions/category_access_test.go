package transactions

import (
	"catatan-keuangan/modules/categories"
	"catatan-keuangan/modules/common"
	groupmembers "catatan-keuangan/modules/group_members"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestEnsureCategoryAccessScopingRules(t *testing.T) {
	creatorID := uuid.New()
	otherMemberID := uuid.New()
	outsiderID := uuid.New()
	groupA := uuid.New()
	groupB := uuid.New()

	globalCat := categories.Category{
		ID:   uuid.New(),
		Name: "Makan",
		Type: "expense",
		Icon: "Utensils",
	}
	personalCat := categories.Category{
		ID:          uuid.New(),
		OwnerUserID: &creatorID,
		Name:        "Kopi Pribadi",
		Type:        "expense",
		Icon:        "Coffee",
	}
	groupCatByCreator := categories.Category{
		ID:          uuid.New(),
		GroupID:     &groupA,
		OwnerUserID: &creatorID,
		Name:        "Belanja Grup",
		Type:        "expense",
		Icon:        "ShoppingBag",
	}
	legacyGroupCat := categories.Category{
		ID:      uuid.New(),
		GroupID: &groupA,
		Name:    "Kas Legacy",
		Type:    "expense",
		Icon:    "Users",
	}

	db := newTransferMemDB()
	for _, cat := range []categories.Category{globalCat, personalCat, groupCatByCreator, legacyGroupCat} {
		db.categories[cat.ID] = cat
	}
	db.members = []groupmembers.GroupMember{
		{ID: uuid.New(), GroupID: groupA, UserID: creatorID, Role: "member", IsActive: true},
		{ID: uuid.New(), GroupID: groupA, UserID: otherMemberID, Role: "member", IsActive: true},
		{ID: uuid.New(), GroupID: groupB, UserID: creatorID, Role: "owner", IsActive: true},
	}

	gdb := db.openGormDB(t)
	svc := NewService(NewRepository(gdb), gdb, nil, categories.NewRepository(gdb))

	cases := []struct {
		name       string
		categoryID uuid.UUID
		userID     uuid.UUID
		groupID    *uuid.UUID
		wantErr    error
	}{
		{
			name:       "global default allowed in personal",
			categoryID: globalCat.ID,
			userID:     creatorID,
			groupID:    nil,
		},
		{
			name:       "global default allowed in group",
			categoryID: globalCat.ID,
			userID:     otherMemberID,
			groupID:    &groupA,
		},
		{
			name:       "personal category allowed in owner personal transaction",
			categoryID: personalCat.ID,
			userID:     creatorID,
			groupID:    nil,
		},
		{
			name:       "personal category forbidden for another user personal transaction",
			categoryID: personalCat.ID,
			userID:     otherMemberID,
			groupID:    nil,
			wantErr:    common.ErrForbidden,
		},
		{
			name:       "personal category forbidden in group transaction even by owner",
			categoryID: personalCat.ID,
			userID:     creatorID,
			groupID:    &groupA,
			wantErr:    common.ErrForbidden,
		},
		{
			name:       "group category allowed in same group for creator",
			categoryID: groupCatByCreator.ID,
			userID:     creatorID,
			groupID:    &groupA,
		},
		{
			name:       "group category allowed in same group for other active member",
			categoryID: groupCatByCreator.ID,
			userID:     otherMemberID,
			groupID:    &groupA,
		},
		{
			name:       "group category forbidden in same group for non-member",
			categoryID: groupCatByCreator.ID,
			userID:     outsiderID,
			groupID:    &groupA,
			wantErr:    common.ErrForbidden,
		},
		{
			name:       "group category allowed in personal transaction for creator who is active member",
			categoryID: groupCatByCreator.ID,
			userID:     creatorID,
			groupID:    nil,
		},
		{
			name:       "group category forbidden in personal transaction for other group member",
			categoryID: groupCatByCreator.ID,
			userID:     otherMemberID,
			groupID:    nil,
			wantErr:    common.ErrForbidden,
		},
		{
			name:       "group category forbidden in another group even by creator",
			categoryID: groupCatByCreator.ID,
			userID:     creatorID,
			groupID:    &groupB,
			wantErr:    common.ErrForbidden,
		},
		{
			name:       "legacy group category allowed in same group",
			categoryID: legacyGroupCat.ID,
			userID:     otherMemberID,
			groupID:    &groupA,
		},
		{
			name:       "legacy group category forbidden in personal transaction",
			categoryID: legacyGroupCat.ID,
			userID:     creatorID,
			groupID:    nil,
			wantErr:    common.ErrForbidden,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := svc.ensureCategoryAccess(gdb, tc.categoryID, tc.userID, tc.groupID)
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("expected nil error, got %v", err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("expected error %v, got %v", tc.wantErr, err)
			}
		})
	}

	t.Run("group category forbidden in personal transaction after creator leaves group", func(t *testing.T) {
		dbRemoved := newTransferMemDB()
		dbRemoved.categories[groupCatByCreator.ID] = groupCatByCreator
		dbRemoved.members = []groupmembers.GroupMember{
			{ID: uuid.New(), GroupID: groupA, UserID: creatorID, Role: "member", IsActive: false},
		}
		gdbRemoved := dbRemoved.openGormDB(t)
		svcRemoved := NewService(NewRepository(gdbRemoved), gdbRemoved, nil, categories.NewRepository(gdbRemoved))

		err := svcRemoved.ensureCategoryAccess(gdbRemoved, groupCatByCreator.ID, creatorID, nil)
		if !errors.Is(err, common.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for removed creator, got %v", err)
		}
	})
}
