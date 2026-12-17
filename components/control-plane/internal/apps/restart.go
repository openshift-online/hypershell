package apps

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

type RestartSandbox func(context.Context, string, string, string, string, string, bool) (string, error)

type observedSupervisor struct {
	name, id, version, image, pod string
	restartAllowed                bool
	listener                      bool
	// certificate is the OSG-SVCX-26 reason a supervisor with the listener
	// needs a same-image restart to load the renewed certificate.
	certificate string
}

// digestID encodes the immutable OCI manifest in the durable restart
// version. A tag or a runtime config ID is not a manifest reference.
func digestID(image string) string {
	repo, digest, ok := strings.Cut(image, "@sha256:")
	if !ok || repo == "" || strings.Contains(repo, "@") || len(digest) != 64 || strings.ToLower(digest) != digest {
		return ""
	}
	b, err := hex.DecodeString(digest)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s observedSupervisor) reviewVersion() string {
	return s.id + ":" + s.version + ":" + s.image
}

func identifySupervisor(p *core.Pod, g Gateway) (observedSupervisor, bool) {
	l := p.Labels
	if workspace, ok := l["openshell.ai/sandbox-workspace"]; ok && workspace != g.Workspace {
		return observedSupervisor{}, false
	}
	if p.Namespace != g.Namespace || p.DeletionTimestamp != nil || p.Spec.HostNetwork || p.UID == "" || l["openshell.ai/managed-by"] != "openshell" || l["openshell.ai/boundary-role"] != "supervisor" || l["openshell.ai/gateway-id"] != strings.TrimPrefix(g.GatewayNamespace, "openshell-") || l["openshell.ai/sandbox-id"] == "" {
		return observedSupervisor{}, false
	}
	s := observedSupervisor{pod: p.Name, id: l["openshell.ai/sandbox-id"], version: string(p.UID)}
	for _, ref := range p.OwnerReferences {
		if ref.Kind == "Sandbox" && strings.HasPrefix(ref.APIVersion, "agents.x-k8s.io/") {
			s.name = ref.Name
		}
	}
	ready := false
	for _, cond := range p.Status.Conditions {
		if cond.Type == core.PodReady && cond.Status == core.ConditionTrue {
			ready = true
		}
	}
	if s.name == "" || !ready {
		return observedSupervisor{}, false
	}
	for _, container := range p.Spec.Containers {
		if container.Name != "supervisor" {
			continue
		}
		for _, st := range p.Status.ContainerStatuses {
			if st.Name == "supervisor" && st.Ready {
				s.image = digestID(st.ImageID)
			}
		}
		for _, env := range container.Env {
			if env.Name == "OPENSHELL_APP_LISTENER_ENABLED" {
				s.listener = env.Value == "true"
			}
		}
		return s, true
	}
	return observedSupervisor{}, false
}

// A missing or ambiguous configuration must never authorize a stop.
// Keep reporting affected supervisors so the console can explain the remedy.
func (c *controller) configuredSupervisorImage(ctx context.Context, g Gateway) (string, error) {
	cm, err := c.kube.CoreV1().ConfigMaps(g.GatewayNamespace).Get(ctx, "openshell-gateway-config", meta.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("read gateway configuration: %w", err)
	}
	var cfg struct {
		OpenShell struct {
			Drivers struct {
				Kubernetes struct {
					Image string `toml:"supervisor_image"`
				} `toml:"kubernetes"`
			} `toml:"drivers"`
		} `toml:"openshell"`
	}
	if err := toml.Unmarshal([]byte(cm.Data["gateway.toml"]), &cfg); err != nil {
		return "", fmt.Errorf("parse gateway configuration: %w", err)
	}
	if cfg.OpenShell.Drivers.Kubernetes.Image == "" {
		return "", errors.New("gateway configuration names no supervisor image")
	}
	return cfg.OpenShell.Drivers.Kubernetes.Image, nil
}

func (c *controller) supervisors(ctx context.Context, g Gateway) ([]observedSupervisor, error) {
	if !gatewayNamespace.MatchString(g.GatewayNamespace) || g.Namespace != g.GatewayNamespace+"-default" || g.Workspace != "default" {
		return nil, errors.New("invalid workspace")
	}
	ns, err := c.kube.CoreV1().Namespaces().Get(ctx, g.Namespace, meta.GetOptions{})
	if err != nil {
		return nil, err
	}
	if ns.Labels["openshell.ai/managed-by"] != "openshell" || ns.Labels["openshell.ai/gateway-id"] != strings.TrimPrefix(g.GatewayNamespace, "openshell-") || ns.Labels["openshell.ai/sandbox-workspace"] != "default" {
		return nil, errors.New("invalid workspace owner")
	}
	pods, err := c.kube.CoreV1().Pods(g.Namespace).List(ctx, meta.ListOptions{LabelSelector: "openshell.ai/boundary-role=supervisor"})
	if err != nil {
		return nil, err
	}
	var list []observedSupervisor
	var image string
	checked := false
	for i := range pods.Items {
		if s, ok := identifySupervisor(&pods.Items[i], g); ok {
			if s.listener {
				s.certificate = c.listenerStateOf(types.UID(s.version)).restartReason()
			}
			if !s.listener || s.certificate != "" {
				if !checked {
					configured, err := c.configuredSupervisorImage(ctx, g)
					if err != nil {
						slog.WarnContext(ctx, "Sandbox restart is not offered until the configured supervisor image is known", "gateway", g.Name, "error", err)
					}
					image = digestID(configured)
					checked = true
				}
				s.restartAllowed = image != "" && image == s.image
			}
			list = append(list, s)
		}
	}
	return list, nil
}

// One observation and at most one mutation per reconciliation. Only the
// original ready supervisor authorizes stopping. A stopped sandbox has no pod,
// so start uses the recorded sandbox identity and a separate durable phase.
//
// The API keeps a pending restart after exposure is turned off. A stop that
// was already issued still finishes by starting the same sandbox under the
// same operation and reviewed image; a stop that was never sent is never
// issued. Once exposure is confirmed off the restarted supervisor runs
// without the application listener, so a ready replacement pod with the
// unchanged sandbox identity and image completes the restart.
func (c *controller) restartOne(ctx context.Context, g Gateway, cmd *pb.SupervisorRestart, done chan<- *pb.SupervisorRestart) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	out := &pb.SupervisorRestart{Sandbox: cmd.Sandbox, Version: cmd.Version, Operation: cmd.Operation, State: cmd.State}
	defer func() { done <- out }()
	id, rest, _ := strings.Cut(cmd.Version, ":")
	uid, expected, ok := strings.Cut(rest, ":")
	if !ok || expected == "" || uid == "" || id == "" || cmd.Operation == "" || c.restart == nil {
		slog.WarnContext(ctx, "Sandbox restart failed: malformed restart command or restarts not configured", "gateway", g.Name, "sandbox", cmd.Sandbox, "phase", cmd.State, "restartConfigured", c.restart != nil)
		out.State = "failed"
		return
	}
	list, err := c.supervisors(ctx, g)
	if err != nil {
		slog.WarnContext(ctx, "Sandbox restart observation will retry", "gateway", g.Name, "sandbox", cmd.Sandbox, "phase", cmd.State, "error", err)
		return
	}
	c.mu.RLock()
	fresh := c.connected[g.Name]
	exposureOff := c.managed && c.disabled[g.Name]
	c.mu.RUnlock()
	original := false
	for _, s := range list {
		if s.name != cmd.Sandbox {
			continue
		}
		if s.id != id || s.image != expected {
			slog.WarnContext(ctx, "Sandbox restart failed: the sandbox identity or supervisor image changed since review", "gateway", g.Name, "sandbox", cmd.Sandbox, "phase", cmd.State)
			out.State = "failed"
			return
		}
		if s.version != uid && (s.listener || exposureOff) {
			out.State = "ready"
			return
		}
		// A supervisor with the listener is restarted only to load a
		// renewed listener certificate (OSG-SVCX-26).
		if s.version == uid && s.listener && s.certificate == "" && !c.listenerChecked(types.UID(uid)) {
			// After a controller restart the served certificate has not
			// been checked yet; observe again instead of failing.
			return
		}
		if s.version != uid || (s.listener && s.certificate == "") {
			slog.WarnContext(ctx, "Sandbox restart failed: the supervisor was replaced or no longer needs a restart", "gateway", g.Name, "sandbox", cmd.Sandbox, "phase", cmd.State)
			out.State = "failed"
			return
		}
		original = s.restartAllowed
	}
	if cmd.State == "verifying" {
		slog.DebugContext(ctx, "Sandbox restart still verifying the replacement supervisor", "gateway", g.Name, "sandbox", cmd.Sandbox)
		return
	}
	mayStop := original && fresh && c.isEnabled(g.Name)
	// Even after a lost stop response, never start under a different
	// configuration. The original pod may no longer exist in this phase.
	// A restart that can neither stop nor start needs no image check: it
	// only observes whether a stop was already issued.
	if cmd.State == "starting" || mayStop {
		configured, err := c.configuredSupervisorImage(ctx, g)
		if err != nil {
			slog.WarnContext(ctx, "Sandbox restart waits for the configured supervisor image", "gateway", g.Name, "sandbox", cmd.Sandbox, "phase", cmd.State, "error", err)
			return
		}
		if digestID(configured) != expected {
			slog.WarnContext(ctx, "Sandbox restart failed: the configured supervisor image differs from the reviewed image", "gateway", g.Name, "sandbox", cmd.Sandbox, "phase", cmd.State)
			out.State = "failed"
			return
		}
	}
	state, err := c.restart(ctx, g.GatewayNamespace, cmd.Sandbox, id, cmd.Operation, cmd.State, mayStop)
	if err != nil {
		slog.WarnContext(ctx, "Sandbox restart reconciliation will retry", "gateway", g.Name, "sandbox", cmd.Sandbox, "phase", cmd.State, "code", status.Code(err), "error", redactError(err))
		return
	}
	out.State = state
}
