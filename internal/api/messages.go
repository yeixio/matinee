package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yeixio/matinee/internal/store"
)

// Messages from the admin: a short note everyone on the server sees, such
// as "The server is down Saturday morning for a disk swap". Each shows as a
// banner on Home that each person can dismiss, and as a notification under
// the bell (which phones show through their background check, and open
// players at once). Nothing goes through an outside service.
//
// An admin picks who sees one (everyone, the household or friends), when it
// ends, and whether kids profiles see it too. A message can also go out by
// itself while the server installs an update or restarts.

// adminMessage is one message from an admin.
type adminMessage struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Audience string `json:"audience"` // everyone, household or friends
	Kids     bool   `json:"kids"`     // kids profiles see it too
	// EndsAt is when it stops showing (Unix seconds); 0 is when an admin
	// takes it down.
	EndsAt    int64  `json:"endsAt,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	From      string `json:"from,omitempty"` // the admin who wrote it
	// Auto is set on one the server sent by itself: update or restart.
	// Apps can show their own words for it; Text is in English.
	Auto string `json:"auto,omitempty"`
}

// messageBoard is every message, and the admin's choices for them.
type messageBoard struct {
	Messages []adminMessage `json:"messages"`
	// AutoRestart sends a message by itself while the server installs an
	// update or restarts. Off by default.
	AutoRestart bool `json:"autoRestart"`
}

const (
	settingMessages   = "messages"
	maxMessageLength  = 500
	maxMessages       = 20
	autoMessageLasts  = 15 * time.Minute
	audienceEveryone  = "everyone"
	audienceHousehold = "household"
	audienceFriends   = "friends"
)

func userDismissedKey(userID int64) string {
	return "messages:dismissed:user:" + strconv.FormatInt(userID, 10)
}

func (s *Server) messageBoard(ctx context.Context) (messageBoard, error) {
	b := messageBoard{Messages: []adminMessage{}}
	raw, err := s.Store.Setting(ctx, settingMessages)
	if err != nil || raw == "" {
		return b, err
	}
	if json.Unmarshal([]byte(raw), &b) != nil || b.Messages == nil {
		b.Messages = []adminMessage{}
	}
	return b, nil
}

// saveMessageBoard keeps the board, leaving out messages that have ended.
func (s *Server) saveMessageBoard(ctx context.Context, b messageBoard) (messageBoard, error) {
	now := time.Now().Unix()
	b.Messages = slices.DeleteFunc(b.Messages, func(m adminMessage) bool { return m.EndsAt > 0 && m.EndsAt <= now })
	raw, _ := json.Marshal(b)
	return b, s.Store.SetSetting(ctx, settingMessages, string(raw))
}

// forUser says whether a person sees a message.
func (m adminMessage) forUser(u store.User, now int64) bool {
	if m.EndsAt > 0 && m.EndsAt <= now {
		return false
	}
	if u.KidsLevel > 0 && !m.Kids {
		return false
	}
	switch m.Audience {
	case audienceHousehold:
		return !u.Friend
	case audienceFriends:
		return u.Friend
	}
	return true
}

// listMyMessages answers GET /messages: the messages the person sees and
// hasn't dismissed, newest first.
func (s *Server) listMyMessages(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), currentUser(r)
	b, err := s.messageBoard(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	dismissed, err := s.dismissedMessages(ctx, u.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	now := time.Now().Unix()
	out := []adminMessage{}
	for _, m := range slices.Backward(b.Messages) {
		if m.forUser(u, now) && !slices.Contains(dismissed, m.ID) {
			out = append(out, m)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) dismissedMessages(ctx context.Context, userID int64) ([]string, error) {
	var ids []string
	raw, err := s.Store.Setting(ctx, userDismissedKey(userID))
	if err == nil && raw != "" {
		json.Unmarshal([]byte(raw), &ids)
	}
	return ids, err
}

// dismissMessage answers POST /messages/{id}/dismiss: the person's banner
// for it goes, on every device. Others still see it.
func (s *Server) dismissMessage(w http.ResponseWriter, r *http.Request) {
	ctx, u := r.Context(), currentUser(r)
	b, err := s.messageBoard(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	id := r.PathValue("id")
	if !slices.ContainsFunc(b.Messages, func(m adminMessage) bool { return m.ID == id }) {
		writeError(w, http.StatusNotFound, "no such message")
		return
	}
	ids, err := s.dismissedMessages(ctx, u.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	// Only messages still up are remembered, so the list stays short.
	ids = slices.DeleteFunc(ids, func(d string) bool {
		return !slices.ContainsFunc(b.Messages, func(m adminMessage) bool { return m.ID == d })
	})
	if !slices.Contains(ids, id) {
		ids = append(ids, id)
	}
	raw, _ := json.Marshal(ids)
	if err := s.Store.SetSetting(ctx, userDismissedKey(u.ID), string(raw)); err != nil {
		s.serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// getMessageBoard answers GET /admin/messages: every message still up, and
// the admin's choices.
func (s *Server) getMessageBoard(w http.ResponseWriter, r *http.Request) {
	b, err := s.messageBoard(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	now := time.Now().Unix()
	b.Messages = slices.DeleteFunc(b.Messages, func(m adminMessage) bool { return m.EndsAt > 0 && m.EndsAt <= now })
	writeJSON(w, http.StatusOK, b)
}

// postMessage answers POST /admin/messages: it puts a message up and tells
// the people who see it under the bell.
func (s *Server) postMessage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text     string `json:"text"`
		Audience string `json:"audience"`
		Kids     bool   `json:"kids"`
		EndsAt   int64  `json:"endsAt"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	m := adminMessage{Text: strings.TrimSpace(in.Text), Audience: in.Audience, Kids: in.Kids, EndsAt: in.EndsAt, From: currentUser(r).Username}
	if m.Audience == "" {
		m.Audience = audienceEveryone
	}
	switch {
	case m.Text == "":
		writeError(w, http.StatusBadRequest, "write a message")
		return
	case len([]rune(m.Text)) > maxMessageLength:
		writeError(w, http.StatusBadRequest, "a message is 500 characters at most")
		return
	case !slices.Contains([]string{audienceEveryone, audienceHousehold, audienceFriends}, m.Audience):
		writeError(w, http.StatusBadRequest, "audience is everyone, household or friends")
		return
	case m.EndsAt < 0 || m.EndsAt > 0 && m.EndsAt <= time.Now().Unix():
		writeError(w, http.StatusBadRequest, "the end is in the past")
		return
	}
	saved, err := s.putUpMessage(r.Context(), m)
	if errors.Is(err, errTooManyMessages) {
		writeError(w, http.StatusConflict, "take a message down before putting up another; 20 at most")
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

var errTooManyMessages = errors.New("too many messages")

// putUpMessage adds a message to the board and tells the people who see it.
func (s *Server) putUpMessage(ctx context.Context, m adminMessage) (adminMessage, error) {
	b, err := s.messageBoard(ctx)
	if err != nil {
		return m, err
	}
	now := time.Now().Unix()
	b.Messages = slices.DeleteFunc(b.Messages, func(o adminMessage) bool { return o.EndsAt > 0 && o.EndsAt <= now })
	if len(b.Messages) >= maxMessages {
		return m, errTooManyMessages
	}
	id := make([]byte, 8)
	rand.Read(id)
	m.ID, m.CreatedAt = hex.EncodeToString(id), now
	b.Messages = append(b.Messages, m)
	if _, err := s.saveMessageBoard(ctx, b); err != nil {
		return m, err
	}
	return m, s.notifyMessage(ctx, m)
}

// notifyMessage puts a message under the bell of each account that sees it
// (their grown-up profiles see their account's), and on their open players.
func (s *Server) notifyMessage(ctx context.Context, m adminMessage) error {
	users, err := s.Store.Users(ctx)
	if err != nil {
		return err
	}
	title := "Message from the server"
	if m.From != "" {
		title = "Message from " + m.From
	}
	now := time.Now().Unix()
	for _, u := range users {
		if !m.forUser(u, now) {
			continue
		}
		note := store.Notification{UserID: u.ID, Source: "message:" + m.ID, Event: "message", Title: title, Body: m.Text}
		saved, added, err := s.Store.AddNotification(ctx, note)
		if err != nil {
			return err
		}
		if added == store.AddedNew {
			s.pushNotification(ctx, u.ID, s.notificationView(ctx, saved))
		}
	}
	return nil
}

// deleteMessage answers DELETE /admin/messages/{id}: the message comes
// down for everyone. What's under the bell stays until people clear it.
func (s *Server) deleteMessage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	b, err := s.messageBoard(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	id := r.PathValue("id")
	n := len(b.Messages)
	b.Messages = slices.DeleteFunc(b.Messages, func(m adminMessage) bool { return m.ID == id })
	if len(b.Messages) == n {
		writeError(w, http.StatusNotFound, "no such message")
		return
	}
	if _, err := s.saveMessageBoard(ctx, b); err != nil {
		s.serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// putMessageSettings answers PUT /admin/messages/settings.
func (s *Server) putMessageSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AutoRestart *bool `json:"autoRestart"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	ctx := r.Context()
	b, err := s.messageBoard(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if in.AutoRestart != nil {
		b.AutoRestart = *in.AutoRestart
	}
	if b, err = s.saveMessageBoard(ctx, b); err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

// AnnounceRestart puts up the automatic message for an update (with the
// version being installed) or a restart, when the admin turned it on. It
// lasts 15 minutes; once the server is back, people see it ended.
func (s *Server) AnnounceRestart(ctx context.Context, kind, version string) {
	b, err := s.messageBoard(ctx)
	if err != nil || !b.AutoRestart {
		return
	}
	text := "The server is restarting. It should be back in a minute or two."
	if kind == "update" {
		text = "The server is installing an update. It should be back in a minute or two."
		if version != "" {
			text = "The server is installing version " + version + ". It should be back in a minute or two."
		}
	}
	m := adminMessage{Text: text, Audience: audienceEveryone, Kids: true, Auto: kind, EndsAt: time.Now().Add(autoMessageLasts).Unix()}
	if _, err := s.putUpMessage(ctx, m); err != nil {
		s.Log.Warn("messages: automatic message", "err", err)
	}
}
