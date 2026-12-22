package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/yeixio/matinee/internal/store"
)

// An admin's message shows to the people it's for until each dismisses it,
// lands under their bell, and comes down for everyone when the admin takes
// it down.
func TestAdminMessages(t *testing.T) {
	admin, _, _ := newTestServerStore(t)
	var login struct{ Token string }
	admin.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	admin.token = login.Token
	admin.do("POST", "/api/v1/users", map[string]any{"username": "ellen", "password": "password123"}, nil)
	ellen := &client{t: t, base: admin.base}
	ellen.do("POST", "/api/v1/auth/login", credentials{"ellen", "password123"}, &login)
	ellen.token = login.Token

	for _, bad := range []map[string]any{
		{"text": "  "},
		{"text": "hi", "audience": "neighbours"},
		{"text": "hi", "endsAt": time.Now().Add(-time.Hour).Unix()},
	} {
		if code := admin.do("POST", "/api/v1/admin/messages", bad, nil); code != http.StatusBadRequest {
			t.Errorf("%v: %d", bad, code)
		}
	}
	if code := ellen.do("POST", "/api/v1/admin/messages", map[string]any{"text": "hi"}, nil); code != http.StatusForbidden {
		t.Fatalf("not an admin: %d", code)
	}
	var m adminMessage
	if code := admin.do("POST", "/api/v1/admin/messages", map[string]any{"text": "Down Saturday morning for a disk swap."}, &m); code != http.StatusCreated ||
		m.ID == "" || m.Audience != audienceEveryone || m.From != "admin" {
		t.Fatalf("post: %d %+v", code, m)
	}
	mine := func(c *client) []adminMessage {
		var out []adminMessage
		if code := c.do("GET", "/api/v1/messages", nil, &out); code != 200 {
			t.Fatalf("messages: %d", code)
		}
		return out
	}
	if got := mine(ellen); len(got) != 1 || got[0].Text != "Down Saturday morning for a disk swap." {
		t.Fatalf("ellen sees: %+v", got)
	}
	var bell struct {
		Notifications []store.Notification
		Unread        int
	}
	ellen.do("GET", "/api/v1/notifications", nil, &bell)
	if len(bell.Notifications) != 1 || bell.Notifications[0].Event != "message" || bell.Notifications[0].Title != "Message from admin" {
		t.Fatalf("bell: %+v", bell)
	}
	if code := ellen.do("POST", "/api/v1/messages/"+m.ID+"/dismiss", nil, nil); code != http.StatusNoContent {
		t.Fatalf("dismiss: %d", code)
	}
	if got := mine(ellen); len(got) != 0 {
		t.Fatalf("dismissed, still sees: %+v", got)
	}
	if got := mine(admin); len(got) != 1 {
		t.Fatalf("others still see it: %+v", got)
	}
	if code := admin.do("DELETE", "/api/v1/admin/messages/"+m.ID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("take down: %d", code)
	}
	if got := mine(admin); len(got) != 0 {
		t.Fatalf("taken down, still shows: %+v", got)
	}
	if code := ellen.do("POST", "/api/v1/messages/"+m.ID+"/dismiss", nil, nil); code != http.StatusNotFound {
		t.Fatalf("dismiss a message that's gone: %d", code)
	}
	// A message for friends only isn't for ellen, who's in the household.
	admin.do("POST", "/api/v1/admin/messages", map[string]any{"text": "Friends: new season is in.", "audience": "friends"}, nil)
	if got := mine(ellen); len(got) != 0 {
		t.Fatalf("household sees a friends' message: %+v", got)
	}
}

// Who sees a message: its audience, kids only when ticked, and not once it
// ended.
func TestMessageAudience(t *testing.T) {
	now := time.Now().Unix()
	home, friend, kid := store.User{}, store.User{Friend: true}, store.User{KidsLevel: 2}
	for _, tc := range []struct {
		m    adminMessage
		u    store.User
		sees bool
	}{
		{adminMessage{Audience: audienceEveryone}, home, true},
		{adminMessage{Audience: audienceEveryone}, friend, true},
		{adminMessage{Audience: audienceHousehold}, friend, false},
		{adminMessage{Audience: audienceFriends}, home, false},
		{adminMessage{Audience: audienceFriends}, friend, true},
		{adminMessage{Audience: audienceEveryone}, kid, false},
		{adminMessage{Audience: audienceEveryone, Kids: true}, kid, true},
		{adminMessage{Audience: audienceEveryone, EndsAt: now - 1}, home, false},
		{adminMessage{Audience: audienceEveryone, EndsAt: now + 60}, home, true},
	} {
		if got := tc.m.forUser(tc.u, now); got != tc.sees {
			t.Errorf("%+v for %+v: %v", tc.m, tc.u, got)
		}
	}
}

// With the automatic message on, an update or restart puts one up for
// everyone, kids too, for 15 minutes.
func TestAutomaticRestartMessage(t *testing.T) {
	var srv *Server
	admin, _, _ := newTestServerStore(t, func(s *Server) { srv = s })
	var login struct{ Token string }
	admin.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	admin.token = login.Token
	ctx := context.Background()
	srv.AnnounceRestart(ctx, "update", "0.3.0")
	var b messageBoard
	admin.do("GET", "/api/v1/admin/messages", nil, &b)
	if len(b.Messages) != 0 || b.AutoRestart {
		t.Fatalf("off by default: %+v", b)
	}
	if code := admin.do("PUT", "/api/v1/admin/messages/settings", map[string]any{"autoRestart": true}, &b); code != 200 || !b.AutoRestart {
		t.Fatalf("turn on: %d %+v", code, b)
	}
	srv.AnnounceRestart(ctx, "update", "0.3.0")
	admin.do("GET", "/api/v1/admin/messages", nil, &b)
	if len(b.Messages) != 1 || b.Messages[0].Auto != "update" || !b.Messages[0].Kids || b.Messages[0].EndsAt < time.Now().Add(14*time.Minute).Unix() {
		t.Fatalf("update message: %+v", b.Messages)
	}
}
