package ciTrusts

import (
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/util"
)

func ConvertCITrust(r openapi.CITrust) *CITrust {
	c := &CITrust{
		Meta: api.Meta{
			ID: util.NilToEmptyString(r.Id),
		},
		Name:                util.NilToEmptyString(r.Name),
		CIProviderID:        r.CiProviderId,
		GatewayID:           r.GatewayId,
		SubjectRepository:   r.Subject.Repository,
		SubjectProjectPath:  r.Subject.ProjectPath,
		SubjectRef:          r.Subject.Ref,
		SubjectEnvironment:  r.Subject.Environment,
		SubjectRefProtected: r.Subject.RefProtected,
		SubjectWorkflowRef:  r.Subject.WorkflowRef,
		Role:                r.Role,
	}
	if r.CreatedAt != nil {
		c.CreatedAt = *r.CreatedAt
		c.UpdatedAt = *r.UpdatedAt
	}
	if r.Status != nil {
		c.StatusExchangeEndpoint = r.Status.ExchangeEndpoint
		c.StatusWorkspace = r.Status.Workspace
		c.StatusWorkflowHint = r.Status.WorkflowHint
	}
	return c
}

func PresentCITrust(t *CITrust) openapi.CITrust {
	reference := presenters.PresentReference(t.ID, t)
	result := openapi.CITrust{
		Id:           reference.Id,
		Kind:         reference.Kind,
		Href:         reference.Href,
		CreatedAt:    openapi.PtrTime(t.CreatedAt),
		UpdatedAt:    openapi.PtrTime(t.UpdatedAt),
		Name:         openapi.PtrString(t.Name),
		CiProviderId: t.CIProviderID,
		GatewayId:    t.GatewayID,
		Subject: openapi.CITrustAllOfSubject{
			Repository:   t.SubjectRepository,
			ProjectPath:  t.SubjectProjectPath,
			Ref:          t.SubjectRef,
			Environment:  t.SubjectEnvironment,
			RefProtected: t.SubjectRefProtected,
			WorkflowRef:  t.SubjectWorkflowRef,
		},
		Role:         t.Role,
		RepositoryId: t.RepositoryID,
	}
	if t.StatusExchangeEndpoint != nil || t.StatusWorkspace != nil || t.StatusWorkflowHint != nil {
		result.Status = &openapi.CITrustAllOfStatus{
			ExchangeEndpoint: t.StatusExchangeEndpoint,
			Workspace:        t.StatusWorkspace,
			WorkflowHint:     t.StatusWorkflowHint,
		}
	}
	if !t.SubjectIDs.IsZero() {
		result.SubjectIds = presentSubjectIDs(t.SubjectIDs)
	}
	return result
}

// presentSubjectIDs returns the read-only immutable forge IDs (PLAT-DATA-25).
// ConvertCITrust never reads them: the server resolves them from the forge.
func presentSubjectIDs(ids cisubject.IDs) *openapi.CITrustAllOfSubjectIds {
	return &openapi.CITrustAllOfSubjectIds{
		RepositoryId:      optionalString(ids.RepositoryID),
		RepositoryOwnerId: optionalString(ids.RepositoryOwnerID),
		ProjectId:         optionalString(ids.ProjectID),
		NamespaceId:       optionalString(ids.NamespaceID),
	}
}

func optionalString(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
