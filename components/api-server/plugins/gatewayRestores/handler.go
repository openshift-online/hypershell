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

var _ handlers.RestHandler = gatewayRestoreHandler{}

type gatewayRestoreHandler struct {
	gatewayRestore GatewayRestoreService
}

func NewGatewayRestoreHandler(gatewayRestore GatewayRestoreService) *gatewayRestoreHandler {
	return &gatewayRestoreHandler{
		gatewayRestore: gatewayRestore,
	}
}

func (h gatewayRestoreHandler) Create(w http.ResponseWriter, r *http.Request) {
	var gatewayRestore openapi.GatewayRestore
	cfg := &handlers.HandlerConfig{
		Body: &gatewayRestore,
		Validators: []handlers.Validate{
			handlers.ValidateEmpty(&gatewayRestore, "Id", "id"),
		},
		Action: func() (interface{}, *errors.ServiceError) {
			ctx := r.Context()
			gatewayRestoreModel := ConvertGatewayRestore(gatewayRestore)
			gatewayRestoreModel, err := h.gatewayRestore.Create(ctx, gatewayRestoreModel)
			if err != nil {
				return nil, err
			}
			return PresentGatewayRestore(gatewayRestoreModel), nil
		},
		ErrorHandler: handlers.HandleError,
	}

	handlers.Handle(w, r, cfg, http.StatusCreated)
}

func (h gatewayRestoreHandler) Patch(w http.ResponseWriter, r *http.Request) {
	var patch openapi.GatewayRestorePatchRequest

	cfg := &handlers.HandlerConfig{
		Body:       &patch,
		Validators: []handlers.Validate{},
		Action: func() (interface{}, *errors.ServiceError) {
			ctx := r.Context()
			id := mux.Vars(r)["id"]
			gatewayRestoreModel, err := h.gatewayRestore.Patch(ctx, id, ConvertGatewayRestorePatch(patch))
			if err != nil {
				return nil, err
			}
			return PresentGatewayRestore(gatewayRestoreModel), nil
		},
		ErrorHandler: handlers.HandleError,
	}

	handlers.Handle(w, r, cfg, http.StatusOK)
}

func (h gatewayRestoreHandler) List(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			ctx := r.Context()

			listArgs := services.NewListArguments(r.URL.Query())
			gatewayRestores, paging, err := h.gatewayRestore.List(ctx, listArgs)
			if err != nil {
				return nil, err
			}
			kindStr := "GatewayRestoreList"
			pageVal := int32(paging.Page)
			sizeVal := int32(paging.Size)
			totalVal := int32(paging.Total)
			gatewayRestoreList := openapi.GatewayRestoreList{
				Kind:  &kindStr,
				Page:  &pageVal,
				Size:  &sizeVal,
				Total: &totalVal,
				Items: []openapi.GatewayRestore{},
			}

			for _, gatewayRestore := range gatewayRestores {
				converted := PresentGatewayRestore(&gatewayRestore)
				gatewayRestoreList.Items = append(gatewayRestoreList.Items, converted)
			}
			if listArgs.Fields != nil {
				filteredItems, err := presenters.SliceFilter(listArgs.Fields, gatewayRestoreList.Items)
				if err != nil {
					return nil, err
				}
				return filteredItems, nil
			}
			return gatewayRestoreList, nil
		},
	}

	handlers.HandleList(w, r, cfg)
}

func (h gatewayRestoreHandler) Get(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			id := mux.Vars(r)["id"]
			ctx := r.Context()
			gatewayRestore, err := h.gatewayRestore.Get(ctx, id)
			if err != nil {
				return nil, err
			}

			return PresentGatewayRestore(gatewayRestore), nil
		},
	}

	handlers.HandleGet(w, r, cfg)
}

func (h gatewayRestoreHandler) Delete(w http.ResponseWriter, r *http.Request) {
	cfg := &handlers.HandlerConfig{
		Action: func() (interface{}, *errors.ServiceError) {
			id := mux.Vars(r)["id"]
			ctx := r.Context()
			err := h.gatewayRestore.Delete(ctx, id)
			if err != nil {
				return nil, err
			}
			return nil, nil
		},
	}
	handlers.HandleDelete(w, r, cfg, http.StatusNoContent)
}
