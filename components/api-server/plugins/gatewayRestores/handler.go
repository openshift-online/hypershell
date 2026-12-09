package gatewayRestores

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/handlers"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// gatewayRestoreHandler serves the GatewayRestore REST API. The RBAC middleware
// admits only platform:admin, for every method and the rebuild action
// (SEC-RBAC-38).
type gatewayRestoreHandler struct {
	service GatewayRestoreService
	generic services.GenericService
}

func NewGatewayRestoreHandler(service GatewayRestoreService, generic services.GenericService) *gatewayRestoreHandler {
	return &gatewayRestoreHandler{service: service, generic: generic}
}

func (h *gatewayRestoreHandler) List(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			listArgs := services.NewListArguments(r.URL.Query())
			var items []GatewayRestore
			paging, err := h.generic.List(r.Context(), "id", listArgs, &items)
			if err != nil {
				return nil, err
			}
			kind := "GatewayRestoreList"
			page, size, total := int32(paging.Page), int32(paging.Size), int32(paging.Total)
			list := openapi.GatewayRestoreList{Kind: &kind, Page: &page, Size: &size, Total: &total, Items: []openapi.GatewayRestore{}}
			for i := range items {
				list.Items = append(list.Items, PresentGatewayRestore(&items[i]))
			}
			if listArgs.Fields != nil {
				return presenters.SliceFilter(listArgs.Fields, list.Items)
			}
			return list, nil
		},
	}
	handlers.HandleList(w, r, cfg)
}

func (h *gatewayRestoreHandler) Get(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			item, err := h.service.Get(r.Context(), mux.Vars(r)["id"])
			if err != nil {
				return nil, err
			}
			return PresentGatewayRestore(item), nil
		},
	}
	handlers.HandleGet(w, r, cfg)
}

func (h *gatewayRestoreHandler) Create(w http.ResponseWriter, r *http.Request) {
	var body openapi.GatewayRestore
	cfg := &handlers.HandlerConfig{
		Body: &body,
		Action: func() (interface{}, *errors.ServiceError) {
			created, err := h.service.Create(r.Context(), CreateInput{
				BackupID:         body.BackupId,
				TargetCluster:    body.TargetCluster,
				RebuildSandboxes: body.GetRebuildSandboxes(),
			})
			if err != nil {
				return nil, err
			}
			return PresentGatewayRestore(created), nil
		},
	}
	handlers.Handle(w, r, cfg, http.StatusCreated)
}

func (h *gatewayRestoreHandler) Delete(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			return nil, h.service.Delete(r.Context(), mux.Vars(r)["id"])
		},
	}
	handlers.HandleDelete(w, r, cfg, http.StatusNoContent)
}

// RebuildSandboxes is POST /gateway_restores/{id}/rebuild_sandboxes
// (GTW-BKP-13). It answers 202: the restore's sandboxes field reports progress.
func (h *gatewayRestoreHandler) RebuildSandboxes(w http.ResponseWriter, r *http.Request) {
	var body openapi.GatewayRebuildSandboxesRequest
	cfg := &handlers.HandlerConfig{
		Body: &body,
		Action: func() (interface{}, *errors.ServiceError) {
			updated, err := h.service.RequestRebuild(r.Context(), mux.Vars(r)["id"], body.Sandboxes, body.GetAll())
			if err != nil {
				return nil, err
			}
			return PresentGatewayRestore(updated), nil
		},
	}
	handlers.Handle(w, r, cfg, http.StatusAccepted)
}
