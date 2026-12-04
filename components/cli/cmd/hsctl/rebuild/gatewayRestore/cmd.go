// Package gatewayRestore is hsctl rebuild gatewayRestore: request a rebuild of
// sandboxes a Succeeded gateway restore listed (gateway-backup-restore.spec.md
// GTW-BKP-13, GTW-BKP-17).
package gatewayRestore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/dump"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

var args struct {
	sandboxes []string
	all       bool
}

var Cmd = &cobra.Command{
	Use:     "gatewayRestore ID (--sandbox WORKSPACE/NAME ... | --all)",
	Aliases: []string{"gateway-restore"},
	Short:   "Rebuild sandboxes of a succeeded gateway restore",
	Long: "Ask the restore's controller to rebuild backed-up sandboxes from their definitions in the backup.\n" +
		"A rebuilt sandbox is a new sandbox with the same name; it starts when it is created.\n\n" +
		"Examples:\n" +
		"  hsctl rebuild gatewayRestore <id> --sandbox dev/agent-1\n" +
		"  hsctl rebuild gatewayRestore <id> --sandbox dev/agent-1 --sandbox ci/runner\n" +
		"  hsctl rebuild gatewayRestore <id> --all",
	Args: cobra.ExactArgs(1),
	RunE: run,
}

func init() {
	flags := Cmd.Flags()
	flags.StringArrayVar(&args.sandboxes, "sandbox", nil, "Sandbox to rebuild, as WORKSPACE/NAME. Repeatable.")
	flags.BoolVar(&args.all, "all", false, "Rebuild every sandbox that is pending or failed.")
}

// RequestBody builds the rebuild_sandboxes request body. Exactly one of a
// non-empty sandbox list or all is accepted.
func RequestBody(sandboxes []string, all bool) ([]byte, error) {
	if all && len(sandboxes) > 0 {
		return nil, fmt.Errorf("use --sandbox or --all, not both")
	}
	if !all && len(sandboxes) == 0 {
		return nil, fmt.Errorf("name at least one --sandbox WORKSPACE/NAME, or use --all")
	}
	for _, s := range sandboxes {
		workspace, name, ok := strings.Cut(s, "/")
		if !ok || workspace == "" || name == "" || strings.Contains(name, "/") {
			return nil, fmt.Errorf("--sandbox %q is not WORKSPACE/NAME", s)
		}
	}
	request := map[string]interface{}{}
	if all {
		request["all"] = true
	} else {
		request["sandboxes"] = sandboxes
	}
	return json.Marshal(request)
}

// Path is the rebuild action of a restore.
func Path(id string) string {
	return urls.GatewayRestorePath(id) + "/rebuild_sandboxes"
}

func run(cmd *cobra.Command, argv []string) error {
	body, err := RequestBody(args.sandboxes, args.all)
	if err != nil {
		return err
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

	resp, err := conn.Post(Path(argv[0]), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("can't request the rebuild: %v", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("can't read response: %v", err)
	}
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("API returned %d: %s", resp.StatusCode, string(respBody))
	}
	return dump.Pretty(cmd.OutOrStdout(), respBody)
}
