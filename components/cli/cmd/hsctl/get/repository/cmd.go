package repository

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/dump"
	"github.com/openshift-online/hypershell/components/cli/pkg/repoverify"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

var Cmd = &cobra.Command{
	Use:     "repository ID",
	Aliases: []string{"repositories"},
	Short:   "Get a repository by ID",
	Long: "Get a repository by ID and display its details, including the read-only status.\n\n" +
		"Standard output is the JSON object of the repository. The registration guidance follows on\n" +
		"standard error: the verification state, and how to commit the registration file and request\n" +
		"a verification (hsctl verify repository).",
	Args: cobra.ExactArgs(1),
	RunE: run,
}

func run(cmd *cobra.Command, argv []string) error {
	id := argv[0]

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	conn, err := connection.NewConnection().Config(cfg).Build()
	if err != nil {
		return err
	}
	defer conn.Close()

	resp, err := conn.Get(urls.RepositoryPath(id), nil)
	if err != nil {
		return fmt.Errorf("can't retrieve repository: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("can't read response: %w", err)
	}

	if resp.StatusCode != 200 {
		return fmt.Errorf("API returned %d: %s", resp.StatusCode, string(body))
	}

	if err := dump.Pretty(cmd.OutOrStdout(), body); err != nil {
		return err
	}
	// Standard output stays one JSON document; the guidance goes to standard
	// error and does not change the exit status (CLI-RVER-01).
	if err := repoverify.WriteGuidance(cmd.ErrOrStderr(), body, repoverify.SignedInUsername(cfg)); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "The registration guidance is not available: %v\n", err)
	}
	return nil
}
