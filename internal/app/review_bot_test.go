package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"teampulse/internal/domain"
)

func botStub(t *testing.T, fn reviewTransport) {
	t.Helper()
	t.Setenv("TELEGRAM_BOT_USERNAME", "test_bot")
	t.Setenv("TELEGRAM_BOT_TOKEN", "mock")
	prev := telegramClient.Transport
	telegramClient.Transport = fn
	t.Cleanup(func() { telegramClient.Transport = prev })
}
func botResponse(code int, payload string) (*http.Response, error) {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(payload))}, nil
}

func TestDeliveryRespectsRetryAndCurrentRecipients(t *testing.T) {
	var sent []int64
	botStub(t, func(req *http.Request) (*http.Response, error) {
		var msg struct {
			Chat int64 `json:"chat_id"`
			Text string
		}
		if err := json.NewDecoder(req.Body).Decode(&msg); err != nil {
			t.Fatal(err)
		}
		sent = append(sent, msg.Chat)
		if len(sent) == 1 {
			return botResponse(429, `{"ok":false,"parameters":{"retry_after":620}}`)
		}
		return botResponse(200, `{"ok":true,"result":{}}`)
	})
	now := time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)
	s := newFlow()
	s.Members["a"] = &Member{Profile: Profile{Login: "a", Team: "api"}, Chat: 20, TGUser: 20}
	s.Members["lead"] = &Member{Profile: Profile{Login: "lead", Team: "api", Role: "manager"}, Chat: 21, TGUser: 21}
	s.Members["other"] = &Member{Profile: Profile{Login: "other", Team: "web", Role: "manager"}, Chat: 22, TGUser: 22}
	r := &FlowRow{IID: 41, pr: &domain.Pull{FilesOK: true}}
	x := s.begin(r, "a", now, false)
	s.enqueue(x, "assign", now)
	f := &flowBoard{byID: map[int]*FlowRow{41: r}, state: s, now: now}
	send := func(at time.Time) {
		t.Helper()
		f.now = at
		if err := f.deliver(t.Context(), 5, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	send(now)
	if s.Jobs[0].Done || len(s.Jobs) != 2 || !s.nextRun(now).Equal(now.Add(620*time.Second)) || !x.Technical {
		t.Fatal("retry schedule", s.Jobs)
	}
	send(now.Add(5 * time.Minute))
	if len(sent) != 1 {
		t.Fatal("ignored retry_after")
	}
	s.Members["lead"].Team = "web"
	send(now.Add(620 * time.Second))
	if len(sent) != 2 || sent[1] != 20 || x.Delivery != "Отправлено" {
		t.Fatal("leaked manager alert", sent)
	}
	s.Members["lead"].Team = "api"
	s.schedule(x.Due)
	s.schedule(x.Due.Add(time.Minute))
	send(x.Due.Add(time.Minute))
	if len(sent) != 4 || sent[2] != 20 || sent[3] != 21 || !x.Late || x.Verified {
		t.Fatal("notification failure incorrectly penalized", sent, x)
	}
}

func TestBotQueueWakesOnConfiguration(t *testing.T) {
	a, p := reviewFixture(t, 1)
	ctx := t.Context()
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	s := newFlow()
	v, err := a.Store.ReadFlow(ctx, p.ID, s, true)
	if err != nil {
		t.Fatal(err)
	}
	s.Members["a"] = &Member{Profile: Profile{Login: "a", Name: "Alex", Status: "active"}, Chat: 100, TGUser: 100}
	if err = a.Store.SaveFlow(ctx, p.ID, v, s, nil); err != nil {
		t.Fatal(err)
	}
	a.Store.ReleaseFlow(p.ID, v)
	if _, err = a.ReviewFlow(ctx, p, "owner", true, FlowRequest{Action: "assign", Login: "a", IID: 1}); err != nil {
		t.Fatal(err)
	}
	if err = a.reviewTick(ctx, p); err != nil {
		t.Fatal(err)
	}
	if due, _, err := a.Store.ReviewDue(ctx, p.ID); err != nil || due {
		t.Fatal("busy polling disabled bot")
	}
	var sent int
	botStub(t, func(req *http.Request) (*http.Response, error) {
		sent++
		return botResponse(200, `{"ok":true,"result":{}}`)
	})
	for range 2 {
		if err = a.Store.WakeReviewNotices(ctx); err != nil {
			t.Fatal(err)
		}
		if err = a.reviewTick(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if sent != 1 {
		t.Fatal("lost/duplicate delivery", sent)
	}
}

func TestPersonalTelegramPolling(t *testing.T) {
	a, p := reviewFixture(t, 2)
	ctx := t.Context()
	var replies []string
	var raw string
	botStub(t, func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/botmock/getUpdates":
			var q struct{ Offset int }
			if err := json.NewDecoder(req.Body).Decode(&q); err != nil {
				t.Fatal(err)
			}
			if q.Offset == 107 {
				return botResponse(200, `{"ok":true,"result":[]}`)
			}
			if q.Offset != 0 {
				t.Fatal(q.Offset)
			}
			var messages []string
			for i, cmd := range []string{"/start " + raw, "/start " + raw, "/reviews", "/limits", "/stats", "/help", "/start " + raw} {
				chat, kind := 17, "private"
				if i == 0 {
					chat, kind = -8, "group"
				}
				if i == 6 {
					chat = 99
				}
				messages = append(messages, fmt.Sprintf(`{"update_id":%d,"message":{"chat":{"id":%d,"type":%q},"from":{"id":%d},"text":%q}}`, 100+i, chat, kind, chat, cmd))
			}
			return botResponse(200, `{"ok":true,"result":[`+strings.Join(messages, ",")+`]}`)
		case "/botmock/sendMessage":
			var msg struct {
				Text string
				Chat int64 `json:"chat_id"`
			}
			if err := json.NewDecoder(req.Body).Decode(&msg); err != nil {
				t.Fatal(err)
			}
			if msg.Chat != 17 && msg.Chat != 99 {
				t.Fatal("sent to group")
			}
			if msg.Chat == 99 && strings.HasPrefix(msg.Text, p.Name+"\n") {
				t.Fatal("leaked project on reused link")
			}
			replies = append(replies, msg.Text)
			return botResponse(200, `{"ok":true,"result":{}}`)
		default:
			t.Fatal("unexpected method", req.URL.Path)
		}
		return nil, nil
	})
	for _, q := range []FlowRequest{
		{Action: "member", Member: Profile{Login: "a", Name: "Alex"}},
		{Action: "assign", IID: 1, Login: "a"},
		{Action: "assign", IID: 2, Login: "b"},
		{Action: "link", Login: "a"},
	} {
		b, err := a.ReviewFlow(ctx, p, "owner", true, q)
		if err != nil {
			t.Fatal(err)
		}
		if q.Action == "link" {
			_, raw, _ = strings.Cut(b.Link, "?start=")
		}
	}
	for range 2 {
		if err := a.pollTelegram(ctx, []domain.Project{p}); err != nil {
			t.Fatal(err)
		}
	}
	if len(replies) != 6 || !strings.Contains(replies[0], "подключён") || !strings.Contains(replies[1], "#1") || strings.Contains(replies[1], "#2") || !strings.Contains(replies[2], "3 из 3") || !strings.Contains(replies[3], "Активных 1") || !strings.Contains(replies[4], "/help") {
		t.Fatal(replies)
	}
	if cursor, err := a.Store.BotCursor(ctx); err != nil || cursor != 107 {
		t.Fatal(cursor, err)
	}
}
