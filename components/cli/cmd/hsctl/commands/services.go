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
	Access    string `json:"access"`
	Version   string `json:"version"`
	Applied   bool   `json:"applied"`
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
			cmd.Flags().StringVar(&auth, "authentication", "", "required or public")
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
			data, _, err := serviceaccount.Request(conn, "GET", "/api/hypershell/v1/services", nil, nil, 200)
			if err != nil {
				return err
			}
			var result struct {
				Items []service `json:"items"`
			}
			if err := json.Unmarshal(data, &result); err != nil {
				return err
			}
			rows := []service{}
			for _, s := range result.Items {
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
				if auth == "required" {
					auth = "authenticated"
				}
				body, _ := json.Marshal(map[string]any{"version": s.Version, "access": auth, "confirm": confirm})
				_, _, err = serviceaccount.Request(conn, "PATCH", "/api/hypershell/v1/gateways/"+url.PathEscape(s.GatewayID)+"/services/"+url.PathEscape(s.ID), nil, bytes.NewReader(body), 204)
				if err == nil {
					cmd.Printf("Service %s authentication update accepted.\n", s.ID)
				}
				return err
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
				fmt.Fprintln(tw, "ID\tGATEWAY\tWORKSPACE\tSANDBOX\tSERVICE\tACCESS\tURL")
			}
			for _, s := range rows {
				if !s.Applied {
					s.Access += " (pending)"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\thttps://%s/\n", s.ID, s.Gateway, s.Workspace, s.Sandbox, s.Name, s.Access, s.Host)
			}
			return tw.Flush()
		}
		entry.parent.AddCommand(cmd)
	}
}
