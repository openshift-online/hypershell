package e2e

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	sdktypes "github.com/openshift-online/hypershell/components/sdk-go/types"
	"github.com/openshift-online/hypershell/tests/e2e/driver"
	"github.com/openshift-online/hypershell/tests/e2e/harness"
)

// A deleted directory user with a gateway:user grant makes the shared
// access list report workspace visibility unavailable for every subject.
// Revoke first, with a fresh deadline if the test timed out.
func (s *E2ESuite) revokeTemporaryUserAccess(t *testing.T, gatewayID, userID string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := s.admin.GatewayAccesses().Delete(ctx, gatewayID, userID); err != nil {
		t.Errorf("revoke temporary gateway access before deleting directory user (HTTP status %d)", apiStatus(err))
	}
}

// Verifies: GTW-ACC-04.02, GTW-ACC-05.03, GTW-ACC-08.01
func (s *E2ESuite) p2_5GatewayAccessManagement(t *testing.T) {
	if s.driver.Name() != "kind" || envOrDefault("E2E_OIDC_GRANT", "password") != "password" {
		t.Skip("secondary-user gateway access matrix requires the Kind password-grant environment")
	}
	s.ensurePrimaryGateway(t)
	ctx := t.Context()
	gatewayID := s.primary.ID
	access := s.admin.GatewayAccesses()

	ownerList, err := access.List(ctx, gatewayID, nil)
	s.Require().NoError(err, "owner lists gateway access")
	s.Assert().Equal(sdktypes.GatewayAccessRoleOwner, ownerList.Capabilities.CallerRole)
	s.Assert().True(ownerList.Capabilities.CanManageAccess)
	s.Assert().True(ownerList.Capabilities.CanManageOwners)

	devUsername := s.devCreds().Username
	directory, err := access.SearchDirectory(ctx, gatewayID, devUsername)
	s.Require().NoError(err, "owner searches gateway user directory")
	s.Require().True(directoryContains(directory.Items, devUsername), "directory contains developer %q", devUsername)
	runtimeUsername := "e2e-directory-" + s.runID
	s.Require().NoError(s.driver.CreateTestUser(ctx, runtimeUsername, "E2e-directory-"+s.runID+"!"), "create runtime directory user")
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.driver.DeleteTestUser(cleanupCtx, runtimeUsername); err != nil {
			t.Errorf("delete runtime directory user: %v", err)
		}
	}()
	s.Require().NoError(harness.Poll(ctx, time.Second, 30*time.Second, func(ctx context.Context) (bool, error) {
		users, err := access.SearchDirectory(ctx, gatewayID, runtimeUsername)
		return err == nil && directoryContains(users.Items, runtimeUsername), nil
	}), "gateway directory picks up a user created after the suite started")

	devGrant, err := access.Create(ctx, gatewayID, &sdktypes.GatewayAccessGrantRequest{
		Username: devUsername,
		Role:     sdktypes.GatewayAccessRoleUser,
	})
	s.Require().NoError(err, "owner grants developer gateway user access")
	s.Require().NotEmpty(devGrant.UserID)
	runtimeGrant, err := access.Create(ctx, gatewayID, &sdktypes.GatewayAccessGrantRequest{
		Username: runtimeUsername,
		Role:     sdktypes.GatewayAccessRoleUser,
	})
	s.Require().NoError(err, "owner grants runtime user gateway user access")
	s.Require().NotEmpty(runtimeGrant.UserID)
	// Registered after DeleteTestUser so this runs first, even on FailNow.
	defer s.revokeTemporaryUserAccess(t, gatewayID, runtimeGrant.UserID)

	devAPI := s.apiClientForCreds(t, s.devCreds())
	devList, err := devAPI.GatewayAccesses().List(ctx, gatewayID, nil)
	s.Require().NoError(err, "gateway user lists access")
	s.Assert().Equal(sdktypes.GatewayAccessRoleUser, devList.Capabilities.CallerRole)
	s.Assert().False(devList.Capabilities.CanManageAccess)
	status, body, err := devAPI.RawJSON(ctx, http.MethodPost, "/gateways/"+gatewayID+"/access", sdktypes.GatewayAccessGrantRequest{
		Username: s.platformAdminCreds().Username,
		Role:     sdktypes.GatewayAccessRoleUser,
	})
	s.Require().NoError(err, "gateway user access grant request")
	s.Assert().Equalf(http.StatusForbidden, status, "gateway user cannot grant access (body: %s)", string(body))

	// A user grant answers before the gateway adds the member; the developer
	// uses the default workspace only once its membership is ready.
	s.waitDefaultWorkspaceReady(t, gatewayID, devGrant.UserID)
	s.exerciseDeveloperSandbox(t)

	updated, err := access.Update(ctx, gatewayID, devGrant.UserID,
		&sdktypes.GatewayAccessChangeRoleRequest{Role: sdktypes.GatewayAccessRoleAdmin})
	s.Require().NoError(err, "owner promotes developer to gateway admin")
	s.Assert().Equal(sdktypes.GatewayAccessRoleAdmin, updated.Role)

	devList, err = devAPI.GatewayAccesses().List(ctx, gatewayID, nil)
	s.Require().NoError(err, "gateway admin lists access")
	s.Assert().Equal(sdktypes.GatewayAccessRoleAdmin, devList.Capabilities.CallerRole)
	s.Assert().True(devList.Capabilities.CanManageAccess)
	s.Assert().False(devList.Capabilities.CanManageOwners)

	status, body, err = devAPI.RawJSON(ctx, http.MethodPatch,
		fmt.Sprintf("/gateways/%s/access/%s", gatewayID, runtimeGrant.UserID),
		sdktypes.GatewayAccessChangeRoleRequest{Role: sdktypes.GatewayAccessRoleOwner})
	s.Require().NoError(err, "gateway admin owner-escalation request")
	s.Assert().Equalf(http.StatusForbidden, status, "gateway admin cannot grant owner (body: %s)", string(body))

	updated, err = devAPI.GatewayAccesses().Update(ctx, gatewayID, runtimeGrant.UserID,
		&sdktypes.GatewayAccessChangeRoleRequest{Role: sdktypes.GatewayAccessRoleAdmin})
	s.Require().NoError(err, "gateway admin promotes user to admin")
	s.Assert().Equal(sdktypes.GatewayAccessRoleAdmin, updated.Role)
	_, err = devAPI.GatewayAccesses().Update(ctx, gatewayID, runtimeGrant.UserID,
		&sdktypes.GatewayAccessChangeRoleRequest{Role: sdktypes.GatewayAccessRoleUser})
	s.Require().NoError(err, "gateway admin restores user role")

	updated, err = access.Update(ctx, gatewayID, runtimeGrant.UserID,
		&sdktypes.GatewayAccessChangeRoleRequest{Role: sdktypes.GatewayAccessRoleOwner})
	s.Require().NoError(err, "owner grants another owner")
	s.Assert().Equal(sdktypes.GatewayAccessRoleOwner, updated.Role)
	_, err = access.Update(ctx, gatewayID, runtimeGrant.UserID,
		&sdktypes.GatewayAccessChangeRoleRequest{Role: sdktypes.GatewayAccessRoleUser})
	s.Require().NoError(err, "owner restores runtime user role")

	_, err = access.Delete(ctx, gatewayID, devGrant.UserID)
	s.Require().NoError(err, "owner revokes developer access")
	finalList, err := access.List(ctx, gatewayID, nil)
	s.Require().NoError(err, "list access after revoke")
	s.Assert().False(accessListContains(finalList.Items, devUsername), "revoked developer absent from access list")

	// The primary belongs to the suite owner. Use the separate platform
	// administrator on that running gateway after removing the owner's grant
	// to the developer. This exercises both operations without provisioning
	// another gateway solely for an access check.
	s.Assert().False(accessListContains(finalList.Items, s.platformAdminCreds().Username), "platform admin has no gateway binding")
	s.Require().NoError(s.driver.AssignRealmRole(ctx, s.platformAdminCreds().Username, "platform:admin"), "grant platform:admin")
	platformAPI := s.apiClientForCreds(t, s.platformAdminCreds())
	platformGrant, err := platformAPI.GatewayAccesses().Create(ctx, gatewayID, &sdktypes.GatewayAccessGrantRequest{
		Username: devUsername,
		Role:     sdktypes.GatewayAccessRoleUser,
	})
	s.Require().NoError(err, "platform admin grants access on a gateway it does not own")
	_, err = platformAPI.GatewayAccesses().Delete(ctx, gatewayID, platformGrant.UserID)
	s.Require().NoError(err, "platform admin revokes access on a gateway it does not own")
	finalList, err = access.List(ctx, gatewayID, nil)
	s.Require().NoError(err, "list access after platform admin revoke")
	s.Assert().False(accessListContains(finalList.Items, devUsername), "developer absent after platform admin revoke")
}

// Verifies: E2E-CORE-15.01, GTW-BOOT-03.01, OSG-KCLK-05.03
func (s *E2ESuite) exerciseDeveloperSandbox(t *testing.T) {
	ctx := t.Context()
	clientID := s.primary.ClientID
	tok, err := s.driver.AcquireGatewayTokenWithRole(ctx, s.devCreds(), clientID, "openshell-user")
	s.Require().NoError(err, "developer gateway token carries openshell-user")

	endpoint, err := s.driver.DiscoverGatewayEndpoint(ctx, s.primary)
	s.Require().NoError(err, "discover primary endpoint for developer")
	developerLocal := cliLocalName(s.primary.Namespace) + "-developer"
	s.registerGatewayCLI(t, cliGatewayMetadata{
		Name:            developerLocal,
		GatewayEndpoint: endpoint,
		IsRemote:        true,
		AuthMode:        "oidc",
		OIDCIssuer:      envOrDefault("E2E_OIDC_ISSUER", "https://keycloak.hypershell.localhost/realms/hypershell"),
		OIDCClientID:    clientID,
		GatewayInsecure: gatewayTLSInsecure(s.driver.Name()),
	}, tok.AccessToken)

	name := fmt.Sprintf("dev-%06d", time.Now().UnixNano()%1000000)
	sandboxTimeout := durationSecondsEnv("E2E_SANDBOX_TIMEOUT", 120*time.Second)
	createOut := s.createSandboxUntilAccepted(t, developerLocal, name, sandboxTimeout)
	s.Require().NoError(s.waitPodRunning(ctx, sandboxPodNamespace(s.primaryWorkspaceMode, s.primary.Namespace, "default"), sandboxPodName(s.primaryWorkspaceMode, "default", name),
		sandboxTimeout), "developer may create sandbox as workspace user (last create output: %s)", createOut)
	s.deleteSandboxAndWaitForCount(t, developerLocal, name, s.primary.ID, 0)
}

// readyGateway rejects create and role changes before any writes while the
// gateway is unhealthy. Retry only that precise conflict. A transport failure
// may have committed, and a degraded response already accepted the change.
func provisionWhenHealthy[T any](ctx context.Context, call func(context.Context) (*T, error)) (*T, error) {
	var result *T
	err := harness.Poll(ctx, 2*time.Second, 90*time.Second, func(ctx context.Context) (bool, error) {
		v, err := call(ctx)
		if isGatewayStatusNotReady(err) {
			return false, nil
		}
		result = v
		return true, err
	})
	return result, err
}

// Verifies: GTW-BOOT-04.01, OSG-SACC-04.01, OSG-SACC-18.01, OSG-SACC-18.02, OSG-SACC-18.03
func (s *E2ESuite) p2_6GatewayServiceAccounts(t *testing.T) {
	s.ensurePrimaryGateway(t)
	ctx := t.Context()
	expires := time.Now().UTC().Add(2 * time.Hour)
	created, createErr := provisionWhenHealthy(ctx, func(ctx context.Context) (*sdktypes.OpenShellGatewayServiceAccountCreateResponse, error) {
		return s.admin.OpenShellGatewayServiceAccounts().Create(ctx, s.primary.ID,
			&sdktypes.OpenShellGatewayServiceAccountCreateRequest{
				Name:           "e2e-service-account-" + s.runID,
				Role:           sdktypes.OpenShellGatewayServiceAccountRoleOpenshellAdmin,
				CredentialType: "client_secret",
				ExpiresAt:      &expires,
			})
	})
	s.Require().NoError(createErr, "create gateway service account")
	s.Require().Equal(s.primary.ID, created.GatewayID)
	s.Require().Equal(sdktypes.OpenShellGatewayServiceAccountStatusReady, created.Status)
	s.Require().NotEmpty(created.Subject)
	s.Require().NotEmpty(created.Credential.ClientSecret)
	s.Require().Equal("client_credentials", created.Credential.GrantType)
	s.Require().Equal(s.primary.ClientID, created.Credential.Audience)
	s.Require().Equal(created.ClientID, created.Credential.ClientID)
	s.Require().Equal(strings.TrimSuffix(envOrDefault("E2E_OIDC_ISSUER", "https://keycloak.hypershell.localhost/realms/hypershell"), "/"), created.Credential.Issuer)
	s.Require().Equal(created.Credential.Issuer+"/protocol/openid-connect/token", created.Credential.TokenEndpoint)

	s.Run("default-workspace-bootstrap", func() {
		s.exerciseDefaultWorkspaceServiceAccount(s.T())
	})

	for attempt := range 2 {
		token, status, tokenErr := requestClientCredentialsToken(ctx, created.Credential)
		s.Require().NoError(tokenErr, "mint gateway service-account token %d", attempt+1)
		s.Require().Equal(http.StatusOK, status)
		claims, decodeErr := decodeJWTClaims(token)
		s.Require().NoError(decodeErr, "decode gateway service-account token")
		s.Require().NoError(validateGatewayServiceAccountClaims(claims, created), "gateway service-account token claims")
	}

	// In-place role update: the account becomes openshell-user without replacing
	// its client credentials. The token minted before the change keeps the prior
	// role until it expires; the next grant carries the new role only.
	preUpdateToken, status, tokenErr := requestClientCredentialsToken(ctx, created.Credential)
	s.Require().NoError(tokenErr, "mint token before the role update")
	s.Require().Equal(http.StatusOK, status)
	description := "e2e role-update " + s.runID
	updated, err := provisionWhenHealthy(ctx, func(ctx context.Context) (*sdktypes.OpenShellGatewayServiceAccountListItem, error) {
		return s.admin.OpenShellGatewayServiceAccounts().UpdateRole(ctx, s.primary.ID, created.ID,
			&sdktypes.OpenShellGatewayServiceAccountRoleUpdateRequest{
				Role:        sdktypes.OpenShellGatewayServiceAccountRoleOpenshellUser,
				Description: &description,
			})
	})
	s.Require().NoError(err, "update gateway service-account role in place")
	s.Require().Equal(sdktypes.OpenShellGatewayServiceAccountRoleOpenshellUser, updated.Role)
	// UpdateRole also accepts a pending Keycloak projection (HTTP 202).
	// Wait for the reconciler without replaying the role change. Keep the
	// token checks below as independent proof of the effective permissions.
	statusAfterUpdate := updated.Status
	if statusAfterUpdate == sdktypes.OpenShellGatewayServiceAccountStatusDegraded {
		s.Require().NoError(harness.Poll(ctx, 3*time.Second, 90*time.Second, func(ctx context.Context) (bool, error) {
			current, err := s.admin.OpenShellGatewayServiceAccounts().Get(ctx, s.primary.ID, created.ID)
			if err != nil {
				return false, fmt.Errorf("read updated service account: %w", err)
			}
			if current.Role != updated.Role {
				return false, fmt.Errorf("service account role changed to %q during reconciliation", current.Role)
			}
			statusAfterUpdate = current.Status
			return statusAfterUpdate != sdktypes.OpenShellGatewayServiceAccountStatusDegraded, nil
		}), "Keycloak converges after the role update")
	}
	s.Require().Equal(sdktypes.OpenShellGatewayServiceAccountStatusReady, statusAfterUpdate)
	s.Require().Equal(description, *updated.Description)

	postUpdateToken, status, tokenErr := requestClientCredentialsToken(ctx, created.Credential)
	s.Require().NoError(tokenErr, "mint token after the role update")
	s.Require().Equal(http.StatusOK, status)
	postClaims, decodeErr := decodeJWTClaims(postUpdateToken)
	s.Require().NoError(decodeErr, "decode post-update gateway service-account token")
	s.Require().Equal(created.Credential.Issuer, postClaims["iss"], "issuer unchanged by the role update")
	s.Require().Equal(created.Subject, postClaims["sub"], "subject unchanged by the role update")
	s.Require().Equal([]string{created.Credential.Audience}, jwtAudiences(postClaims), "audience unchanged by the role update")
	s.Require().Equal(map[string]bool{"openshell-user": true}, jwtHypershellRoles(postClaims),
		"post-update token carries only openshell-user")

	preClaims, decodeErr := decodeJWTClaims(preUpdateToken)
	s.Require().NoError(decodeErr, "decode pre-update gateway service-account token")
	s.Require().Equal(map[string]bool{"openshell-admin": true, "openshell-user": true}, jwtHypershellRoles(preClaims),
		"token issued before the role update keeps the prior roles until it expires")

	// The requested role is capped at the account creator's current gateway
	// binding, not the actor's: an owner cannot raise a viewer-created account to
	// openshell-admin, and the viewer cannot request it either. It needs a second
	// principal, so it runs only in the Kind password-grant environment, the same
	// condition P2.5 uses for its secondary-user matrix.
	s.Run("creator-cap", func() {
		// s.Run swaps the suite's testing.T to this subtest, so skips and
		// cleanup errors must target s.T(); calling Skipf on the captured
		// outer t would FailNow the parent step (panic(nil)/Goexit).
		subt := s.T()
		if s.driver.Name() != "kind" || envOrDefault("E2E_OIDC_GRANT", "password") != "password" {
			subt.Skipf("creator-cap check requires the Kind password-grant environment (driver %s, grant %s)", s.driver.Name(), envOrDefault("E2E_OIDC_GRANT", "password"))
		}
		viewerUsername := "e2e-sa-cap-" + s.runID
		viewerPassword := "E2e-sa-cap-" + s.runID + "!"
		s.Require().NoError(s.driver.CreateTestUser(ctx, viewerUsername, viewerPassword), "create viewer user for the creator-cap check")
		defer func() {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := s.driver.DeleteTestUser(cleanupCtx, viewerUsername); err != nil {
				subt.Errorf("delete viewer user: %v", err)
			}
		}()
		// The API server only recognizes callers whose token carries the base
		// hypershell-users role, which the seeded identities get from the realm
		// setup and a runtime-created Keycloak user does not. Grant exactly that:
		// the check needs API access plus a gateway binding, not gateway:creator.
		// (Authentication itself is a separate trap: see the profile fields in
		// createKeycloakTestUser.)
		s.Require().NoError(s.driver.AssignRealmRole(ctx, viewerUsername, "hypershell-users"), "grant the viewer user hypershell-users")
		// A grant requires the user to be resolvable in the identity directory, which
		// lags Keycloak user creation; wait for it the same way P2.5 does before
		// granting access to a runtime-created user.
		s.Require().NoError(harness.Poll(ctx, time.Second, 30*time.Second, func(ctx context.Context) (bool, error) {
			users, err := s.admin.GatewayAccesses().SearchDirectory(ctx, s.primary.ID, viewerUsername)
			return err == nil && directoryContains(users.Items, viewerUsername), nil
		}), "gateway directory picks up the runtime viewer user")
		grant, err := s.admin.GatewayAccesses().Create(ctx, s.primary.ID, &sdktypes.GatewayAccessGrantRequest{
			Username: viewerUsername,
			Role:     sdktypes.GatewayAccessRoleUser,
		})
		s.Require().NoError(err, "owner grants the viewer user access")
		defer s.revokeTemporaryUserAccess(subt, s.primary.ID, grant.UserID)

		viewerAPI := s.apiClientForCreds(subt, driver.Credentials{Username: viewerUsername, Password: viewerPassword})
		viewerAccount, err := provisionWhenHealthy(ctx, func(ctx context.Context) (*sdktypes.OpenShellGatewayServiceAccountCreateResponse, error) {
			return viewerAPI.OpenShellGatewayServiceAccounts().Create(ctx, s.primary.ID,
				&sdktypes.OpenShellGatewayServiceAccountCreateRequest{
					Name:           "e2e-sa-cap-" + s.runID,
					Role:           sdktypes.OpenShellGatewayServiceAccountRoleOpenshellUser,
					CredentialType: "client_secret",
					ExpiresAt:      &expires,
				})
		})
		s.Require().NoError(err, "viewer creates an openshell-user service account")
		s.Require().Equal(sdktypes.OpenShellGatewayServiceAccountRoleOpenshellUser, viewerAccount.Role)
		defer func() {
			_, _ = s.admin.OpenShellGatewayServiceAccounts().Delete(ctx, s.primary.ID, viewerAccount.ID)
		}()

		rolePath := fmt.Sprintf("/gateways/%s/service_accounts/%s/role", s.primary.ID, viewerAccount.ID)
		capStatus, capBody, err := viewerAPI.RawJSON(ctx, http.MethodPost, rolePath,
			sdktypes.OpenShellGatewayServiceAccountRoleUpdateRequest{Role: sdktypes.OpenShellGatewayServiceAccountRoleOpenshellAdmin})
		s.Require().NoError(err, "viewer role-update request")
		s.Assert().Equalf(http.StatusForbidden, capStatus, "viewer cannot raise its own service account above the creator ceiling (body: %s)", string(capBody))

		capStatus, capBody, err = s.admin.RawJSON(ctx, http.MethodPost, rolePath,
			sdktypes.OpenShellGatewayServiceAccountRoleUpdateRequest{Role: sdktypes.OpenShellGatewayServiceAccountRoleOpenshellAdmin})
		s.Require().NoError(err, "owner role-update request on a viewer-created account")
		s.Assert().Equalf(http.StatusForbidden, capStatus, "owner cannot raise a viewer-created service account above its creator's ceiling (body: %s)", string(capBody))
	})

	_, err = s.admin.OpenShellGatewayServiceAccounts().Revoke(ctx, s.primary.ID, created.ID)
	s.Require().NoError(err, "revoke gateway service account")
	s.Require().NoError(harness.Poll(ctx, 2*time.Second, 90*time.Second, func(ctx context.Context) (bool, error) {
		_, status, err := requestClientCredentialsToken(ctx, created.Credential)
		return err == nil && (status == http.StatusBadRequest || status == http.StatusUnauthorized), nil
	}), "revoked gateway service account still issues tokens")

	_, err = s.admin.OpenShellGatewayServiceAccounts().Delete(ctx, s.primary.ID, created.ID)
	s.Require().NoError(err, "delete gateway service account")
	s.Require().NoError(harness.Poll(ctx, 2*time.Second, 90*time.Second, func(ctx context.Context) (bool, error) {
		status, _, err := s.admin.RawJSON(ctx, http.MethodGet,
			fmt.Sprintf("/gateways/%s/service_accounts/%s", s.primary.ID, created.ID), nil)
		return err == nil && status == http.StatusNotFound, nil
	}), "gateway service account was not deleted")
}

func (s *E2ESuite) exerciseDefaultWorkspaceServiceAccount(t *testing.T) {
	ctx := t.Context()
	expires := time.Now().UTC().Add(2 * time.Hour)
	created, err := provisionWhenHealthy(ctx, func(ctx context.Context) (*sdktypes.OpenShellGatewayServiceAccountCreateResponse, error) {
		return s.admin.OpenShellGatewayServiceAccounts().Create(ctx, s.primary.ID,
			&sdktypes.OpenShellGatewayServiceAccountCreateRequest{
				Name:           "e2e-default-workspace-" + s.runID,
				Role:           sdktypes.OpenShellGatewayServiceAccountRoleOpenshellUser,
				CredentialType: "client_secret",
				ExpiresAt:      &expires,
			})
	})
	s.Require().NoError(err, "create an openshell-user gateway service account")
	s.Require().Equal(sdktypes.OpenShellGatewayServiceAccountRoleOpenshellUser, created.Role)
	s.Require().Equal(sdktypes.OpenShellGatewayServiceAccountStatusReady, created.Status)
	s.Require().NotEmpty(created.Subject)
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = s.admin.OpenShellGatewayServiceAccounts().Delete(cleanupCtx, s.primary.ID, created.ID)
	}()
	// Creation commits the account and answers at once; the default
	// workspace membership converges in the background.
	s.Require().NotNil(created.DefaultWorkspace, "an openshell-user service account reports default_workspace")
	s.Require().Contains([]string{"pending", "ready"}, created.DefaultWorkspace.Status,
		"creation answers before the membership is attempted")
	s.waitServiceAccountDefaultWorkspaceReady(t, s.primary.ID, created.ID)

	token, status, tokenErr := requestClientCredentialsToken(ctx, created.Credential)
	s.Require().NoError(tokenErr, "mint default-workspace service-account token")
	s.Require().Equal(http.StatusOK, status)

	endpoint, err := s.driver.DiscoverGatewayEndpoint(ctx, s.primary)
	s.Require().NoError(err, "discover primary endpoint for service account")
	local := cliLocalName(s.primary.Namespace) + "-default-workspace-sa"
	s.registerGatewayCLI(t, cliGatewayMetadata{
		Name:            local,
		GatewayEndpoint: endpoint,
		IsRemote:        true,
		AuthMode:        "oidc",
		OIDCIssuer:      envOrDefault("E2E_OIDC_ISSUER", "https://keycloak.hypershell.localhost/realms/hypershell"),
		OIDCClientID:    s.primary.ClientID,
		GatewayInsecure: gatewayTLSInsecure(s.driver.Name()),
	}, token)

	name := fmt.Sprintf("sa-workspace-%06d", time.Now().UnixNano()%1000000)
	sandboxTimeout := durationSecondsEnv("E2E_SANDBOX_TIMEOUT", 120*time.Second)
	createOut := s.createSandboxUntilAccepted(t, local, name, sandboxTimeout)
	s.Require().NoError(s.waitPodRunning(ctx,
		sandboxPodNamespace(s.primaryWorkspaceMode, s.primary.Namespace, "default"),
		sandboxPodName(s.primaryWorkspaceMode, "default", name),
		sandboxTimeout),
		"openshell-user service account may create a sandbox in the default workspace (last create output: %s)", createOut)
	s.deleteSandboxAndWaitForCount(t, local, name, s.primary.ID, 0)
}

func directoryContains(items []sdktypes.GatewayDirectoryUser, username string) bool {
	for _, item := range items {
		if item.Username == username {
			return true
		}
	}
	return false
}

// waitDefaultWorkspaceReady waits until the access list shows the reserved
// default workspace membership of userID on gatewayID as ready. A grant
// answers with the membership pending, and a background worker adds the
// member; a failed attempt is retried, so the wait reports the last state when
// it times out.
//
// Verifies: GTW-ACC-19.03
func (s *E2ESuite) waitDefaultWorkspaceReady(t *testing.T, gatewayID, userID string) {
	t.Helper()
	ctx := t.Context()
	last := "not listed"
	err := harness.Poll(ctx, 2*time.Second, durationSecondsEnv("E2E_ROLE_GRANT_TIMEOUT", 120*time.Second), func(ctx context.Context) (bool, error) {
		list, err := s.admin.GatewayAccesses().List(ctx, gatewayID, nil)
		if err != nil {
			last = err.Error()
			return false, nil
		}
		for _, item := range list.Items {
			if item.UserID != userID {
				continue
			}
			if item.DefaultWorkspace == nil {
				last = "no default_workspace state"
				return false, nil
			}
			last = item.DefaultWorkspace.Status
			if item.DefaultWorkspace.Reason != "" {
				last += " (" + item.DefaultWorkspace.Reason + ": " + item.DefaultWorkspace.Message + ")"
			}
			return item.DefaultWorkspace.Status == "ready", nil
		}
		last = "not listed"
		return false, nil
	})
	s.Require().NoErrorf(err, "default_workspace of user %s on gateway %s becomes ready (last: %s)", userID, gatewayID, last)
}

// waitServiceAccountDefaultWorkspaceReady waits until the gateway service
// account accountID reports its default workspace membership as ready.
// Creation answers with the membership pending, and a background worker adds
// the account; a failed attempt is retried, so the wait reports the last state
// when it times out.
//
// Verifies: GTW-BOOT-04.01, GTW-BOOT-04.05
func (s *E2ESuite) waitServiceAccountDefaultWorkspaceReady(t *testing.T, gatewayID, accountID string) {
	t.Helper()
	ctx := t.Context()
	last := "not read"
	err := harness.Poll(ctx, 2*time.Second, durationSecondsEnv("E2E_ROLE_GRANT_TIMEOUT", 120*time.Second), func(ctx context.Context) (bool, error) {
		account, err := s.admin.OpenShellGatewayServiceAccounts().Get(ctx, gatewayID, accountID)
		if err != nil {
			last = err.Error()
			return false, nil
		}
		if account.DefaultWorkspace == nil {
			last = "no default_workspace state"
			return false, nil
		}
		last = account.DefaultWorkspace.Status
		if account.DefaultWorkspace.Reason != "" {
			last += " (" + account.DefaultWorkspace.Reason + ": " + account.DefaultWorkspace.Message + ")"
		}
		return account.DefaultWorkspace.Status == "ready", nil
	})
	s.Require().NoErrorf(err, "default_workspace of service account %s on gateway %s becomes ready (last: %s)", accountID, gatewayID, last)
}

func accessListContains(items []sdktypes.GatewayAccessListItem, username string) bool {
	for _, item := range items {
		if item.Username == username {
			return true
		}
	}
	return false
}

func requestClientCredentialsToken(ctx context.Context, credential sdktypes.OpenShellGatewayServiceAccountCredential) (string, int, error) {
	result, err := postClientCredentials(ctx, http.DefaultClient, credential)
	return result.AccessToken, result.Status, err
}

// jwtAudiences returns the token's aud claim as a normalized string slice.
func jwtAudiences(claims map[string]any) []string {
	var audiences []string
	switch value := claims["aud"].(type) {
	case string:
		audiences = []string{value}
	case []any:
		for _, item := range value {
			if audience, ok := item.(string); ok {
				audiences = append(audiences, audience)
			}
		}
	}
	return audiences
}

// jwtHypershellRoles returns the hypershell.roles claim as a set.
func jwtHypershellRoles(claims map[string]any) map[string]bool {
	hypershell, _ := claims["hypershell"].(map[string]any)
	rolesValue, _ := hypershell["roles"].([]any)
	roles := map[string]bool{}
	for _, value := range rolesValue {
		if role, ok := value.(string); ok {
			roles[role] = true
		}
	}
	return roles
}

// tokenEndpointResult is the outcome of one client-credentials request. A refusal
// from the token endpoint is a result, not an error: Status and OAuthError (the
// OAuth "error" code, never the request) say why. An error is returned only for
// transport failures and unreadable successful responses.
type tokenEndpointResult struct {
	Status      int
	AccessToken string
	OAuthError  string
}

// postClientCredentials posts the gateway service-account client_credentials
// grant to credential.TokenEndpoint using client.
func postClientCredentials(ctx context.Context, client *http.Client, credential sdktypes.OpenShellGatewayServiceAccountCredential) (tokenEndpointResult, error) {
	form := url.Values{
		"grant_type":    {credential.GrantType},
		"client_id":     {credential.ClientID},
		"client_secret": {credential.ClientSecret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, credential.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return tokenEndpointResult{}, fmt.Errorf("build gateway service-account token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return tokenEndpointResult{}, fmt.Errorf("gateway service-account token request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return tokenEndpointResult{Status: resp.StatusCode}, fmt.Errorf("read gateway service-account token response: %w", err)
	}
	result := tokenEndpointResult{Status: resp.StatusCode}
	if resp.StatusCode != http.StatusOK {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &failure) // best effort: a refusal need not carry JSON
		result.OAuthError = failure.Error
		return result, nil
	}
	var response struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return result, fmt.Errorf("decode gateway service-account token response: %w", err)
	}
	if response.AccessToken == "" {
		return result, fmt.Errorf("token response has no access_token")
	}
	result.AccessToken = response.AccessToken
	return result, nil
}

func decodeJWTClaims(token string) (map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return nil, fmt.Errorf("token is not a JWT")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("decode JWT payload: %w", err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, fmt.Errorf("parse JWT claims: %w", err)
	}
	return claims, nil
}

func validateGatewayServiceAccountClaims(claims map[string]any, account *sdktypes.OpenShellGatewayServiceAccountCreateResponse) error {
	if claims["iss"] != account.Credential.Issuer || claims["sub"] != account.Subject {
		return fmt.Errorf("issuer or subject does not match the created service account")
	}
	var audiences []string
	switch value := claims["aud"].(type) {
	case string:
		audiences = []string{value}
	case []any:
		for _, item := range value {
			if audience, ok := item.(string); ok {
				audiences = append(audiences, audience)
			}
		}
	}
	if len(audiences) != 1 || audiences[0] != account.Credential.Audience {
		return fmt.Errorf("audience %v does not match %q", audiences, account.Credential.Audience)
	}
	hypershell, _ := claims["hypershell"].(map[string]any)
	rolesValue, _ := hypershell["roles"].([]any)
	roles := map[string]bool{}
	for _, value := range rolesValue {
		if role, ok := value.(string); ok {
			roles[role] = true
		}
	}
	if len(roles) != 2 || !roles["openshell-admin"] || !roles["openshell-user"] {
		return fmt.Errorf("roles %v do not contain exactly openshell-admin and openshell-user", roles)
	}
	expiresAt, ok := claims["exp"].(float64)
	if !ok || expiresAt <= float64(time.Now().Unix()+30) || expiresAt > float64(time.Now().Unix()+330) {
		return fmt.Errorf("token expiration %v is outside the expected lifetime", claims["exp"])
	}
	return nil
}
