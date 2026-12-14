package ciProviders

import (
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/util"
)

func ConvertCIProvider(r openapi.CIProvider) *CIProvider {
	c := &CIProvider{
		Meta: api.Meta{
			ID: util.NilToEmptyString(r.Id),
		},
		Name:     util.NilToEmptyString(r.Name),
		Forge:    r.Forge,
		Issuer:   r.Issuer,
		JwksUrl:  r.JwksUrl,
		Audience: r.Audience,
		IdpAlias: util.NilToEmptyString(r.IdpAlias),
	}
	if r.CreatedAt != nil {
		c.CreatedAt = *r.CreatedAt
		c.UpdatedAt = *r.UpdatedAt
	}
	if r.Status != nil {
		c.StatusIdpAlias = r.Status.IdpAlias
	}
	return c
}

// PresentCIProvider renders a CIProvider for REST. status holds the realized
// IdP alias and the control-plane conditions (PLAT-DATA-24); it is omitted when
// neither is set. A stored conditions value that does not parse is an error.
func PresentCIProvider(p *CIProvider) (openapi.CIProvider, *errors.ServiceError) {
	reference := presenters.PresentReference(p.ID, p)
	result := openapi.CIProvider{
		Id:        reference.Id,
		Kind:      reference.Kind,
		Href:      reference.Href,
		CreatedAt: openapi.PtrTime(p.CreatedAt),
		UpdatedAt: openapi.PtrTime(p.UpdatedAt),
		Name:      openapi.PtrString(p.Name),
		Forge:     p.Forge,
		Issuer:    p.Issuer,
		JwksUrl:   p.JwksUrl,
		Audience:  p.Audience,
	}
	if p.IdpAlias != "" {
		result.IdpAlias = openapi.PtrString(p.IdpAlias)
	}
	conditions, err := decodeConditions(p.Conditions)
	if err != nil {
		return openapi.CIProvider{}, errors.GeneralError("unable to present CIProvider %s: %s", p.ID, err)
	}
	if p.StatusIdpAlias != nil || len(conditions) > 0 {
		status := &openapi.CIProviderAllOfStatus{IdpAlias: p.StatusIdpAlias}
		for _, c := range conditions {
			status.Conditions = append(status.Conditions, openapi.CIProviderCondition{
				Type:               c.Type,
				Status:             c.Status,
				Reason:             c.Reason,
				Message:            c.Message,
				LastTransitionTime: c.LastTransitionTime,
			})
		}
		result.Status = status
	}
	return result, nil
}
