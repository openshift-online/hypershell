package defaultWorkspaceBootstrap

import "time"

// States of an asynchronous default-workspace membership. A user-tier grant
// (GTW-ACC-19) and the creation of an openshell-user service account
// (GTW-BOOT-04) record the membership as pending and answer; a background
// worker adds the member after the request commits.
const (
	MembershipPending = "pending"
	MembershipReady   = "ready"
	MembershipFailed  = "failed"
)

// ReasonBootstrapUnavailable is the reason of a failed attempt when the API
// server has no bootstrap service to call.
const ReasonBootstrapUnavailable = "default_workspace_bootstrap_unavailable"

// MembershipState is the default-workspace membership state that a grant and
// a service-account representation carry as default_workspace. Reason and
// Message are set when Status is failed. The JSON tags are the response shape.
type MembershipState struct {
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// Timing of the membership workers. Both workers share it, so a grant and a
// service account converge at the same pace.
const (
	// WorkerInterval is how often a worker looks for due rows.
	WorkerInterval = 2 * time.Second
	// WorkerBatch is the most rows that one pass claims.
	WorkerBatch = 10
	// WorkerLease is how long a claimed row stays hidden from other passes
	// and replicas. It is longer than one attempt, so a row is never worked
	// on twice at once; a worker that stops mid-attempt leaves the row due
	// again after the lease.
	WorkerLease = 2 * time.Minute
	// WorkerWriteTimeout bounds each claim and each result write of a
	// worker, so a hung database connection cannot stop the worker on its
	// replica. A write that times out leaves the row claimed, and it is due
	// again after the lease.
	WorkerWriteTimeout = 10 * time.Second
	// FirstRetry and MaxRetry bound the exponential backoff between failed
	// attempts.
	FirstRetry = 2 * time.Second
	MaxRetry   = 5 * time.Minute
)

// RetryAfter is the backoff after the attempts-th failed attempt: it doubles
// from FirstRetry up to MaxRetry. A worker retries for as long as the member
// is still wanted.
func RetryAfter(attempts int) time.Duration {
	retry := FirstRetry
	for i := 1; i < attempts && retry < MaxRetry; i++ {
		retry *= 2
	}
	if retry > MaxRetry {
		retry = MaxRetry
	}
	return retry
}
