package app

import (
	"testing"
	"time"

	"teampulse/internal/domain"
)

func TestResyncSameReviewer(t *testing.T) {
	start := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	p := &domain.Pull{HeadSHA: "v1", Fetched: start, MergeRequest: domain.MergeRequest{State: "opened", IID: 11, CreatedAt: start.Add(-time.Hour)}}
	r := &FlowRow{IID: 11, pr: p, assigned: []string{"alex"}}
	state := newFlow()
	state.reconcile(r, start)
	state.schedule(start.Add(72 * time.Hour))
	if r.Tab != "active" || !r.Cycles[0].AwaitingDetails || len(state.Jobs) != 0 || r.Cycles[0].Late {
		t.Fatal("timers started before timeline")
	}
	at := start.Add(-30 * time.Minute)
	p.EventsOK = true
	p.Events = []domain.ReviewEvent{{Kind: "assign", ReviewID: 100, Target: "alex", At: at}}
	state.reconcile(r, start)
	if len(r.Cycles) != 1 || r.Cycles[0].AwaitingDetails || !r.Cycles[0].Due.Equal(at.Add(24*time.Hour)) || len(state.Jobs) != 1 {
		t.Fatal("request time not restored")
	}
	p.Events = append(p.Events, domain.ReviewEvent{Kind: "remove", Target: "alex", At: start.Add(time.Minute)}, domain.ReviewEvent{Kind: "assign", Target: "alex", ReviewID: 101, At: start.Add(2 * time.Minute)})
	p.Fetched = start.Add(3 * time.Minute)
	for range 3 {
		state.reconcile(r, p.Fetched)
	}
	if len(r.Cycles) != 2 || r.Cycles[0].Result != "cancelled" || !r.Cycles[1].active() || r.Cycles[1].RequestID != 101 || state.Jobs[0].valid(r.Cycles[0]) {
		t.Fatalf("re-request %+v", r)
	}
	p.Events = append(p.Events, domain.ReviewEvent{Kind: "approved", Actor: "alex", At: start.Add(5 * time.Minute), Commit: "v1", ReviewID: 200})
	r.assigned = nil
	state.reconcile(r, p.Fetched)
	if r.Tab != "done" || !r.Cycles[1].done() {
		t.Fatal("approval")
	}
	p.Events = append(p.Events, domain.ReviewEvent{Kind: "dismissed", At: start.Add(6 * time.Minute), ReviewID: 200})
	state.reconcile(r, p.Fetched)
	if r.Tab != "queue" || r.Cycles[1].RevokedResult != "approved" {
		t.Fatal("dismissal history")
	}
}

func TestReviewScheduledOnlyWhenDue(t *testing.T) {
	a, p := reviewFixture(t, 1)
	ctx := t.Context()
	check := func(want bool) {
		t.Helper()
		due, _, e := a.Store.ReviewDue(ctx, p.ID)
		if e != nil || due != want {
			t.Fatal(due, e)
		}
	}
	check(true)
	if err := a.reviewTick(ctx, p); err != nil {
		t.Fatal(err)
	}
	check(false)
	v, _ := a.Store.ReadFlow(ctx, p.ID, newFlow(), false)
	for range 10 {
		if err := a.reviewTick(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if next, _ := a.Store.ReadFlow(ctx, p.ID, newFlow(), false); v != next {
		t.Fatal("writes on idle ticks")
	}
	if _, err := a.ReviewFlow(ctx, p, "owner", true, FlowRequest{Action: "assign", Login: "b", IID: 1}); err != nil {
		t.Fatal(err)
	}
	check(true)
	if err := a.reviewTick(ctx, p); err != nil {
		t.Fatal(err)
	}
	check(false)
	if err := a.Store.SavePulls(ctx, p.ID, nil, domain.PullCache{}); err != nil {
		t.Fatal(err)
	}
	check(true)
}
