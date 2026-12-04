package saauth

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/spf13/cobra"
)

// WireLogin adds the PlatformServiceAccount login to the generated login
// command: 'hsctl login --url <API> --client-id <id> --client-secret-file <path>'.
// Every other login keeps the generated behavior.
func WireLogin(login *cobra.Command) {
	var secretFile, secretValue string
	flags := login.Flags()
	flags.StringVar(&secretFile, "client-secret-file", "", "Log in as a platform service account: file with its client secret (use /dev/stdin to read from stdin). Needs --client-id.")
	flags.StringVar(&secretValue, "client-secret", "", "Not supported.")
	_ = flags.MarkHidden("client-secret")
	login.Long += "\n\nLog in as a platform service account with its client ID and client secret:\n" +
		"  hsctl login --url https://api.example.com --client-id hs-psa-<id> --client-secret-file ./secret\n" +
		"In CI, set " + EnvURL + ", " + EnvClientID + " and " + EnvClientSecret + " instead; nothing is saved."

	generated := login.RunE
	login.RunE = func(cmd *cobra.Command, argv []string) error {
		if cmd.Flags().Changed("client-secret") {
			return fmt.Errorf("a client secret can't be passed on the command line, where other users and the shell history can read it; use --client-secret-file <path> or the %s environment variable", EnvClientSecret)
		}
		if secretFile == "" {
			return generated(cmd, argv)
		}
		if EnvMode() {
			return fmt.Errorf("%s and %s are set, so hsctl already authenticates from the environment; unset them to save a login", EnvClientID, EnvClientSecret)
		}
		for _, other := range []string{"token", "token-file", "issuer-url", "no-browser"} {
			if cmd.Flags().Changed(other) {
				return fmt.Errorf("--client-secret-file can't be combined with --%s", other)
			}
		}
		if !cmd.Flags().Changed("client-id") {
			return fmt.Errorf("--client-id is required with --client-secret-file")
		}
		clientID, _ := cmd.Flags().GetString("client-id")
		apiURL, _ := cmd.Flags().GetString("url")
		insecure, _ := cmd.Flags().GetBool("insecure")
		secret, err := readSecret(secretFile, cmd.InOrStdin())
		if err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
		defer stop()
		if err := SaveLogin(ctx, apiURL, clientID, secret, insecure); err != nil {
			return fmt.Errorf("login failed: %w", err)
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "Login successful as service account %s. Configuration saved.\n", clientID)
		return nil
	}
}

// WireWhoami makes whoami say that the identity is a service account.
func WireWhoami(whoami *cobra.Command) {
	generated := whoami.RunE
	whoami.RunE = func(cmd *cobra.Command, argv []string) error {
		if err := generated(cmd, argv); err != nil {
			return err
		}
		if clientID, ok := Active(); ok {
			source := "saved client secret"
			if EnvMode() {
				source = "environment variables"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Identity type: service account\nClient ID: %s\nSession: renewed with the client credentials (%s)\n", clientID, source)
		}
		return nil
	}
}

func readSecret(path string, stdin io.Reader) (string, error) {
	var data []byte
	var err error
	if path == "/dev/stdin" || path == "-" {
		data, err = io.ReadAll(io.LimitReader(stdin, 1<<16))
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return "", fmt.Errorf("can't read the client secret file: %w", err)
	}
	secret := strings.TrimSpace(string(data))
	if secret == "" {
		return "", fmt.Errorf("the client secret file is empty")
	}
	return secret, nil
}
