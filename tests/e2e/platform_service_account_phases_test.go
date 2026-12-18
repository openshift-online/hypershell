package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"

	sdktypes "github.com/openshift-online/hypershell/components/sdk-go/types"
)

func TestDeletePSAGateway(t *testing.T) {
	busy := &sdktypes.APIError{StatusCode: http.StatusServiceUnavailable}
	gone := &sdktypes.APIError{StatusCode: http.StatusNotFound}
	denied := &sdktypes.APIError{StatusCode: http.StatusForbidden}
	for _, tc := range []struct {
		name           string
		deletes, reads []error
		wantErr        bool
	}{
		{"busy then accepted", []error{busy, nil}, []error{busy, nil, gone}, false},
		{"already deleted", []error{gone}, nil, false},
		{"delete forbidden", []error{denied}, nil, true},
		{"read forbidden", []error{nil}, []error{denied}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sequence := func(op string, responses []error) func(context.Context) error {
				t.Cleanup(func() {
					if len(responses) != 0 {
						t.Errorf("%s: %d missing calls", op, len(responses))
					}
				})
				return func(context.Context) error {
					if len(responses) == 0 {
						t.Fatalf("unexpected %s", op)
					}
					err := responses[0]
					responses = responses[1:]
					return err
				}
			}
			err := deletePSAGateway(t.Context(), time.Millisecond, sequence("DELETE", tc.deletes), sequence("GET", tc.reads))
			if (err != nil) != tc.wantErr {
				t.Fatalf("deletePSAGateway error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
