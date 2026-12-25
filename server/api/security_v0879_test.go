package api_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestSessionAnomalyAndTrust(t *testing.T) {
	h, _, _ := newTestServer(t)
	_, aliceRegToken, _ := registerAccount(t, h, "alice")
	_, bobRegToken, _ := registerAccount(t, h, "bob")

	login := func(t *testing.T, username, ua, ip string) string {
		t.Helper()
		headers := map[string]string{}
		if ua != "" {
			headers["User-Agent"] = ua
		}
		if ip != "" {
			headers["X-Forwarded-For"] = ip
		}
		rec, out := doJSONHeaders(t, h, http.MethodPost, "/api/v1/auth/login", map[string]any{
			"username": username, "password": testPassword,
		}, headers)
		if rec.Code != http.StatusOK || out["token"] == "" {
			t.Fatalf("login %s: %d %s", username, rec.Code, rec.Body.String())
		}
		return out["token"].(string)
	}
	sessions := func(tok string) []map[string]any {
		t.Helper()
		rec, out := doJSON(t, h, http.MethodGet, "/api/v1/auth/sessions", nil, tok)
		if rec.Code != http.StatusOK {
			t.Fatalf("list sessions: %d %s", rec.Code, rec.Body.String())
		}
		raw := out["sessions"].([]any)
		list := make([]map[string]any, 0, len(raw))
		for _, item := range raw {
			list = append(list, item.(map[string]any))
		}
		return list
	}
	currentSession := func(list []map[string]any) map[string]any {
		t.Helper()
		for _, s := range list {
			if s["current"] == true {
				return s
			}
		}
		t.Fatalf("current session not found")
		return nil
	}
	loginAlertSummaries := func(tok string) []string {
		t.Helper()
		rec, out := doJSON(t, h, http.MethodGet, "/api/v1/notifications", nil, tok)
		if rec.Code != http.StatusOK {
			t.Fatalf("notifications: %d %s", rec.Code, rec.Body.String())
		}
		summaries := make([]string, 0)
		for _, item := range out["notifications"].([]any) {
			n := item.(map[string]any)
			if n["type"] == "login_alert" {
				summaries = append(summaries, n["summary"].(string))
			}
		}
		return summaries
	}

	// Registration session is not flagged as a new device.
	regSessions := sessions(aliceRegToken)
	if len(regSessions) != 1 || regSessions[0]["new_device"] == true || regSessions[0]["trusted"] == true {
		t.Fatalf("registration session flags = %v", regSessions)
	}

	// First login from an unseen IP + User-Agent is a new device.
	tokenA1 := login(t, "alice", "Device-A/1.0", "203.0.113.10")
	list := sessions(tokenA1)
	currentA1 := currentSession(list)
	if currentA1["new_device"] != true || currentA1["trusted"] == true {
		t.Fatalf("A1 flags = %v", currentA1)
	}
	summaries := loginAlertSummaries(tokenA1)
	if len(summaries) != 1 || !strings.Contains(summaries[0], "新しい端末") || !strings.Contains(summaries[0], "203.0.113.10") {
		t.Fatalf("first login alerts = %v", summaries)
	}

	// Second login from the same device is known (not new).
	tokenA2 := login(t, "alice", "Device-A/1.0", "203.0.113.10")
	list = sessions(tokenA2)
	currentA2 := currentSession(list)
	if currentA2["new_device"] == true || currentA2["trusted"] == true {
		t.Fatalf("A2 flags = %v", currentA2)
	}
	summaries = loginAlertSummaries(tokenA2)
	if len(summaries) != 2 {
		t.Fatalf("login alerts after second login = %v", summaries)
	}
	newDeviceAlerts := 0
	for _, s := range summaries {
		if strings.Contains(s, "新しい端末") {
			newDeviceAlerts++
		}
	}
	if newDeviceAlerts != 1 {
		t.Fatalf("new-device alerts = %d, summaries=%v", newDeviceAlerts, summaries)
	}

	// Trusting one Device-A session applies to matching sessions and future logins.
	a1ID := currentA1["id"].(string)
	rec, out := doJSON(t, h, http.MethodPost, "/api/v1/auth/sessions/"+a1ID+"/trust", nil, tokenA2)
	if rec.Code != http.StatusOK || out["trusted"] != true {
		t.Fatalf("trust session: %d %s", rec.Code, rec.Body.String())
	}
	list = sessions(tokenA2)
	for _, s := range list {
		if s["user_agent"] == "Device-A/1.0" && s["trusted"] != true {
			t.Fatalf("matching session not trusted: %v", s)
		}
		if s["user_agent"] == "" && s["trusted"] == true {
			t.Fatalf("registration session unexpectedly trusted: %v", s)
		}
	}
	tokenA3 := login(t, "alice", "Device-A/1.0", "203.0.113.10")
	list = sessions(tokenA3)
	currentA3 := currentSession(list)
	if currentA3["trusted"] != true || currentA3["new_device"] == true {
		t.Fatalf("A3 flags after trust = %v", currentA3)
	}

	// Removing trust clears matching sessions and future logins.
	a3ID := currentA3["id"].(string)
	rec, out = doJSON(t, h, http.MethodDelete, "/api/v1/auth/sessions/"+a3ID+"/trust", nil, tokenA3)
	if rec.Code != http.StatusOK || out["trusted"] == true {
		t.Fatalf("untrust session: %d %s", rec.Code, rec.Body.String())
	}
	list = sessions(tokenA3)
	for _, s := range list {
		if s["user_agent"] == "Device-A/1.0" && s["trusted"] == true {
			t.Fatalf("matching session still trusted: %v", s)
		}
	}
	tokenA4 := login(t, "alice", "Device-A/1.0", "203.0.113.10")
	list = sessions(tokenA4)
	currentA4 := currentSession(list)
	if currentA4["trusted"] == true || currentA4["new_device"] == true {
		t.Fatalf("A4 flags after untrust = %v", currentA4)
	}
	summaries = loginAlertSummaries(tokenA4)
	newDeviceAlerts = 0
	for _, s := range summaries {
		if strings.Contains(s, "新しい端末") {
			newDeviceAlerts++
		}
	}
	if len(summaries) != 4 || newDeviceAlerts != 1 {
		t.Fatalf("alice alerts after trusted logins = %v", summaries)
	}

	// A different device for Bob is a new device.
	tokenB := login(t, "bob", "Device-B/2.0", "198.51.100.20")
	currentB := currentSession(sessions(tokenB))
	if currentB["new_device"] != true || currentB["trusted"] == true {
		t.Fatalf("B flags = %v", currentB)
	}
	bobAlerts := loginAlertSummaries(tokenB)
	if len(bobAlerts) != 1 || !strings.Contains(bobAlerts[0], "新しい端末") || !strings.Contains(bobAlerts[0], "198.51.100.20") {
		t.Fatalf("bob alerts = %v", bobAlerts)
	}

	// Cross-account and missing session trust operations are rejected.
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/sessions/"+a1ID+"/trust", nil, bobRegToken); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-account trust status=%d", rec.Code)
	}
	if rec, _ := doJSON(t, h, http.MethodPost, "/api/v1/auth/sessions/missing/trust", nil, aliceRegToken); rec.Code != http.StatusNotFound {
		t.Fatalf("missing trust status=%d", rec.Code)
	}

	// API tokens cannot manage session trust.
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/tokens", map[string]any{"name": "read", "scopes": []string{"read"}}, tokenA4)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create token: %d %s", rec.Code, rec.Body.String())
	}
	apiToken := out["token"].(string)
	rec, out = doJSON(t, h, http.MethodPost, "/api/v1/auth/sessions/"+a1ID+"/trust", nil, apiToken)
	if rec.Code != http.StatusForbidden || errorCode(t, out) != "session_required" {
		t.Fatalf("api token trust: %d %s", rec.Code, rec.Body.String())
	}
}
