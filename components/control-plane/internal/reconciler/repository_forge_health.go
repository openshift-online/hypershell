package reconciler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// Forge credential rejection and forge read health (control-plane.spec.md
// CTRL-CORE-06, "Rejected credential", "Failed reads", and "Forge read
// health"). A credential only raises the forge rate limit for a public
// repository, so a credential that the forge rejects does not stop a read of
// public data: the read is sent once more with no Authorization header.

// Kinds of a forge read, as the probe fact names them.
const (
	forgeReadKindVerification      = "verification"
	forgeReadKindPullRequestSearch = "pull_request_search"
	forgeReadKindImport            = "import"
)

// Causes of a failed forge read: the read_failure of a READ_FAILED report
// (PLAT-DATA-40) and the cause of a probe fact.
const (
	forgeReadFailureCredentialRejected = "CREDENTIAL_REJECTED"
	forgeReadFailureRateLimited        = "RATE_LIMITED"
	forgeReadFailureServerError        = "SERVER_ERROR"
	forgeReadFailureTimeout            = "TIMEOUT"
	forgeReadFailureInvalidResponse    = "INVALID_RESPONSE"
)

const (
	// credentialWarnInterval bounds the WARN line of a rejected credential to
	// one each 10 minutes for that credential.
	credentialWarnInterval = 10 * time.Minute
	// credentialStateTTL is how long the state of a credential is kept after
	// the forge last rejected it. A minted installation token is replaced each
	// hour, so the state of a replaced token is dropped instead of kept for the
	// life of the process.
	credentialStateTTL = 2 * time.Hour
	// platformTokenSource names the platform credential in the WARN line.
	platformTokenSource = "HYPERSHELL_GITHUB_TOKEN_FILE"
)

// ForgeReadObserver receives one typed fact for each failed forge read. kind is
// verification, pull_request_search, or import; reason is one of the
// read_failure values. A fact carries no token, URL, repository name, or
// Repository ID (OBS-CPL-06).
type ForgeReadObserver interface {
	ForgeReadFailed(ctx context.Context, kind, reason string)
}

// ForgeReadProbeObserver publishes each failed forge read as a structured log
// record (event forge.read_failed) and through Record, which increments the
// hypershell_forge_read_failures_total{reason} counter.
type ForgeReadProbeObserver struct {
	Logger *slog.Logger
	// Record emits the counter; nil disables it.
	Record func(ctx context.Context, reason string)
}

// ForgeReadFailed implements ForgeReadObserver.
func (p ForgeReadProbeObserver) ForgeReadFailed(ctx context.Context, kind, reason string) {
	if p.Record != nil {
		p.Record(ctx, reason)
	}
	logger := p.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.DebugContext(ctx, "Forge read failed", "event", "forge.read_failed", "kind", kind, "reason", reason)
}

// forgeReadScope is what a pass tells the forge reads through the context: the
// kind of the read, whether a rejected credential may be retried anonymously,
// and the source of the credential for the WARN line.
type forgeReadScope struct {
	kind           string
	allowAnonymous bool
	source         string
}

type forgeReadScopeKey struct{}

// withForgeReadScope returns ctx with the read scope of the reads made with it.
func withForgeReadScope(ctx context.Context, kind string, allowAnonymous bool, source string) context.Context {
	return context.WithValue(ctx, forgeReadScopeKey{}, forgeReadScope{kind: kind, allowAnonymous: allowAnonymous, source: source})
}

// forgeReadScopeFrom returns the read scope of ctx. A read with no scope is an
// import read with no anonymous retry.
func forgeReadScopeFrom(ctx context.Context) forgeReadScope {
	if s, ok := ctx.Value(forgeReadScopeKey{}).(forgeReadScope); ok {
		return s
	}
	return forgeReadScope{kind: forgeReadKindImport}
}

// credentialHealth is the state of each credential that the forge rejected,
// keyed by a hash of the credential so no token is kept.
type credentialHealth struct {
	rejected       bool
	warnedAt       time.Time
	lastRejectedAt time.Time
}

// credentialKey is the key of token in the credential state.
func credentialKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// forgeReadHealth is the credential and read-failure state shared by every
// forge reader of the control plane. It lives in ForgeRateLimits, which every
// reader already shares.
type forgeReadHealth struct {
	mu          sync.Mutex
	credentials map[string]*credentialHealth
	observer    ForgeReadObserver
}

// WithReadObserver sets the observer of failed forge reads and returns l.
func (l *ForgeRateLimits) WithReadObserver(o ForgeReadObserver) *ForgeRateLimits {
	if l == nil {
		return nil
	}
	l.health.mu.Lock()
	defer l.health.mu.Unlock()
	l.health.observer = o
	return l
}

// readFailed publishes one failed forge read.
func (l *ForgeRateLimits) readFailed(ctx context.Context, kind, reason string) {
	if l == nil {
		return
	}
	l.health.mu.Lock()
	o := l.health.observer
	l.health.mu.Unlock()
	if o != nil {
		o.ForgeReadFailed(ctx, kind, reason)
	}
}

// credentialRejected records that the forge rejected token. It logs one WARN
// line for the credential at most once each 10 minutes, which names its source
// and contains no token.
func (l *ForgeRateLimits) credentialRejected(ctx context.Context, token string, scope forgeReadScope) {
	if l == nil || token == "" {
		return
	}
	key := credentialKey(token)
	now := l.now()
	l.health.mu.Lock()
	if l.health.credentials == nil {
		l.health.credentials = map[string]*credentialHealth{}
	}
	for k, old := range l.health.credentials {
		if k != key && now.Sub(old.lastRejectedAt) >= credentialStateTTL {
			delete(l.health.credentials, k)
		}
	}
	c := l.health.credentials[key]
	if c == nil {
		c = &credentialHealth{}
		l.health.credentials[key] = c
	}
	c.rejected = true
	c.lastRejectedAt = now
	warn := c.warnedAt.IsZero() || now.Sub(c.warnedAt) >= credentialWarnInterval
	if warn {
		c.warnedAt = now
	}
	l.health.mu.Unlock()
	if !warn {
		return
	}
	source := scope.source
	if source == "" {
		source = platformTokenSource
	}
	slog.WarnContext(ctx, "Forge credential rejected: the forge rejected the credential, the control plane reads public repositories anonymously where it can",
		"credential_source", source)
}

// credentialAccepted records a response to a read that sent token and was not a
// rejection: the credential no longer counts as rejected.
func (l *ForgeRateLimits) credentialAccepted(token string) {
	if l == nil || token == "" {
		return
	}
	key := credentialKey(token)
	l.health.mu.Lock()
	defer l.health.mu.Unlock()
	if c := l.health.credentials[key]; c != nil {
		c.rejected = false
	}
}

// credentialIsRejected reports whether the last read that sent token was
// rejected.
func (l *ForgeRateLimits) credentialIsRejected(token string) bool {
	if l == nil || token == "" {
		return false
	}
	l.health.mu.Lock()
	defer l.health.mu.Unlock()
	c := l.health.credentials[credentialKey(token)]
	return c != nil && c.rejected
}

// rejectsCredential reports whether a response to a read that sent a credential
// is a rejection of that credential: a 401, or a 403 that is not a rate limit.
// A rate-limited 403 never reaches this check: request returns it as a
// rate-limited *forgeError.
func rejectsCredential(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden
}

// classifyReadFailure returns the read_failure of a failed read (CTRL-CORE-06,
// "Failed reads"). A credential that the forge rejected comes first, because a
// working credential would avoid the failure.
func (l *ForgeRateLimits) classifyReadFailure(err error, token string) string {
	if l.credentialIsRejected(token) {
		return forgeReadFailureCredentialRejected
	}
	return classifyForgeError(err)
}

// classifyForgeError returns the cause of a failed read with no rejected
// credential.
func classifyForgeError(err error) string {
	var fe *forgeError
	if !errors.As(err, &fe) {
		if errors.Is(err, context.DeadlineExceeded) {
			return forgeReadFailureTimeout
		}
		return forgeReadFailureInvalidResponse
	}
	switch {
	case fe.RateLimited:
		return forgeReadFailureRateLimited
	case fe.Status >= 500:
		return forgeReadFailureServerError
	case fe.Status == 0 && fe.err != nil:
		return forgeReadFailureTimeout
	}
	return forgeReadFailureInvalidResponse
}

// countedByRequest reports whether request already published the fact of the
// failed read err: a rate limit of a sent request, a 5xx, a transport failure,
// or a rejected credential. A read that a backoff stopped before it was sent is
// no read and is never counted.
func countedByRequest(err error, rejected bool) bool {
	if rejected {
		return true
	}
	var fe *forgeError
	if !errors.As(err, &fe) {
		return false
	}
	return fe.RateLimited || fe.Status >= 500 || (fe.Status == 0 && fe.err != nil)
}

// credentialSource names the credential of repo in the WARN line: the setting
// of the platform token, or the secret_source_id of the Repository.
func credentialSource(secretSourceID string) string {
	if secretSourceID != "" {
		return "secret_source_id " + secretSourceID
	}
	return platformTokenSource
}
