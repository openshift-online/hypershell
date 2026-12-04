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

// BootstrapFailureReason returns the stable reason carried by err, or the gRPC
// status code name when the error carries no recognized reason. The value is
// safe to log: it never contains provider or credential detail.
func BootstrapFailureReason(err error) string {
	if reason, ok := bootstrapFailure(err); ok {
		return string(reason)
	}
	return status.Code(err).String()
}

func bootstrapFailure(err error) (BootstrapFailure, bool) {
	for _, detail := range status.Convert(err).Details() {
		info, ok := detail.(*errdetails.ErrorInfo)
		if ok && info.GetDomain() == bootstrapErrorDomain {
			return BootstrapFailure(info.GetReason()), true
		}
	}
	return "", false
}

// WorkspaceVisibilityFailureMessage translates only recognized details into
// public messages for a failed workspace-membership lookup.
func WorkspaceVisibilityFailureMessage(err error) string {
	if reason, ok := bootstrapFailure(err); ok {
		switch reason {
		case BootstrapAdminUnavailable:
			return "HyperShell could not find the gateway's bootstrap admin credentials to read workspace memberships."
		case BootstrapAdminAuthentication:
			return "HyperShell could not sign in to Keycloak as the gateway's bootstrap admin to read workspace memberships."
		case BootstrapGatewayConnection:
			return "HyperShell could not connect to the OpenShell gateway to read workspace memberships."
		case BootstrapGatewayUnsupported:
			return "The OpenShell gateway does not support listing workspace memberships."
		case BootstrapGatewayDenied:
			return "The OpenShell gateway denied the bootstrap admin's request to read workspace memberships."
		case BootstrapWorkspaceRejected:
			return "The OpenShell gateway rejected the request to read workspace memberships."
		}
	}
	switch status.Code(err) {
	case codes.DeadlineExceeded:
		return "The request to read workspace memberships timed out."
	case codes.Unavailable:
		return "HyperShell could not reach the service that reads workspace memberships."
	default:
		return "OpenShell workspace memberships are unavailable."
	}
}

// BootstrapFailureMessage translates only recognized details into public messages.
func BootstrapFailureMessage(err error) string {
	if reason, ok := bootstrapFailure(err); ok {
		switch reason {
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
