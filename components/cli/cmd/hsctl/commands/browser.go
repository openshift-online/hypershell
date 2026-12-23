package commands

import (
	"encoding/csv"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/apply"
)

// InstallPage is the console page that explains how to install hsctl.
const InstallPage = "/docs/cli/install-hsctl"

// LocalOnlyCommands are the commands that need a local machine: they log in or
// out, read the saved login or configuration, write shell completion scripts,
// take over a terminal, or read only local files or standard input (CLI-WASM-04).
// Paths leave out "hsctl"; a listed command makes its subcommands local-only too.
// apply runs in the browser only with -f - (see LocalOnlyFlags).
var LocalOnlyCommands = []string{
	"login",
	"logout",
	"whoami",
	"config",
	"completion",
	"tui",
	// upload needs --value-file or --value-stdin (CLI-EXT-05).
	"secret-source upload",
	// connect writes openshell gateway files and can start a local command.
	"connect",
	// A gateway token is issued from the saved platform service account login
	// (PLAT-PSA-17), which the browser terminal does not have.
	"create gatewayToken",
}

// signInCommands are the local-only commands that the console sign-in replaces.
var signInCommands = map[string]bool{"login": true, "logout": true, "whoami": true}

// LocalOnlyFlags are the flags that read or write a local file or read standard
// input. A browser command fails when one of them is set (CLI-WASM-04). The
// value lists the flag values that stay in the browser, if any. A value is
// listed only when the command treats it as "no local file": for example an
// empty or '-' --output-file writes to stdout, but an empty --cedar-file still
// reads a file.
var LocalOnlyFlags = map[string][]string{
	"body":                      nil,       // create and update: request body file
	"cedar-file":                nil,       // platform gateway policies: Cedar file or '-' for stdin
	"filename":                  {"-"},     // apply -f: a file or directory; '-' reads a here-document (stdin)
	"kustomize":                 nil,       // apply -k
	"value-file":                nil,       // secret-source upload
	"value-stdin":               nil,       // secret-source upload
	"token-file":                nil,       // login
	"output-file":               {"", "-"}, // create serviceAccount: a new file; '' and '-' are stdout
	"additional-ca-bundle-file": nil,       // create/update gateway: PEM bundle file (CLI-WASM-04)
}

// NewBrowserRoot builds the browser module's command tree: the shared commands,
// with the local-only commands and flags answering that they need the installed
// hsctl (CLI-WASM-04). It changes the shared command singletons, so a process
// that calls it must not run the native tree afterwards.
func NewBrowserRoot() *cobra.Command {
	apply.EmptyStdinError = ErrEmptyApplyInput
	root := newRootCommand()
	addSharedCommands(root)
	root.AddCommand(newTUIStub())
	// Cobra adds help and completion inside Execute. Add them now, so the
	// unknown-subcommand and local-only wrapping below covers them too. Cobra
	// keeps commands that already exist.
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	rejectUnknownSubcommands(root)
	applyLocalOnly(root)
	refuseHelpWithStdin(root)
	return root
}

// helpRefused reports that the current browser call asked for help with
// standard input; the bridge reports ErrStdinNotRead for it.
var helpRefused bool

// refuseHelpWithStdin keeps --help and 'help <command>' from skipping the
// standard input refusal (CLI-WASM-04): Cobra prints help instead of running
// the pre-run guard, so the help function records the refusal and prints
// nothing.
func refuseHelpWithStdin(root *cobra.Command) {
	help := root.HelpFunc()
	root.SetHelpFunc(func(c *cobra.Command, args []string) {
		if browserStdinGiven {
			helpRefused = true
			return
		}
		help(c, args)
	})
}

// TakeHelpRefusal reports whether the call that just ran asked for help with
// standard input, and clears the record for the next call.
func TakeHelpRefusal() bool {
	refused := helpRefused
	helpRefused = false
	return refused
}

// ErrEmptyApplyInput is the browser result of 'apply -f -' when the call has no
// standard input or the input holds no resource document (CLI-WASM-04).
var ErrEmptyApplyInput = errors.New("hsctl apply -f - got no manifest: in the browser terminal, give the manifest " +
	"as a here-document, for example: hsctl apply -f - <<'EOF', then the manifest lines, then a line with EOF")

// ErrStdinNotRead is the browser result of a call that has standard input for a
// command other than 'apply -f -' (CLI-WASM-04). A here-document is kept in the
// terminal history, so only apply reads one.
var ErrStdinNotRead = errors.New("only hsctl apply -f - reads a here-document in the browser terminal; " +
	"run this command without one")

// browserStdinGiven reports whether the current browser call has standard input.
// The bridge sets it before each call and runs one call at a time.
var browserStdinGiven bool

// SetBrowserStdin records whether the next browser call has non-empty standard
// input (CLI-WASM-02).
func SetBrowserStdin(given bool) { browserStdinGiven = given }

// StdinError reports the refusal for a browser call with standard input, or nil
// when the command is 'apply -f -' or the call has no standard input. A
// local-only command or flag is checked first and keeps its own result.
func StdinError(cmd *cobra.Command) error {
	if !browserStdinGiven {
		return nil
	}
	if cmd.Runnable() && relativePath(cmd) == "apply" {
		if f := cmd.Flags().Lookup("filename"); f != nil && f.Changed && f.Value.String() == "-" {
			return nil
		}
	}
	return ErrStdinNotRead
}

// ErrShellCompletion answers Cobra's hidden shell completion request in the
// browser module (CLI-WASM-04). Cobra adds that command inside Execute, after
// NewBrowserRoot wraps the tree, so the bridge refuses the request before it
// runs.
var ErrShellCompletion = fmt.Errorf("shell completion needs the installed hsctl: the browser terminal has no shell; "+
	"install hsctl from the console page %s to use it", InstallPage)

// IsShellCompletionRequest reports whether argv names Cobra's hidden shell
// completion command. Cobra runs that command only when it is the first
// argument that is not a flag (the root command has no flag that takes a
// separate value), so `hsctl get gateway __complete` stays a normal lookup.
func IsShellCompletionRequest(argv []string) bool {
	for _, arg := range argv {
		if arg == "--" {
			return false
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		return arg == cobra.ShellCompRequestCmd || arg == cobra.ShellCompNoDescRequestCmd
	}
	return false
}

// newTUIStub stands in for hsctl tui (CLI-TUI-01), which links a terminal UI
// library the browser module must not include. Use and Short match the native
// command so the command list in help is the same.
func newTUIStub() *cobra.Command {
	return &cobra.Command{
		Use:   "tui",
		Short: "Browse and operate the service from a terminal UI",
		Long:  "Browse and operate the service through its OpenAPI-derived terminal UI.",
	}
}

// IsLocalOnlyPath reports whether a command path (without "hsctl") is a
// local-only command or below one.
func IsLocalOnlyPath(path string) bool {
	return localOnlyTop(path) != ""
}

func localOnlyTop(path string) string {
	for _, top := range LocalOnlyCommands {
		if path == top || strings.HasPrefix(path, top+" ") {
			return top
		}
	}
	return ""
}

// relativePath is the command path without the root command name.
func relativePath(cmd *cobra.Command) string {
	path := cmd.CommandPath()
	if i := strings.IndexByte(path, ' '); i >= 0 {
		return path[i+1:]
	}
	return ""
}

func applyLocalOnly(cmd *cobra.Command) {
	for _, c := range cmd.Commands() {
		applyLocalOnly(c)
	}
	if cmd.Parent() == nil {
		return
	}
	if top := localOnlyTop(relativePath(cmd)); top != "" {
		makeLocalOnly(cmd, top)
		return
	}
	if cmd.Runnable() {
		guardLocalOnlyFlags(cmd)
	}
}

// makeLocalOnly turns a command into one that only reports that it needs the
// installed hsctl. Help still works: cobra answers --help before running it.
func makeLocalOnly(cmd *cobra.Command, top string) {
	cmd.Args = cobra.ArbitraryArgs
	cmd.FParseErrWhitelist.UnknownFlags = true
	cmd.PersistentPreRun, cmd.PersistentPreRunE = nil, nil
	cmd.PreRun, cmd.PreRunE = nil, nil
	cmd.PostRun, cmd.PostRunE = nil, nil
	cmd.PersistentPostRun, cmd.PersistentPostRunE = nil, nil
	cmd.Run = nil
	cmd.RunE = func(*cobra.Command, []string) error {
		return localOnlyCommandError(top)
	}
	// Required and grouped flags would fail before the command runs, with an
	// error that does not say why the command cannot run here.
	clearGroups := func(f *pflag.Flag) {
		for key := range f.Annotations {
			if strings.HasPrefix(key, "cobra_annotation_") {
				delete(f.Annotations, key)
			}
		}
	}
	cmd.Flags().VisitAll(clearGroups)
	cmd.PersistentFlags().VisitAll(clearGroups)
	// A flag error, such as "-f" with no value, would otherwise stop the
	// command at parsing, before RunE can say that it needs the installed
	// hsctl (CLI-WASM-04).
	cmd.SetFlagErrorFunc(func(*cobra.Command, error) error {
		return localOnlyCommandError(top)
	})
}

func localOnlyCommandError(top string) error {
	if signInCommands[top] {
		return fmt.Errorf("hsctl %s needs the installed hsctl: the browser terminal uses the console sign-in, "+
			"so it has no saved login; install hsctl from the console page %s to run it locally", top, InstallPage)
	}
	return fmt.Errorf("hsctl %s needs the installed hsctl: it uses the local machine, which the browser terminal "+
		"cannot reach; install hsctl from the console page %s to run it locally", top, InstallPage)
}

// guardLocalOnlyFlags makes a command fail before it runs when a local-only flag
// is set.
func guardLocalOnlyFlags(cmd *cobra.Command) {
	preE, pre := cmd.PreRunE, cmd.PreRun
	cmd.PreRun = nil
	cmd.PreRunE = func(c *cobra.Command, args []string) error {
		if err := localOnlyFlagError(c); err != nil {
			return err
		}
		if err := StdinError(c); err != nil {
			return err
		}
		if preE != nil {
			return preE(c, args)
		}
		if pre != nil {
			pre(c, args)
		}
		return nil
	}
}

func localOnlyFlagError(cmd *cobra.Command) error {
	var err error
	// pflag's Visit walks every flag the FlagSet has ever parsed, and ResetFlags
	// cannot clear that record. Check Changed, which ResetFlags does clear, so a
	// local-only flag from an earlier run does not block later runs.
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		allowed, local := LocalOnlyFlags[f.Name]
		if !f.Changed || !local || err != nil || slices.Contains(allowed, f.Value.String()) {
			return
		}
		err = fmt.Errorf("%s --%s needs the installed hsctl: it reads or writes a local file or standard input, "+
			"which the browser terminal cannot reach; install hsctl from the console page %s to run it locally",
			cmd.CommandPath(), f.Name, InstallPage)
	})
	return err
}

// ResetFlags restores every flag in the tree to its default and marks it unset,
// so a flag given to one run of a package-level command does not leak into the
// next run (CLI-WASM-02). It reports every flag whose default does not parse
// back, because such a flag would keep the previous run's value.
//
// pflag slice flags remember internally that they were set, so a later run that
// sets one again appends to the restored default. That is harmless for an empty
// default; the drift tests require a slice flag with a non-empty default to be
// local-only in the browser.
func ResetFlags(cmd *cobra.Command) error {
	var errs []error
	reset := func(f *pflag.Flag) {
		var err error
		if slice, ok := f.Value.(pflag.SliceValue); ok {
			err = slice.Replace(sliceDefault(f.DefValue))
		} else {
			err = f.Value.Set(f.DefValue)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("reset %s --%s to its default %q: %w", cmd.CommandPath(), f.Name, f.DefValue, err))
		}
		f.Changed = false
	}
	cmd.Flags().VisitAll(reset)
	cmd.PersistentFlags().VisitAll(reset)
	for _, sub := range cmd.Commands() {
		if err := ResetFlags(sub); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// sliceDefault parses the "[a,b]" default pflag records for slice flags.
func sliceDefault(def string) []string {
	def = strings.TrimSuffix(strings.TrimPrefix(def, "["), "]")
	if def == "" {
		return []string{}
	}
	values, err := csv.NewReader(strings.NewReader(def)).Read()
	if err != nil {
		return []string{def}
	}
	return values
}
