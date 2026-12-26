package metrics

import (
	"time"

	"teampulse/internal/domain"
)

func computeProvider(ds *domain.Dataset, p domain.Period, f Filter, opt Options, s *Snapshot, get func(int64) *authorAcc) {
	var lead, firstReview, mrSizes []float64
	var large int
	sm := &s.Summary
	for _, mr := range ds.MergeRequests {
		if p.Contains(mr.CreatedAt) && f.has(mr.AuthorID) {
			sm.MROpened++
			if fr := firstReviewAt(mr); fr != nil {
				firstReview = append(firstReview, hours(fr.Sub(mr.CreatedAt)))
			}
		}
		for _, r := range mr.Reviews {
			if p.Contains(r.At) && f.has(r.AuthorID) {
				sm.ReviewsGiven++
				get(r.AuthorID).reviews++
			}
		}
		if mr.MergedAt == nil || !p.Contains(*mr.MergedAt) || !f.has(mr.AuthorID) {
			continue
		}
		sm.MRMerged++
		lt := hours(mr.MergedAt.Sub(mr.CreatedAt))
		lead = append(lead, lt)
		a := get(mr.AuthorID)
		a.leadTimes = append(a.leadTimes, lt)
		if len(mr.Reviews) > 0 {
			s.ReviewedMR++
		} else if mr.IID > 0 && len(s.UnreviewedExamples) < 3 {
			s.UnreviewedExamples = append(s.UnreviewedExamples, mr.IID)
		}
		if mr.Additions >= 0 {
			size := mr.Additions + mr.Deletions
			mrSizes = append(mrSizes, float64(size))
			if size > opt.LargeMRLines {
				large++
			}
		}
	}
	sm.MRLeadTimeMedianH = median(lead)
	sm.MRLeadTimeP85H = percentile(lead, 0.85)
	sm.FirstReviewMedianH = median(firstReview)
	sm.MedianMRSize = median(mrSizes)
	sm.LargeMRShare = ratio(large, len(mrSizes))
	sm.ReviewCoverage = ratio(s.ReviewedMR, sm.MRMerged)

	var cycle []float64
	for _, is := range ds.Issues {
		if p.Contains(is.CreatedAt) && (f == nil || f.has(is.AssigneeID)) {
			sm.IssuesOpened++
		}
		if is.ClosedAt == nil || !p.Contains(*is.ClosedAt) {
			continue
		}
		if f != nil && !f.has(is.AssigneeID) {
			continue
		}
		sm.IssuesClosed++
		cycle = append(cycle, hours(is.ClosedAt.Sub(is.CreatedAt)))
		if is.AssigneeID != 0 {
			get(is.AssigneeID).issuesClosed++
		}
	}
	sm.IssueCycleMedianH = median(cycle)
}

func firstReviewAt(mr domain.MergeRequest) *time.Time {
	if mr.FirstReviewAt != nil {
		return mr.FirstReviewAt
	}
	if len(mr.Reviews) > 0 {
		t := mr.Reviews[0].At
		return &t
	}
	return nil
}
