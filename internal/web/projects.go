package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"teampulse/internal/app"
	"teampulse/internal/domain"
	"teampulse/internal/httpx"
	"teampulse/internal/metrics"
)

type indexView struct {
	Base
	SectionName, Destination string
	Projects                 []projectCard
	Invitations              []domain.Project
}

type projectCard struct {
	domain.Project
	Platform, Repository string
	Running              bool
	Weeks                []commitBar
}

type commitBar struct {
	Date                time.Time
	Count, X, Top, Left int
}

const catalogWeeks = 14

// Высота столбиков нормируется по самому активному периоду проекта.
func commitBars(start time.Time, counts []int) []commitBar {
	if len(counts) == 0 {
		return nil
	}
	peak := max(1, slices.Max(counts))
	bars := make([]commitBar, len(counts))
	for i, count := range counts {
		height := 180 * count / peak
		if count > 0 {
			height = max(4, height)
		}
		bars[i] = commitBar{
			Date: start.AddDate(0, 0, 7*i), Count: count,
			X: i * 330 / catalogWeeks, Top: 180 - height, Left: 180 - height + min(10, height/2),
		}
	}
	return bars
}

func repositoryLabel(p domain.Project) (string, string) {
	platform, repo := "Git", p.RepoURL
	if u, err := url.Parse(p.RepoURL); err == nil {
		if u.Hostname() != "" {
			repo = strings.Trim(u.Path, "/")
			if strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") == "github.com" {
				platform = "GitHub"
			}
		} else {
			repo = path.Base(u.Path)
		}
	}
	if p.Provider == domain.ProviderT1Code {
		platform = "Т1 Код"
	}
	return platform, strings.TrimSuffix(repo, ".git")
}

func (h *Handler) index(w http.ResponseWriter, r *http.Request) {
	user := httpx.User(r)
	ps, err := h.App.Store.ListUserProjects(r.Context(), user.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	invites, err := h.App.Store.ReviewInvitations(r.Context(), user)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	v := indexView{Base: h.base(r, "Проекты"), Invitations: invites}
	section := r.URL.Query().Get("section")
	if link, ok := projectSections[section]; ok {
		v.Tab, v.SectionName, v.Destination = section, link.name, link.suffix
	}
	start := metrics.WeekStart(time.Now()).AddDate(0, 0, -7*(catalogWeeks-1))
	activity, err := h.App.Store.UserCommitWeeks(r.Context(), user.ID, start, catalogWeeks)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	for _, p := range ps {
		platform, repository := repositoryLabel(p)
		running := h.App.IsRunning(p.ID)
		v.Refresh = v.Refresh || running
		v.Projects = append(v.Projects, projectCard{Project: p, Platform: platform, Repository: repository,
			Running: running, Weeks: commitBars(start, activity[p.ID])})
	}
	h.render(w, r, http.StatusOK, "index.html", v)
}

var projectSections = map[string]struct{ name, suffix string }{
	"overview":  {"Обзор", ""},
	"analytics": {"Аналитика", "?view=analytics"},
	"team":      {"Команда", "?view=team"},
	"graph":     {"Граф PR", "/graph"},
	"board":     {"Доска", "/board"},
	"reports":   {"Отчёты", "/reports"},
	"delivery":  {"Журнал поставки", "/delivery"},
	"agents":    {"Разработка с ИИ", "?view=analytics#agents"},
	"settings":  {"Настройки", "/settings"},
}

func (h *Handler) newProject(w http.ResponseWriter, r *http.Request) {
	h.renderNewProject(w, r, http.StatusOK, app.ProjectInput{}, "")
}

func (h *Handler) renderNewProject(w http.ResponseWriter, r *http.Request, status int, form app.ProjectInput, errMsg string) {
	base := h.base(r, "Новый проект")
	base.Error = errMsg
	h.render(w, r, status, "new_project.html", struct {
		Base
		Form app.ProjectInput
	}{base, form})
}

func formInput(r *http.Request) app.ProjectInput {
	return app.ProjectInput{
		Name: r.PostFormValue("name"), RepoURL: r.PostFormValue("repo_url"), Branch: r.PostFormValue("branch"),
		Provider: r.PostFormValue("provider"), ProviderURL: r.PostFormValue("provider_url"),
		ProviderProjectID: r.PostFormValue("provider_project_id"), Token: r.PostFormValue("token"),
		ClearToken: r.PostFormValue("clear_token") == "on",
	}
}

func (h *Handler) createProject(w http.ResponseWriter, r *http.Request) {
	in := formInput(r)
	p, err := h.App.CreateProject(r.Context(), httpx.User(r).ID, in)
	if err != nil {
		in.Token = "" // токен не возвращаем в форму
		status, msg := httpx.StatusOf(err)
		h.renderNewProject(w, r, status, in, msg)
		return
	}
	_ = h.App.SyncAsync(p.ID)
	redirect(w, r, fmt.Sprintf("/projects/%d", p.ID), "created")
}

func (h *Handler) sync(w http.ResponseWriter, r *http.Request) {
	p, ok := h.project(w, r)
	if !ok {
		return
	}
	if err := h.App.SyncAsync(p.ID); err != nil && !errors.Is(err, domain.ErrSyncActive) {
		h.fail(w, r, err)
		return
	}
	back := fmt.Sprintf("/projects/%d", p.ID)
	if b := r.PostFormValue("back"); b != "" {
		back = httpx.SafeNext(b)
	}
	redirect(w, r, back, "sync")
}
