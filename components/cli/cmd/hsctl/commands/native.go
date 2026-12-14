//go:build !(js && wasm)

package commands

import (
	"github.com/spf13/cobra"

	tuicmd "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/tui"
	"github.com/openshift-online/hypershell/components/cli/pkg/saauth"
)

// addNativeCommands registers the commands only the native binary has. The
// browser module is built without this file, so it links neither bubbletea nor
// atotto/clipboard (CLI-WASM-01). Every command added here must be local-only in
// the browser (LocalOnlyCommands); the drift test fails otherwise.
func addNativeCommands(root *cobra.Command) {
	root.AddCommand(tuicmd.Cmd)

	// Log in as a platform service account with a client ID and secret, from a
	// saved login or from HSCTL_CLIENT_ID and HSCTL_CLIENT_SECRET (PLAT-PSA-16).
	// This replaces the configuration store and the token provider, and login and
	// whoami are local-only in the browser, so the browser module does not get it.
	saauth.Install()
	for _, c := range root.Commands() {
		switch c.Name() {
		case "login":
			saauth.WireLogin(c)
		case "whoami":
			saauth.WireWhoami(c)
		}
	}
}
