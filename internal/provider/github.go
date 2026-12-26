package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"teampulse/internal/domain"
	"teampulse/internal/metrics"
	"teampulse/internal/secure"
)

type GitHub struct {
	base, token string
	client      *http.Client
	exhausted   bool
}

var githubPath = regexp.MustCompile(`^/[a-zA-Z0-9_-]+/[a-zA-Z0-9_.-]+$`)

func NewGitHub(raw, token string) *GitHub {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") || u.User != nil {
		return nil
	}
	repo := strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), ".git")
	if !githubPath.MatchString(repo) || strings.HasSuffix(repo, "/.") || strings.HasSuffix(repo, "/..") {
		return nil
	}
	return &GitHub{base: "https://api.github.com/repos" + repo, token: token, client: secure.NewRemoteClient(false, 25*time.Second)}
}

var errQuota = errors.New("лимит API GitHub исчерпан, повторите позже или подключите токен")

func (g *GitHub) request(ctx context.Context, method, path string, input, out any) (bool, error) {
	if g.exhausted {
		return false, errQuota
	}
	var data []byte
	if input != nil {
		data, _ = json.Marshal(input)
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, g.base+path, bytes.NewReader(data))
		if err != nil {
			return false, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		if input != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if g.token != "" {
			req.Header.Set("Authorization", "Bearer "+g.token)
		}
		res, err := g.client.Do(req)
		if err != nil || res.StatusCode >= 500 {
			if res != nil {
				res.Body.Close()
			}
			if attempt >= 4 || method != "GET" {
				return false, errors.New("GitHub временно недоступен")
			}
			select {
			case <-ctx.Done():
				return false, ctx.Err()
			case <-time.After(250 * time.Millisecond << attempt):
			}
			continue
		}
		defer res.Body.Close()
		g.exhausted = res.Header.Get("X-RateLimit-Remaining") == "0"
		if res.StatusCode == 429 || res.StatusCode == 403 && (g.exhausted || res.Header.Get("Retry-After") != "") {
			return false, errQuota
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return false, fmt.Errorf("GitHub HTTP %d: проверьте доступ к репозиторию", res.StatusCode)
		}
		if out != nil {
			if err = json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(out); err != nil {
				return false, errors.New("неполный ответ GitHub")
			}
		}
		return strings.Contains(res.Header.Get("Link"), `rel="next"`), nil
	}
}

func ghPages[T any](ctx context.Context, g *GitHub, path string, visit func(T) bool) error {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	for page := 1; page <= 1000; page++ {
		var items []T
		next, err := g.request(ctx, "GET", fmt.Sprintf("%s%sper_page=100&page=%d", path, sep, page), nil, &items)
		if err != nil {
			return err
		}
		for _, item := range items {
			if !visit(item) {
				return nil
			}
		}
		if !next {
			return nil
		}
	}
	return errors.New("превышен лимит страниц GitHub")
}

type ghUser struct{ Login, Type string }
type ghPR struct {
	Number             int
	Title, Body, State string
	HTML               string `json:"html_url"`
	Draft              bool
	Head, Base         struct{ Ref string }
	User               ghUser
	Reviewers          []ghUser   `json:"requested_reviewers"`
	Created            time.Time  `json:"created_at"`
	Updated            time.Time  `json:"updated_at"`
	Merged             *time.Time `json:"merged_at"`
	Closed             *time.Time `json:"closed_at"`
}

func human(login, author string) bool {
	return login != "" && !strings.EqualFold(login, author) && !metrics.IsBot(domain.Author{Login: login})
}

func (g *GitHub) Pulls(ctx context.Context, old []*domain.Pull, meta *domain.PullCache) ([]*domain.Pull, error) {
	start := time.Now().UTC()
	meta.GitHub = true
	if meta.Blocked == nil {
		meta.Blocked = map[string]bool{}
	}
	byID := map[int]*domain.Pull{}
	for _, p := range old {
		byID[p.IID] = p
	}
	seen := map[int]bool{}
	collect := func(m ghPR) bool {
		if m.State == "closed" && m.Updated.Before(meta.Updated.Add(-time.Hour)) {
			return false
		}
		if seen[m.Number] {
			return true
		}
		seen[m.Number] = true
		byID[m.Number] = githubSummary(m, byID[m.Number], meta)
		return true
	}
	err := ghPages(ctx, g, "/pulls?state=open&sort=created&direction=asc", collect)
	if err == nil {
		// Недавние закрытые PR нужны для выборки времени и опыта ревью.
		cutoff := start.AddDate(0, -3, 0)
		err = ghPages(ctx, g, "/pulls?state=closed&sort=updated&direction=desc", func(m ghPR) bool { return m.Updated.After(cutoff) && collect(m) })
		if err == nil {
			meta.Updated = start
		}
	}
	list := make([]*domain.Pull, 0, len(byID))
	for _, p := range byID {
		list = append(list, p)
	}
	slices.SortFunc(list, func(a, b *domain.Pull) int {
		if (a.State == "opened") != (b.State == "opened") {
			if a.State == "opened" {
				return -1
			}
			return 1
		}
		return a.CreatedAt.Compare(b.CreatedAt)
	})
	if err != nil {
		return list, err
	}
	if meta.Accounts == nil {
		meta.Accounts = map[string]string{}
	}
	if len(list) > 0 {
		g.identities(ctx, meta)
	}
	var incomplete error
	// Оставляем возможность запросить приоритетную карточку отдельно.
	loaded := 0
	for _, p := range list {
		if p.FilesOK && p.EventsOK {
			continue
		}
		if g.token == "" && loaded >= 15 {
			return list, errors.New("Загружена часть PR. Для продолжения нажмите «Обновить PR»")
		}
		loaded++
		if err = g.details(ctx, p); err != nil {
			if ctx.Err() != nil {
				return list, errors.New("Обновление прервано по времени. Для продолжения нажмите «Обновить PR»")
			}
			if errors.Is(err, errQuota) {
				return list, err
			}
			incomplete = err
		}
	}
	return list, incomplete
}

type ghEvent struct {
	Event, State, SHA               string
	Actor, User, Requested_reviewer ghUser
	Created_at, Submitted_at        time.Time
}

func (g *GitHub) details(ctx context.Context, p *domain.Pull) error {
	if !p.FilesOK {
		var files []domain.PullFile
		err := ghPages(ctx, g, fmt.Sprintf("/pulls/%d/files", p.IID), func(f struct {
			Filename, Previous_filename, Status string
			Additions, Deletions                int
		}) bool {
			files = append(files, domain.PullFile{FileChange: domain.FileChange{Path: f.Filename, PreviousPath: f.Previous_filename, Kind: f.Status, Additions: f.Additions, Deletions: f.Deletions}})
			return true
		})
		if err != nil {
			return err
		}
		p.Changes = files
		p.FilesOK = len(files) < 3000
	}
	if !p.EventsOK {
		var events []domain.ReviewEvent
		var shas []string
		err := ghPages(ctx, g, fmt.Sprintf("/issues/%d/timeline", p.IID), func(e ghEvent) bool {
			kind, at, u := e.Event, e.Created_at, e.Actor
			switch kind {
			case "reviewed":
				at, u = e.Submitted_at, e.User
				if u.Type == "Bot" || !human(u.Login, p.AuthorLogin) {
					return true
				}
				switch strings.ToUpper(e.State) {
				case "APPROVED":
					kind = "approved"
				case "CHANGES_REQUESTED":
					kind = "changes"
				case "COMMENTED":
					kind = "review"
				default:
					return true
				}
			case "review_requested":
				if e.Requested_reviewer.Login == "" {
					return true
				}
				kind = "assign"
			case "review_request_removed":
				kind = "remove"
			case "ready_for_review":
				kind = "ready"
			case "committed":
				shas = append(shas, e.SHA)
				return true
			case "convert_to_draft":
				kind = "draft"
			case "reopened":
				kind = "reopen"
			default:
				return true
			}
			if !at.IsZero() {
				events = append(events, domain.ReviewEvent{Kind: kind, Actor: strings.ToLower(u.Login), Target: strings.ToLower(e.Requested_reviewer.Login), At: at.UTC()})
			}
			return true
		})
		if err != nil {
			return err
		}
		p.Events, p.CommitsSHA, p.EventsOK = events, shas, true
		p.MissingCommits = false
	}
	return nil
}

// Проверяем набор до и после записи. Никогда не удаляем чужие параллельные назначения.
func (g *GitHub) Assign(ctx context.Context, iid int, before, after []string) error {
	if g.token == "" {
		return errors.New("нужен токен GitHub")
	}
	route := fmt.Sprintf("/pulls/%d/requested_reviewers", iid)
	verify := func(expected []string) error {
		var r struct{ Users []ghUser }
		if _, err := g.request(ctx, "GET", route, nil, &r); err != nil {
			return err
		}
		var got []string
		for _, u := range r.Users {
			got = append(got, strings.ToLower(u.Login))
		}
		expected = slices.Clone(expected)
		slices.Sort(expected)
		slices.Sort(got)
		if !slices.Equal(got, expected) {
			return errors.New("назначения изменились, обновите PR")
		}
		return nil
	}
	if err := verify(before); err != nil {
		return err
	}
	for _, method := range []string{"POST", "DELETE"} {
		a, b := after, before
		if method == "DELETE" {
			a, b = b, a
		}
		var diff []string
		for _, k := range a {
			if !slices.Contains(b, k) {
				diff = append(diff, k)
			}
		}
		if len(diff) > 0 {
			if _, err := g.request(ctx, method, route, map[string][]string{"reviewers": diff}, nil); err != nil {
				return err
			}
		}
	}
	return verify(after)
}

// Связь аккаунта и email берём из одного ответа GitHub. Имена не сравниваем.
func (g *GitHub) identities(ctx context.Context, meta *domain.PullCache) {
	var commits []struct {
		Author ghUser
		Commit struct{ Author struct{ Email string } }
	}
	if _, err := g.request(ctx, "GET", "/commits?per_page=100", nil, &commits); err != nil {
		return
	}
	for _, c := range commits {
		email, key := strings.ToLower(c.Commit.Author.Email), strings.ToLower(c.Author.Login)
		if email == "" || key == "" {
			continue
		}
		meta.Accounts[email] = key
		if c.Author.Type == "Bot" {
			meta.Blocked[key] = true
		}
	}
}

func githubSummary(m ghPR, p *domain.Pull, meta *domain.PullCache) *domain.Pull {
	if p == nil {
		p = &domain.Pull{}
	}
	if !m.Updated.Equal(p.Updated) || p.State == "opened" && m.State == "closed" {
		p.FilesOK = false
		p.EventsOK = false
		p.MissingCommits = true
	}
	state := "opened"
	if m.Merged != nil {
		state = "merged"
	} else if m.State == "closed" {
		state = "closed"
	}
	p.MergeRequest = domain.MergeRequest{IID: m.Number, Title: m.Title, State: state, AuthorLogin: strings.ToLower(m.User.Login), AuthorName: m.User.Login, CreatedAt: m.Created.UTC(), MergedAt: utc(m.Merged), ClosedAt: utc(m.Closed), Additions: -1, Deletions: -1}
	p.Fetched = time.Now().UTC()
	p.Source, p.Target, p.URL, p.Draft, p.Updated, p.Body = m.Head.Ref, m.Base.Ref, m.HTML, m.Draft, m.Updated.UTC(), m.Body
	if m.User.Type == "Bot" {
		meta.Blocked[p.AuthorLogin] = true
	}
	p.Remote = nil
	for _, u := range m.Reviewers {
		if u.Type != "Bot" {
			p.Remote = append(p.Remote, strings.ToLower(u.Login))
		}
	}

	return p
}

// RefreshOne сначала получает согласованный снимок. При любой ошибке
// оставляет ранее сохранённые данные в SQLite без изменений.
func (g *GitHub) RefreshOne(ctx context.Context, iid int, meta *domain.PullCache) (*domain.Pull, error) {
	var m ghPR
	if _, err := g.request(ctx, "GET", fmt.Sprintf("/pulls/%d", iid), nil, &m); err != nil {
		return nil, err
	}
	if m.Number != iid || m.Created.IsZero() {
		return nil, errors.New("некорректный ответ GitHub")
	}
	if meta.Blocked == nil {
		meta.Blocked = map[string]bool{}
	}
	meta.GitHub = true
	p := githubSummary(m, nil, meta)
	if err := g.details(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}
