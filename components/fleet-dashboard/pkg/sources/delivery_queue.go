package sources

import (
	"context"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The merge queue section of the Pipeline now panel
// (fleet-dashboard-delivery-pipeline.spec FLT-DLV-26): the pull requests
// waiting to merge into the application repository's main.

// srcQueue is the merge queue's source key (FLT-DLV-13, FLT-DLV-26).
const srcQueue = "queue"

// queueLimit bounds the queued pull requests listed, and so the check-runs
// calls per refresh.
const queueLimit = 10

// Merge queue states (FLT-DLV-26), in list order. The UI owns the wording.
const (
	queueChecking = "checking"
	queueQueued   = "queued"
	queueWaiting  = "waiting"
	queueDequeued = "dequeued"
	queueUnknown  = "unknown"
)

var queueRank = map[string]int{queueChecking: 0, queueQueued: 1, queueWaiting: 2, queueDequeued: 3, queueUnknown: 4}

// DeliveryQueue is the merge queue (FLT-DLV-26).
type DeliveryQueue struct {
	Entries []DeliveryQueueEntry `json:"entries"`
	// Omitted counts the queued pull requests past queueLimit.
	Omitted int `json:"omitted"`
}

// DeliveryQueueEntry is one queued pull request.
type DeliveryQueueEntry struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url,omitempty"`
	Author string `json:"author,omitempty"`
	State  string `json:"state"`
	// Detail is the queue check run's title, unchanged.
	Detail string `json:"detail,omitempty"`
	// Since is when the queue check run started: the time in the queue.
	Since string `json:"since,omitempty"`
}

var prRef = regexp.MustCompile(`#(\d+)`)

// readQueue reads the merge queue, or returns nil and no status when the queue
// is not configured (FLT-DLV-26.03). A failed read keeps the last good list
// and reads stale (FLT-DLV-26.04).
func (d *Delivery) readQueue(ctx context.Context, now time.Time) (*DeliveryQueue, *DeliverySourceStatus) {
	if d.queueLabel == "" {
		return nil, nil
	}
	prs, err := d.gh.OpenPullRequests(ctx)
	var q *DeliveryQueue
	if err == nil {
		q = d.buildQueue(ctx, prs)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err == nil {
		d.queue, d.queueAt, d.queueErr = q, now, ""
	} else {
		d.queueErr = err.Error()
	}
	st := status(d.queueAt, d.queueErr)
	return d.queue, &st
}

// buildQueue decides each queued pull request's state (FLT-DLV-26.01,
// FLT-DLV-26.02).
func (d *Delivery) buildQueue(ctx context.Context, prs []OpenPR) *DeliveryQueue {
	checking := map[int]bool{}
	var queued []OpenPR
	for _, p := range prs {
		if p.Draft {
			if d.queuePrefix != "" && strings.HasPrefix(p.HeadRef, d.queuePrefix) {
				for _, m := range prRef.FindAllStringSubmatch(p.Title, -1) {
					if n, err := strconv.Atoi(m[1]); err == nil {
						checking[n] = true
					}
				}
			}
			continue
		}
		if slices.Contains(p.Labels, d.queueLabel) {
			queued = append(queued, p)
		}
	}
	// The oldest pull requests first, so the limit drops the newest.
	sort.Slice(queued, func(i, j int) bool { return queued[i].Number < queued[j].Number })
	out := &DeliveryQueue{Entries: []DeliveryQueueEntry{}}
	if len(queued) > queueLimit {
		out.Omitted = len(queued) - queueLimit
		queued = queued[:queueLimit]
	}
	for _, p := range queued {
		e := DeliveryQueueEntry{Number: p.Number, Title: p.Title, URL: p.URL, Author: p.Author}
		var run *CheckRun
		if d.queueCheck != "" && p.HeadSHA != "" {
			// A failed read leaves the pull request Unknown; the list stands.
			run, _ = d.gh.NamedCheckRun(ctx, p.HeadSHA, d.queueCheck)
		}
		if run != nil {
			e.Detail, e.Since = run.Title, run.StartedAt
		}
		e.State = queueState(checking[p.Number], run)
		out.Entries = append(out.Entries, e)
	}
	sort.SliceStable(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		if queueRank[a.State] != queueRank[b.State] {
			return queueRank[a.State] < queueRank[b.State]
		}
		if a.Since != b.Since && a.Since != "" && b.Since != "" {
			return a.Since < b.Since
		}
		return a.Number < b.Number
	})
	return out
}

// queueState is one queued pull request's state (FLT-DLV-26).
func queueState(checking bool, run *CheckRun) string {
	switch {
	case checking:
		return queueChecking
	case run == nil:
		return queueUnknown
	case strings.HasPrefix(run.Title, "Dequeued"):
		return queueDequeued
	}
	switch run.Conclusion {
	case "failure", "cancelled", "timed_out", "action_required":
		return queueDequeued
	}
	if strings.HasPrefix(run.Title, "Waiting") {
		return queueWaiting
	}
	return queueQueued
}
