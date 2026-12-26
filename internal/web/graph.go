package web

import (
	"fmt"
	"net/http"
)

func (h *Handler) graph(w http.ResponseWriter, r *http.Request) {
	p, ok := h.project(w, r)
	if !ok {
		return
	}
	f, _, err := parseFilter(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	b := h.base(r, "Граф PR — "+p.Name)
	b.Project, b.Tab = p, "graph"
	b.DashboardURL = fmt.Sprintf("/projects/%d?%s", p.ID, f.Query())
	h.render(w, r, http.StatusOK, "graph.html", struct {
		Base
		Filter Filter
	}{b, f})
}
