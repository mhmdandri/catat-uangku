package notifications

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

const (
	TypeGroupInvitation         = "group_invitation"
	TypeInvitationAccepted      = "invitation_accepted"
	TypeInvitationDeclined      = "invitation_declined"
	TypeGroupMemberJoined       = "group_member_joined"
	TypeGroupTransactionCreated = "group_transaction_created"
	TypeGroupTransactionUpdated = "group_transaction_updated"
	TypeGroupTransactionDeleted = "group_transaction_deleted"
	TypeGroupMemberRemoved      = "group_member_removed"
	TypeGroupDeleted            = "group_deleted"
)

const (
	EntityInvitation  = "invitation"
	EntityGroup       = "group"
	EntityTransaction = "transaction"
)

// MetadataMap stores structured JSONB metadata on a notification row.
type MetadataMap map[string]any

func (m MetadataMap) Value() (driver.Value, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return string(raw), nil
}

func (m *MetadataMap) Scan(src any) error {
	if src == nil {
		*m = MetadataMap{}
		return nil
	}
	var raw []byte
	switch v := src.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return fmt.Errorf("notifications: unsupported metadata scan type %T", src)
	}
	if len(raw) == 0 {
		*m = MetadataMap{}
		return nil
	}
	out := MetadataMap{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return err
	}
	*m = out
	return nil
}

func (m MetadataMap) Clone() MetadataMap {
	if len(m) == 0 {
		return MetadataMap{}
	}
	cp := make(MetadataMap, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}
