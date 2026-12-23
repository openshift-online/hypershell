package gateway

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// Keep the generated update command intact until the CLI generator supports
// x-file-input. The browser rejects this local-only flag before this hook runs.
func init() {
	Cmd.Flags().String("additional-ca-bundle-file", "", "Read the additional destination CA bundle from a local PEM file.")
	Cmd.PreRunE = applyAdditionalCAFile
}

func applyAdditionalCAFile(cmd *cobra.Command, _ []string) error {
	flags := cmd.Flags()
	if !flags.Changed("additional-ca-bundle-file") {
		return nil
	}
	if flags.Changed("additional-ca-bundle") || flags.Changed("body") {
		return fmt.Errorf("--additional-ca-bundle-file cannot be used with --additional-ca-bundle or --body")
	}
	path, err := flags.GetString("additional-ca-bundle-file")
	if err != nil {
		return err
	}
	bundle, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("can't read additional-ca-bundle file: %w", err)
	}
	return flags.Set("additional-ca-bundle", string(bundle))
}
