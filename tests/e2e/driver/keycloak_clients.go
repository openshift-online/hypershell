package driver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

func (d *kindDriver) KeycloakClientExists(ctx context.Context, clientID string) (bool, error) {
	adminToken, err := d.kcAdminToken(ctx)
	if err != nil {
		return false, err
	}
	return keycloakClientExists(ctx, d.httpClient, d.kcAdminBase(), adminToken, clientID)
}

func (d *openshiftDriver) KeycloakClientExists(ctx context.Context, clientID string) (bool, error) {
	adminToken, err := d.kcAdminToken(ctx)
	if err != nil {
		return false, err
	}
	return keycloakClientExists(ctx, d.httpClient, d.kcAdminBase(), adminToken, clientID)
}

// keycloakClientExists looks the client up by its exact client ID: the admin
// API's clientId query matches a substring unless search=false.
func keycloakClientExists(ctx context.Context, client *http.Client, adminBase, adminToken, clientID string) (bool, error) {
	status, body, err := kcDoJSON(ctx, client, http.MethodGet,
		adminBase+"/clients?search=false&clientId="+url.QueryEscape(clientID), adminToken, nil)
	if err != nil {
		return false, err
	}
	if status != http.StatusOK {
		return false, fmt.Errorf("look up Keycloak client %q: status %d", clientID, status)
	}
	var clients []struct {
		ClientID string `json:"clientId"`
	}
	if err := json.Unmarshal(body, &clients); err != nil {
		return false, fmt.Errorf("parse Keycloak clients: %w", err)
	}
	for _, c := range clients {
		if c.ClientID == clientID {
			return true, nil
		}
	}
	return false, nil
}
