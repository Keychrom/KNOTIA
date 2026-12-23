package store_test

import (
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/model"
	"github.com/knotia-project/knotia/server/store"
)

func TestTransferMediaOwnership(t *testing.T) {
	st := store.NewMemory()
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	media := []*model.Media{
		{ID: "m1", AccountID: "alice", ContentType: "image/png", Size: 10, CreatedAt: now},
		{ID: "m2", AccountID: "alice", ContentType: "image/png", Size: 20, CreatedAt: now},
		{ID: "m3", AccountID: "bob", ContentType: "image/png", Size: 30, CreatedAt: now},
	}
	for _, m := range media {
		if err := st.AddMedia(m); err != nil {
			t.Fatalf("AddMedia: %v", err)
		}
	}
	if moved := st.TransferMediaOwnership("alice", "carol"); moved != 2 {
		t.Errorf("moved = %d, want 2", moved)
	}
	if got := len(st.ListMedia("carol")); got != 2 {
		t.Errorf("carol media = %d, want 2", got)
	}
	if got := len(st.ListMedia("alice")); got != 0 {
		t.Errorf("alice media = %d, want 0", got)
	}
	if _, err := st.GetMedia("m1"); err != nil {
		t.Errorf("media should remain accessible: %v", err)
	}
	if moved := st.TransferMediaOwnership("carol", "carol"); moved != 0 {
		t.Errorf("self transfer = %d", moved)
	}
}

func TestTransferDMsMovesAndMerges(t *testing.T) {
	st := store.NewMemory()
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	author := func(id, name string) model.Author {
		return model.Author{Protocol: model.ProtocolKnotia, ID: id, Handle: "@" + name + "@example.test", LocalAccountID: id}
	}
	alice, carol, bob, dave := author("alice", "alice"), author("carol", "carol"), author("bob", "bob"), author("dave", "dave")
	carolAuthor := carol

	// 1) Direct conversation alice↔bob (no collision): should transfer to carol↔bob.
	conv1 := &model.Conversation{ID: "c1", Kind: model.ConversationKindDirect, ParticipantIDs: []string{"alice", "bob"}, CreatedBy: "alice", CreatedAt: now, UpdatedAt: now.Add(time.Hour)}
	if err := st.CreateConversation(conv1); err != nil {
		t.Fatalf("CreateConversation c1: %v", err)
	}
	for i, content := range []string{"hi bob from alice", "hi alice from bob"} {
		sender := alice
		if i == 1 {
			sender = bob
		}
		ts := now.Add(time.Duration(i+1) * time.Minute)
		if err := st.AddDirectMessage(&model.DirectMessage{ID: "m1-" + string(rune('a'+i)), ConversationID: "c1", SenderID: sender.LocalAccountID, Sender: sender, Content: content, CreatedAt: ts}); err != nil {
			t.Fatalf("AddDirectMessage c1: %v", err)
		}
	}
	_ = st.MarkConversationRead("c1", "bob", "m1-b")

	// 2) Direct conversation alice↔dave collides with existing carol↔dave: merge.
	conv2 := &model.Conversation{ID: "c2", Kind: model.ConversationKindDirect, ParticipantIDs: []string{"alice", "dave"}, CreatedBy: "alice", CreatedAt: now, UpdatedAt: now}
	if err := st.CreateConversation(conv2); err != nil {
		t.Fatalf("CreateConversation c2: %v", err)
	}
	if err := st.AddDirectMessage(&model.DirectMessage{ID: "m2-a", ConversationID: "c2", SenderID: "alice", Sender: alice, Content: "old dm", CreatedAt: now.Add(-time.Minute)}); err != nil {
		t.Fatalf("AddDirectMessage c2: %v", err)
	}
	conv3 := &model.Conversation{ID: "c3", Kind: model.ConversationKindDirect, ParticipantIDs: []string{"carol", "dave"}, CreatedBy: "carol", CreatedAt: now, UpdatedAt: now.Add(-2 * time.Minute)}
	if err := st.CreateConversation(conv3); err != nil {
		t.Fatalf("CreateConversation c3: %v", err)
	}
	if err := st.AddDirectMessage(&model.DirectMessage{ID: "m3-a", ConversationID: "c3", SenderID: "dave", Sender: dave, Content: "existing dm", CreatedAt: now.Add(-3 * time.Minute)}); err != nil {
		t.Fatalf("AddDirectMessage c3: %v", err)
	}
	_ = st.MarkConversationRead("c3", "dave", "m3-a")

	// 3) Group conversation with alice, bob, dave: replace alice with carol.
	conv4 := &model.Conversation{ID: "c4", Kind: model.ConversationKindGroup, Title: "group", ParticipantIDs: []string{"alice", "bob", "dave"}, CreatedBy: "alice", CreatedAt: now, UpdatedAt: now}
	if err := st.CreateConversation(conv4); err != nil {
		t.Fatalf("CreateConversation c4: %v", err)
	}
	if err := st.AddDirectMessage(&model.DirectMessage{ID: "m4-a", ConversationID: "c4", SenderID: "alice", Sender: alice, Content: "group post", CreatedAt: now}); err != nil {
		t.Fatalf("AddDirectMessage c4: %v", err)
	}

	// 4) Direct conversation alice↔carol (old account with successor): removed.
	conv5 := &model.Conversation{ID: "c5", Kind: model.ConversationKindDirect, ParticipantIDs: []string{"alice", "carol"}, CreatedBy: "alice", CreatedAt: now, UpdatedAt: now}
	if err := st.CreateConversation(conv5); err != nil {
		t.Fatalf("CreateConversation c5: %v", err)
	}
	if err := st.AddDirectMessage(&model.DirectMessage{ID: "m5-a", ConversationID: "c5", SenderID: "alice", Sender: alice, Content: "self", CreatedAt: now}); err != nil {
		t.Fatalf("AddDirectMessage c5: %v", err)
	}

	convs, msgs := st.TransferDMs("alice", "carol", carolAuthor, now.Add(2*time.Hour))
	if convs != 3 || msgs != 5 {
		t.Errorf("transfer stats = convs %d msgs %d, want 3/5", convs, msgs)
	}
	// c1 transferred to carol↔bob, message sender rewritten.
	c1, err := st.GetConversation("c1")
	if err != nil {
		t.Fatalf("c1 missing: %v", err)
	}
	if !containsString(c1.ParticipantIDs, "carol") || containsString(c1.ParticipantIDs, "alice") || c1.CreatedBy != "carol" {
		t.Errorf("c1 = %+v", c1)
	}
	msgs1 := st.ListDirectMessages("c1", 10, "")
	if len(msgs1) != 2 || msgs1[0].SenderID != "carol" || msgs1[0].Sender.DisplayName != carolAuthor.DisplayName {
		t.Errorf("c1 messages = %+v", msgs1)
	}
	// c2 merged into c3 and removed.
	if _, err := st.GetConversation("c2"); err == nil {
		t.Errorf("c2 should be removed after merge")
	}
	msgs3 := st.ListDirectMessages("c3", 10, "")
	if len(msgs3) != 2 || msgs3[0].Content != "existing dm" || msgs3[1].Content != "old dm" || msgs3[1].ConversationID != "c3" || msgs3[1].SenderID != "carol" {
		t.Errorf("c3 merged messages = %+v", msgs3)
	}
	if st.UnreadDirectMessages("c3", "dave") != 1 {
		t.Errorf("dave read state should be preserved in merged conversation (unread=%d, want 1)", st.UnreadDirectMessages("c3", "dave"))
	}
	// c4 group participants replaced, sender rewritten.
	c4, err := st.GetConversation("c4")
	if err != nil || containsString(c4.ParticipantIDs, "alice") || !containsString(c4.ParticipantIDs, "carol") || len(c4.ParticipantIDs) != 3 {
		t.Errorf("c4 = %+v err=%v", c4, err)
	}
	msgs4 := st.ListDirectMessages("c4", 10, "")
	if len(msgs4) != 1 || msgs4[0].SenderID != "carol" {
		t.Errorf("c4 messages = %+v", msgs4)
	}
	// c5 removed.
	if _, err := st.GetConversation("c5"); err == nil {
		t.Errorf("c5 self conversation should be removed")
	}
	// Old account no longer has conversations; successor sees them.
	if got := st.ListConversations("alice"); len(got) != 0 {
		t.Errorf("alice conversations = %+v", got)
	}
	if got := len(st.ListConversations("carol")); got != 3 {
		t.Errorf("carol conversations = %d, want 3", got)
	}
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
