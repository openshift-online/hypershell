package serviceaccountkeycloak

import (
	"errors"
	"fmt"
	"testing"
)

// A provision writes the configured access token lifespan on the new client.
// Verifies: PLAT-PSA-29.28
func TestConvergeImportedClientCreatesTheConfiguredAccessTokenLifespan(t *testing.T) {
	for _, lifespan := range []int{0, 1, 170, 180} {
		t.Run(fmt.Sprint(lifespan), func(t *testing.T) {
			f := newImportedKeycloak(t)
			spec := f.spec()
			spec.AccessTokenLifespanSeconds = lifespan
			if _, err := f.client().ConvergeImportedClient(t.Context(), spec); err != nil {
				t.Fatalf("ConvergeImportedClient() error = %v", err)
			}
			want := fmt.Sprint(lifespan)
			if lifespan == 0 {
				want = "175"
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			assertImportedClientConfigurationWithLifespan(t, f, f.clientByClientID(importedTestClientID), true, want)
		})
	}
}

// A pass converges a client whose access token lifespan is another value, keeps
// every other value, and a second pass makes no write.
// Verifies: PLAT-PSA-29.29
func TestConvergeImportedClientPassConvergesTheAccessTokenLifespan(t *testing.T) {
	f := newImportedKeycloak(t)
	client := f.client()
	spec := f.spec()
	if _, err := client.ConvergeImportedClient(t.Context(), spec); err != nil {
		t.Fatalf("first ConvergeImportedClient() error = %v", err)
	}
	f.mu.Lock()
	created := f.clientByClientID(importedTestClientID)
	uuid := created.rep.ID
	// The value of a client that an earlier release wrote.
	created.rep.Attributes[accessTokenLifespanAttribute] = "180"
	f.mu.Unlock()
	f.resetWrites()

	spec.AccessTokenLifespanSeconds = 170
	result, err := client.ConvergeImportedClient(t.Context(), spec)
	if err != nil {
		t.Fatalf("pass ConvergeImportedClient() error = %v", err)
	}
	if result.Created || !result.Changed || result.ClientUUID != uuid {
		t.Errorf("pass result = %#v", result)
	}
	if writes := f.writeLog(); len(writes) == 0 {
		t.Error("pass made no write")
	}
	f.mu.Lock()
	assertImportedClientConfigurationWithLifespan(t, f, f.clientByClientID(importedTestClientID), true, "170")
	f.mu.Unlock()

	f.resetWrites()
	result, err = client.ConvergeImportedClient(t.Context(), spec)
	if err != nil {
		t.Fatalf("second ConvergeImportedClient() error = %v", err)
	}
	if result.Changed || result.Created {
		t.Errorf("second result = %#v, want no change", result)
	}
	if writes := f.writeLog(); len(writes) != 0 {
		t.Errorf("second pass wrote %v", writes)
	}
}

// A lifespan outside 1 to 180 is refused before any Keycloak request.
func TestConvergeImportedClientRefusesAnAccessTokenLifespanOutOfRange(t *testing.T) {
	for _, lifespan := range []int{-5, -1, 181, 3600} {
		t.Run(fmt.Sprint(lifespan), func(t *testing.T) {
			f := newImportedKeycloak(t)
			spec := f.spec()
			spec.AccessTokenLifespanSeconds = lifespan
			_, err := f.client().ConvergeImportedClient(t.Context(), spec)
			if !errors.Is(err, ErrInvalidPlatformSpec) || errors.Is(err, ErrImportedClientWrite) {
				t.Fatalf("ConvergeImportedClient() error = %v, want ErrInvalidPlatformSpec before any write", err)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.requests) != 0 {
				t.Errorf("refused spec made Keycloak requests %v", f.requests)
			}
			if f.clientByClientID(importedTestClientID) != nil {
				t.Error("refused spec created a client")
			}
		})
	}
}
