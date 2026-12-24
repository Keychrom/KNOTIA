package store_test

import (
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestTimedSuspensionAutoLift(t *testing.T) {
	st := store.NewMemory()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	acct := &model.Account{ID: "bob", Username: "bob", Handle: "@bob@example.test", CreatedAt: now}
	if err := st.CreateAccount(acct); err != nil {
		t.Fatalf("create account: %v", err)
	}
	until := now.Add(time.Hour)
	if _, _, err := st.SuspendAccount("bob", "spam", &until, "admin", now); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	if lifted, changed := st.LiftExpiredSuspension("bob", now.Add(30*time.Minute)); changed || lifted.Disabled != true {
		t.Errorf("lifted early: changed=%v lifted=%+v", changed, lifted)
	}
	lifted, changed := st.LiftExpiredSuspension("bob", now.Add(2*time.Hour))
	if !changed || lifted == nil || lifted.Disabled {
		t.Fatalf("lifted expired: changed=%v lifted=%+v", changed, lifted)
	}
	meta := st.GetAdminUserMeta("bob")
	if meta.DisabledUntil != nil || meta.DisabledReason != "" {
		t.Errorf("suspension metadata not cleared: %+v", meta)
	}
}
