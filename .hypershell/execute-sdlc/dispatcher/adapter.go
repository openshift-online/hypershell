package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type Config struct {
	SettingsFile string             `json:"settings_file"`
	Settings     []Setting          `json:"settings"`
	Runtime      string             `json:"runtime_settings"`
	RetryFailed  string             `json:"retry"`
	Scope        string             `json:"scope"`
	Watch        bool               `json:"watch"`
	DryRun       bool               `json:"dry_run"`
	Plain        bool               `json:"plain"`
	Status       bool               `json:"status"`
	Retry        string             `json:"retry_uncertain"`
	Concurrency  int                `json:"concurrency"`
	Poll         int                `json:"poll_interval"`
	AuthRetry    int                `json:"auth_retry"`
	AuthCheck    int                `json:"auth_check_interval"`
	Backoff      int                `json:"backoff"`
	BackoffMax   int                `json:"backoff_max"`
	Lifecycle    string             `json:"lifecycle"`
	Repo         string             `json:"repo"`
	FullsendDir  string             `json:"fullsend_dir"`
	TargetRepo   string             `json:"target_repo"`
	StateDir     string             `json:"state_dir"`
	LogDir       string             `json:"log_dir"`
	Model        string             `json:"model"`
	GatewayName  string             `json:"gateway_name"`
	Jira         json.RawMessage    `json:"jira_selection"`
	Environment  map[string]*string `json:"environment"`
}
type Adapter struct {
	Runtime string
	Path    string
	Args    []string
}

// Cancel the entire helper process group, including gh/acli child commands.
// Detached Fullsend workers never use this context.
func contextCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err == syscall.ESRCH {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd
}
func (a Adapter) command(ctx context.Context, action string) *exec.Cmd {
	args := []string{a.Path, action}
	if action != "snapshot" && action != "sync-baseline" {
		args = append(args, a.Args...)
	}
	if action == "gateway" {
		// Bubble Tea has released the terminal for this prompt. Keep the helper
		// in our foreground process group: Setpgid would stop input with SIGTTIN.
		cmd := exec.CommandContext(ctx, "python3", args...)
		cmd.WaitDelay = 2 * time.Second
		if a.Runtime != "" {
			cmd.Env = mergeEnv(os.Environ(), map[string]string{"FULLSEND_RUNTIME_SETTINGS": a.Runtime})
		}
		return cmd
	}
	cmd := contextCommand(ctx, "python3", args...)
	if a.Runtime != "" {
		cmd.Env = mergeEnv(os.Environ(), map[string]string{"FULLSEND_RUNTIME_SETTINGS": a.Runtime})
	}
	return cmd
}
func (a Adapter) call(ctx context.Context, action string, input any, result any) error {
	cmd := a.command(ctx, action)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if input != nil {
		b, err := json.Marshal(input)
		if err != nil {
			return err
		}
		cmd.Stdin = bytes.NewReader(b)
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %s", action, strings.TrimSpace(stderr.String()))
	}
	if err := json.Unmarshal(out.Bytes(), result); err != nil {
		return fmt.Errorf("%s returned invalid JSON: %w", action, err)
	}
	return nil
}
func loadConfig(ctx context.Context, a Adapter) (Config, error) {
	var c Config
	err := a.call(ctx, "config", nil, &c)
	if err != nil {
		return c, err
	}
	for k, v := range c.Environment {
		if v == nil {
			os.Unsetenv(k)
		} else {
			os.Setenv(k, *v)
		}
	}
	return c, nil
}
func (c Config) dependencies() error {
	if c.Status || c.RetryFailed != "" {
		return nil
	}
	names := []string{"gh", "fullsend", "git"}
	if !c.DryRun {
		names = append(names, "openshell")
		if c.Lifecycle == "jira" {
			names = append(names, "jq")
		}
	}
	for _, name := range names {
		if _, err := exec.LookPath(name); err != nil {
			return fmt.Errorf("install %s before starting the dispatcher", name)
		}
	}
	return nil
}
func workerMain(args []string) int {
	if len(args) != 7 {
		fmt.Fprintln(os.Stderr, "invalid worker arguments")
		return 127
	}
	// db, key, run, backoff, cap, adapter, repo-root. fd 3 is the inherited run lock.
	s, err := openStore(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 127
	}
	defer s.db.Close()
	var payload string
	if err = s.db.QueryRow(`SELECT payload FROM jobs WHERE key=? AND run_id=?`, args[1], args[2]).Scan(&payload); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 127
	}
	var job Job
	if err = json.Unmarshal([]byte(payload), &job); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 127
	}
	base, cap := 0, 0
	if _, err = fmt.Sscan(args[3], &base); err != nil {
		return 127
	}
	if _, err = fmt.Sscan(args[4], &cap); err != nil {
		return 127
	}
	lock := os.NewFile(3, "run-lock")
	defer lock.Close()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	if _, err = s.db.Exec(`INSERT INTO worker_control(run_id) VALUES(?)`, args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 127
	}
	done := make(chan struct{})
	go func() { defer close(done); s.watchCancellation(ctx, job.Key, args[2], stop) }()
	rc := runWorkerContext(ctx, job, Adapter{Path: args[5]}, args[6], lock)
	if rc == 0 && ctx.Err() == nil && canonicalAgent(job.Agent) == "reconcile" {
		baselineCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		var result json.RawMessage
		err = (Adapter{Path: args[5]}).call(baselineCtx, "sync-baseline", map[string]string{"db": args[0], "key": job.Key, "run_id": args[2]}, &result)
		cancel()
		if err != nil {
			fmt.Fprintln(os.Stderr, "Warning: cannot save reconciliation baseline; mechanical observation will retry:", err)
		}
	}
	stop()
	<-done
	if err = s.finishReliably(job.Key, args[2], rc, base, cap); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 127
	}
	return rc
}
func runWorker(job Job, a Adapter, root string, lock *os.File) int {
	return runWorkerContext(context.Background(), job, a, root, lock)
}
func runWorkerContext(ctx context.Context, job Job, a Adapter, root string, lock *os.File) int {
	job.Agent = canonicalAgent(job.Agent)
	env := map[string]string{"FULLSEND_WORK_ITEM_URL": job.URL, "ISSUE_NUMBER": job.Item, "REPOSITORY": job.Repo, "REPO_FULL_NAME": job.Repo, "LABEL_SCOPE": job.Scope, "DRY_RUN": envDefault("AGENT_DRY_RUN", "false"), "PR_NUMBER": job.PRNumber, "PR_URL": job.PRURL, "PREVIOUS_PHASE": job.PreviousPhase}
	if job.Agent == "ingest" || job.Agent == "reconcile" {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		var credentials json.RawMessage
		if err := a.call(ctx, "snapshot", map[string]any{"selection": job.Jira, "scope": job.Scope}, &credentials); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 127
		}
		file, err := os.CreateTemp("", "local-dispatch-jira-*.json")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 127
		}
		defer os.Remove(file.Name())
		_, writeErr := file.Write(credentials)
		closeErr := file.Close()
		if writeErr != nil || closeErr != nil {
			fmt.Fprintln(os.Stderr, "cannot write private Jira credential snapshot")
			return 127
		}
		env["LOCAL_DISPATCH_JIRA_CREDENTIALS_FILE"] = file.Name()
	}
	if job.Agent != "ingest" && job.Agent != "reconcile" {
		// Private per-worker folder for issue images staged by the lifecycle
		// pre-script (.fullsend/scripts/lib/issue-images.sh) and mounted into
		// the sandbox via host_files. Concurrent workers must not share it.
		images, err := os.MkdirTemp("", "fullsend-issue-images-*")
		if err != nil {
			fmt.Fprintln(os.Stderr, "create issue image directory:", err)
			return 127
		}
		defer os.RemoveAll(images)
		env["FULLSEND_ISSUE_IMAGES_DIR"] = images
	}
	if len(job.Command) == 0 {
		fmt.Fprintln(os.Stderr, "missing worker command")
		return 127
	}
	command := append([]string(nil), job.Command...)
	if len(command) > 2 && command[1] == "run" {
		command[2] = canonicalAgent(command[2])
	}
	if job.Agent == "ingest" || job.Agent == "reconcile" {
		for i := 1; i+1 < len(command); i++ {
			if command[i] != "--fullsend-dir" {
				continue
			}
			helper := exec.CommandContext(ctx, "python3", filepath.Join(filepath.Dir(a.Path), "local_harness.py"), command[i+1], job.Agent)
			helper.Stderr = os.Stderr
			output, err := helper.Output()
			if err != nil {
				fmt.Fprintln(os.Stderr, "prepare local harness:", err)
				return 127
			}
			directory := strings.TrimSpace(string(output))
			defer os.RemoveAll(directory)
			command[i+1] = directory
			break
		}
	}

	// Load the gateway-side Vertex provider (refresh material stays on the
	// gateway; the sandbox sees only a placeholder token). SDLC-LOC-02.
	for i := 1; i+1 < len(command); i++ {
		if command[i] != "--fullsend-dir" {
			continue
		}
		if _, err := os.Stat(filepath.Join(command[i+1], "providers", "hypershell-vertex.yaml")); err != nil {
			break
		}
		helperEnv := mergeEnv(os.Environ(), env)
		credentials := ""
		for _, entry := range helperEnv {
			if value, ok := strings.CutPrefix(entry, "GOOGLE_APPLICATION_CREDENTIALS="); ok {
				credentials = value
			}
		}
		helper := exec.CommandContext(ctx, "python3", filepath.Join(filepath.Dir(a.Path), "vertex_provider.py"), "ensure", "--fullsend-dir", command[i+1], "--credentials-file", credentials)
		helper.Env = helperEnv
		helper.Stdout = os.Stderr
		helper.Stderr = os.Stderr
		if err := helper.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "prepare Vertex provider:", err)
			return 127
		}
		break
	}

	for i := 1; i+1 < len(command); i++ {
		if command[i] != "--target-repo" {
			continue
		}
		fmt.Fprintln(os.Stdout, "Preparing an independent Git checkout with local edits")
		checkout, cleanup, err := prepareCheckout(command[i+1], job.Repo)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 127
		}
		defer cleanup()
		command[i+1] = checkout
		break
	}
	cmd := gracefulCommand(ctx, command[0], command[1:]...)
	cmd.Env = mergeEnv(os.Environ(), env)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.ExtraFiles = []*os.File{lock}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return 130
		}
		if code := cmd.ProcessState; code != nil && code.ExitCode() > 0 {
			return code.ExitCode()
		}
		fmt.Fprintln(os.Stderr, err)
		return 127
	}
	return 0
}
func mergeEnv(base []string, values map[string]string) []string {
	out := []string{}
	for _, entry := range base {
		key, _, _ := strings.Cut(entry, "=")
		if _, ok := values[key]; !ok {
			out = append(out, entry)
		}
	}
	for k, v := range values {
		out = append(out, k+"="+v)
	}
	return out
}
func envDefault(k, d string) string {
	if value := os.Getenv(k); value != "" {
		return value
	}
	return d
}
func (s *Store) launch(c Config, a Adapter, j Job) error {
	j.Repo = c.Repo
	j.Command = []string{"fullsend", "run", j.Agent, "--fullsend-dir", c.FullsendDir, "--target-repo", c.TargetRepo}
	if c.Model != "" {
		j.Command = append(j.Command, "--model", c.Model)
	}
	if j.Agent == "ingest" || j.Agent == "reconcile" {
		j.Jira = c.Jira
	}
	log := filepath.Join(c.LogDir, fmt.Sprintf("%s-%s-%d.log", j.Agent, safeName(j.Item), time.Now().UnixNano()))
	id, err := s.start(j, log)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		if finishErr := s.finish(j.Key, id, 127, c.Backoff, c.BackoffMax); finishErr != nil {
			return fmt.Errorf("%v; %w", err, finishErr)
		}
		return err
	}
	lock, err := s.runLock(id)
	if err != nil {
		return fail(err)
	}
	defer lock.Close()
	out, err := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return fail(err)
	}
	defer out.Close()
	executable, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(a.Path)))
	cmd := exec.Command(executable, "--worker", s.path, j.Key, id, fmt.Sprint(c.Backoff), fmt.Sprint(c.BackoffMax), a.Path, root)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	values := map[string]string{}
	baseEnv := os.Environ()
	for key, value := range c.Environment {
		if value != nil {
			values[key] = *value
		} else {
			filtered := []string{}
			for _, entry := range baseEnv {
				if !strings.HasPrefix(entry, key+"=") {
					filtered = append(filtered, entry)
				}
			}
			baseEnv = filtered
		}
	}
	cmd.Env = mergeEnv(baseEnv, values)
	cmd.ExtraFiles = []*os.File{lock}
	cmd.Stdout = out
	cmd.Stderr = out
	if err = cmd.Start(); err != nil {
		return fail(err)
	}
	go func() { _ = cmd.Wait() }() // Outcome is persisted by the detached worker, not this waiter.
	return nil
}
func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r) {
			return r
		}
		return '_'
	}, s)
}
