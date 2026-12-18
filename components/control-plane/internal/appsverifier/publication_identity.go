package appsverifier

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"sync"
	"time"
)

// Only the transport can supply this identity. Never take a certificate
// fingerprint or a source address from the publisher's request.
type rpcPeerKey struct{}

type publicationIdentity struct {
	leaf                [32]byte
	source              string
	controller, replica Workload
}

// One slot per configured controller DNS identity on this verifier pod.
// Successful local inspections prime it with their final live inventory
// check. Only publications may reuse the result. Renew before a lease gets
// too short for the next publication, without extending evidence on a hit.
type publicationEvidence struct {
	mu             sync.Mutex
	id             publicationIdentity
	checked, until time.Time
}

func (p *publicationEvidence) invalidate() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.checked = time.Now()
	p.until = time.Time{}
}

func (p *publicationEvidence) verify(ctx context.Context, q Resolve, resolve resolver, publication bool) (time.Time, error) {
	leaf, _ := ctx.Value(rpcPeerKey{}).(*x509.Certificate)
	start := time.Now()
	if leaf == nil || len(leaf.Raw) == 0 || start.Before(leaf.NotBefore) || !start.Before(leaf.NotAfter) {
		return time.Time{}, errDenied
	}
	key := publicationIdentity{sha256.Sum256(leaf.Raw), q.Source, q.Request.Controller, q.Request.Replica}
	p.mu.Lock()
	if publication && key == p.id && start.Add(3*time.Second).Before(p.until) {
		until := p.until
		p.mu.Unlock()
		return until, nil
	}
	p.mu.Unlock()

	_, err := resolve(ctx, q)
	until := start.Add(8 * time.Second)
	if leaf.NotAfter.Before(until) {
		until = leaf.NotAfter
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	// An overlapping older response cannot reinstate a rejected identity.
	if p.checked.After(start) {
		if err != nil || p.id != key || !time.Now().Before(p.until) {
			return time.Time{}, errDenied
		}
		return p.until, nil
	}
	p.checked = start
	if err != nil || ctx.Err() != nil || !time.Now().Before(until) {
		p.until = time.Time{}
		return time.Time{}, errDenied
	}
	p.id, p.until = key, until
	return until, nil
}
