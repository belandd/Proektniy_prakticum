package web

import (
	"errors"
	"fmt"
	"net/http"

	"teampulse/internal/app"
	"teampulse/internal/domain"
	"teampulse/internal/httpx"
)

type indexView struct {
	Base
	Projects, Invitations []domain.Project
	Running               map[int64]bool
	Form                  app.ProjectInput
}

func (h *Handler) index(w http.ResponseWriter, r *http.Request) {
	h.renderIndex(w, r, http.StatusOK, app.ProjectInput{}, "")
}

func (h *Handler) renderIndex(w http.ResponseWriter, r *http.Request, status int, form app.ProjectInput, errMsg string) {
	ps, err := h.App.Store.ListUserProjects(r.Context(), httpx.User(r).ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	invites, err := h.App.Store.ReviewInvitations(r.Context(), httpx.User(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	v := indexView{Base: h.base(r, "Проекты"), Invitations: invites, Projects: ps, Running: map[int64]bool{}, Form: form}
	v.Error = errMsg
	for _, p := range ps {
		if h.App.IsRunning(p.ID) {
			v.Running[p.ID] = true
			v.Refresh = true
		}
	}
	h.render(w, r, status, "index.html", v)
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
		h.renderIndex(w, r, status, in, msg)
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
