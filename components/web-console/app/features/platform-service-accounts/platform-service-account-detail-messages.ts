import { defineMessages } from "react-intl";

/**
 * Copy for the platform service account detail page header, status alerts,
 * Details tab, and states (WEB-PSA-16, WEB-PSA-17, WEB-PSA-23).
 */
export const platformServiceAccountDetailMessages = defineMessages({
  loading: {
    id: "app.platformServiceAccounts.detail.loading",
    defaultMessage: "Loading platform service account",
    description: "Screen reader label of the spinner while the account loads.",
  },
  headingLoading: {
    id: "app.platformServiceAccounts.detail.headingLoading",
    defaultMessage: "Loading platform service account name",
    description: "Screen reader label of the heading skeleton while loading.",
  },
  notFoundTitle: {
    id: "app.platformServiceAccounts.detail.notFoundTitle",
    defaultMessage: "Platform service account not found",
    description: "Title of the not found state of the detail page.",
  },
  notFoundBody: {
    id: "app.platformServiceAccounts.detail.notFoundBody",
    defaultMessage:
      "The account may have been deleted, or you may not be one of its owners. Only owners and platform administrators can see a platform service account.",
    description: "Body of the not found state of the detail page.",
  },
  backToList: {
    id: "app.platformServiceAccounts.detail.backToList",
    defaultMessage: "Go to platform service accounts",
    description: "Link from the not found state to the collection page.",
  },
  loadErrorTitle: {
    id: "app.platformServiceAccounts.detail.loadErrorTitle",
    defaultMessage: "Couldn't load the platform service account",
    description: "Title of the inline alert when the account fails to load.",
  },
  refreshErrorTitle: {
    id: "app.platformServiceAccounts.detail.refreshErrorTitle",
    defaultMessage: "Couldn't refresh the platform service account",
    description:
      "Title of the inline alert when a refresh of an already loaded account fails.",
  },
  refreshErrorBody: {
    id: "app.platformServiceAccounts.detail.refreshErrorBody",
    defaultMessage:
      "The details shown may be out of date. Retry to load the latest values.",
    description:
      "Body of the inline alert when a refresh of an already loaded account fails.",
  },
  deniedTitle: {
    id: "app.platformServiceAccounts.detail.deniedTitle",
    defaultMessage: "You can't view this platform service account",
    description: "Title of the detail page when the API refuses with 403.",
  },
  retry: {
    id: "app.platformServiceAccounts.detail.retry",
    defaultMessage: "Retry",
    description: "Action that requests a failed query again.",
  },
  platformLine: {
    id: "app.platformServiceAccounts.detail.platformLine",
    defaultMessage:
      "Platform service account. It belongs to the platform, not to one gateway.",
    description: "Line below the detail page heading.",
  },
  actions: {
    id: "app.platformServiceAccounts.detail.actions",
    defaultMessage: "Actions",
    description: "Visible text of the detail page Actions menu toggle.",
  },
  actionsLabel: {
    id: "app.platformServiceAccounts.detail.actionsLabel",
    defaultMessage: "Actions for {accountName}",
    description: "Accessible name of the detail page Actions menu toggle.",
  },
  edit: {
    id: "app.platformServiceAccounts.detail.edit",
    defaultMessage: "Edit",
    description: "Actions menu item that edits the account.",
  },
  regenerate: {
    id: "app.platformServiceAccounts.detail.regenerate",
    defaultMessage: "Regenerate secret",
    description: "Actions menu item that regenerates the client secret.",
  },
  disable: {
    id: "app.platformServiceAccounts.detail.disable",
    defaultMessage: "Disable",
    description: "Actions menu item that disables the account.",
  },
  enable: {
    id: "app.platformServiceAccounts.detail.enable",
    defaultMessage: "Enable",
    description: "Actions menu item and alert action that enables the account.",
  },
  delete: {
    id: "app.platformServiceAccounts.detail.delete",
    defaultMessage: "Delete",
    description: "Actions menu item that deletes the account.",
  },
  enableCancelsDisable: {
    id: "app.platformServiceAccounts.detail.enableCancelsDisable",
    defaultMessage: "Cancels the disable that is still being applied.",
    description: "Description of Enable while a disable is pending.",
  },
  reasonProvisioning: {
    id: "app.platformServiceAccounts.detail.reasonProvisioning",
    defaultMessage: "Available when provisioning finishes.",
    description: "Reason a menu item is disabled while provisioning.",
  },
  reasonDeleting: {
    id: "app.platformServiceAccounts.detail.reasonDeleting",
    defaultMessage: "Not available while the account is being deleted.",
    description: "Reason a menu item is disabled while deleting.",
  },
  reasonStatus: {
    id: "app.platformServiceAccounts.detail.reasonStatus",
    defaultMessage: "Not available in the account's current status.",
    description: "Reason a menu item is disabled for any other status.",
  },
  alertDisabledTitle: {
    id: "app.platformServiceAccounts.detail.alertDisabledTitle",
    defaultMessage: "{accountName} is disabled",
    description: "Title of the info alert of a disabled account.",
  },
  alertDisabledBody: {
    id: "app.platformServiceAccounts.detail.alertDisabledBody",
    defaultMessage:
      "It can't get new tokens. Its gateway access, owners, and client secret are kept, so enabling it needs no new secret.",
    description: "Body of the info alert of a disabled account.",
  },
  alertDisabledRepositoryBody: {
    id: "app.platformServiceAccounts.detail.alertDisabledRepositoryBody",
    defaultMessage:
      "It can't get new tokens. Its gateway access, owners, and federated credentials are kept. The repository import doesn't enable it again, so only an owner or a platform administrator can enable it.",
    description:
      "Body of the info alert of a disabled repository-managed account.",
  },
  alertProvisioningTitle: {
    id: "app.platformServiceAccounts.detail.alertProvisioningTitle",
    defaultMessage: "Setting up {accountName}",
    description: "Title of the info alert of a provisioning account.",
  },
  alertProvisioningBody: {
    id: "app.platformServiceAccounts.detail.alertProvisioningBody",
    defaultMessage:
      "HyperShell is setting up the account's identity. Connection details appear when it is ready.",
    description: "Body of the info alert of a provisioning account.",
  },
  alertProvisioningRepositoryBody: {
    id: "app.platformServiceAccounts.detail.alertProvisioningRepositoryBody",
    defaultMessage:
      "HyperShell is setting up the account's identity. When it is ready, CI runs that match its federated credentials can get tokens.",
    description:
      "Body of the info alert of a provisioning repository-managed account.",
  },
  repositoryAlertTitle: {
    id: "app.platformServiceAccounts.detail.repositoryAlertTitle",
    defaultMessage: "{accountName} is managed by a repository",
    description: "Title of the info alert of a repository-managed account.",
  },
  repositoryAlertBody: {
    id: "app.platformServiceAccounts.detail.repositoryAlertBody",
    defaultMessage:
      "The account is declared in the repository {repository} and is changed there. Its owners come from that declaration, and it has no client secret. Its owners and platform administrators can still disable and enable it.",
    description:
      "Body of the repository alert. {repository} is a link to the repository.",
  },
  repositoryAlertUnknownBody: {
    id: "app.platformServiceAccounts.detail.repositoryAlertUnknownBody",
    defaultMessage:
      "The account is declared in a repository and is changed there, but the repository is unknown. Its owners come from that declaration, and it has no client secret. Its owners and platform administrators can still disable and enable it.",
    description:
      "Body of the repository alert when the repository URL is unknown.",
  },
  repositoryLinkLabel: {
    id: "app.platformServiceAccounts.detail.repositoryLinkLabel",
    defaultMessage: "Repository {repository} (opens in a new tab)",
    description:
      "Accessible name of the external link to the declaring repository.",
  },
  alertDisablePendingTitle: {
    id: "app.platformServiceAccounts.detail.alertDisablePendingTitle",
    defaultMessage: "A disable is being applied",
    description: "Title of the info alert of a pending disable.",
  },
  alertDisablePendingBody: {
    id: "app.platformServiceAccounts.detail.alertDisablePendingBody",
    defaultMessage:
      "The disable was accepted and is still being applied. Until then, the account may still get new tokens.",
    description: "Body of the info alert of a pending disable.",
  },
  alertEnablePendingTitle: {
    id: "app.platformServiceAccounts.detail.alertEnablePendingTitle",
    defaultMessage: "An enable is being applied",
    description: "Title of the info alert of a pending enable.",
  },
  alertEnablePendingBody: {
    id: "app.platformServiceAccounts.detail.alertEnablePendingBody",
    defaultMessage:
      "The enable was accepted and is still being applied. Until then, the account may not get new tokens.",
    description: "Body of the info alert of a pending enable.",
  },
  tabsLabel: {
    id: "app.platformServiceAccounts.detail.tabsLabel",
    defaultMessage: "Platform service account sections",
    description: "Accessible name of the detail page tabs.",
  },
  tabDetails: {
    id: "app.platformServiceAccounts.detail.tabDetails",
    defaultMessage: "Details",
    description: "Title of the Details tab.",
  },
  tabOwners: {
    id: "app.platformServiceAccounts.detail.tabOwners",
    defaultMessage: "Owners",
    description: "Title of the Owners tab.",
  },
  tabGateways: {
    id: "app.platformServiceAccounts.detail.tabGateways",
    defaultMessage: "Gateways",
    description: "Title of the Gateways tab.",
  },
  deletedToastTitle: {
    id: "app.platformServiceAccounts.detail.deletedToastTitle",
    defaultMessage: "Platform service account {accountName} deleted",
    description: "Success toast title after the account is deleted.",
  },
  deletedToastBody: {
    id: "app.platformServiceAccounts.detail.deletedToastBody",
    defaultMessage: "Its client secret and gateway access were removed.",
    description: "Success toast body after the account is deleted.",
  },
  deletingToastTitle: {
    id: "app.platformServiceAccounts.detail.deletingToastTitle",
    defaultMessage: "Deleting {accountName}",
    description: "Info toast title when the deletion was accepted.",
  },
  deletingToastBody: {
    id: "app.platformServiceAccounts.detail.deletingToastBody",
    defaultMessage: "The deletion is in progress.",
    description: "Info toast body when the deletion was accepted.",
  },
  aboutTitle: {
    id: "app.platformServiceAccounts.detail.aboutTitle",
    defaultMessage: "About",
    description: "Heading of the About section of the Details tab.",
  },
  description: {
    id: "app.platformServiceAccounts.detail.description",
    defaultMessage: "Description",
    description: "Term for the account description.",
  },
  costCenter: {
    id: "app.platformServiceAccounts.detail.costCenter",
    defaultMessage: "Cost center",
    description: "Term for the account cost center.",
  },
  status: {
    id: "app.platformServiceAccounts.detail.status",
    defaultMessage: "Status",
    description: "Term for the account status.",
  },
  platformRole: {
    id: "app.platformServiceAccounts.detail.platformRole",
    defaultMessage: "Platform role",
    description: "Term for the account platform role.",
  },
  platformRoleValue: {
    id: "app.platformServiceAccounts.detail.platformRoleValue",
    defaultMessage:
      "Can provision gateways. Its role on each gateway comes from that gateway's access list.",
    description: "Fixed description of the account platform role.",
  },
  created: {
    id: "app.platformServiceAccounts.detail.created",
    defaultMessage: "Created",
    description: "Term for the account creation time.",
  },
  secretGenerated: {
    id: "app.platformServiceAccounts.detail.secretGenerated",
    defaultMessage: "Secret generated",
    description: "Term for the time the client secret was generated.",
  },
  availableWhenProvisioned: {
    id: "app.platformServiceAccounts.detail.availableWhenProvisioned",
    defaultMessage: "Available when provisioning finishes",
    description: "Value shown while the account is provisioning.",
  },
  noClientSecret: {
    id: "app.platformServiceAccounts.detail.noClientSecret",
    defaultMessage: "This account has no client secret",
    description:
      "Secret generated value for a repository-managed account, which has no client secret.",
  },
  federatedTitle: {
    id: "app.platformServiceAccounts.detail.federatedTitle",
    defaultMessage: "Federated credentials",
    description: "Heading of the Federated credentials section.",
  },
  federatedIntro: {
    id: "app.platformServiceAccounts.detail.federatedIntro",
    defaultMessage:
      "CI runs of the declaring repository whose tokens match one of these credentials get short-lived tokens for this account from the HyperShell CI token broker. No client secret exists.",
    description: "Introduction of the Federated credentials section.",
  },
  federatedTableLabel: {
    id: "app.platformServiceAccounts.detail.federatedTableLabel",
    defaultMessage: "Federated credentials of {accountName}",
    description: "Accessible name of the federated credentials table.",
  },
  federatedColumnName: {
    id: "app.platformServiceAccounts.detail.federatedColumnName",
    defaultMessage: "Name",
    description: "Column header: federated credential name.",
  },
  federatedColumnProvider: {
    id: "app.platformServiceAccounts.detail.federatedColumnProvider",
    defaultMessage: "Provider",
    description: "Column header: federated credential provider.",
  },
  federatedColumnSubject: {
    id: "app.platformServiceAccounts.detail.federatedColumnSubject",
    defaultMessage: "Subject",
    description:
      "Column header: the claims a CI token must match for the credential.",
  },
  federatedEmptyTitle: {
    id: "app.platformServiceAccounts.detail.federatedEmptyTitle",
    defaultMessage: "No federated credentials",
    description: "Title of the empty Federated credentials section.",
  },
  federatedEmptyBody: {
    id: "app.platformServiceAccounts.detail.federatedEmptyBody",
    defaultMessage:
      "No CI run can act as this account until the repository declaration lists a federated credential.",
    description: "Body of the empty Federated credentials section.",
  },
  subjectRepository: {
    id: "app.platformServiceAccounts.detail.subjectRepository",
    defaultMessage: "Repository",
    description:
      "Claim label of the federated credential subject key repository.",
  },
  subjectProjectPath: {
    id: "app.platformServiceAccounts.detail.subjectProjectPath",
    defaultMessage: "Project path",
    description:
      "Claim label of the federated credential subject key project_path.",
  },
  subjectRef: {
    id: "app.platformServiceAccounts.detail.subjectRef",
    defaultMessage: "Ref",
    description: "Claim label of the federated credential subject key ref.",
  },
  subjectEnvironment: {
    id: "app.platformServiceAccounts.detail.subjectEnvironment",
    defaultMessage: "Environment",
    description:
      "Claim label of the federated credential subject key environment.",
  },
  subjectWorkflowRef: {
    id: "app.platformServiceAccounts.detail.subjectWorkflowRef",
    defaultMessage: "Workflow ref",
    description:
      "Claim label of the federated credential subject key workflow_ref.",
  },
  subjectRefProtected: {
    id: "app.platformServiceAccounts.detail.subjectRefProtected",
    defaultMessage: "Protected ref",
    description:
      "Claim label of the federated credential subject key ref_protected.",
  },
  subjectYes: {
    id: "app.platformServiceAccounts.detail.subjectYes",
    defaultMessage: "Yes",
    description:
      "Value of a true boolean subject claim, such as Protected ref.",
  },
  subjectNo: {
    id: "app.platformServiceAccounts.detail.subjectNo",
    defaultMessage: "No",
    description:
      "Value of a false boolean subject claim, such as Protected ref.",
  },
  subjectEntry: {
    id: "app.platformServiceAccounts.detail.subjectEntry",
    defaultMessage: "{label}: {value}",
    description:
      "One line of the Subject cell: a claim label and the value it must match.",
  },
  connectionTitle: {
    id: "app.platformServiceAccounts.detail.connectionTitle",
    defaultMessage: "Connection",
    description: "Heading of the Connection section of the Details tab.",
  },
  connectionIntro: {
    id: "app.platformServiceAccounts.detail.connectionIntro",
    defaultMessage:
      "Use these values with the client secret to get short-lived tokens. HyperShell never stores or shows the secret after it is handed over.",
    description: "Introduction of the Connection section.",
  },
  clientId: {
    id: "app.platformServiceAccounts.detail.clientId",
    defaultMessage: "Client ID",
    description: "Term for the OAuth client ID.",
  },
  tokenEndpoint: {
    id: "app.platformServiceAccounts.detail.tokenEndpoint",
    defaultMessage: "Token endpoint",
    description: "Term for the token endpoint URL.",
  },
  issuer: {
    id: "app.platformServiceAccounts.detail.issuer",
    defaultMessage: "Issuer",
    description: "Term for the token issuer URL.",
  },
  managementScope: {
    id: "app.platformServiceAccounts.detail.managementScope",
    defaultMessage: "Management scope",
    description: "Term for the token scope used for management.",
  },
  tokenLifetime: {
    id: "app.platformServiceAccounts.detail.tokenLifetime",
    defaultMessage: "Token lifetime",
    description: "Term for the access token lifetime.",
  },
  tokenLifetimeValue: {
    id: "app.platformServiceAccounts.detail.tokenLifetimeValue",
    defaultMessage:
      "{minutes, plural, one {# minute} other {# minutes}} ({seconds})",
    description: "Access token lifetime in minutes, with the seconds value.",
  },
  copyClientId: {
    id: "app.platformServiceAccounts.detail.copyClientId",
    defaultMessage: "Copy client ID",
    description: "Accessible name of the control that copies the client ID.",
  },
  copyTokenEndpoint: {
    id: "app.platformServiceAccounts.detail.copyTokenEndpoint",
    defaultMessage: "Copy token endpoint",
    description: "Accessible name of the control that copies the endpoint.",
  },
  copyIssuer: {
    id: "app.platformServiceAccounts.detail.copyIssuer",
    defaultMessage: "Copy issuer",
    description: "Accessible name of the control that copies the issuer.",
  },
  copied: {
    id: "app.platformServiceAccounts.detail.copied",
    defaultMessage: "Copied",
    description: "Visible feedback after a value is copied.",
  },
  loginTitle: {
    id: "app.platformServiceAccounts.detail.loginTitle",
    defaultMessage: "Log in with hsctl",
    description: "Heading of the hsctl login command.",
  },
  loginHelp: {
    id: "app.platformServiceAccounts.detail.loginHelp",
    defaultMessage:
      "Replace the API URL with your HyperShell API URL. Save the client secret to a file that only you can read, and pass that file. hsctl refuses a secret on the command line.",
    description: "Help text of the hsctl login command.",
  },
  copyLoginCommand: {
    id: "app.platformServiceAccounts.detail.copyLoginCommand",
    defaultMessage: "Copy hsctl login command",
    description: "Accessible name of the control that copies the command.",
  },
  apiUrlField: {
    id: "app.platformServiceAccounts.detail.apiUrlField",
    defaultMessage: "API URL",
    description: "Accessible name of the editable API URL in the command.",
  },
});

/** Copy for the Gateways tab (WEB-PSA-20). */
export const platformServiceAccountGatewaysMessages = defineMessages({
  title: {
    id: "app.platformServiceAccounts.gateways.title",
    defaultMessage: "Gateways",
    description: "Heading of the Gateways tab section.",
  },
  description: {
    id: "app.platformServiceAccounts.gateways.description",
    defaultMessage:
      "Gateways this account has a role on. Access is granted or changed on each gateway's user access tab.",
    description: "Description of the Gateways tab section.",
  },
  refresh: {
    id: "app.platformServiceAccounts.gateways.refresh",
    defaultMessage: "Refresh gateways",
    description: "Accessible name of the Gateways tab refresh control.",
  },
  loading: {
    id: "app.platformServiceAccounts.gateways.loading",
    defaultMessage: "Loading gateways",
    description: "Screen reader label of the spinner while gateways load.",
  },
  loadError: {
    id: "app.platformServiceAccounts.gateways.loadError",
    defaultMessage: "Couldn't load the gateways",
    description: "Title of the inline alert when gateways fail to load.",
  },
  tableLabel: {
    id: "app.platformServiceAccounts.gateways.tableLabel",
    defaultMessage: "Gateways of {accountName}",
    description: "Accessible name of the gateways table.",
  },
  paginationTop: {
    id: "app.platformServiceAccounts.gateways.paginationTop",
    defaultMessage: "Gateways pagination, top",
    description: "Accessible name of the pagination above the table.",
  },
  paginationBottom: {
    id: "app.platformServiceAccounts.gateways.paginationBottom",
    defaultMessage: "Gateways pagination, bottom",
    description: "Accessible name of the pagination below the table.",
  },
  columnGateway: {
    id: "app.platformServiceAccounts.gateways.columnGateway",
    defaultMessage: "Gateway",
    description: "Column header for the gateway name.",
  },
  columnRole: {
    id: "app.platformServiceAccounts.gateways.columnRole",
    defaultMessage: "Role",
    description: "Column header for the account's role on the gateway.",
  },
  columnOwnership: {
    id: "app.platformServiceAccounts.gateways.columnOwnership",
    defaultMessage: "Ownership",
    description: "Column header for the account's ownership of the gateway.",
  },
  ownershipSole: {
    id: "app.platformServiceAccounts.gateways.ownershipSole",
    defaultMessage: "Only owner",
    description: "Ownership when the account is the gateway's only owner.",
  },
  ownershipShared: {
    id: "app.platformServiceAccounts.gateways.ownershipShared",
    defaultMessage: "Shared with other owners",
    description: "Ownership when the gateway has other owners too.",
  },
  ownershipNone: {
    id: "app.platformServiceAccounts.gateways.ownershipNone",
    defaultMessage: "Not an owner",
    description: "Ownership when the account is not a gateway owner.",
  },
  hiddenCount: {
    id: "app.platformServiceAccounts.gateways.hiddenCount",
    defaultMessage:
      "{count, plural, one {This account also has access to # other gateway that you can't view.} other {This account also has access to # other gateways that you can't view.}} A platform administrator can give details.",
    description: "Statement below the table about gateways you cannot view.",
  },
  hiddenOnly: {
    id: "app.platformServiceAccounts.gateways.hiddenOnly",
    defaultMessage:
      "{count, plural, one {This account has access to # gateway that you can't view.} other {This account has access to # gateways that you can't view.}} A platform administrator can give details.",
    description: "Statement when every gateway of the account is hidden.",
  },
  soleOwnerTitle: {
    id: "app.platformServiceAccounts.gateways.soleOwnerTitle",
    defaultMessage:
      "{accountName} is the only owner of {count, plural, one {# gateway} other {# gateways}}",
    description: "Title of the info alert about sole gateway ownership.",
  },
  soleOwnerLoadError: {
    id: "app.platformServiceAccounts.gateways.soleOwnerLoadError",
    defaultMessage:
      "Couldn't check whether {accountName} is the only owner of a gateway",
    description:
      "Title of the inline warning when the sole-owner gateway check fails.",
  },
  soleOwnerLoadErrorBody: {
    id: "app.platformServiceAccounts.gateways.soleOwnerLoadErrorBody",
    defaultMessage:
      "Retry to see whether any gateway depends on this account as its only owner. Delete runs this check again and doesn't continue until it succeeds.",
    description:
      "Body of the inline warning when the sole-owner gateway check fails.",
  },
  soleOwnerBody: {
    id: "app.platformServiceAccounts.gateways.soleOwnerBody",
    defaultMessage:
      "It can't be deleted until each of these gateways has another owner or is deleted.",
    description: "Body of the info alert about sole gateway ownership.",
  },
  soleOwnerHidden: {
    id: "app.platformServiceAccounts.gateways.soleOwnerHidden",
    defaultMessage:
      "{count, plural, one {You can't view # of these gateways.} other {You can't view # of these gateways.}}",
    description: "Number of solely owned gateways the user cannot view.",
  },
  emptyTitle: {
    id: "app.platformServiceAccounts.gateways.emptyTitle",
    defaultMessage: "No gateway access yet",
    description: "Title of the empty state when the account has no gateways.",
  },
  emptyBody: {
    id: "app.platformServiceAccounts.gateways.emptyBody",
    defaultMessage:
      "This account can provision its own gateways. A gateway's owner or admin can grant it access to an existing gateway.",
    description: "Body of the empty state when the account has no gateways.",
  },
});
