package directory

import (
	"context"
	"errors"
	"testing"
)

type stubResolver struct {
	users []User
	err   error
	limit int
}

func (s *stubResolver) Search(_ context.Context, _ string, limit int) ([]User, error) {
	s.limit = limit
	return s.users, s.err
}

func (s *stubResolver) Resolve(context.Context, string) (User, bool, error) {
	return User{}, false, nil
}

func (s *stubResolver) ResolveMany(context.Context, []string) ([]User, error) {
	return nil, nil
}

// Verifies: GTW-ACC-09, PLAT-PSA-21
func TestSearchAppliesTheSharedCapAndClassifiesFailures(t *testing.T) {
	resolver := &stubResolver{}
	users, err := Search(context.Background(), resolver, "da")
	if err != nil || users == nil || len(users) != 0 {
		t.Fatalf("Search() = %#v, %v, want an empty non-nil slice", users, err)
	}
	if resolver.limit != SearchLimit {
		t.Fatalf("Search() limit = %d, want %d", resolver.limit, SearchLimit)
	}

	if _, err := Search(context.Background(), nil, "da"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Search(nil) error = %v, want ErrUnavailable", err)
	}
	if _, err := Search(context.Background(), Unconfigured{}, "da"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Search(Unconfigured) error = %v, want ErrUnavailable", err)
	}
	if _, err := Search(context.Background(), &stubResolver{err: errors.New("boom")}, "da"); !errors.Is(err, ErrSearchFailed) || errors.Is(err, ErrUnavailable) {
		t.Fatalf("Search(failing) error = %v, want ErrSearchFailed", err)
	}
}

func TestFromEnvironmentPrefersTheOverride(t *testing.T) {
	stub := &stubResolver{}
	SetOverride(stub)
	defer SetOverride(nil)
	if FromEnvironment() != Resolver(stub) {
		t.Fatal("FromEnvironment() did not return the override")
	}
	SetOverride(nil)
	t.Setenv("HYPERSHELL_SERVICE_ACCOUNT_PROVISIONER_ADDR", "")
	if _, ok := FromEnvironment().(Unconfigured); !ok {
		t.Fatal("FromEnvironment() without an address must be Unconfigured")
	}
}
