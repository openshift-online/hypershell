package gatewaydb

import (
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"google.golang.org/protobuf/proto"

	openshellv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
)

// ObjectsTable is OpenShell's single object store table.
const ObjectsTable = "objects"

// DefaultWorkspace is the workspace OpenShell uses when a row names none.
const DefaultWorkspace = "default"

// SandboxDefinition is one sandbox read from the database item
// (GTW-BKP-13): its stored definition and its service endpoints.
type SandboxDefinition struct {
	Workspace string
	Name      string
	Sandbox   *openshellv1.Sandbox
	Services  []*openshellv1.ServiceEndpoint
}

type objectRow struct {
	id, objectType, name, workspace string
	payload                         []byte
}

// Sandboxes returns every sandbox stored in the dump's objects table, sorted
// by workspace and name. A dump without that table has no sandboxes.
func (d *Dump) Sandboxes() ([]SandboxDefinition, error) {
	data := d.Data[ObjectsTable]
	if data == nil {
		return nil, nil
	}
	col := map[string]int{}
	for i, c := range data.Columns {
		col[c] = i
	}
	for _, required := range []string{"object_type", "payload"} {
		if _, ok := col[required]; !ok {
			return nil, fmt.Errorf("objects table has no %s column", required)
		}
	}
	cell := func(row []*string, name string) string {
		i, ok := col[name]
		if !ok || i >= len(row) || row[i] == nil {
			return ""
		}
		return *row[i]
	}

	var sandboxes []objectRow
	var services []objectRow
	for idx, row := range data.Rows {
		objectType := cell(row, "object_type")
		if objectType != "sandbox" && objectType != "service_endpoint" {
			continue
		}
		payload, err := decodeBytea(cell(row, "payload"))
		if err != nil {
			return nil, fmt.Errorf("objects row %d: %w", idx, err)
		}
		workspace := cell(row, "workspace")
		if workspace == "" {
			workspace = DefaultWorkspace
		}
		r := objectRow{id: cell(row, "id"), objectType: objectType, name: cell(row, "name"), workspace: workspace, payload: payload}
		if objectType == "sandbox" {
			sandboxes = append(sandboxes, r)
		} else {
			services = append(services, r)
		}
	}

	opts := proto.UnmarshalOptions{DiscardUnknown: true}
	type decodedService struct {
		workspace string
		endpoint  *openshellv1.ServiceEndpoint
	}
	var endpoints []decodedService
	for _, r := range services {
		ep := &openshellv1.ServiceEndpoint{}
		if err := opts.Unmarshal(r.payload, ep); err != nil {
			return nil, fmt.Errorf("decode service endpoint %s: payload is not a ServiceEndpoint", r.id)
		}
		endpoints = append(endpoints, decodedService{workspace: r.workspace, endpoint: ep})
	}

	out := make([]SandboxDefinition, 0, len(sandboxes))
	for _, r := range sandboxes {
		sb := &openshellv1.Sandbox{}
		if err := opts.Unmarshal(r.payload, sb); err != nil {
			return nil, fmt.Errorf("decode sandbox %s: payload is not a Sandbox", r.id)
		}
		name := r.name
		if name == "" {
			name = sb.GetMetadata().GetName()
		}
		id := sb.GetMetadata().GetId()
		if id == "" {
			id = r.id
		}
		def := SandboxDefinition{Workspace: r.workspace, Name: name, Sandbox: sb}
		for _, ep := range endpoints {
			e := ep.endpoint
			if (e.GetSandboxId() != "" && e.GetSandboxId() == id) ||
				(e.GetSandboxId() == "" && e.GetSandbox() == name && ep.workspace == r.workspace) {
				def.Services = append(def.Services, e)
			}
		}
		sort.Slice(def.Services, func(i, j int) bool { return def.Services[i].GetName() < def.Services[j].GetName() })
		out = append(out, def)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Workspace != out[j].Workspace {
			return out[i].Workspace < out[j].Workspace
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// decodeBytea decodes the hex text form of a bytea value (\x...).
func decodeBytea(text string) ([]byte, error) {
	hexText, ok := strings.CutPrefix(text, `\x`)
	if !ok {
		return nil, fmt.Errorf("payload is not in bytea hex format")
	}
	b, err := hex.DecodeString(hexText)
	if err != nil {
		return nil, fmt.Errorf("payload is not valid bytea hex")
	}
	return b, nil
}
