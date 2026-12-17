package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/openshift-online/hypershell/components/cli/pkg/arguments"
	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/serviceaccount"
	"github.com/spf13/cobra"
)

type service struct {
	ID        string `json:"id"`
	GatewayID string `json:"gateway_id"`
	Gateway   string `json:"gateway"`
	Host      string `json:"host"`
	Workspace string `json:"workspace"`
	Sandbox   string `json:"sandbox"`
	Name      string `json:"name"`
	Protocol  string `json:"protocol"`
	Access    string `json:"access"`
	Version   string `json:"version"`
	Applied   bool   `json:"applied"`
	// LegacyURL is the gateway-mediated URL a legacy gateway serves for the
	// service until its cutover (OSG-SVXT-02).
	LegacyURL string `json:"legacy_url,omitempty"`
}

// serviceStatus is the STATUS column: a service on a legacy gateway is served
// through its gateway URL (OSG-SVXT-06), otherwise the access policy is
// applied or still applying (OSG-SVCX-20).
func serviceStatus(s service) string {
	switch {
	case s.LegacyURL != "":
		return "legacy routing"
	case !s.Applied:
		return "applying"
	default:
		return "active"
	}
}

// serviceURL is the address that answers now: the gateway URL on a legacy
// gateway, otherwise the application host.
func serviceURL(s service) string {
	if s.LegacyURL != "" {
		return s.LegacyURL
	}
	return "https" + "://" + s.Host + "/"
}

func wireServices(list, get, update *cobra.Command) {
	for _, entry := range []struct {
		parent     *cobra.Command
		use, short string
		aliases    []string
	}{
		{list, "services", "List exposed sandbox services", []string{"service", "apps"}},
		{get, "service ID", "Get an exposed sandbox service", []string{"services"}},
		{update, "service ID", "Change the authentication requirement for an exposed sandbox service", []string{"services"}},
	} {
		var gateway, format, auth string
		var confirm, noHeaders bool
		cmd := &cobra.Command{Use: entry.use, Short: entry.short, Aliases: entry.aliases, Args: cobra.ExactArgs(1)}
		cmd.Flags().StringVar(&gateway, "gateway", "", "Gateway name or ID")
		if entry.parent == list {
			cmd.Args = cobra.NoArgs
		}
		if entry.parent == update {
			cmd.Flags().StringVar(&auth, "authentication", "", "required (sign-in required) or public")
			cmd.Flags().BoolVar(&confirm, "confirm-public", false, "Confirm that anonymous users may access the service")
		} else {
			arguments.AddOutputFlag(cmd.Flags(), &format)
			arguments.AddNoHeadersFlag(cmd.Flags(), &noHeaders)
		}
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			if entry.parent == update {
				if auth != "required" && auth != "public" {
					return fmt.Errorf("choose --authentication required or public")
				}
				if auth == "public" && !confirm {
					return fmt.Errorf("anonymous access removes identity headers. Repeat with --confirm-public")
				}
			} else if format != "table" && format != "json" {
				return fmt.Errorf("choose table or json")
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			conn, err := connection.NewConnectionBuilder().Config(cfg).Build()
			if err != nil {
				return err
			}
			defer conn.Close()
			search := ""
			if len(args) > 0 {
				search = strings.TrimSuffix(strings.TrimPrefix(args[0], "https://"), "/")
				if search == "" {
					return fmt.Errorf("provide a service ID or hostname")
				}
			}
			items, err := listAllServices(conn, gateway, search)
			if err != nil {
				return err
			}
			rows := []service{}
			for _, s := range items {
				if gateway != "" && gateway != s.Gateway && gateway != s.GatewayID {
					continue
				}
				if len(args) > 0 && args[0] != s.ID && args[0] != s.Host && strings.TrimSuffix(args[0], "/") != "https://"+s.Host {
					continue
				}
				rows = append(rows, s)
			}
			if len(args) > 0 && len(rows) != 1 {
				return fmt.Errorf("expected one active service, found %d. Check the ID and --gateway", len(rows))
			}
			if entry.parent == update {
				s := rows[0]
				body, _ := json.Marshal(map[string]any{"version": s.Version, "access": accessPolicy(auth), "confirm": confirm})
				data, code, err := serviceaccount.Request(conn, "PATCH", "/api/hypershell/v1/gateways/"+url.PathEscape(s.GatewayID)+"/services/"+url.PathEscape(s.ID), nil, bytes.NewReader(body), 202, 400, 403, 404, 409)
				if err != nil {
					return err
				}
				if code != 202 {
					return serviceUpdateError(s.ID, code, data)
				}
				var result struct {
					Access  string `json:"access"`
					Applied bool   `json:"applied"`
				}
				if err := json.Unmarshal(data, &result); err != nil {
					return err
				}
				state := "applied"
				if !result.Applied {
					state = "pending"
				}
				cmd.Printf("Service %s access set to %s (%s).\n", s.ID, accessLabel(result.Access), state)
				return nil
			}
			sort.Slice(rows, func(i, j int) bool { return rows[i].Host < rows[j].Host })
			if format == "json" {
				if entry.parent == get {
					return json.NewEncoder(cmd.OutOrStdout()).Encode(rows[0])
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(rows)
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			if !noHeaders {
				fmt.Fprintln(tw, "ID\tGATEWAY\tWORKSPACE\tSANDBOX\tSERVICE\tPROTOCOL\tURL\tACCESS\tSTATUS")
			}
			for _, s := range rows {
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", s.ID, s.Gateway, s.Workspace, s.Sandbox, s.Name, s.Protocol, serviceURL(s), accessLabel(s.Access), serviceStatus(s))
			}
			return tw.Flush()
		}
		entry.parent.AddCommand(cmd)
	}
}

// serviceUpdateError turns a rejected policy change into a message that names
// the API reason code and the recovery step (OSG-SVCX-16, OSG-SVCX-20). A 409
// with the stale_version reason is reported as a stale version.
func serviceUpdateError(id string, code int, body []byte) error {
	var problem struct {
		Code   string `json:"code"`
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(body, &problem)
	detail := ""
	if problem.Reason != "" {
		detail = ": " + problem.Reason
	}
	reason := problem.Code
	if reason == "" {
		reason = "unknown"
	}
	switch {
	case code == 409 && problem.Code == "stale_version":
		return fmt.Errorf("service %s changed after it was loaded (stale version, reason %s)%s Run `hsctl get service %s` to review the current version, then repeat the update", id, reason, terminate(detail), id)
	case code == 409 && problem.Code == "inventory_unavailable":
		return fmt.Errorf("service %s cannot be changed now (reason %s)%s Check that service discovery is enabled on the gateway, then run `hsctl get service %s` and repeat the update when the gateway reports services", id, reason, terminate(detail), id)
	case code == 409:
		return fmt.Errorf("service %s change was rejected (conflict, reason %s)%s Run `hsctl get service %s` to review the current state, then retry", id, reason, terminate(detail), id)
	case code == 403:
		return fmt.Errorf("not allowed to change service %s (reason %s)%s Ask a gateway owner for the gateway:owner or gateway:admin role", id, reason, terminate(detail))
	case code == 404:
		return fmt.Errorf("service %s was not found (reason %s)%s Run `hsctl list services` to find the current service ID", id, reason, terminate(detail))
	default:
		return fmt.Errorf("service %s change was rejected (HTTP %d, reason %s)%s", id, code, reason, terminate(detail))
	}
}

// terminate ends an API message with a period so the recovery step reads as
// a separate sentence.
func terminate(detail string) string {
	if detail == "" {
		return "."
	}
	if strings.HasSuffix(detail, ".") {
		return detail
	}
	return detail + "."
}

// accessPolicy maps the --authentication value to the API access policy
// (OSG-SVCX-20.03). Callers validate the value first.
func accessPolicy(flag string) string {
	if flag == "required" {
		return "authenticated"
	}
	return flag
}

// accessLabel shows the API access policy in CLI terms (OSG-SVCX-20.03).
func accessLabel(policy string) string {
	if policy == "authenticated" {
		return "sign-in required"
	}
	return policy
}

// serviceSearch narrows the collection to one service in the collection
// search language (OSG-SVCX-16, STD-API-02): an exact hostname, or the
// hostname prefix of a service ID. Quotes are doubled and LIKE wildcards
// escaped, so the value matches only literally.
func serviceSearch(value string) string {
	quoted := strings.ReplaceAll(value, "'", "''")
	if strings.Contains(value, ".") {
		return "host = '" + quoted + "'"
	}
	literal := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(quoted)
	return "host like '" + literal + ".%'"
}

// listAllServices reads every page of the caller's authorized services,
// filtered by gateway on the server (OSG-SVCX-16).
func listAllServices(conn *connection.Connection, gateway, search string) ([]service, error) {
	all := []service{}
	for page := 1; ; page++ {
		query := url.Values{"page": {fmt.Sprint(page)}, "size": {"100"}, "orderBy": {"gateway asc,name asc"}}
		if search != "" {
			query.Set("search", serviceSearch(search))
		}
		if gateway != "" {
			query.Set("gateway", gateway)
		}
		data, _, err := serviceaccount.Request(conn, "GET", "/api/hypershell/v1/services", query, nil, 200)
		if err != nil {
			return nil, err
		}
		var result struct {
			Total int       `json:"total"`
			Items []service `json:"items"`
		}
		if err := json.Unmarshal(data, &result); err != nil {
			return nil, err
		}
		all = append(all, result.Items...)
		if len(result.Items) == 0 || len(all) >= result.Total || page >= 1000 {
			return all, nil
		}
	}
}
