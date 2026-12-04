package gatewayRestore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/dump"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

var args struct {
	backupId         string
	rebuildSandboxes string
	targetCluster    string
	bodyFile         string
}

var Cmd = &cobra.Command{
	Use:   "gatewayRestore [flags]",
	Short: "Create a gatewayRestore",
	Long: "Create a new gatewayRestore.\n\n" +
		"Examples:\n" +
		"  hsctl create gatewayRestore --backup-id <value> --rebuild-sandboxes <value> --target-cluster <value> \n" +
		"  hsctl create gatewayRestore --body request.json",
	Args: cobra.NoArgs,
	RunE: run,
}

func init() {
	fs := Cmd.Flags()
	fs.StringVar(&args.backupId, "backup-id", "", "backup_id value.")
	fs.StringVar(&args.rebuildSandboxes, "rebuild-sandboxes", "", "rebuild_sandboxes value.")
	fs.StringVar(&args.targetCluster, "target-cluster", "", "target_cluster value.")
	fs.StringVar(&args.bodyFile, "body", "", "File containing the request body as JSON.")
}

func run(cmd *cobra.Command, argv []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	conn, err := connection.NewConnectionBuilder().Config(cfg).Build()
	if err != nil {
		return err
	}
	defer conn.Close()

	var body []byte

	if args.bodyFile != "" {
		body, err = os.ReadFile(args.bodyFile)
		if err != nil {
			return fmt.Errorf("can't read body file: %v", err)
		}
	} else {
		request := map[string]interface{}{}
		if args.backupId != "" {
			request["backup_id"] = args.backupId
		}
		if args.rebuildSandboxes != "" {
			request["rebuild_sandboxes"] = args.rebuildSandboxes
		}
		if args.targetCluster != "" {
			request["target_cluster"] = args.targetCluster
		}
		body, err = json.Marshal(request)
		if err != nil {
			return fmt.Errorf("can't marshal request: %v", err)
		}
	}

	resp, err := conn.Post(urls.GatewayRestoresPath, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("can't create gatewayRestore: %v", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("can't read response: %v", err)
	}

	if resp.StatusCode != 201 && resp.StatusCode != 200 {
		return fmt.Errorf("API returned %d: %s", resp.StatusCode, string(respBody))
	}

	return dump.Pretty(os.Stdout, respBody)
}
