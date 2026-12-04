package serviceAccounts

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v4"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/auth"
)

// Verifies: PLAT-PSA-11.02
func TestCreateRefusesPlatformServiceAccountCaller(t *testing.T) {
	// A nil service proves the refusal comes before any work.
	handler := NewHandler(nil)
	token := &jwt.Token{Claims: jwt.MapClaims{"username": "service-account-hs-psa-abc"}}
	request := httptest.NewRequest(http.MethodPost, "/gateways/gateway-id/service_accounts", strings.NewReader(`{"name":"x"}`))
	request = request.WithContext(context.WithValue(request.Context(), auth.ContextAuthKey, token))
	recorder := httptest.NewRecorder()

	handler.Create(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body = %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "service_account_cannot_create_service_accounts") {
		t.Fatalf("body = %s, want the refusal code", recorder.Body.String())
	}
}
