package atproto_test

import (
	"context"
	"strings"
	"testing"

	"github.com/knotia-project/knotia/adapters/atproto"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
	"github.com/rivo/uniseg"
)

func TestATProtoPersonalPublishLimitsAndSessionInfo(t *testing.T) {
	mock := newMockATProto(t)
	a := atproto.NewWithOptions(mock.server.Client(), mock.server.URL)
	a.SetDirectoryURL(mock.server.URL)
	ctx := context.Background()
	const accountID = "urn:knotia:user:alice"
	if _, _, _, ok := a.SessionInfo(accountID); ok {
		t.Errorf("session should not exist before login")
	}
	did, handle, pds, err := a.CreateSession(ctx, accountID, "alice.example", "app-password")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if did != "did:plc:alice" || handle != "alice.example" || pds != mock.server.URL {
		t.Errorf("session = %s %s %s", did, handle, pds)
	}
	sdid, shandle, spds, ok := a.SessionInfo(accountID)
	if !ok || sdid != did || shandle != handle || spds != pds {
		t.Errorf("SessionInfo = %s %s %s %v", sdid, shandle, spds, ok)
	}
	actor := model.Author{Protocol: model.ProtocolKnotia, ID: accountID, Handle: "@alice@social.example", LocalAccountID: accountID}

	// 300 graphemes are accepted; 301 are rejected.
	if _, err := a.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: strings.Repeat("a", 300), Visibility: model.VisibilityPublic}); err != nil {
		t.Errorf("300 graphemes should be accepted: %v", err)
	}
	if _, err := a.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: strings.Repeat("💬", 301), Visibility: model.VisibilityPublic}); err == nil {
		t.Errorf("301 graphemes should be rejected")
	}
	// A family emoji is one grapheme cluster even though it uses many code points/bytes.
	family := "👨‍👩‍👧‍👦"
	if uniseg.GraphemeClusterCount(family) != 1 {
		t.Fatalf("test fixture is not a single grapheme")
	}
	if _, err := a.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: strings.Repeat("😀", 300), Visibility: model.VisibilityPublic}); err != nil {
		t.Errorf("300 simple emoji graphemes should be accepted: %v", err)
	}
	if _, err := a.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: strings.Repeat("😀", 301), Visibility: model.VisibilityPublic}); err == nil {
		t.Errorf("301 emoji graphemes should be rejected")
	}
	// Even 300 grapheme clusters are rejected when the UTF-8 byte limit is exceeded.
	if _, err := a.Publish(ctx, adapter.PublishRequest{Actor: actor, Content: strings.Repeat(family, 300), Visibility: model.VisibilityPublic}); err == nil {
		t.Errorf("300 family emoji clusters exceed the 3000-byte limit and should be rejected")
	}
	// Attachments require a configured media loader and image content type.
	if _, err := a.Publish(ctx, adapter.PublishRequest{
		Actor: actor, Content: "with image", Visibility: model.VisibilityPublic,
		Attachments: []model.Attachment{{URL: "https://example.test/a.png", MediaType: "image/png"}},
	}); err == nil {
		t.Errorf("attachments should be rejected by text-only AT Protocol adapter")
	}
}
