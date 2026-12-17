package apps

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"
)

// Reconcile only exact callbacks. Newly discovered hosts remain protected while
// Keycloak converges. An expired route no longer accepts callbacks at the edge.
func (c *controller) callbacks(ctx context.Context, client *keycloak.Client, gateways []Gateway) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	last := map[string][]string{}
	refresh := map[string]time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			active := c.active(now)
			for _, g := range gateways {
				urls := callbackURLs(active, g.Name)
				if now.Before(refresh[g.Name]) && slices.Equal(last[g.Name], urls) {
					continue
				}
				if err := client.ReconcileAppRedirects(ctx, g.ClientID, g.Name, urls); err != nil {
					// Admin API errors may contain sensitive response data;
					// log the cause without the response body.
					cpotel.ServiceEvent(ctx, "callback_error", 1)
					slog.WarnContext(ctx, "Could not reconcile application redirects", "gateway", g.Name, "error", redactError(err))
					continue
				}
				last[g.Name] = urls
				refresh[g.Name] = now.Add(time.Minute)
			}
		}
	}
}

func callbackURLs(active map[string]route, name string) []string {
	urls := []string{}
	for _, r := range active {
		if r.Gateway.Name == name {
			urls = append(urls, "https://"+r.Host+"/oauth2/callback")
		}
	}
	slices.Sort(urls)
	return urls
}
