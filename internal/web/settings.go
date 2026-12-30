package web

import (
	"fmt"
	"net/http"
	"strconv"

	"teampulse/internal/app"
	"teampulse/internal/domain"
	"teampulse/internal/httpx"
)

type settingsView struct {
	Base
	Form     app.ProjectInput
	Telegram app.TelegramSettings
	Authors  []domain.Author
	Teams    []domain.Team
	Members  map[int64]map[int64]bool
}

func (h *Handler) settings(w http.ResponseWriter, r *http.Request) {
	p, ok := h.project(w, r)
	if !ok {
		return
	}
	h.renderSettings(w, r, p, http.StatusOK, app.ProjectInput{
		Name: p.Name, RepoURL: p.RepoURL, Branch: p.Branch, Provider: p.Provider,
		ProviderURL: p.ProviderURL, ProviderProjectID: p.ProviderProjectID,
	}, "")
}

func (h *Handler) renderSettings(w http.ResponseWriter, r *http.Request, p *domain.Project, status int, form app.ProjectInput, errMsg string) {
	authors, err := h.App.Store.ListAuthors(r.Context(), p.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	teams, err := h.App.Store.ListTeams(r.Context(), p.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	bot, err := h.App.TelegramSettings(r.Context(), p.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	v := settingsView{Telegram: bot, Base: h.base(r, "Настройки — "+p.Name), Form: form, Authors: authors, Teams: teams,
		Members: map[int64]map[int64]bool{}}
	for _, t := range teams {
		v.Members[t.ID] = map[int64]bool{}
		for _, m := range t.MemberIDs {
			v.Members[t.ID][m] = true
		}
	}
	v.Project, v.Tab, v.Error = p, "settings", errMsg
	h.render(w, r, status, "settings.html", v)
}

func (h *Handler) saveSettings(w http.ResponseWriter, r *http.Request) {
	p, ok := h.project(w, r)
	if !ok {
		return
	}
	in := formInput(r)
	if _, err := h.App.UpdateProject(r.Context(), p.ID, in); err != nil {
		in.Token = ""
		status, msg := httpx.StatusOf(err)
		h.renderSettings(w, r, p, status, in, msg)
		return
	}
	redirect(w, r, fmt.Sprintf("/projects/%d/settings", p.ID), "saved")
}

func (h *Handler) saveTelegram(w http.ResponseWriter, r *http.Request) {
	p, ok := h.project(w, r)
	if !ok {
		return
	}
	remove := r.PostFormValue("disconnect") == "yes"
	err := h.App.ConfigureTelegram(r.Context(), p.ID, httpx.User(r).Login, r.PostFormValue("bot_token"), remove)
	if err != nil {
		status, msg := httpx.StatusOf(err)
		h.renderSettings(w, r, p, status, app.ProjectInput{Name: p.Name, RepoURL: p.RepoURL, Branch: p.Branch, Provider: p.Provider, ProviderURL: p.ProviderURL, ProviderProjectID: p.ProviderProjectID}, msg)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/projects/%d/settings?msg=saved#telegram", p.ID), http.StatusSeeOther)
}

func (h *Handler) deleteProject(w http.ResponseWriter, r *http.Request) {
	p, ok := h.project(w, r)
	if !ok {
		return
	}
	if r.PostFormValue("confirm") != p.Name {
		h.renderSettings(w, r, p, http.StatusBadRequest, app.ProjectInput{Name: p.Name, RepoURL: p.RepoURL, Branch: p.Branch,
			Provider: p.Provider, ProviderURL: p.ProviderURL, ProviderProjectID: p.ProviderProjectID},
			"Для удаления введите точное название проекта.")
		return
	}
	if err := h.App.DeleteProject(r.Context(), p.ID); err != nil {
		h.fail(w, r, err)
		return
	}
	redirect(w, r, "/", "deleted")
}

func (h *Handler) saveTeam(w http.ResponseWriter, r *http.Request) {
	p, ok := h.project(w, r)
	if !ok {
		return
	}
	t := domain.Team{ProjectID: p.ID, Name: r.PostFormValue("name")}
	t.ID, _ = strconv.ParseInt(r.PostFormValue("team_id"), 10, 64)
	for _, v := range r.PostForm["members"] {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			t.MemberIDs = append(t.MemberIDs, id)
		}
	}
	if err := h.App.Store.SaveTeam(r.Context(), &t); err != nil {
		h.fail(w, r, err)
		return
	}
	redirect(w, r, fmt.Sprintf("/projects/%d/settings", p.ID), "team")
}

func (h *Handler) deleteTeam(w http.ResponseWriter, r *http.Request) {
	p, ok := h.project(w, r)
	if !ok {
		return
	}
	tid, err := httpx.PathID(r, "tid")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.App.Store.DeleteTeam(r.Context(), p.ID, tid); err != nil {
		h.fail(w, r, err)
		return
	}
	redirect(w, r, fmt.Sprintf("/projects/%d/settings", p.ID), "team_deleted")
}

func (h *Handler) mergeAuthors(w http.ResponseWriter, r *http.Request) {
	p, ok := h.project(w, r)
	if !ok {
		return
	}
	dst, _ := strconv.ParseInt(r.PostFormValue("target"), 10, 64)
	src, _ := strconv.ParseInt(r.PostFormValue("source"), 10, 64)
	if err := h.App.Store.MergeAuthors(r.Context(), p.ID, dst, src); err != nil {
		h.fail(w, r, err)
		return
	}
	redirect(w, r, fmt.Sprintf("/projects/%d/settings", p.ID), "merged")
}
