package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
	"github.com/openshift-online/hypershell/components/control-plane/internal/backup/gatewaydb"
	"github.com/openshift-online/hypershell/components/control-plane/internal/defaultworkspace"
	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	"github.com/openshift-online/hypershell/components/control-plane/internal/serviceaccountkeycloak"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// JWTSecretName is the gateway's sandbox JWT signing Secret, written by
// OpenShell's certificate generator for the release (GTW-BKP-05).
const JWTSecretName = helm.ReleaseName + "-jwt-keys"

const (
	jwtSigningKey = "signing.pem"
	jwtPublicKey  = "public.pem"
	jwtKIDKey     = "kid"
)

// KubeCluster is the production Cluster port.
type KubeCluster struct {
	Kube                  kubernetes.Interface
	ControlPlaneNamespace string
}

func (c *KubeCluster) NamespaceExists(ctx context.Context, namespace string) (bool, error) {
	_, err := c.Kube.CoreV1().Namespaces().Get(ctx, namespace, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get namespace %s: %w", namespace, err)
	}
	return true, nil
}

func (c *KubeCluster) EnsureNamespace(ctx context.Context, namespace string) error {
	return gateway.EnsureManagedNamespace(ctx, c.Kube, namespace, c.ControlPlaneNamespace)
}

func (c *KubeCluster) ReadJWTKey(ctx context.Context, namespace string) (*backupcontract.JWTKey, error) {
	secret, err := c.Kube.CoreV1().Secrets(namespace).Get(ctx, JWTSecretName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("read Secret %s/%s: %w", namespace, JWTSecretName, err)
	}
	key := &backupcontract.JWTKey{
		SigningPEM: secret.Data[jwtSigningKey], PublicPEM: secret.Data[jwtPublicKey], KID: string(secret.Data[jwtKIDKey]),
	}
	if len(key.SigningPEM) == 0 || len(key.PublicPEM) == 0 || key.KID == "" {
		return nil, fmt.Errorf("secret %s/%s lacks %s, %s, or %s", namespace, JWTSecretName, jwtSigningKey, jwtPublicKey, jwtKIDKey)
	}
	return key, nil
}

func (c *KubeCluster) WriteJWTKey(ctx context.Context, namespace string, key *backupcontract.JWTKey) error {
	data := map[string][]byte{jwtSigningKey: key.SigningPEM, jwtPublicKey: key.PublicPEM, jwtKIDKey: []byte(key.KID)}
	for attempt := 0; attempt < 3; attempt++ {
		existing, err := c.Kube.CoreV1().Secrets(namespace).Get(ctx, JWTSecretName, metav1.GetOptions{})
		if k8serrors.IsNotFound(err) {
			secret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: JWTSecretName, Namespace: namespace, Labels: map[string]string{
					"app.kubernetes.io/managed-by": "hypershell-control-plane",
					"hypershell.redhat.io/managed": "true",
				}},
				Type: corev1.SecretTypeOpaque,
				Data: data,
			}
			if _, err := c.Kube.CoreV1().Secrets(namespace).Create(ctx, secret, metav1.CreateOptions{}); err != nil {
				if k8serrors.IsAlreadyExists(err) {
					continue
				}
				return fmt.Errorf("create Secret %s/%s: %w", namespace, JWTSecretName, err)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("get Secret %s/%s: %w", namespace, JWTSecretName, err)
		}
		updated := existing.DeepCopy()
		updated.Data = data
		if _, err := c.Kube.CoreV1().Secrets(namespace).Update(ctx, updated, metav1.UpdateOptions{}); err != nil {
			if k8serrors.IsConflict(err) {
				continue
			}
			return fmt.Errorf("update Secret %s/%s: %w", namespace, JWTSecretName, err)
		}
		return nil
	}
	return fmt.Errorf("secret %s/%s kept changing; retry", namespace, JWTSecretName)
}

// KeycloakClients is the production Keycloak port.
type KeycloakClients struct {
	Gateway         *keycloak.Client
	ServiceAccounts *serviceaccountkeycloak.Client
}

func (k *KeycloakClients) ClientExists(ctx context.Context, clientID string) (bool, error) {
	uuid, err := k.Gateway.GetClientUUID(ctx, clientID)
	if err != nil {
		return false, fmt.Errorf("look up Keycloak client %s: %w", clientID, err)
	}
	return uuid != "", nil
}

func (k *KeycloakClients) ConsoleClientSecret(ctx context.Context, consoleClientID string) (string, bool, error) {
	secret, err := k.Gateway.GetConsoleClientSecret(ctx, consoleClientID)
	var notFound *keycloak.ClientNotFoundError
	if errors.As(err, &notFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read console client %s secret: %w", consoleClientID, err)
	}
	return secret, true, nil
}

func (k *KeycloakClients) ServiceAccountClientSecret(ctx context.Context, clientUUID, clientID string) (string, error) {
	if clientUUID == "" {
		uuid, err := k.ServiceAccounts.LookupClientUUID(ctx, clientID)
		if err != nil {
			return "", fmt.Errorf("look up service-account client %s: %w", clientID, err)
		}
		if uuid == "" {
			return "", fmt.Errorf("service-account client %s does not exist", clientID)
		}
		clientUUID = uuid
	}
	secret, err := k.ServiceAccounts.ClientSecret(ctx, clientUUID)
	if err != nil {
		return "", fmt.Errorf("read service-account client %s secret: %w", clientID, err)
	}
	return secret, nil
}

func (k *KeycloakClients) EnsureGatewayClient(ctx context.Context, clientID string) error {
	exists, err := k.ClientExists(ctx, clientID)
	if err != nil || exists {
		return err
	}
	if _, err := k.Gateway.ProvisionGatewayClient(ctx, clientID); err != nil {
		return fmt.Errorf("create gateway client %s: %w", clientID, err)
	}
	return nil
}

func (k *KeycloakClients) EnsureConsoleClient(ctx context.Context, consoleClientID, gatewayClientID, redirectURI, webOrigin, secret string) error {
	exists, err := k.ClientExists(ctx, consoleClientID)
	if err != nil || exists {
		// An existing console client is reconciled (redirect URIs, mappers)
		// by normal provisioning after the hold is released.
		return err
	}
	if _, err := k.Gateway.ProvisionConsoleClientWithSecret(ctx, consoleClientID, gatewayClientID, redirectURI, webOrigin, secret); err != nil {
		return fmt.Errorf("create console client %s: %w", consoleClientID, err)
	}
	return nil
}

func (k *KeycloakClients) ServiceAccountSubject(ctx context.Context, clientID string) (string, bool, error) {
	uuid, err := k.ServiceAccounts.LookupClientUUID(ctx, clientID)
	if err != nil {
		return "", false, fmt.Errorf("look up service-account client %s: %w", clientID, err)
	}
	if uuid == "" {
		return "", false, nil
	}
	subject, err := k.ServiceAccounts.ServiceAccountSubject(ctx, uuid)
	if err != nil {
		return "", false, fmt.Errorf("read service-account client %s subject: %w", clientID, err)
	}
	return subject, true, nil
}

// GatewayDatabases is the production Database port over the mounted gateway
// database admin credentials.
type GatewayDatabases struct {
	Config gateway.DatabaseConfig
	Kube   kubernetes.Interface
}

func (d *GatewayDatabases) Dump(ctx context.Context, gatewayID string) (*gatewaydb.Dump, error) {
	db, release, err := gateway.OpenGatewayDatabase(ctx, d.Config, gatewayID)
	if err != nil {
		return nil, err
	}
	defer release()
	return gatewaydb.Read(ctx, db, gateway.GatewayDatabaseRole(gatewayID))
}

func (d *GatewayDatabases) Exists(ctx context.Context, gatewayID string) (bool, error) {
	return gateway.GatewayDatabaseExists(ctx, d.Config, gatewayID)
}

func (d *GatewayDatabases) Provision(ctx context.Context, namespace, gatewayID string) error {
	return gateway.ReconcileGatewayDatabase(ctx, d.Kube, namespace, gatewayID, d.Config)
}

func (d *GatewayDatabases) Load(ctx context.Context, gatewayID string, dump *gatewaydb.Dump) error {
	db, release, err := gateway.OpenGatewayDatabase(ctx, d.Config, gatewayID)
	if err != nil {
		return err
	}
	defer release()
	return gatewaydb.Restore(ctx, db, gateway.GatewayDatabaseRole(gatewayID), dump)
}

// TenantVault is the production Vault port through the control plane's scoped
// provisioner identity.
type TenantVault struct {
	Kube                  kubernetes.Interface
	ControlPlaneNamespace string
}

func (v *TenantVault) MountExists(ctx context.Context, namespace string) (bool, error) {
	return gateway.VaultTenantMountExists(ctx, v.Kube, v.ControlPlaneNamespace, namespace)
}

func (v *TenantVault) EnsureMount(ctx context.Context, namespace string) error {
	if err := gateway.EnsureVaultCAConfigMap(ctx, v.Kube, namespace); err != nil {
		return err
	}
	return gateway.EnsureVaultTenantMountFor(ctx, v.Kube, v.ControlPlaneNamespace, namespace)
}

// BootstrapWorkspaces is the production Workspaces port.
type BootstrapWorkspaces struct {
	Manager *defaultworkspace.Manager
}

func (w *BootstrapWorkspaces) Open(ctx context.Context, spec defaultworkspace.AdminSpec) (GatewayAPI, error) {
	if w == nil || w.Manager == nil {
		return nil, errors.New("the gateway bootstrap admin is not configured on this control plane")
	}
	session, err := w.Manager.OpenGatewaySession(ctx, spec)
	if err != nil {
		return nil, err
	}
	return session, nil
}
