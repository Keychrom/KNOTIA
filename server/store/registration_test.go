package store_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/auth"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestPendingRegistrationsAndInvitesPersist(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	st := store.NewMemory()
	hash, err := auth.HashPassword("password123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	pending := &model.PendingRegistration{
		ID: "urn:knotia:pending:1", Username: "bob", Handle: "@bob@example.test",
		DisplayName: "Bob", PasswordHash: hash, CreatedAt: now,
	}
	if err := st.CreatePendingRegistration(pending); err != nil {
		t.Fatalf("CreatePendingRegistration: %v", err)
	}
	// Duplicate username/handle against pending registrations is rejected.
	if err := st.CreatePendingRegistration(&model.PendingRegistration{
		ID: "urn:knotia:pending:2", Username: "bob", Handle: "@bob2@example.test", CreatedAt: now,
	}); err != store.ErrConflict {
		t.Errorf("duplicate pending username error = %v, want ErrConflict", err)
	}
	exp := now.Add(time.Hour)
	inv := &model.InviteCode{
		ID: "urn:knotia:invite:1", Code: "knotia-invite-test", Note: "friends",
		MaxUses: 2, CreatedAt: now, ExpiresAt: &exp,
	}
	if err := st.CreateInviteCode(inv); err != nil {
		t.Fatalf("CreateInviteCode: %v", err)
	}

	path := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(path); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}
	loaded := store.NewMemory()
	if err := loaded.LoadFromFile(path); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}
	pendingList := loaded.ListPendingRegistrations()
	if len(pendingList) != 1 || pendingList[0].Username != "bob" {
		t.Fatalf("pending after reload = %+v", pendingList)
	}
	invites := loaded.ListInviteCodes()
	if len(invites) != 1 || invites[0].Code != "knotia-invite-test" || invites[0].MaxUses != 2 {
		t.Fatalf("invites after reload = %+v", invites)
	}
	got, err := loaded.GetInviteCodeByCode("knotia-invite-test")
	if err != nil || got.ExpiresAt == nil || !got.ExpiresAt.Equal(exp) {
		t.Fatalf("invite expiry not preserved: %+v err=%v", got, err)
	}

	// Approving the persisted pending registration creates a usable account.
	acct, err := loaded.ApprovePendingRegistration(pending.ID, now)
	if err != nil {
		t.Fatalf("ApprovePendingRegistration: %v", err)
	}
	if acct.Username != "bob" || acct.Handle != "@bob@example.test" {
		t.Errorf("approved account = %+v", acct)
	}
	pw, err := loaded.GetPasswordHash(acct.ID)
	if err != nil || !auth.VerifyPassword("password123", pw) {
		t.Errorf("approved password hash not preserved (err=%v)", err)
	}
	if len(loaded.ListPendingRegistrations()) != 0 {
		t.Errorf("pending list should be empty after approval")
	}

	// Consume increments usage and enforces max_uses; refund decrements.
	if _, err := loaded.ConsumeInviteCode("knotia-invite-test", now); err != nil {
		t.Fatalf("ConsumeInviteCode: %v", err)
	}
	consumed, err := loaded.ConsumeInviteCode("knotia-invite-test", now)
	if err != nil || consumed.UsedCount != 2 {
		t.Fatalf("second consume = %+v err=%v", consumed, err)
	}
	if _, err := loaded.ConsumeInviteCode("knotia-invite-test", now); err != store.ErrForbidden {
		t.Errorf("over-consumed invite error = %v, want ErrForbidden", err)
	}
	loaded.RefundInviteCode(inv.ID)
	if got, _ := loaded.GetInviteCode(inv.ID); got.UsedCount != 1 {
		t.Errorf("refunded used_count = %d, want 1", got.UsedCount)
	}
}
