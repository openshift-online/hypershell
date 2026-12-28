package ciTrusts

import (
	"bytes"
	"encoding/json"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"gorm.io/gorm"
)

type CITrust struct {
	api.Meta
	// Name is the queryable find-by-name key (SDLC-CONF-13). It defaults to a
	// stable identity derived from ci_provider_id/gateway_id/role when a client
	// does not supply one. A PARTIAL UNIQUE index (live rows only) makes find-by-name
	// resolve exactly one live row (an ambiguous name would make hsctl apply resolve
	// the wrong record) while leaving a soft-deleted row's lingering name free, so a
	// reconcile can re-apply a deleted CITrust without a 409. The index is created by
	// migrationAddName, NOT by a model-level uniqueIndex tag: a full tag would make
	// CreateTable build a full index covering deleted rows (SDLC-CONF-13, FINDING 1).
	Name string `json:"name"`
	// The gorm column tag pins the snake_case name; GORM's default naming would
	// mangle the CI initialism to "c_iprovider_id", which the migration never
	// created (SDLC-CONF-08).
	CIProviderID        string  `json:"ci_provider_id" gorm:"column:ci_provider_id;index"`
	GatewayID           string  `json:"gateway_id" gorm:"column:gateway_id;index"`
	SubjectRepository   *string `json:"subject_repository"`
	SubjectProjectPath  *string `json:"subject_project_path"`
	SubjectRef          *string `json:"subject_ref"`
	SubjectEnvironment  *string `json:"subject_environment"`
	SubjectRefProtected *bool   `json:"subject_ref_protected"`
	// SubjectWorkflowRef matches the GitHub job_workflow_ref claim (PLAT-DATA-25).
	SubjectWorkflowRef *string `json:"subject_workflow_ref" gorm:"column:subject_workflow_ref"`
	// SubjectEvents is the GitHub event allowlist (PLAT-DATA-25, "Event
	// rule"), stored sorted as a JSON array. NULL means not set, so the
	// default list applies at the broker.
	SubjectEvents *[]string `json:"subject_events" gorm:"column:subject_events;serializer:json;type:jsonb"`
	Role          string    `json:"role"`
	// RepositoryID is the ownership mark set by the control-plane declarative
	// import reconciler (SEC-RBAC-26, PLAT-DATA-25). It is NULL for a CITrust
	// created directly over REST or hsctl apply, and carries the owning
	// Repository id for an imported trust so prune is scoped per-Repository. It is
	// set server-side from trusted metadata, never from a client request body.
	RepositoryID *string `json:"repository_id" gorm:"column:repository_id;index"`
	// SourceCommitSha is the 40-hex commit from which the declarative .hypershell
	// import last created or changed this resource (PLAT-DATA-11, "Source commit").
	// It is read-only: set server-side only from the import metadata
	// (x-hypershell-import-commit-sha), never from a client body, and nil for a
	// resource created directly through the REST API or hsctl apply.
	SourceCommitSha *string `json:"source_commit_sha" gorm:"column:source_commit_sha"`
	// SourcePath is the repository-relative path of the file that declared this
	// resource at SourceCommitSha (PLAT-DATA-11, "Source path"). It is read-only:
	// set server-side only from the source_path of an import write, never from a
	// client body; empty when no file of the repository declared it, and nil for a
	// resource created directly through the REST API or hsctl apply.
	SourcePath             *string `json:"source_path" gorm:"column:source_path"`
	StatusExchangeEndpoint *string `json:"status_exchange_endpoint"`
	StatusWorkspace        *string `json:"status_workspace"`
	StatusWorkflowHint     *string `json:"status_workflow_hint"`
	// RegisteredRepositoryID is the Verified Repository that the subject names,
	// found by the repository lookup or set by the link on verification
	// (PLAT-DATA-42). It is empty when there is none. No client value sets it.
	RegisteredRepositoryID string `json:"registered_repository_id" gorm:"column:registered_repository_id"`
	// RepositoryRegistration and EnforceWouldBlock are computed at read time
	// from the registered Repository (PLAT-DATA-42); they are not stored.
	RepositoryRegistration string   `json:"repository_registration" gorm:"-"`
	EnforceWouldBlock      []string `json:"enforce_would_block" gorm:"-"`
	// The revocation context is recorded on the soft-deleted row (the
	// tombstone) in the delete transaction, each value as it was at the time of
	// the delete (ci-trust-ext-api.spec.md PLAT-CITR-29). It is NULL on a live
	// row and never appears in REST: the REST presenter does not copy it and
	// the search fields do not list it.
	RevocationState           *string `json:"-" gorm:"column:revocation_state"`
	RevocationClusterID       *string `json:"-" gorm:"column:revocation_cluster_id"`
	RevocationGatewayClientID *string `json:"-" gorm:"column:revocation_gateway_client_id"`
	RevocationForge           *string `json:"-" gorm:"column:revocation_forge"`
	RevocationIdpAlias        *string `json:"-" gorm:"column:revocation_idp_alias"`
}

// Revocation states of a CITrust tombstone (PLAT-CITR-29).
const (
	RevocationStatePending   = "pending"
	RevocationStateFinalized = "finalized"
)

// RevocationContext is the revocation context that a delete records on the
// tombstone (PLAT-CITR-29).
type RevocationContext struct {
	State           string
	ClusterID       string
	GatewayClientID string
	Forge           string
	IdpAlias        string
}

// IsTombstone reports whether the row is soft-deleted.
func (c *CITrust) IsTombstone() bool { return c.DeletedAt.Valid }

// IsRealized reports whether a control plane has reported the trust realized:
// it writes the status fields only after the trust is fully realized
// (PLAT-CITR-06). A trust without any status was never reported realized, so
// its delete records a finalized tombstone (PLAT-CITR-29, "Tombstone").
func (c *CITrust) IsRealized() bool {
	return nonEmpty(c.StatusExchangeEndpoint) || nonEmpty(c.StatusWorkspace) || nonEmpty(c.StatusWorkflowHint)
}

func nonEmpty(s *string) bool { return s != nil && *s != "" }

// TableName pins the table to the clean plural "ci_trusts" that the OpenAPI
// path and the ci_providers delete-guard DAO use, rather than GORM's mangled
// default "c_itrusts" (SDLC-CONF-08).
func (CITrust) TableName() string { return "ci_trusts" }

type CITrustList []*CITrust

// CITrustPatchRequest is the body of a REST PATCH. It accepts the nested
// subject object of the OpenAPI contract (subject.repository, ...,
// subject.events) and the flat subject_* fields that earlier clients send. nil
// means "unchanged" for every field.
type CITrustPatchRequest struct {
	SubjectRepository   *string `json:"subject_repository"`
	SubjectProjectPath  *string `json:"subject_project_path"`
	SubjectRef          *string `json:"subject_ref"`
	SubjectEnvironment  *string `json:"subject_environment"`
	SubjectRefProtected *bool   `json:"subject_ref_protected"`
	SubjectWorkflowRef  *string `json:"subject_workflow_ref"`
	// SubjectEvents replaces the stored list when set (PLAT-DATA-25).
	SubjectEvents *[]string            `json:"subject_events"`
	Subject       *CITrustPatchSubject `json:"subject"`
	Role          *string              `json:"role"`
	// EventsNull is true when the body sets subject.events (or
	// subject_events) to JSON null, which PLAT-DATA-25 refuses with 400.
	EventsNull bool `json:"-"`
}

// CITrustPatchSubject is the nested subject of a REST PATCH.
type CITrustPatchSubject struct {
	Repository   *string   `json:"repository"`
	ProjectPath  *string   `json:"project_path"`
	Ref          *string   `json:"ref"`
	Environment  *string   `json:"environment"`
	RefProtected *bool     `json:"ref_protected"`
	WorkflowRef  *string   `json:"workflow_ref"`
	Events       *[]string `json:"events"`
}

// UnmarshalJSON decodes the body and records whether it sets the event list
// to JSON null: encoding/json decodes null and an absent key to the same nil
// pointer, and only the absent key keeps the stored list.
func (p *CITrustPatchRequest) UnmarshalJSON(data []byte) error {
	type plain CITrustPatchRequest
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*p = CITrustPatchRequest(decoded)
	var raw struct {
		SubjectEvents json.RawMessage `json:"subject_events"`
		Subject       json.RawMessage `json:"subject"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if isJSONNull(raw.SubjectEvents) {
		p.EventsNull = true
	}
	if len(raw.Subject) > 0 && !isJSONNull(raw.Subject) {
		var subject struct {
			Events json.RawMessage `json:"events"`
		}
		if err := json.Unmarshal(raw.Subject, &subject); err != nil {
			return err
		}
		if isJSONNull(subject.Events) {
			p.EventsNull = true
		}
	}
	return nil
}

// isJSONNull reports whether a present raw value is the JSON literal null.
// An absent key leaves the raw message empty.
func isJSONNull(raw json.RawMessage) bool {
	return len(raw) > 0 && string(bytes.TrimSpace(raw)) == "null"
}

func (d *CITrust) BeforeCreate(tx *gorm.DB) error {
	if d.ID == "" {
		d.ID = api.NewID()
	}
	// Guarantee a find-by-name key on every row regardless of entry path (REST or
	// gRPC). When a client does not supply a name, derive a stable identity from
	// the composite identity columns. This mirrors the migration backfill for
	// pre-existing rows (SDLC-CONF-13).
	if d.Name == "" {
		d.Name = DeriveName(d.CIProviderID, d.GatewayID, d.Role)
	}
	return nil
}

// DeriveName builds the default find-by-name key for a CITrust from its composite
// identity (ci_provider_id/gateway_id/role). The migration backfill derives the
// same shape for pre-existing rows so new and old rows resolve identically.
func DeriveName(ciProviderID, gatewayID, role string) string {
	return ciProviderID + "/" + gatewayID + "/" + role
}

// Subject returns the forge-discriminated claim matcher the trust declares
// (PLAT-DATA-25), for validation against the CIProvider forge and for claim
// matching.
func (d *CITrust) Subject() cisubject.Subject {
	return cisubject.Subject{
		Repository:   d.SubjectRepository,
		ProjectPath:  d.SubjectProjectPath,
		Ref:          d.SubjectRef,
		Environment:  d.SubjectEnvironment,
		WorkflowRef:  d.SubjectWorkflowRef,
		RefProtected: d.SubjectRefProtected,
		Events:       d.SubjectEvents,
	}
}
