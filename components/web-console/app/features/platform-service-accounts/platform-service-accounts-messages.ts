import { defineMessages } from "react-intl";

/**
 * Copy shared across the platform service accounts area (WEB-PSA-23):
 * navigation, titles, status labels, and common states.
 */
export const platformServiceAccountsMessages = defineMessages({
  navEntry: {
    id: "app.platformServiceAccounts.nav.entry",
    defaultMessage: "Platform service accounts",
    description: "Primary navigation entry for platform service accounts.",
  },
  pageTitle: {
    id: "app.platformServiceAccounts.page.title",
    defaultMessage: "Platform service accounts",
    description: "Browser title and heading of the collection page.",
  },
  pageDescription: {
    id: "app.platformServiceAccounts.page.description",
    defaultMessage:
      "Create and manage automation identities that belong to the platform, not to one gateway.",
    description: "Browser metadata description of the collection page.",
  },
  detailPageTitle: {
    id: "app.platformServiceAccounts.page.detailTitle",
    defaultMessage: "Platform service account",
    description: "Browser title of the platform service account detail page.",
  },
  detailPageDescription: {
    id: "app.platformServiceAccounts.page.detailDescription",
    defaultMessage:
      "Review a platform service account's connection details, owners, and gateways.",
    description: "Browser metadata description of the detail page.",
  },
  breadcrumbLoading: {
    id: "app.platformServiceAccounts.breadcrumb.loading",
    defaultMessage: "Loading platform service account",
    description: "Breadcrumb current item while the account loads.",
  },
  breadcrumbNotFound: {
    id: "app.platformServiceAccounts.breadcrumb.notFound",
    defaultMessage: "Platform service account not found",
    description: "Breadcrumb current item when the account is not found.",
  },
  breadcrumbUnavailable: {
    id: "app.platformServiceAccounts.breadcrumb.unavailable",
    defaultMessage: "Platform service account",
    description:
      "Breadcrumb current item when the account could not be loaded for a reason other than not found.",
  },
  statusProvisioning: {
    id: "app.platformServiceAccounts.status.provisioning",
    defaultMessage: "Provisioning",
    description: "Status of an account whose identity is being set up.",
  },
  statusReady: {
    id: "app.platformServiceAccounts.status.ready",
    defaultMessage: "Ready",
    description: "Status of an account that can get tokens.",
  },
  statusApplyingChange: {
    id: "app.platformServiceAccounts.status.applyingChange",
    defaultMessage: "Applying change",
    description:
      "Status of an account whose requested disable or enable is still being applied.",
  },
  statusDisabled: {
    id: "app.platformServiceAccounts.status.disabled",
    defaultMessage: "Disabled",
    description: "Status of an account that cannot get new tokens.",
  },
  statusDeleting: {
    id: "app.platformServiceAccounts.status.deleting",
    defaultMessage: "Deleting",
    description: "Status of an account that is being deleted.",
  },
  statusFailed: {
    id: "app.platformServiceAccounts.status.failed",
    defaultMessage: "Failed",
    description: "Status of an account whose creation failed.",
  },
  statusUnknown: {
    id: "app.platformServiceAccounts.status.unknown",
    defaultMessage: "Unknown",
    description: "Status shown for a status value the console does not know.",
  },
  notSet: {
    id: "app.platformServiceAccounts.value.notSet",
    defaultMessage: "Not set",
    description: "Value shown when an optional field has no value.",
  },
  unknownValue: {
    id: "app.platformServiceAccounts.value.unknown",
    defaultMessage: "Unknown",
    description: "Value shown when a value is missing or cannot be read.",
  },
  roleOwner: {
    id: "app.platformServiceAccounts.gatewayRole.owner",
    defaultMessage: "Owner",
    description: "Gateway role of the account: owner.",
  },
  roleAdmin: {
    id: "app.platformServiceAccounts.gatewayRole.admin",
    defaultMessage: "Admin",
    description: "Gateway role of the account: admin.",
  },
  roleUser: {
    id: "app.platformServiceAccounts.gatewayRole.user",
    defaultMessage: "User",
    description: "Gateway role of the account: user.",
  },
  deniedOperation: {
    id: "app.platformServiceAccounts.error.denied",
    defaultMessage:
      "You do not have permission to do this. Ask a platform admin for help.",
    description: "Message shown when the API refuses an operation with 403.",
  },
  accountGone: {
    id: "app.platformServiceAccounts.error.accountGone",
    defaultMessage:
      "This platform service account no longer exists. It may have been deleted.",
    description:
      "Message shown when an operation returns 404 because the account was deleted.",
  },
  repositoryManagedReason: {
    id: "app.platformServiceAccounts.repository.managedReason",
    defaultMessage:
      "Managed by its repository. Change the account in the repository declaration.",
    description:
      "Reason Edit and Delete are disabled for a repository-managed account.",
  },
  repositoryNoSecretReason: {
    id: "app.platformServiceAccounts.repository.noSecretReason",
    defaultMessage:
      "This account has no client secret. CI uses its federated credentials.",
    description:
      "Reason Regenerate secret is disabled for a repository-managed account.",
  },
  repositoryOwnersReason: {
    id: "app.platformServiceAccounts.repository.ownersReason",
    defaultMessage:
      "The owners come from the repository declaration. Change them there.",
    description:
      "Reason Add owner and Remove owner are disabled for a repository-managed account.",
  },
  repositoryManagedRefusal: {
    id: "app.platformServiceAccounts.repository.managedRefusal",
    defaultMessage:
      "This account is managed by its repository, so this change is not allowed here. Change it in the repository declaration.",
    description:
      "Message when the API returns 409 service_account_managed_by_repository.",
  },
  repositoryFederationOnlyRefusal: {
    id: "app.platformServiceAccounts.repository.federationOnlyRefusal",
    defaultMessage:
      "This account is managed by its repository and has no client secret. CI uses its federated credentials.",
    description:
      "Message when regenerate returns 409 service_account_federation_only.",
  },
  repositoryRefusalTitle: {
    id: "app.platformServiceAccounts.repository.refusalTitle",
    defaultMessage: "Nothing was changed",
    description:
      "Title of the dialog alert when the API refuses a change to a repository-managed account.",
  },
  notifications: {
    id: "app.platformServiceAccounts.toast.region",
    defaultMessage: "Platform service account notifications",
    description: "Accessible name of the toast notification region.",
  },
  closeNotification: {
    id: "app.platformServiceAccounts.toast.close",
    defaultMessage: "Close notification",
    description: "Accessible name of the control that closes a toast.",
  },
  accessArea: {
    id: "app.platformServiceAccounts.access.area",
    defaultMessage: "platform service accounts",
    description:
      "Area name in the access gate sentences of the platform service account routes, as in 'You don't have access to platform service accounts'.",
  },
  accessSignedOutBody: {
    id: "app.platformServiceAccounts.access.signedOutBody",
    defaultMessage:
      "Platform service accounts are available to gateway creators and platform administrators.",
    description:
      "Shown to a signed-out user on a platform service account route, before the Log in action.",
  },
  accessNoRoleBody: {
    id: "app.platformServiceAccounts.access.noRoleBody",
    defaultMessage:
      "They're available to gateway creators and platform administrators. Ask a platform administrator for access. For automation on one gateway, use that gateway's service accounts.",
    description:
      "Shown to a signed-in user without gateway:creator or platform:admin on a platform service account route.",
  },
  accessGatewaysLink: {
    id: "app.platformServiceAccounts.access.gatewaysLink",
    defaultMessage: "Go to gateways",
    description:
      "Link from the access gate's No role state to the gateway list.",
  },
});
