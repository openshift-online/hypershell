package ciTrusts

import (
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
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
		Role:                   t.Role,
		RepositoryId:           t.RepositoryID,
		SourceCommitSha:        *openapi.NewNullableString(t.SourceCommitSha),
		RegisteredRepositoryId: openapi.PtrString(t.RegisteredRepositoryID),
		RepositoryRegistration: openapi.PtrString(t.RepositoryRegistration),
		EnforceWouldBlock:      enforceWouldBlock(t),
	}
	if t.StatusExchangeEndpoint != nil || t.StatusWorkspace != nil || t.StatusWorkflowHint != nil {
		result.Status = &openapi.CITrustAllOfStatus{
			ExchangeEndpoint: t.StatusExchangeEndpoint,
			Workspace:        t.StatusWorkspace,
			WorkflowHint:     t.StatusWorkflowHint,
		}
	}
	return result
}

// enforceWouldBlock is never null: an empty list when the trust is verified.
func enforceWouldBlock(t *CITrust) []string {
	if t.EnforceWouldBlock == nil {
		return []string{}
	}
	return t.EnforceWouldBlock
}
