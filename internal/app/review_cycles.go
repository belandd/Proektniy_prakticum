package app

import (
	"slices"
	"strings"
	"time"

	"teampulse/internal/domain"
)

// События GitHub могут прийти позже снимка списка PR. У решения есть
// собственный ID, у запроса — ID события review_requested. Один и тот же
// разработчик может быть запрошен несколько раз в разных циклах.
func (s *flowState) reconcile(r *FlowRow, now time.Time) {
	p := r.pr
	active := map[string]*Cycle{}
	known := map[int64]*Cycle{}
	for _, x := range r.Cycles {
		if x.active() {
			active[x.Login] = x
			if p.FilesOK {
				x.Units = x.Terms.size(p).Units
			}
		}
		if x.ReviewID != 0 {
			known[x.ReviewID] = x
		}
	}
	events := slices.Clone(p.Events)
	slices.SortStableFunc(events, func(a, b domain.ReviewEvent) int { return a.At.Compare(b.At) })
	requests := map[string]domain.ReviewEvent{}
	removed := map[string]time.Time{}
	comments := map[string]time.Time{}
	var reopened time.Time
	if p.EventsOK {
		for _, e := range events {
			switch e.Kind {
			case "assign":
				requests[e.Target] = e
			case "remove":
				removed[e.Target] = e.At
				delete(requests, e.Target)
			case "reopen":
				reopened = e.At
			case "dismissed":
				if x := known[e.ReviewID]; x != nil && x.done() {
					x.RevokedResult = x.Result
					x.Result = "dismissed"
				}
			case "approved", "changes", "review":
				if e.Kind == "review" {
					comments[e.Actor] = e.At
				}
				if !eligible(p, e.Actor) || e.At.Before(p.CreatedAt) {
					continue
				}
				x := active[e.Actor]
				if e.Kind == "review" {
					count := s.Policy.Comments
					if x != nil && !e.At.Before(x.Start.Truncate(time.Second)) {
						count = x.Terms.Comments
					}
					if !count {
						continue
					}
				}
				if known[e.ReviewID] != nil || alreadyReviewed(r, e) {
					delete(requests, e.Actor)
					continue
				}
				req := requests[e.Actor]
				// Точность временных отметок GitHub — секунды. Более раннее решение
				// не должно завершать новый цикл того же проверяющего.
				if x != nil && x.AwaitingDetails && !req.At.IsZero() {
					x.confirmRequest(req)
				}
				if x == nil || e.At.Before(x.Start.Truncate(time.Second)) {
					start := req.At
					unknown := start.IsZero() || start.After(e.At)
					if unknown {
						start = e.At
					}
					x = s.begin(r, e.Actor, start, true)
					x.UnknownStart = unknown
				} else {
					delete(active, e.Actor)
				}
				x.AwaitingDetails = false
				x.RequestID, x.RequestAt = req.ReviewID, req.At
				x.Result, x.Finished, x.URL, x.ReviewID, x.Head = e.Kind, e.At, e.URL, e.ReviewID, e.Commit
				if x.Finished.Before(x.Start) {
					x.Start = x.Finished
				}
				if e.ReviewID != 0 {
					known[e.ReviewID] = x
				}
				delete(requests, e.Actor)
			}
		}
	}
	// Сначала освобождаем предыдущую нагрузку. Изменение SHA само по себе
	// не является новым запросом и не переносит текущий дедлайн.
	for k, x := range active {
		req := requests[k]
		cutoff := x.Start.Truncate(time.Second)
		hasRequest := slices.Contains(r.assigned, k)
		removedAfterStart := !removed[k].IsZero() && !removed[k].Before(cutoff)
		replaced := hasRequest && !req.At.IsZero() && (x.RequestID != 0 && req.ReviewID != 0 && req.ReviewID != x.RequestID && req.At.After(x.RequestAt) ||
			removedAfterStart && req.At.After(removed[k]) && (x.RequestAt.IsZero() || req.At.After(x.RequestAt)) ||
			reopened.After(x.Start) && !req.At.Before(reopened))
		missing := !hasRequest && (r.lastChange.After(x.Start) || p.EventsOK && p.Fetched.After(x.Start) && (removedAfterStart || comments[k].Before(cutoff)))
		if p.State != "opened" || replaced || missing {
			at := now
			if p.ClosedAt != nil && !p.ClosedAt.Before(x.Start) {
				at = *p.ClosedAt
			} else if removedAfterStart {
				at = removed[k]
			} else if replaced {
				at = req.At
			}
			x.Result, x.Finished = "cancelled", at.UTC()
			delete(active, k)
			if p.State == "opened" {
				s.enqueue(x, "cancel", now)
			}
			continue
		}
		if p.EventsOK && x.AwaitingDetails {
			x.confirmRequest(req)
			s.enqueue(x, "assign", now)
		} else if !req.At.IsZero() && x.RequestID == 0 {
			x.RequestID, x.RequestAt = req.ReviewID, req.At
		}
	}
	if p.State == "opened" {
		for _, k := range r.assigned {
			if active[k] != nil || !eligible(p, k) {
				continue
			}
			req := requests[k]
			at := req.At
			if at.IsZero() && !r.lastChange.IsZero() {
				at = r.lastChange
			}
			// У провайдера ещё может оставаться старый список на момент
			// получения решения. Не открываем цикл повторно без нового запроса.
			if slices.ContainsFunc(r.Cycles, func(x *Cycle) bool {
				return x.Login == k && !x.active() && (!x.Finished.Before(at) || req.ReviewID != 0 && x.RequestID == req.ReviewID)
			}) {
				continue
			}
			if at.IsZero() {
				at = p.Fetched
			}
			if at.IsZero() {
				at = now
			}
			x := s.begin(r, k, at, true)
			x.RequestID, x.RequestAt = req.ReviewID, req.At
			x.AwaitingDetails = !p.EventsOK
			active[k] = x
			if !x.AwaitingDetails {
				s.enqueue(x, "assign", now)
			}
		}
	}
	// Источник Assigned у старых локальных назначений хранит последний
	// состав, даже если проверка уже закончилась.
	r.assigned = slices.DeleteFunc(slices.Clone(r.assigned), func(k string) bool { return active[k] == nil })
	for _, x := range r.Cycles {
		if x.active() && !slices.Contains(r.assigned, x.Login) {
			r.assigned = append(r.assigned, x.Login)
		}
	}
	r.classify(reopened, len(active) > 0)
}

func alreadyReviewed(r *FlowRow, e domain.ReviewEvent) bool {
	// Старые снимки и Т1 Код могут не содержать числовой идентификатор.
	for _, x := range r.Cycles {
		if x.Login == e.Actor && x.Finished.Equal(e.At) && (x.Result == e.Kind || x.RevokedResult == e.Kind) && (e.ReviewID == 0 || x.ReviewID == 0) {
			if e.ReviewID != 0 {
				x.ReviewID = e.ReviewID
				x.URL = e.URL
				x.Head = e.Commit
			}
			return true
		}
	}
	return false
}

func (x *Cycle) confirmRequest(req domain.ReviewEvent) {
	x.AwaitingDetails = false
	x.RequestID, x.RequestAt = req.ReviewID, req.At
	if !req.At.IsZero() {
		x.Start = req.At
		x.Due = x.Terms.deadline(req.At, x.Terms.Hours)
	}
}

func (r *FlowRow) classify(reopened time.Time, active bool) {
	p := r.pr
	r.Tab = "queue"
	var latest time.Time
	for _, x := range r.Cycles {
		if !x.done() && x.Result != "dismissed" {
			continue
		}
		if !x.Finished.Before(latest) {
			r.Previous = x.Login
			latest = x.Finished
		}
		if x.done() && (p.State != "opened" || !reopened.After(x.Finished) && (x.Head == "" || x.Head == p.HeadSHA)) {
			r.Tab = "done"
		}
	}
	switch {
	case p.State != "opened" && r.Tab != "done":
		r.Tab = "archive"
	case active:
		r.Tab = "active"
	case p.State == "opened" && p.Draft:
		r.Tab = "draft"
	}
}

func eventTitle(e domain.ReviewEvent) string {
	labels := map[string]string{"ready": "Готово к проверке", "assign": "Запрошено ревью", "remove": "Запрос снят", "review": "Комментарий к ревью", "approved": "Одобрено", "changes": "Запрошены изменения", "dismissed": "Ревью отозвано", "reopen": "PR открыт повторно", "closed": "PR закрыт", "merged": "PR объединён", "draft": "Переведено в черновик", "revision": "Изменена версия"}
	t := labels[e.Kind]
	if t == "" {
		t = e.Kind
	}
	return strings.TrimSpace(t + " " + e.Target)
}
