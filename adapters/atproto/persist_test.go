package atproto_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/knotia-project/knotia/adapters/atproto"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestATProtoOAuthSessionPersistenceAndRestore(t *testing.T) {
	mock := newMockOAuthATProto(t)
	ctx := context.Background()
	const accountID = "urn:knotia:user:alice"
	const clientID = "https://knotia.example/api/v1/atproto/oauth/client-metadata.json"
	const redirectURI = "https://knotia.example/api/v1/atproto/oauth/callback"
	actor := model.Author{Protocol: model.ProtocolKnotia, ID: accountID, LocalAccountID: accountID}

	mem := store.NewMemory()
	a := atproto.NewWithOptions(mock.server.Client(), mock.server.URL)
	a.SetDirectoryURL(mock.server.URL)
	a.SetSessionPersistence(mem)
	a.SetPersistSessions(true)
	if !a.PersistSessionsEnabled() {
		t.Fatalf("expected persistence enabled")
	}
	_, state, err := a.StartOAuth(ctx, accountID, "alice.example", clientID, redirectURI)
	if err != nil {
		t.Fatalf("StartOAuth: %v", err)
	}
	if _, _, _, _, err := a.FinishOAuth(ctx, state, "auth-code", mock.server.URL); err != nil {
		t.Fatalf("FinishOAuth: %v", err)
	}
	rec, err := mem.GetATProtoSession(accountID)
	if err != nil {
		t.Fatalf("GetATProtoSession: %v", err)
	}
	if rec.DID != "did:plc:alice" || rec.Handle != "alice.example" || rec.PDS != mock.server.URL || rec.RefreshToken != "refresh-oauth-1" || rec.AccessToken != "access-oauth-1" || rec.DPoPKey == "" || rec.TokenExpiry == nil {
		t.Fatalf("persisted record = %+v", rec)
	}
	if !a.SessionPersisted(accountID) {
		t.Errorf("SessionPersisted = false, want true")
	}

	// Round-trip through the JSON snapshot and restore in a fresh adapter.
	path := filepath.Join(t.TempDir(), "state.json")
	if err := mem.SaveToFile(path); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}
	mem2 := store.NewMemory()
	if err := mem2.LoadFromFile(path); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}
	a2 := atproto.NewWithOptions(mock.server.Client(), mock.server.URL)
	a2.SetDirectoryURL(mock.server.URL)
	a2.SetSessionPersistence(mem2)
	a2.SetPersistSessions(true)
	restored, err := a2.RestoreSessions(ctx)
	if err != nil || restored != 1 {
		t.Fatalf("RestoreSessions = %d, %v", restored, err)
	}
	if did, handle, pds, ok := a2.SessionInfo(accountID); !ok || did != "did:plc:alice" || handle != "alice.example" || pds != mock.server.URL {
		t.Errorf("restored SessionInfo = %q %q %q %v", did, handle, pds, ok)
	}
	if method := a2.SessionAuthMethod(accountID); method != "oauth" {
		t.Errorf("restored auth method = %q", method)
	}
	if !a2.SessionPersisted(accountID) {
		t.Errorf("restored session should be marked persisted")
	}
	// Publishing proves the restored DPoP key and access token work.
	if _, err := a2.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: "restored post", Visibility: model.VisibilityPublic}); err != nil {
		t.Fatalf("Publish after restore: %v", err)
	}
	if mock.lastRecordText != "restored post" {
		t.Errorf("record text = %q", mock.lastRecordText)
	}

	// Expired access tokens are refreshed during startup restore.
	rec2, err := mem2.GetATProtoSession(accountID)
	if err != nil {
		t.Fatalf("GetATProtoSession after restore: %v", err)
	}
	past := time.Now().Add(-time.Hour)
	rec2.TokenExpiry = &past
	if err := mem2.SaveATProtoSession(rec2); err != nil {
		t.Fatalf("SaveATProtoSession expired: %v", err)
	}
	beforeRefresh := mock.refreshCalls
	a3 := atproto.NewWithOptions(mock.server.Client(), mock.server.URL)
	a3.SetDirectoryURL(mock.server.URL)
	a3.SetSessionPersistence(mem2)
	a3.SetPersistSessions(true)
	restored, err = a3.RestoreSessions(ctx)
	if err != nil || restored != 1 {
		t.Fatalf("RestoreSessions expired = %d, %v", restored, err)
	}
	if mock.refreshCalls != beforeRefresh+1 {
		t.Errorf("refresh calls = %d, want %d", mock.refreshCalls, beforeRefresh+1)
	}
	updated, err := mem2.GetATProtoSession(accountID)
	if err != nil {
		t.Fatalf("GetATProtoSession refreshed: %v", err)
	}
	if updated.AccessToken != "access-oauth-2" || updated.RefreshToken != "refresh-oauth-2" {
		t.Errorf("refreshed persisted tokens = %q / %q", updated.AccessToken, updated.RefreshToken)
	}
	if _, err := a3.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: "refresh restored", Visibility: model.VisibilityPublic}); err != nil {
		t.Fatalf("Publish after refresh restore: %v", err)
	}

	// Disabling persistence removes stored records but keeps the live session.
	a3.SetPersistSessions(false)
	if len(mem2.ListATProtoSessions()) != 0 {
		t.Errorf("persisted sessions remain after disabling: %+v", mem2.ListATProtoSessions())
	}
	if a3.SessionPersisted(accountID) {
		t.Errorf("session should not be reported as persisted")
	}
	if _, _, _, ok := a3.SessionInfo(accountID); !ok {
		t.Errorf("live session should remain after disabling persistence")
	}

	// Re-enabling saves the active session; logout deletes it again.
	a3.SetPersistSessions(true)
	if len(mem2.ListATProtoSessions()) != 1 {
		t.Fatalf("persisted sessions after re-enable = %d, want 1", len(mem2.ListATProtoSessions()))
	}
	a3.DeleteSession(accountID)
	if len(mem2.ListATProtoSessions()) != 0 {
		t.Errorf("persisted session remained after logout")
	}

	// A revoked refresh token drops the restored session on startup.
	mem3 := store.NewMemory()
	bad := model.CloneATProtoSession(rec)
	bad.RefreshToken = "revoked-refresh"
	bad.TokenExpiry = &past
	if err := mem3.SaveATProtoSession(&bad); err != nil {
		t.Fatalf("SaveATProtoSession bad: %v", err)
	}
	a4 := atproto.NewWithOptions(mock.server.Client(), mock.server.URL)
	a4.SetDirectoryURL(mock.server.URL)
	a4.SetSessionPersistence(mem3)
	a4.SetPersistSessions(true)
	restored, err = a4.RestoreSessions(ctx)
	if err != nil || restored != 0 {
		t.Fatalf("RestoreSessions revoked = %d, %v", restored, err)
	}
	if len(mem3.ListATProtoSessions()) != 0 {
		t.Errorf("revoked session was not removed from persistence")
	}

	// App-password sessions are never persisted.
	mem4 := store.NewMemory()
	a5 := atproto.NewWithOptions(mock.server.Client(), mock.server.URL)
	a5.SetDirectoryURL(mock.server.URL)
	a5.SetSessionPersistence(mem4)
	a5.SetPersistSessions(true)
	if _, _, _, err := a5.CreateSession(ctx, "urn:knotia:user:bob", "alice.example", "app-password"); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if len(mem4.ListATProtoSessions()) != 0 {
		t.Errorf("app-password session must not be persisted")
	}
	if method := a5.SessionAuthMethod("urn:knotia:user:bob"); method != "password" {
		t.Errorf("password session auth method = %q", method)
	}
}
