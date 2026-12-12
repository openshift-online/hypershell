// Package directory maintains an in-memory projection of the Keycloak realm
// users and serves it to the API server (GTW-ACC-09). The API server never reads the
// Keycloak admin Secret; it reads this projection over the private in-cluster
// provisioner channel.
package directory

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	defaultRefreshInterval = 5 * time.Minute
	defaultSearchLimit     = 50
)

// startupRetryInterval is the cadence used while the snapshot is still empty at
// startup (e.g. the Keycloak realm import has not finished when the control
// plane comes up). It is a var so tests can shrink it.
var startupRetryInterval = 10 * time.Second

// refreshReads bounds the realm listings of one refresh cycle. A listing is
// read again only when the realm changed under it (keycloak.ErrInconsistentListing)
// or when it differs from the published snapshot and needs a confirming read,
// so a short burst of realm changes does not delay a new user by a whole
// refresh interval (GTW-ACC-09 snapshot consistency). After an inconsistent
// result the next read backs off: the first delay is inconsistentRetryDelay
// and each later one doubles, so a realm that keeps changing is not read in a
// tight loop. inconsistentRetryDelay is a var so tests can shrink it.
const refreshReads = 4

var inconsistentRetryDelay = 2 * time.Second

// lister is the slice of the Keycloak client the projection depends on.
type lister interface {
	ListRealmUsers(ctx context.Context) ([]keycloak.RealmUser, error)
}

// Projection is a periodically-refreshed snapshot of the realm directory.
type Projection struct {
	lister   lister
	interval time.Duration

	mu    sync.RWMutex
	users []keycloak.RealmUser
	// refreshedAt and failedCycles describe a projection that stops refreshing
	// (for example under steady realm changes) in its warning logs.
	refreshedAt  time.Time
	failedCycles int
}

func NewProjection(l lister, interval time.Duration) *Projection {
	if interval <= 0 {
		interval = defaultRefreshInterval
	}
	return &Projection{lister: l, interval: interval}
}

// Run refreshes immediately, then on the configured interval until ctx is done.
// While the snapshot is still empty it retries on the shorter startupRetryInterval
// so the console "Add users" picker is not blank for a full refresh interval after
// a fresh deploy, when Keycloak may not have finished importing the realm yet.
// After that, each refresh cycle starts one full interval after the previous
// cycle ended, so a cycle that reads the realm again (or waits on a slow
// Keycloak) never brings the next cycle closer than the configured interval.
func (p *Projection) Run(ctx context.Context) error {
	slog.InfoContext(ctx, "Keycloak directory projection started", "interval", p.interval)
	p.refreshOnce(ctx)
	// ponytail: fast-poll while empty; a realm that is genuinely empty keeps
	// polling at startupRetryInterval forever rather than falling back to the
	// steady interval - fine, deployed realms always have users, and the first
	// one then shows up within startupRetryInterval instead of p.interval.
	for len(p.snapshot()) == 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(startupRetryInterval):
			p.refreshOnce(ctx)
		}
	}
	timer := time.NewTimer(p.interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			p.refreshOnce(ctx)
			timer.Reset(p.interval)
		}
	}
}

// refreshOnce replaces the snapshot with a consistent realm listing
// (GTW-ACC-09.03, GTW-ACC-09.06). A listing that holds the same users as the
// published snapshot is published at once: one listing per refresh of a
// stable realm. A listing that differs from it, or the first listing after
// startup, is published only when a second listing holds the same users.
//
// The confirming read closes the one gap a single listing leaves: a listing
// that reached the realm user count can miss an existing user when a user
// created and deleted during the read took that user's place. Such a listing
// holds a user that did not exist when its count was read, so it differs from
// the published snapshot, and no second listing can hold that same user
// without also holding the missed one.
//
// A listing the realm changed under, or a confirming read that disagrees, is
// read again with a growing delay, up to refreshReads listings. Any other error
// (Keycloak unavailable or slow) is not read again in the cycle, so a
// struggling Keycloak gets no extra load. When no listing can be published it
// keeps the previous snapshot so search stays available across transient
// Keycloak unavailability and realm changes; Run reads the realm again on the
// next cycle. With no previous snapshot it publishes nothing: the projection
// stays not yet refreshed and Run keeps the fast startup retry (GTW-ACC-09.04,
// GTW-ACC-09.05).
func (p *Projection) refreshOnce(ctx context.Context) {
	previous, hasPrevious := p.published()
	var candidate []keycloak.RealmUser // a listing awaiting its confirming read
	hasCandidate := false
	var err error
	delay := inconsistentRetryDelay
	for read := 1; read <= refreshReads; read++ {
		var users []keycloak.RealmUser
		users, err = p.lister.ListRealmUsers(ctx)
		if err == nil {
			confirmed := hasCandidate && sameUsers(candidate, users)
			unchanged := !hasCandidate && hasPrevious && sameUsers(previous, users)
			if confirmed || unchanged {
				p.publish(ctx, users, read)
				return
			}
			first := !hasCandidate
			candidate, hasCandidate = users, true
			if first {
				continue // confirm a changed listing at once, without a delay
			}
			err = fmt.Errorf("%w: the confirming read holds different users", keycloak.ErrInconsistentListing)
		}
		if !errors.Is(err, keycloak.ErrInconsistentListing) || read == refreshReads {
			break
		}
		slog.InfoContext(ctx, "Keycloak realm changed during the directory refresh, reading it again",
			"read", read, "retry_in", delay, "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay *= 2
	}
	if err == nil { // the cycle ended on an unconfirmed listing
		err = fmt.Errorf("%w: no confirming read in %d listings", keycloak.ErrInconsistentListing, refreshReads)
	}
	p.mu.Lock()
	p.failedCycles++
	failedCycles, refreshedAt, published := p.failedCycles, p.refreshedAt, p.users != nil
	p.mu.Unlock()
	if !published {
		slog.WarnContext(ctx, "Keycloak directory refresh failed, no snapshot published yet",
			"error", err, "failed_cycles", failedCycles)
		return
	}
	slog.WarnContext(ctx, "Keycloak directory refresh failed, keeping previous snapshot",
		"error", err, "failed_cycles", failedCycles, "snapshot_age", time.Since(refreshedAt).Round(time.Second))
}

func (p *Projection) publish(ctx context.Context, users []keycloak.RealmUser, reads int) {
	p.mu.Lock()
	p.users = users
	p.refreshedAt = time.Now()
	p.failedCycles = 0
	p.mu.Unlock()
	slog.InfoContext(ctx, "Keycloak directory refreshed", "count", len(users), "listings", reads)
}

// sameUsers reports whether a and b hold the same users (by Keycloak subject).
// Neither holds a user twice: ListRealmUsers rejects such a listing.
func sameUsers(a, b []keycloak.RealmUser) bool {
	if len(a) != len(b) {
		return false
	}
	held := make(map[string]struct{}, len(a))
	for _, u := range a {
		held[keycloak.RealmUserKey(u)] = struct{}{}
	}
	for _, u := range b {
		if _, ok := held[keycloak.RealmUserKey(u)]; !ok {
			return false
		}
	}
	return true
}

// published returns the published snapshot, and false while none is.
func (p *Projection) published() ([]keycloak.RealmUser, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.users, p.users != nil
}

func (p *Projection) snapshot() []keycloak.RealmUser {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.users
}

// Search returns realm users whose username or name contains query (case-
// insensitive substring), capped at limit. It returns each realm user at most
// once (GTW-ACC-09), keyed by Keycloak subject.
// ponytail: O(n) scan over the snapshot; fine for realm sizes served from memory.
func (p *Projection) Search(query string, limit int) []keycloak.RealmUser {
	if limit <= 0 || limit > defaultSearchLimit {
		limit = defaultSearchLimit
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]keycloak.RealmUser, 0, limit)
	seen := make(map[string]struct{}, limit)
	for _, u := range p.snapshot() {
		if q == "" || strings.Contains(strings.ToLower(u.Username), q) || strings.Contains(strings.ToLower(u.Name), q) {
			key := keycloak.RealmUserKey(u)
			if _, duplicate := seen[key]; duplicate {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, u)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

// Resolve returns the realm user for an exact (case-insensitive) username.
func (p *Projection) Resolve(username string) (keycloak.RealmUser, bool) {
	want := strings.ToLower(strings.TrimSpace(username))
	if want == "" {
		return keycloak.RealmUser{}, false
	}
	for _, u := range p.snapshot() {
		if strings.ToLower(u.Username) == want {
			return u, true
		}
	}
	return keycloak.RealmUser{}, false
}

func (p *Projection) ResolveMany(usernames []string) []keycloak.RealmUser {
	out := make([]keycloak.RealmUser, 0, len(usernames))
	seen := make(map[string]struct{}, len(usernames))
	for _, username := range usernames {
		u, found := p.Resolve(username)
		if !found {
			continue
		}
		key := strings.ToLower(u.Username)
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, u)
	}
	return out
}

// Server adapts a Projection to the gRPC DirectoryService.
type Server struct {
	pb.UnimplementedDirectoryServiceServer
	projection *Projection
}

func NewServer(p *Projection) *Server { return &Server{projection: p} }

func (s *Server) SearchDirectory(_ context.Context, req *pb.SearchDirectoryRequest) (*pb.SearchDirectoryResponse, error) {
	users := s.projection.Search(req.GetQuery(), int(req.GetLimit()))
	resp := &pb.SearchDirectoryResponse{Users: make([]*pb.DirectoryUser, 0, len(users))}
	for _, u := range users {
		resp.Users = append(resp.Users, toProto(u))
	}
	return resp, nil
}

func (s *Server) ResolveUser(_ context.Context, req *pb.ResolveUserRequest) (*pb.ResolveUserResponse, error) {
	if req.GetUsername() == "" {
		return nil, status.Error(codes.InvalidArgument, "username is required")
	}
	u, found := s.projection.Resolve(req.GetUsername())
	if !found {
		return &pb.ResolveUserResponse{Found: false}, nil
	}
	return &pb.ResolveUserResponse{Found: true, User: toProto(u)}, nil
}

func (s *Server) ResolveUsers(_ context.Context, req *pb.ResolveUsersRequest) (*pb.ResolveUsersResponse, error) {
	if len(req.GetUsernames()) == 0 {
		return nil, status.Error(codes.InvalidArgument, "at least one username is required")
	}
	if len(req.GetUsernames()) > 100 {
		return nil, status.Error(codes.InvalidArgument, "too many usernames")
	}
	users := s.projection.ResolveMany(req.GetUsernames())
	response := &pb.ResolveUsersResponse{Users: make([]*pb.DirectoryUser, 0, len(users))}
	for _, u := range users {
		response.Users = append(response.Users, toProto(u))
	}
	return response, nil
}

func toProto(u keycloak.RealmUser) *pb.DirectoryUser {
	return &pb.DirectoryUser{Username: u.Username, Name: u.Name, Email: u.Email, Subject: u.Subject}
}
