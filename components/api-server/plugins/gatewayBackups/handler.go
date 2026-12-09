package gatewayBackups

import (
	"net/http"

	"github.com/gorilla/mux"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/handlers"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// gatewayBackupHandler serves the GatewayBackup REST API. The RBAC middleware
// admits only platform:admin (SEC-RBAC-38).
type gatewayBackupHandler struct {
	service GatewayBackupService
	generic services.GenericService
}

func NewGatewayBackupHandler(service GatewayBackupService, generic services.GenericService) *gatewayBackupHandler {
	return &gatewayBackupHandler{service: service, generic: generic}
}

func (h *gatewayBackupHandler) List(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			listArgs := services.NewListArguments(r.URL.Query())
			var items []GatewayBackup
			paging, err := h.generic.List(r.Context(), "id", listArgs, &items)
			if err != nil {
				return nil, err
			}
			kind := "GatewayBackupList"
			page, size, total := int32(paging.Page), int32(paging.Size), int32(paging.Total)
			list := openapi.GatewayBackupList{Kind: &kind, Page: &page, Size: &size, Total: &total, Items: []openapi.GatewayBackup{}}
			for i := range items {
				list.Items = append(list.Items, PresentGatewayBackup(&items[i]))
			}
			if listArgs.Fields != nil {
				return presenters.SliceFilter(listArgs.Fields, list.Items)
			}
			return list, nil
		},
	}
	handlers.HandleList(w, r, cfg)
}

func (h *gatewayBackupHandler) Get(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			item, err := h.service.Get(r.Context(), mux.Vars(r)["id"])
			if err != nil {
				return nil, err
			}
			return PresentGatewayBackup(item), nil
		},
	}
	handlers.HandleGet(w, r, cfg)
}

func (h *gatewayBackupHandler) Create(w http.ResponseWriter, r *http.Request) {
	var body openapi.GatewayBackup
	cfg := &handlers.HandlerConfig{
		Body: &body,
		Action: func() (interface{}, *errors.ServiceError) {
			created, err := h.service.Create(r.Context(), body.GatewayId)
			if err != nil {
				return nil, err
			}
			return PresentGatewayBackup(created), nil
		},
	}
	handlers.Handle(w, r, cfg, http.StatusCreated)
}

func (h *gatewayBackupHandler) Delete(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			return nil, h.service.Delete(r.Context(), mux.Vars(r)["id"])
		},
	}
	handlers.HandleDelete(w, r, cfg, http.StatusNoContent)
}
