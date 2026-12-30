package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"teampulse/internal/domain"
)

func TestReviewWebhook(t *testing.T) {
	e := newEnv(t)
	p := domain.Project{Name: "signed", RepoURL: "https://github.com/test/repo"}
	if err := e.app.Store.CreateProject(t.Context(), &p); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_WEBHOOK_SECRET", "secret")
	body := `{"repository":{"full_name":"test/repo"},"pull_request":{"number":4}}`
	for _, code := range []int{403, 202, 202} {
		req, _ := http.NewRequest("POST", fmt.Sprintf("%s/hooks/github/%d", e.srv.URL, p.ID), strings.NewReader(body))
		req.Header.Set("X-GitHub-Delivery", "delivery")
		if code == 202 {
			mac := hmac.New(sha256.New, []byte("secret"))
			mac.Write([]byte(body))
			req.Header.Set("X-Hub-Signature-256", fmt.Sprintf("sha256=%x", mac.Sum(nil)))
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != code {
			t.Fatal(resp.StatusCode)
		}
	}
	n, iid, err := e.app.Store.PendingHook(t.Context(), p.ID)
	if err != nil || n != 1 || iid != 4 {
		t.Fatal(n, iid, err)
	}
}
