package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestAdditionalCAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bundle.pem")
	if err := os.WriteFile(path, []byte("certificate\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		file    string
		other   string
		wantErr string
	}{
		{name: "reads file", file: path},
		{name: "missing file", file: path + ".missing", wantErr: "can't read additional-ca-bundle file"},
		{name: "raw conflict", file: path, other: "additional-ca-bundle", wantErr: "cannot be used"},
		{name: "body conflict", file: path, other: "body", wantErr: "cannot be used"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := &cobra.Command{}
			cmd.Flags().String("additional-ca-bundle-file", "", "")
			cmd.Flags().String("additional-ca-bundle", "", "")
			cmd.Flags().String("body", "", "")
			_ = cmd.Flags().Set("additional-ca-bundle-file", tc.file)
			if tc.other != "" {
				_ = cmd.Flags().Set(tc.other, "value")
			}
			err := applyAdditionalCAFile(cmd, nil)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("got %v, want %s", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, _ := cmd.Flags().GetString("additional-ca-bundle")
			if got != "certificate\n" || !cmd.Flags().Changed("additional-ca-bundle") {
				t.Fatalf("bundle = %q", got)
			}
		})
	}
}
