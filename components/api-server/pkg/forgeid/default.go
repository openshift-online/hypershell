package forgeid

import (
	"context"
	"sync"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
)

var (
	defaultMu       sync.Mutex
	defaultResolver Resolver
)

// Configure reads the settings from the process environment and installs the
// process resolver. The serve command calls it before it serves, so a missing
// or invalid setting fails the start and the error names the setting
// (PLAT-DATA-25).
func Configure() error {
	r, err := NewFromEnv()
	if err != nil {
		return err
	}
	SetDefault(r)
	return nil
}

// SetDefault installs r as the process resolver. Tests use it to install a
// fake.
func SetDefault(r Resolver) {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	defaultResolver = r
}

// Default returns the process resolver. It never returns nil: before
// Configure or SetDefault it reads the settings on each call, and when they are
// invalid every lookup is unavailable, so a write is rejected rather than
// stored without IDs.
func Default() Resolver { return lazyResolver{} }

type lazyResolver struct{}

func (lazyResolver) Resolve(ctx context.Context, forge, issuer string, s cisubject.Subject) (cisubject.IDs, error) {
	defaultMu.Lock()
	r := defaultResolver
	defaultMu.Unlock()
	if r == nil {
		built, err := NewFromEnv()
		if err != nil {
			return cisubject.IDs{}, &UnavailableError{Key: "subject", Detail: "the forge lookup settings are invalid"}
		}
		r = built
	}
	return r.Resolve(ctx, forge, issuer, s)
}
