// Package connect holds the hand-written 'hsctl connect' commands
// (PLAT-PSA-17).
package connect

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/saauth"
)

var args struct {
	name string
}

var Cmd = &cobra.Command{
	Use:   "connect RESOURCE ID",
	Short: "Connect another tool to a resource",
}

var gatewayCmd = &cobra.Command{
	Use:   "gateway ID [flags] [-- COMMAND [ARG...]]",
	Short: "Register a gateway with the openshell CLI, as a platform service account",
	Long: "Register a gateway with the openshell CLI of the current operating-system user and store a\n" +
		"new gateway token for it. The current login must be a platform service account.\n\n" +
		"A gateway token lives for a few minutes. To run an openshell command with a valid token,\n" +
		"put the command after '--'. hsctl renews the token, runs the command with OPENSHELL_GATEWAY\n" +
		"set, and exits with the command's exit status:\n\n" +
		"  hsctl connect gateway <id> -- openshell sandbox list",
	Args: func(cmd *cobra.Command, argv []string) error {
		dash := cmd.ArgsLenAtDash()
		if (dash == -1 && len(argv) != 1) || (dash != -1 && dash != 1) {
			return fmt.Errorf("give exactly one gateway ID before '--'")
		}
		if dash == 1 && len(argv) == 1 {
			return fmt.Errorf("give a command after '--'")
		}
		return nil
	},
	RunE: run,
}

func init() {
	gatewayCmd.Flags().StringVar(&args.name, "name", "", "Local name of the gateway for the openshell CLI. Default: the gateway name.")
	Cmd.AddCommand(gatewayCmd)
}

func run(cmd *cobra.Command, argv []string) error {
	gatewayID := argv[0]
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
	defer stop()
	gateway, token, err := saauth.GatewayTokenFor(ctx, gatewayID)
	if errors.Is(err, saauth.ErrNotServiceAccount) {
		return fmt.Errorf("%w; a user logs in to a gateway with the openshell CLI, see 'hsctl get gateway %s --show-connection'", err, gatewayID)
	}
	if err != nil {
		return fmt.Errorf("can't get a gateway token: %w", err)
	}
	name := args.name
	if name == "" {
		name = gateway.Name
	}
	dir, err := saauth.RegisterWithOpenShell(name, token)
	if err != nil {
		return err
	}
	command := argv[1:]
	if len(command) == 0 {
		fmt.Fprintf(cmd.ErrOrStderr(), "Gateway %s is registered with the openshell CLI as %q (%s).\nRun: hsctl connect gateway %s -- openshell sandbox list\n", gatewayID, name, dir, gatewayID)
		return nil
	}
	// The interrupt goes to the child too, which shares the terminal.
	stop()
	child := exec.Command(command[0], command[1:]...) // #nosec G204 -- the user names the command.
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	child.Env = append(os.Environ(), "OPENSHELL_GATEWAY="+name)
	err = child.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		os.Exit(exit.ExitCode())
	}
	if err != nil {
		return fmt.Errorf("can't run %s: %w", command[0], err)
	}
	return nil
}
