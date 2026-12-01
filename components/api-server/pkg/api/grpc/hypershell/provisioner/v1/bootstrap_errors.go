package provisioner_v1

import (
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const bootstrapErrorDomain = "hypershell.default-workspace-bootstrap"

type BootstrapFailure string

const (
	BootstrapAdminUnavailable    BootstrapFailure = "ADMIN_UNAVAILABLE"
	BootstrapAdminAuthentication BootstrapFailure = "ADMIN_AUTHENTICATION_FAILED"
	BootstrapGatewayConnection   BootstrapFailure = "GATEWAY_CONNECTION_FAILED"
	BootstrapGatewayUnsupported  BootstrapFailure = "GATEWAY_UNSUPPORTED"
	BootstrapGatewayDenied       BootstrapFailure = "GATEWAY_DENIED"
	BootstrapWorkspaceRejected   BootstrapFailure = "WORKSPACE_REJECTED"
)

// BootstrapFailureStatus sends only a stable failure reason over the provisioner RPC.
func BootstrapFailureStatus(reason BootstrapFailure) error {
	problem := status.New(codes.Internal, "default-workspace bootstrap failed")
	withDetails, err := problem.WithDetails(&errdetails.ErrorInfo{Domain: bootstrapErrorDomain, Reason: string(reason)})
	if err != nil {
		return problem.Err()
	}
	return withDetails.Err()
}

// BootstrapFailureMessage translates only recognized details into public messages.
func BootstrapFailureMessage(err error) string {
	for _, detail := range status.Convert(err).Details() {
		info, ok := detail.(*errdetails.ErrorInfo)
		if !ok || info.GetDomain() != bootstrapErrorDomain {
			continue
		}
		switch BootstrapFailure(info.GetReason()) {
		case BootstrapAdminUnavailable:
			return "HyperShell could not prepare the gateway's bootstrap admin credentials."
		case BootstrapAdminAuthentication:
			return "HyperShell could not sign in to Keycloak as the gateway's bootstrap admin."
		case BootstrapGatewayConnection:
			return "HyperShell could not connect to the OpenShell gateway to add a default workspace member."
		case BootstrapGatewayUnsupported:
			return "The OpenShell gateway does not support the default workspace membership request."
		case BootstrapGatewayDenied:
			return "The OpenShell gateway denied the bootstrap admin's request to add a default workspace member."
		case BootstrapWorkspaceRejected:
			return "The OpenShell gateway rejected the request to add this identity to the default workspace."
		}
	}
	switch status.Code(err) {
	case codes.DeadlineExceeded:
		return "The request to add a default workspace member timed out."
	case codes.Unavailable:
		return "HyperShell could not reach the service that adds default workspace members."
	default:
		return "HyperShell could not add this identity to the default workspace."
	}
}
