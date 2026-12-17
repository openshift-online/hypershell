package appsverifier

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsedge"
)

// Only the first protected route of each gateway carries its trust bundle.
// Never inherit trust from another gateway, installation, or previous snapshot.
// The compact field names leave room for 4096 ordinary routes in one RPC.
type policyRow struct {
	Host       string    `json:"h"`
	Gateway    string    `json:"g"`
	Workspace  string    `json:"w"`
	Sandbox    string    `json:"s"`
	Service    string    `json:"n"`
	Version    string    `json:"v"`
	Generation string    `json:"r"`
	PodUID     string    `json:"p"`
	SandboxID  string    `json:"id"`
	IP         string    `json:"ip"`
	Public     bool      `json:"public,omitempty"`
	Until      time.Time `json:"until"`
	ProxyCA    []byte    `json:"ca,omitempty"`
}

type wirePolicy struct {
	Receipt      int64 `json:",omitempty"`
	Installation string
	IssuedAt     time.Time
	ClientCert   []byte
	Routes       policyRows
}

const maxPolicyRows = 4096

var errPolicyWire = errors.New("invalid or oversized application policy")

type policyRows []policyRow

// Bound allocation before growing a slice from an untrusted array of rows.
// The outer decoder has already validated the complete JSON value.
func (rows *policyRows) UnmarshalJSON(data []byte) error {
	if bytes.Equal(data, []byte("null")) {
		*rows = nil
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if token, err := d.Token(); err != nil || token != json.Delim('[') {
		return errPolicyWire
	}
	result := policyRows{}
	for d.More() {
		var row policyRow
		if len(result) >= maxPolicyRows || d.Decode(&row) != nil {
			return errPolicyWire
		}
		result = append(result, row)
	}
	*rows = result
	return nil
}

// Check the entire PEM input, including concatenated rotation bundles.
// pem.Decode alone accepts arbitrary preceding and trailing material.
func onlyCertificates(data []byte) bool {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return false
	}
	for len(data) > 0 {
		block, rest := pem.Decode(data)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 ||
			!bytes.HasPrefix(data, []byte("-----BEGIN CERTIFICATE-----")) ||
			bytes.Count(data[:len(data)-len(rest)], []byte("-----BEGIN ")) != 1 {
			return false
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return false
		}
		data = bytes.TrimSpace(rest)
	}
	return true
}

// MarshalJSON sends one complete replacement or fails. The transport also
// checks the size of the full request, including its workload identities.
func (p Publication) MarshalJSON() ([]byte, error) {
	s := p.Snapshot
	if len(s.Routes) > maxPolicyRows || len(p.ClientCert) > maxRequest || !onlyCertificates(p.ClientCert) {
		return nil, errPolicyWire
	}
	wire := wirePolicy{Receipt: p.Receipt, Installation: s.Installation, IssuedAt: s.IssuedAt, ClientCert: p.ClientCert}
	if s.Routes != nil {
		wire.Routes = make(policyRows, 0, len(s.Routes))
	}
	roots := make(map[string][]byte)
	budget := maxRequest - len(p.ClientCert)
	for _, r := range s.Routes {
		// Explicit conversions require any future policy field to be reviewed
		// here before it can cross the wire.
		row := policyRow(r)
		row.ProxyCA = nil
		budget -= len(r.Host) + len(r.Gateway) + len(r.Workspace) + len(r.Sandbox) + len(r.Service) + len(r.Version) + len(r.Generation) + len(r.PodUID) + len(r.SandboxID) + len(r.IP)
		switch root := roots[r.Gateway]; {
		case r.Public:
			if len(r.ProxyCA) != 0 {
				return nil, errPolicyWire
			}
		case root == nil:
			budget -= len(r.ProxyCA)
			if budget < 0 || !onlyCertificates(r.ProxyCA) {
				return nil, errPolicyWire
			}
			roots[r.Gateway] = r.ProxyCA
			row.ProxyCA = r.ProxyCA
		case !bytes.Equal(root, r.ProxyCA):
			return nil, errPolicyWire
		}
		if budget < 0 {
			return nil, errPolicyWire
		}
		wire.Routes = append(wire.Routes, row)
	}
	data, err := json.Marshal(wire)
	if err != nil || len(data) > maxRequest {
		return nil, errPolicyWire
	}
	return data, nil
}

// UnmarshalJSON installs no partial result on errors. The engine separately
// verifies the binding, deadline, and installation before accepting a policy.
func (p *Publication) UnmarshalJSON(data []byte) error {
	var wire wirePolicy
	if len(data) > maxRequest || decode(data, &wire) != nil || !onlyCertificates(wire.ClientCert) {
		return errPolicyWire
	}
	s := appsedge.Snapshot{Installation: wire.Installation, IssuedAt: wire.IssuedAt}
	if wire.Routes != nil {
		s.Routes = make([]appsedge.Route, 0, len(wire.Routes))
	}
	roots := make(map[string][]byte)
	for _, row := range wire.Routes {
		r := appsedge.Route(row)
		if row.ProxyCA != nil {
			if row.Public || roots[row.Gateway] != nil || !onlyCertificates(row.ProxyCA) {
				return errPolicyWire
			}
			roots[row.Gateway] = row.ProxyCA
		}
		if !row.Public {
			r.ProxyCA = roots[row.Gateway]
			if r.ProxyCA == nil {
				return errPolicyWire
			}
		}
		s.Routes = append(s.Routes, r)
	}
	*p = Publication{Receipt: wire.Receipt, Snapshot: s, ClientCert: wire.ClientCert}
	return nil
}
