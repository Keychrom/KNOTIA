package atproto_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/knotia-project/knotia/adapters/atproto"
	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

func TestATProtoImageUploadAndQuoteEmbeds(t *testing.T) {
	mock := newMockOAuthATProto(t)
	ctx := context.Background()
	const accountID = "urn:knotia:user:alice"
	const clientID = "https://knotia.example/api/v1/atproto/oauth/client-metadata.json"
	const redirectURI = "https://knotia.example/api/v1/atproto/oauth/callback"

	a := atproto.NewWithOptions(mock.server.Client(), mock.server.URL)
	a.SetDirectoryURL(mock.server.URL)
	_, state, err := a.StartOAuth(ctx, accountID, "alice.example", clientID, redirectURI)
	if err != nil {
		t.Fatalf("StartOAuth: %v", err)
	}
	if _, _, _, _, err := a.FinishOAuth(ctx, state, "auth-code", mock.server.URL); err != nil {
		t.Fatalf("FinishOAuth: %v", err)
	}
	a.SetAttachmentLoader(func(_ context.Context, rawURL string) ([]byte, string, error) {
		switch rawURL {
		case "/media/m1":
			return []byte("fake-png-bytes"), "image/png", nil
		case "/media/m2":
			return []byte("fake-jpg-bytes"), "image/jpeg", nil
		case "/media/big":
			return make([]byte, 2_000_001), "image/png", nil
		case "/media/video":
			return []byte("fake-mp4"), "video/mp4", nil
		default:
			return nil, "", fmt.Errorf("unexpected media URL %s", rawURL)
		}
	})
	actor := model.Author{Protocol: model.ProtocolKnotia, ID: accountID, LocalAccountID: accountID}
	quoted := &adapter.ExternalRef{Protocol: model.ProtocolATProto, Identifier: "at://did:plc:bob/app.bsky.feed.post/q1"}

	// Images only: uploadBlob per image with raw content types and an images embed.
	if _, err := a.Publish(ctx, adapter.PublishRequest{
		Actor: actor, Content: "Media post", Visibility: model.VisibilityPublic,
		Attachments: []model.Attachment{
			{URL: "/media/m1", MediaType: "image/png", Description: "Alt text", Width: 800, Height: 600},
			{URL: "/media/m2", MediaType: "image/jpeg"},
		},
	}); err != nil {
		t.Fatalf("Publish with images: %v", err)
	}
	if mock.uploadCalls != 2 {
		t.Fatalf("upload calls = %d, want 2", mock.uploadCalls)
	}
	if len(mock.uploadedTypes) != 2 || mock.uploadedTypes[0] != "image/png" || mock.uploadedTypes[1] != "image/jpeg" {
		t.Errorf("uploaded types = %v", mock.uploadedTypes)
	}
	embed, ok := mock.lastRecord["embed"].(map[string]any)
	if !ok || embed["$type"] != "app.bsky.embed.images" {
		t.Fatalf("images embed = %+v", mock.lastRecord["embed"])
	}
	images, _ := embed["images"].([]any)
	if len(images) != 2 {
		t.Fatalf("images = %+v", embed["images"])
	}
	first, _ := images[0].(map[string]any)
	if first["alt"] != "Alt text" {
		t.Errorf("first alt = %v", first["alt"])
	}
	blob, _ := first["image"].(map[string]any)
	if blob["$type"] != "blob" || blob["mimeType"] != "image/png" {
		t.Errorf("first blob = %+v", blob)
	}
	ref, _ := blob["ref"].(map[string]any)
	if ref["$link"] != "bafyfake1" {
		t.Errorf("first blob ref = %+v", ref)
	}
	aspect, _ := first["aspectRatio"].(map[string]any)
	if aspect["width"] != float64(800) || aspect["height"] != float64(600) {
		t.Errorf("aspectRatio = %+v", aspect)
	}
	second, _ := images[1].(map[string]any)
	if second["alt"] != "" {
		t.Errorf("second alt = %v", second["alt"])
	}
	if _, hasAspect := second["aspectRatio"]; hasAspect {
		t.Errorf("second image unexpectedly has aspectRatio")
	}

	// Quote only: app.bsky.embed.record referencing the quoted post CID.
	if _, err := a.Publish(ctx, adapter.PublishRequest{
		Actor: actor, Content: "Quote post", Visibility: model.VisibilityPublic, Quoted: quoted,
	}); err != nil {
		t.Fatalf("Publish quote: %v", err)
	}
	embed, _ = mock.lastRecord["embed"].(map[string]any)
	if embed["$type"] != "app.bsky.embed.record" {
		t.Fatalf("quote embed = %+v", embed)
	}
	quoteRec, _ := embed["record"].(map[string]any)
	if quoteRec["uri"] != quoted.Identifier || quoteRec["cid"] != "cid-quote" {
		t.Errorf("quote record = %+v", quoteRec)
	}

	// Quote + images: recordWithMedia wrapping the record and images embeds.
	if _, err := a.Publish(ctx, adapter.PublishRequest{
		Actor: actor, Content: "Quote with image", Visibility: model.VisibilityPublic, Quoted: quoted,
		Attachments: []model.Attachment{{URL: "/media/m1", MediaType: "image/png", Description: "Quote alt"}},
	}); err != nil {
		t.Fatalf("Publish quote+image: %v", err)
	}
	if mock.uploadCalls != 3 {
		t.Errorf("upload calls after quote+image = %d, want 3", mock.uploadCalls)
	}
	embed, _ = mock.lastRecord["embed"].(map[string]any)
	if embed["$type"] != "app.bsky.embed.recordWithMedia" {
		t.Fatalf("recordWithMedia embed = %+v", embed)
	}
	recordWrap, _ := embed["record"].(map[string]any)
	if recordWrap["$type"] != "app.bsky.embed.record" {
		t.Errorf("recordWithMedia.record = %+v", recordWrap)
	}
	media, _ := embed["media"].(map[string]any)
	if media["$type"] != "app.bsky.embed.images" {
		t.Errorf("recordWithMedia.media = %+v", media)
	}
	mediaImages, _ := media["images"].([]any)
	if len(mediaImages) != 1 || mediaImages[0].(map[string]any)["alt"] != "Quote alt" {
		t.Errorf("recordWithMedia images = %+v", media["images"])
	}

	// Unsupported or invalid attachments are rejected before creating a record.
	if _, err := a.Publish(ctx, adapter.PublishRequest{
		Actor: actor, Content: "Video", Visibility: model.VisibilityPublic,
		Attachments: []model.Attachment{{URL: "/media/video", MediaType: "video/mp4"}},
	}); err == nil {
		t.Errorf("video attachment should be rejected")
	}
	if _, err := a.Publish(ctx, adapter.PublishRequest{
		Actor: actor, Content: "Big image", Visibility: model.VisibilityPublic,
		Attachments: []model.Attachment{{URL: "/media/big", MediaType: "image/png"}},
	}); err == nil {
		t.Errorf("2MB+ image should be rejected")
	}
	if _, err := a.Publish(ctx, adapter.PublishRequest{
		Actor: actor, Content: "External image", Visibility: model.VisibilityPublic,
		Attachments: []model.Attachment{{URL: "https://example.test/a.png", MediaType: "image/png"}},
	}); err == nil {
		t.Errorf("external image URL should be rejected")
	}
	tooMany := make([]model.Attachment, 0, 5)
	for i := 0; i < 5; i++ {
		tooMany = append(tooMany, model.Attachment{URL: "/media/m1", MediaType: "image/png"})
	}
	if _, err := a.Publish(ctx, adapter.PublishRequest{
		Actor: actor, Content: "Too many", Visibility: model.VisibilityPublic, Attachments: tooMany,
	}); err == nil {
		t.Errorf("more than 4 attachments should be rejected")
	}

	// App-password sessions use the same raw upload path with Bearer auth.
	const passwordAccount = "urn:knotia:user:bob"
	if _, _, _, err := a.CreateSession(ctx, passwordAccount, "alice.example", "app-password"); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	before := mock.uploadCalls
	pwActor := model.Author{Protocol: model.ProtocolKnotia, ID: passwordAccount, LocalAccountID: passwordAccount}
	if _, err := a.Publish(ctx, adapter.PublishRequest{
		Actor: pwActor, Content: "Password image", Visibility: model.VisibilityPublic,
		Attachments: []model.Attachment{{URL: "/media/m2", MediaType: "image/jpeg"}},
	}); err != nil {
		t.Fatalf("Publish with password session: %v", err)
	}
	if mock.uploadCalls != before+1 {
		t.Errorf("upload calls after password image = %d, want %d", mock.uploadCalls, before+1)
	}
	embed, _ = mock.lastRecord["embed"].(map[string]any)
	if embed["$type"] != "app.bsky.embed.images" {
		t.Errorf("password image embed = %+v", embed)
	}
}
