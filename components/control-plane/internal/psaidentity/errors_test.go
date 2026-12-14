package psaidentity

import (
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func errForbidden() error {
	return apierrors.NewForbidden(schema.GroupResource{Resource: "namespaces"}, testNamespace, nil)
}

func errNamespaceNotFound() error {
	return apierrors.NewNotFound(schema.GroupResource{Resource: "namespaces"}, testNamespace)
}
