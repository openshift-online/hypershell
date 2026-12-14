package sources

import (
	"errors"
	"testing"
)

// withQueue turns the fixture's merge queue on.
func withQueue(f *fixture) {
	f.d.queueLabel, f.d.queueCheck, f.d.queuePrefix = "approved", "Merge Queue", "mergify/merge-queue/"
}

func queueRun(title, conclusion, started string) *CheckRun {
	return &CheckRun{Name: "Merge Queue", Status: "completed", Conclusion: conclusion, Title: title, StartedAt: started}
}

func queueEntries(t *testing.T, p DeliveryPayload) []DeliveryQueueEntry {
	t.Helper()
	if p.Now.Queue == nil {
		t.Fatal("payload carries no merge queue")
	}
	return p.Now.Queue.Entries
}

func TestDeliveryQueueStates(t *testing.T) {
	// Verifies: FLT-DLV-26.01, FLT-DLV-26.02
	f := newFixture(t)
	withQueue(f)
	f.gh.openPRs = []OpenPR{
		{Number: 13, Title: "thirteen", HeadSHA: "h13", Labels: []string{"approved"}},
		{Number: 12, Title: "twelve", HeadSHA: "h12", Labels: []string{"other", "approved"}},
		{Number: 11, Title: "eleven", HeadSHA: "h11", Labels: []string{"approved"}},
		{Number: 10, Title: "ten", URL: "https://example.test/pull/10", Author: "ana", HeadSHA: "h10", Labels: []string{"approved"}},
		{Number: 20, Title: "merge queue: checking #10 on main", HeadRef: "mergify/merge-queue/abc", Draft: true},
		{Number: 21, Title: "draft but labelled", HeadSHA: "h21", Draft: true, Labels: []string{"approved"}},
		{Number: 22, Title: "not labelled", HeadSHA: "h22"},
	}
	f.gh.named = map[string]*CheckRun{
		"h10": queueRun("The pull request is the 1st in the queue", "neutral", "2026-11-01T11:50:00Z"),
		"h11": queueRun("Dequeued - checks failed", "neutral", "2026-11-01T09:00:00Z"),
		"h12": queueRun("Waiting for queue conditions to match", "neutral", "2026-11-01T11:00:00Z"),
	}
	got := queueEntries(t, f.refresh(t))
	want := []struct {
		n     int
		state string
	}{{10, queueChecking}, {12, queueWaiting}, {11, queueDequeued}, {13, queueUnknown}}
	if len(got) != len(want) {
		t.Fatalf("queue = %+v, want #10, #12, #11, #13 only: drafts and unlabelled pull requests are not queued", got)
	}
	for i, w := range want {
		if got[i].Number != w.n || got[i].State != w.state {
			t.Errorf("queue[%d] = #%d %s, want #%d %s", i, got[i].Number, got[i].State, w.n, w.state)
		}
	}
	if got[2].Detail != "Dequeued - checks failed" {
		t.Errorf("#11 detail = %q, want the queue check title unchanged", got[2].Detail)
	}
	if got[0].URL != "https://example.test/pull/10" || got[0].Author != "ana" || got[0].Since != "2026-11-01T11:50:00Z" {
		t.Errorf("#10 = %+v, want its link, author and queue start", got[0])
	}
	if f.gh.queueCalls.list != 1 || f.gh.queueCalls.named != 4 {
		t.Errorf("calls = %+v, want one list call and one check call per queued pull request", f.gh.queueCalls)
	}
}

func TestQueueStateFromCheckRun(t *testing.T) {
	// Verifies: FLT-DLV-26.01
	cases := []struct {
		run  *CheckRun
		want string
	}{
		{queueRun("The pull request is the 2nd in the queue", "", ""), queueQueued},
		{queueRun("Waiting for queue conditions to match", "neutral", ""), queueWaiting},
		{queueRun("Anything", "failure", ""), queueDequeued},
		{queueRun("Waiting", "cancelled", ""), queueDequeued},
		{nil, queueUnknown},
	}
	for _, c := range cases {
		if got := queueState(false, c.run); got != c.want {
			t.Errorf("queueState(%+v) = %s, want %s", c.run, got, c.want)
		}
	}
	if queueState(true, nil) != queueChecking {
		t.Error("a pull request a queue check names is Checking")
	}
}

func TestDeliveryQueueLimit(t *testing.T) {
	// Verifies: FLT-DLV-26
	f := newFixture(t)
	withQueue(f)
	for n := 1; n <= queueLimit+3; n++ {
		f.gh.openPRs = append(f.gh.openPRs, OpenPR{Number: n, HeadSHA: "h", Labels: []string{"approved"}})
	}
	q := f.refresh(t).Now.Queue
	if len(q.Entries) != queueLimit || q.Omitted != 3 || q.Entries[queueLimit-1].Number != queueLimit {
		t.Errorf("queue = %d entries, %d omitted, want the %d oldest and 3 omitted", len(q.Entries), q.Omitted, queueLimit)
	}
}

func TestDeliveryQueueNotConfigured(t *testing.T) {
	// Verifies: FLT-DLV-26.03
	f := newFixture(t)
	f.gh.openPRs = []OpenPR{{Number: 10, Labels: []string{"approved"}}}
	p := f.refresh(t)
	if p.Now.Queue != nil {
		t.Errorf("queue = %+v, want none without a queue label", p.Now.Queue)
	}
	if _, ok := p.Sources[srcQueue]; ok || f.gh.queueCalls.list != 0 {
		t.Errorf("queue source or call present without a queue label: calls %+v", f.gh.queueCalls)
	}
}

func TestDeliveryQueueKeepsLastGood(t *testing.T) {
	// Verifies: FLT-DLV-26.04
	f := newFixture(t)
	withQueue(f)
	f.gh.openPRs = []OpenPR{{Number: 10, HeadSHA: "h10", Labels: []string{"approved"}}}
	if p := f.refresh(t); p.Sources[srcQueue].Stale || len(queueEntries(t, p)) != 1 {
		t.Fatalf("first read: source %+v, queue %+v", p.Sources[srcQueue], p.Now.Queue)
	}
	f.gh.openPRsErr = errors.New("boom")
	p := f.refresh(t)
	if got := queueEntries(t, p); len(got) != 1 || got[0].Number != 10 {
		t.Errorf("queue = %+v, want the last good list with #10", got)
	}
	if st := p.Sources[srcQueue]; !st.Stale || st.Never {
		t.Errorf("queue source = %+v, want stale after a success", st)
	}
}

func TestDeliveryQueueNeverRead(t *testing.T) {
	// Verifies: FLT-DLV-26
	f := newFixture(t)
	withQueue(f)
	f.gh.openPRsErr = errors.New("boom")
	p := f.refresh(t)
	if st := p.Sources[srcQueue]; !st.Never {
		t.Errorf("queue source = %+v, want never succeeded", st)
	}
	if p.Now.Queue != nil {
		t.Errorf("queue = %+v, want none before a first read", p.Now.Queue)
	}
}
