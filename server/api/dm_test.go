package api_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/knotia-project/knotia/server/store"
)

func TestDirectMessages(t *testing.T) {
	h, st := newTestHandler(t)
	_, aliceToken, aliceAcc := registerAccount(t, h, "alice")
	_, bobToken, bobAcc := registerAccount(t, h, "bob")
	_, carolToken, carolAcc := registerAccount(t, h, "carol")
	aliceHandle := aliceAcc["handle"].(string)
	bobHandle := bobAcc["handle"].(string)
	carolHandle := carolAcc["handle"].(string)

	// Auth required.
	rec, _ := doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated conversations status=%d, want 401", rec.Code)
	}

	// Create a direct conversation; duplicate creation returns the same thread.
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations", map[string]any{
		"participants": []string{bobHandle},
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create direct: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if out["created"] != true {
		t.Errorf("created = %v", out["created"])
	}
	conv := out["conversation"].(map[string]any)
	convID := conv["id"].(string)
	if conv["kind"] != "direct" || conv["display_title"] != "bob" || conv["unread_count"].(float64) != 0 {
		t.Errorf("direct conversation = %v", conv)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations", map[string]any{
		"participants": []string{aliceHandle},
	}, bobToken)
	if rec.Code != http.StatusOK || out["created"] != false || out["conversation"].(map[string]any)["id"] != convID {
		t.Errorf("duplicate direct: status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Validation.
	for _, body := range []map[string]any{
		{"participants": []string{}},
		{"participants": []string{aliceHandle}},
		{"participants": []string{"@nobody@social.example"}},
	} {
		rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations", body, aliceToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad conversation %v status=%d, want 400", body, rec.Code)
		}
	}

	// Send a message.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations/"+convID+"/messages", map[string]any{
		"content": "  hello bob  ",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("send message: status=%d body=%s", rec.Code, rec.Body.String())
	}
	msg := out["message"].(map[string]any)
	if msg["content"] != "hello bob" || msg["sender_id"] != aliceAcc["id"] || msg["conversation_id"] != convID {
		t.Errorf("message = %v", msg)
	}
	firstMsgID := msg["id"].(string)
	if out["conversation"].(map[string]any)["last_message"].(map[string]any)["content"] != "hello bob" {
		t.Errorf("conversation last_message = %v", out["conversation"])
	}

	// Unread counts per participant.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations", nil, bobToken)
	if rec.Code != http.StatusOK || out["total_unread"].(float64) != 1 {
		t.Fatalf("bob conversations: status=%d body=%s", rec.Code, rec.Body.String())
	}
	bobConv := out["conversations"].([]any)[0].(map[string]any)
	if bobConv["unread_count"].(float64) != 1 || bobConv["display_title"] != "alice" {
		t.Errorf("bob conversation view = %v", bobConv)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations", nil, aliceToken)
	if rec.Code != http.StatusOK || out["total_unread"].(float64) != 0 {
		t.Errorf("alice conversations unread = %v", out["total_unread"])
	}

	// Bob reads the thread.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations/"+convID+"/messages", nil, bobToken)
	if rec.Code != http.StatusOK || out["count"].(float64) != 1 {
		t.Fatalf("bob messages: status=%d body=%s", rec.Code, rec.Body.String())
	}
	msgs := out["messages"].([]any)
	if msgs[0].(map[string]any)["content"] != "hello bob" || msgs[0].(map[string]any)["sender"].(map[string]any)["handle"] != aliceHandle {
		t.Errorf("bob messages = %v", msgs)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations/"+convID+"/read", nil, bobToken)
	if rec.Code != http.StatusOK || out["conversation"].(map[string]any)["unread_count"].(float64) != 0 {
		t.Errorf("mark read: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations", nil, bobToken)
	if out["total_unread"].(float64) != 0 {
		t.Errorf("bob unread after read = %v", out["total_unread"])
	}

	// Bob replies; Alice gets an unread message and a DM notification.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations/"+convID+"/messages", map[string]any{
		"content": "hi alice",
	}, bobToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bob reply: status=%d body=%s", rec.Code, rec.Body.String())
	}
	replyID := out["message"].(map[string]any)["id"].(string)
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations", nil, aliceToken)
	if out["total_unread"].(float64) != 1 {
		t.Errorf("alice unread after reply = %v", out["total_unread"])
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, aliceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice notifications: status=%d", rec.Code)
	}
	notifs := out["notifications"].([]any)
	if len(notifs) != 1 {
		t.Fatalf("alice notifications = %v, want 1", notifs)
	}
	n := notifs[0].(map[string]any)
	if n["type"] != "direct_message" || n["conversation_id"] != convID {
		t.Errorf("DM notification = %v", n)
	}

	// Messages are chronological; limit picks the newest ones.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations/"+convID+"/messages?limit=1", nil, aliceToken)
	m := out["messages"].([]any)
	if len(m) != 1 || m[0].(map[string]any)["content"] != "hi alice" {
		t.Errorf("limited messages = %v", m)
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations/"+convID+"/messages?before="+replyID, nil, aliceToken)
	m = out["messages"].([]any)
	if len(m) != 1 || m[0].(map[string]any)["content"] != "hello bob" {
		t.Errorf("before messages = %v", m)
	}

	// Message validation.
	long := strings.Repeat("a", 4001)
	badMsgs := []map[string]any{
		{"content": "   "},
		{"content": long},
		{"content": "ok", "attachments": []map[string]any{{"url": "ftp://example.com/x"}}},
		{"content": "ok", "attachments": []map[string]any{{"url": "/media/unknown"}}},
	}
	for i, body := range badMsgs {
		rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations/"+convID+"/messages", body, aliceToken)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad message #%d status=%d, want 400 (%s)", i, rec.Code, rec.Body.String())
		}
	}

	// Non-participants cannot see or write the conversation.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations/"+convID, nil, carolToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("foreign get conversation status=%d, want 404", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations/"+convID+"/messages", nil, carolToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("foreign messages status=%d, want 404", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations/"+convID+"/messages", map[string]any{"content": "intrude"}, carolToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("foreign send status=%d, want 404", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations/"+convID+"/read", nil, carolToken)
	if rec.Code != http.StatusNotFound {
		t.Errorf("foreign read status=%d, want 404", rec.Code)
	}

	// Group conversation: 3 participants, custom title, every participant sees it.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations", map[string]any{
		"participants": []string{bobHandle, carolHandle}, "title": "Team Chat",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create group: status=%d body=%s", rec.Code, rec.Body.String())
	}
	group := out["conversation"].(map[string]any)
	groupID := group["id"].(string)
	if group["kind"] != "group" || group["title"] != "Team Chat" || group["display_title"] != "Team Chat" || len(group["participants"].([]any)) != 3 {
		t.Errorf("group conversation = %v", group)
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations/"+groupID+"/messages", map[string]any{
		"content": "hello team",
	}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("group send: status=%d body=%s", rec.Code, rec.Body.String())
	}
	for _, token := range []string{bobToken, carolToken} {
		rec, out = doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations", nil, token)
		if rec.Code != http.StatusOK || !containsAny(mustJSON(out["conversations"]), groupID, "hello team") {
			t.Errorf("group not visible: %s", rec.Body.String())
		}
	}
	// Carol has 1 unread in the group.
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations", nil, carolToken)
	if out["total_unread"].(float64) != 1 {
		t.Errorf("carol unread = %v", out["total_unread"])
	}

	// Blocks prevent creating/sending DMs. Carol blocks Alice; Alice cannot
	// send into the group anymore, and cannot start a new direct thread.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/blocks", map[string]any{"target": aliceHandle}, carolToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("carol block alice: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations/"+groupID+"/messages", map[string]any{"content": "blocked?"}, aliceToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "blocked" {
		t.Errorf("blocked group send: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Delete own message; cannot delete others'.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/dm/messages/"+firstMsgID, nil, bobToken)
	if rec.Code != http.StatusForbidden {
		t.Errorf("foreign delete message status=%d, want 403", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/v1/dm/messages/"+firstMsgID, nil, aliceToken)
	if rec.Code != http.StatusNoContent {
		t.Errorf("delete own message status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec, out = doJSON(t, h, http.MethodGet, "/api/v1/dm/conversations/"+convID+"/messages", nil, aliceToken)
	msgs = out["messages"].([]any)
	if len(msgs) != 1 || msgs[0].(map[string]any)["content"] != "hi alice" {
		t.Errorf("messages after delete = %v", msgs)
	}

	// Persistence round-trip.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/v1/dm/conversations/"+convID+"/messages", map[string]any{"content": "persist me"}, aliceToken)
	if rec.Code != http.StatusCreated {
		t.Fatalf("send before save: status=%d", rec.Code)
	}
	stateFile := filepath.Join(t.TempDir(), "state.json")
	if err := st.SaveToFile(stateFile); err != nil {
		t.Fatalf("SaveToFile: %v", err)
	}
	reloaded := store.NewMemory()
	if err := reloaded.LoadFromFile(stateFile); err != nil {
		t.Fatalf("LoadFromFile: %v", err)
	}
	convAfter, err := reloaded.GetConversation(convID)
	if err != nil || convAfter.Kind != "direct" {
		t.Fatalf("reloaded conversation = %+v, err=%v", convAfter, err)
	}
	reloadedMsgs := reloaded.ListDirectMessages(convID, 100, "")
	if len(reloadedMsgs) != 2 || reloadedMsgs[1].Content != "persist me" {
		t.Errorf("reloaded messages = %+v", reloadedMsgs)
	}
	if unread := reloaded.UnreadDirectMessages(convID, bobAcc["id"].(string)); unread != 1 {
		t.Errorf("reloaded bob unread = %d, want 1", unread)
	}
	if unread := reloaded.UnreadDirectMessages(convID, aliceAcc["id"].(string)); unread != 0 {
		t.Errorf("reloaded alice unread = %d, want 0", unread)
	}
}
