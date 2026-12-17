package gateways

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type supervisor struct {
	Sandbox        string `json:"sandbox"`
	Version        string `json:"version"`
	RestartAllowed bool   `json:"restart_allowed"`
	Reason         string `json:"reason,omitempty"`
}

// Restart rejections carry a stable reason code (OSG-SVCX-17.04).
var (
	errRestartPending = errors.New("another sandbox restart is in progress")
)

type restart struct {
	supervisor
	State     string `json:"state"`
	Operation string `json:"operation,omitempty"`
	At        int64  `json:"at"`
}

func (r restart) pending() bool {
	return r.State == "queued" || r.State == "restarting" || r.State == "starting" || r.State == "verifying"
}

// Each locked heartbeat commits the next phase before returning it. Repeated
// deliveries use the same operation ID until the controller observes readiness.
func syncRestarts(row snapshot, req *pb.SyncServicesRequest, active bool, reply *pb.SyncServicesResponse, now time.Time) (string, string, error) {
	var action restart
	if err := json.Unmarshal([]byte(row.Restart), &action); err != nil {
		return "", "", fmt.Errorf("decode restart state for gateway %s: %w", row.GatewayID, err)
	}
	affected := []supervisor{}
	if active {
		for _, s := range req.MissingListeners {
			if s == nil || s.GetSandbox() == "" || len(s.Sandbox) > 253 || s.Version == "" || len(s.Version) > 128 || (s.GetReason() != "" && !reasonCode.MatchString(s.GetReason())) {
				// Invalid input is not retried by the controller.
				return "", "", status.Error(codes.InvalidArgument, "invalid supervisor")
			}
			affected = append(affected, supervisor{s.Sandbox, s.Version, s.RestartAllowed, s.GetReason()})
		}
	}
	age := now.Sub(time.Unix(action.At, 0))
	switch {
	case action.State == "queued":
		if !active || age >= heartbeatTTL {
			action.State = "failed"
			break
		}
		for _, s := range affected {
			if s.RestartAllowed && s == action.supervisor {
				action.State = "restarting"
				break
			}
		}
	case action.pending():
		r := req.Result
		if action.Operation == "" || age >= 15*time.Minute {
			action.State = "failed"
			action.At = now.Unix()
		} else if r != nil && r.Operation == action.Operation && r.Version == action.Version && r.Sandbox == action.Sandbox {
			switch r.State {
			case "ready", "failed":
				action.State = r.State
				action.At = now.Unix()
			case "starting":
				if action.State == "restarting" {
					action.State = r.State
				}
			case "verifying":
				action.State = r.State
			}
		}
	case age > time.Minute:
		action = restart{}
	}
	if action.pending() && action.State != "queued" {
		reply.Restart = &pb.SupervisorRestart{Sandbox: action.Sandbox, Version: action.Version, Operation: action.Operation, State: action.State}
	}
	list, _ := json.Marshal(affected)
	state, _ := json.Marshal(action)
	return string(list), string(state), nil
}

var errUnsupportedRestart = errors.New("supervisor digest unverified")

func requestRestart(w http.ResponseWriter, r *http.Request, db *gorm.DB, id string) {
	var in struct {
		Sandbox string `json:"sandbox"`
		Version string `json:"version"`
		Confirm bool   `json:"confirm"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || !in.Confirm || in.Sandbox == "" || in.Version == "" {
		serviceError(w, http.StatusBadRequest, "missing_confirmation", "sandbox, version and confirm=true are required")
		return
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		var row snapshot
		if err := tx.Table("gateway_services").Clauses(clause.Locking{Strength: "UPDATE"}).Where("gateway_id = ? AND connected AND seen > ? AND EXISTS (SELECT 1 FROM gateways WHERE id = ? AND deleted_at IS NULL AND workspace_mode = 'managed' AND service_discovery_enabled IS NOT FALSE)", id, time.Now().Add(-heartbeatTTL), id).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errInventoryUnavailable
			}
			return err
		}
		var affected []supervisor
		var current restart
		if json.Unmarshal([]byte(row.Restart), &current) != nil || json.Unmarshal([]byte(row.Supervisors), &affected) != nil {
			return fmt.Errorf("decode restart state for gateway %s", id)
		}
		if current.pending() {
			if current.Sandbox == in.Sandbox && current.Version == in.Version {
				return nil
			}
			return errRestartPending
		}
		for _, s := range affected {
			if s.Sandbox == in.Sandbox && s.Version == in.Version {
				if !s.RestartAllowed {
					return errUnsupportedRestart
				}
				state, _ := json.Marshal(restart{supervisor: s, State: "queued", At: time.Now().Unix(), Operation: rand.Text()})
				return tx.Table("gateway_services").Where("gateway_id = ?", id).Update("restart", string(state)).Error
			}
		}
		return errStaleVersion
	})
	switch {
	case err == nil:
	case errors.Is(err, errUnsupportedRestart):
		serviceError(w, http.StatusConflict, "unsupported", "The supervisor image cannot be verified. Create a compatible gateway to expose services.")
		return
	case errors.Is(err, errStaleVersion):
		serviceError(w, http.StatusConflict, "stale_version", "The reviewed supervisor version is no longer current. Refresh and review again.")
		return
	case errors.Is(err, errRestartPending):
		serviceError(w, http.StatusConflict, "restart_pending", "Another sandbox restart is in progress.")
		return
	case errors.Is(err, errInventoryUnavailable):
		// A stale or disconnected inventory, or exposure turned off, is a
		// conflict with the reviewed state, as for a policy change
		// (OSG-SVCX-17, OSG-SVCX-16).
		serviceError(w, http.StatusConflict, "inventory_unavailable", "Service exposure is not enabled or the controller is disconnected. Retry when the gateway reports services.")
		return
	default:
		slog.ErrorContext(r.Context(), "Record sandbox restart failed", "gateway_id", id, "error", err)
		serviceError(w, http.StatusServiceUnavailable, "inventory_unavailable", "The restart could not be recorded. Retry later.")
		return
	}
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]bool{"accepted": true})
}
