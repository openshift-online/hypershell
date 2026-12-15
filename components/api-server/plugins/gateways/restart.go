package gateways

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type supervisor struct {
	Sandbox        string `json:"sandbox"`
	Version        string `json:"version"`
	RestartAllowed bool   `json:"restart_allowed"`
}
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
func syncRestarts(row snapshot, req *pb.SyncServicesRequest, reply *pb.SyncServicesResponse, now time.Time) (string, string, error) {
	var action restart
	if err := json.Unmarshal([]byte(row.Restart), &action); err != nil {
		return "", "", err
	}
	affected := []supervisor{}
	if reply.Enabled && req.Connected {
		for _, s := range req.MissingListeners {
			if s.GetSandbox() == "" || len(s.Sandbox) > 253 || s.Version == "" || len(s.Version) > 128 {
				return "", "", errors.New("invalid supervisor")
			}
			affected = append(affected, supervisor{s.Sandbox, s.Version, s.RestartAllowed})
		}
	}
	age := now.Sub(time.Unix(action.At, 0))
	switch {
	case action.State == "queued":
		if !reply.Enabled || age >= heartbeatTTL {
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

func requestRestart(w http.ResponseWriter, r *http.Request, db *gorm.DB, id string) {
	var in struct {
		Sandbox        string `json:"sandbox"`
		Version        string `json:"version"`
		RestartAllowed bool   `json:"restart_allowed"`
		Confirm        bool   `json:"confirm"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || !in.Confirm || in.Sandbox == "" || in.Version == "" {
		w.WriteHeader(400)
		return
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		var row snapshot
		if err := tx.Table("gateway_services").Clauses(clause.Locking{Strength: "UPDATE"}).Where("gateway_id = ? AND connected AND seen > ? AND EXISTS (SELECT 1 FROM gateways WHERE id = ? AND deleted_at IS NULL AND workspace_mode = 'managed' AND service_discovery_enabled)", id, time.Now().Add(-heartbeatTTL), id).Take(&row).Error; err != nil {
			return err
		}
		var affected []supervisor
		var current restart
		if json.Unmarshal([]byte(row.Restart), &current) != nil || json.Unmarshal([]byte(row.Supervisors), &affected) != nil {
			return gorm.ErrRecordNotFound
		}
		if current.pending() {
			if current.Sandbox == in.Sandbox && current.Version == in.Version {
				return nil
			}
			return gorm.ErrRecordNotFound
		}
		for _, s := range affected {
			if s.RestartAllowed && s.Sandbox == in.Sandbox && s.Version == in.Version {
				state, _ := json.Marshal(restart{supervisor: s, State: "queued", At: time.Now().Unix(), Operation: rand.Text()})
				return tx.Table("gateway_services").Where("gateway_id = ?", id).Update("restart", string(state)).Error
			}
		}
		return gorm.ErrRecordNotFound
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		w.WriteHeader(409)
		return
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]bool{"accepted": true})
}
