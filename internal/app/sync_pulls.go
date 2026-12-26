package app

import (
	"context"
	"strings"
	"time"

	"teampulse/internal/domain"
	"teampulse/internal/provider"
)

func (a *App) RefreshPulls(ctx context.Context, id int64) error {
	if !a.acquire(id) {
		return domain.ErrSyncActive
	}
	defer a.release(id)
	p, err := a.Store.GetProject(ctx, id)
	if err != nil {
		return err
	}
	if p.Provider != domain.ProviderT1Code {
		return a.syncGitHub(ctx, p)
	}
	token, err := a.Box.Decrypt(p.TokenEnc)
	if err != nil {
		return err
	}
	client, err := a.NewProvider(p, token)
	if err != nil {
		return err
	}
	_, _, _, meta, err := a.Store.Pulls(ctx, id)
	if err != nil {
		return err
	}
	since := meta.Updated
	if !since.IsZero() {
		since = since.Add(-time.Hour)
	}
	mrs, err := client.FetchMergeRequests(ctx, since)
	if err != nil {
		return invalid("Т1 Код недоступен, проверьте подключение и права")
	}
	if err = a.Store.SaveMergeRequests(ctx, id, mrs); err != nil {
		return err
	}
	return a.cacheT1(ctx, p.ID, mrs, client)
}

func (a *App) cacheT1(ctx context.Context, id int64, mrs []domain.MergeRequest, client provider.Provider) error {
	old, _, _, meta, err := a.Store.Pulls(ctx, id)
	if err != nil {
		return err
	}
	if t1, ok := client.(*provider.T1Code); ok {
		_ = t1.ReviewMembers(ctx, &meta)
	}
	byID := map[int]*domain.Pull{}
	for _, p := range old {
		byID[p.IID] = p
	}
	var pulls []*domain.Pull
	meta.Updated = time.Now().UTC()
	meta.Warning = ""
	for _, mr := range mrs {
		pull := mr.Details
		if pull == nil {
			pull = &domain.Pull{}
		}
		mr.Details = nil
		mr.AuthorLogin = strings.ToLower(mr.AuthorLogin)
		mr.FirstReviewAt = nil
		mr.Reviews = nil
		pull.MergeRequest = mr
		pull.Fetched = meta.Updated
		if !pull.FilesOK {
			meta.Warning = "Т1 Код не вернул часть файлов"
			if cached := byID[mr.IID]; cached != nil {
				pull.Changes = cached.Changes
			}
		}
		byID[mr.IID] = pull
	}
	for _, pull := range byID {
		pulls = append(pulls, pull)
	}
	if err = a.indexPulls(ctx, id, pulls, meta); err != nil {
		return err
	}
	return a.Store.SavePulls(ctx, id, pulls, meta)
}

func (a *App) syncGitHub(ctx context.Context, p domain.Project) error {
	token, err := a.Box.Decrypt(p.TokenEnc)
	if err != nil {
		return err
	}
	gh := provider.NewGitHub(p.RepoURL, token)
	if gh == nil {
		return invalid("для PR нужен репозиторий GitHub или подключение Т1 Код")
	}
	old, _, _, meta, err := a.Store.Pulls(ctx, p.ID)
	if err != nil {
		return err
	}
	bounded, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	pulls, fetchErr := gh.Pulls(bounded, old, &meta)
	meta.Warning = ""
	if fetchErr != nil {
		meta.Warning = fetchErr.Error()
	}
	if err = a.indexPulls(ctx, p.ID, pulls, meta); err != nil {
		return err
	}
	if err = a.Store.SavePulls(ctx, p.ID, pulls, meta); err != nil {
		return err
	}
	if fetchErr != nil {
		return invalid("%s", meta.Warning)
	}
	return nil
}

func (a *App) RefreshOnePull(ctx context.Context, id int64, iid int) error {
	if !a.acquire(id) {
		return domain.ErrSyncActive
	}
	defer a.release(id)
	p, err := a.Store.GetProject(ctx, id)
	if err != nil {
		return err
	}
	if p.Provider != domain.ProviderNone {
		return invalid("обновите очередь Т1 Код")
	}
	token, err := a.Box.Decrypt(p.TokenEnc)
	if err != nil {
		return err
	}
	gh := provider.NewGitHub(p.RepoURL, token)
	if gh == nil {
		return invalid("нужен репозиторий GitHub")
	}
	old, _, _, meta, err := a.Store.Pulls(ctx, id)
	if err != nil {
		return err
	}
	for _, pr := range old {
		if pr.IID != iid {
			continue
		}
		updated, err := gh.RefreshOne(ctx, iid, &meta)
		if err != nil {
			return invalid("%s", err)
		}
		one := []*domain.Pull{updated}
		if err = a.indexPulls(ctx, id, one, meta); err != nil {
			return err
		}
		return a.Store.SavePulls(ctx, id, one, meta)
	}
	return domain.ErrNotFound
}
