import { defineMessages } from "react-intl";

/** Copy for the gateway CI trusts tab (WEB-CIT-13). */
export const ciTrustMessages = defineMessages({
  tab: {
    id: "app.gateway.ciTrusts.tab",
    defaultMessage: "CI trusts",
    description: "Title of the gateway detail CI trusts tab.",
  },
  heading: {
    id: "app.gateway.ciTrusts.heading",
    defaultMessage: "CI trusts",
    description: "Heading of the CI trusts tab.",
  },
  description: {
    id: "app.gateway.ciTrusts.description",
    defaultMessage:
      "CI runs of a repository whose OIDC token matches a CI trust get short-lived tokens for this gateway from the CI token broker, with no stored secret.",
    description: "First sentence of the CI trusts tab description.",
  },
  defaultEventsDescription: {
    id: "app.gateway.ciTrusts.defaultEventsDescription",
    defaultMessage:
      "A GitHub trust with no event list accepts only push, scheduled, and manually dispatched runs (push, schedule, workflow_dispatch). pull_request_target runs never get a token.",
    description:
      "Second part of the CI trusts tab description: the default GitHub events. Event names are literal and not translated.",
  },
  refresh: {
    id: "app.gateway.ciTrusts.refresh",
    defaultMessage: "Refresh CI trusts",
    description: "Accessible name of the CI trusts tab refresh button.",
  },
  tableLabel: {
    id: "app.gateway.ciTrusts.tableLabel",
    defaultMessage: "CI trusts",
    description: "Accessible name of the CI trusts table.",
  },
  columnName: {
    id: "app.gateway.ciTrusts.columnName",
    defaultMessage: "Name",
    description: "Column header: CI trust name.",
  },
  columnProvider: {
    id: "app.gateway.ciTrusts.columnProvider",
    defaultMessage: "Provider",
    description: "Column header: CI provider of the trust.",
  },
  columnSubject: {
    id: "app.gateway.ciTrusts.columnSubject",
    defaultMessage: "Subject",
    description: "Column header: the claim matcher of the trust.",
  },
  columnRole: {
    id: "app.gateway.ciTrusts.columnRole",
    defaultMessage: "Role",
    description: "Column header: the OpenShell role the trust grants.",
  },
  columnStatus: {
    id: "app.gateway.ciTrusts.columnStatus",
    defaultMessage: "Status",
    description: "Column header: CI trust status.",
  },
  columnSource: {
    id: "app.gateway.ciTrusts.columnSource",
    defaultMessage: "Source",
    description: "Column header: whether a repository manages the trust.",
  },
  forgeGithub: {
    id: "app.gateway.ciTrusts.forgeGithub",
    defaultMessage: "GitHub",
    description: "Forge label of a GitHub CI provider.",
  },
  forgeGitlab: {
    id: "app.gateway.ciTrusts.forgeGitlab",
    defaultMessage: "GitLab",
    description: "Forge label of a GitLab CI provider.",
  },
  forgeForgejo: {
    id: "app.gateway.ciTrusts.forgeForgejo",
    defaultMessage: "Forgejo",
    description: "Forge label of a Forgejo CI provider.",
  },
  providerOption: {
    id: "app.gateway.ciTrusts.providerOption",
    defaultMessage: "{name} ({forge})",
    description:
      "One CI provider choice: provider name (data) and forge label.",
  },
  sourceRepository: {
    id: "app.gateway.ciTrusts.sourceRepository",
    defaultMessage: "Repository-managed",
    description: "Source of a trust that a repository import wrote.",
  },
  sourceDirect: {
    id: "app.gateway.ciTrusts.sourceDirect",
    defaultMessage: "Created directly",
    description: "Source of a trust that a user created.",
  },
  statusReady: {
    id: "app.gateway.ciTrusts.statusReady",
    defaultMessage: "Ready",
    description: "CI trust status: CI can use it.",
  },
  statusSettingUp: {
    id: "app.gateway.ciTrusts.statusSettingUp",
    defaultMessage: "Setting up",
    description: "CI trust status: HyperShell is setting it up.",
  },
  statusProviderNotReady: {
    id: "app.gateway.ciTrusts.statusProviderNotReady",
    defaultMessage: "Provider not ready",
    description: "CI trust status: its CI provider is not ready.",
  },
  statusUnknown: {
    id: "app.gateway.ciTrusts.statusUnknown",
    defaultMessage: "Unknown",
    description: "CI trust status: the console cannot read the provider.",
  },
  statusSettingUpBody: {
    id: "app.gateway.ciTrusts.statusSettingUpBody",
    defaultMessage:
      "HyperShell is setting up this trust. CI cannot use it yet.",
    description: "Explanation of the Setting up status.",
  },
  statusProviderNotReadyBody: {
    id: "app.gateway.ciTrusts.statusProviderNotReadyBody",
    defaultMessage:
      "A platform administrator must finish the setup of the CI provider before CI can use this trust.",
    description: "Explanation of the Provider not ready status.",
  },
  statusUnknownBody: {
    id: "app.gateway.ciTrusts.statusUnknownBody",
    defaultMessage: "The console cannot read the state of the CI provider.",
    description: "Explanation of the Unknown status.",
  },
  registrationNotVerified: {
    id: "app.gateway.ciTrusts.registrationNotVerified",
    defaultMessage: "Repository not verified",
    description: "Registration line: the repository is not verified.",
  },
  registrationNotRegistered: {
    id: "app.gateway.ciTrusts.registrationNotRegistered",
    defaultMessage: "Repository not registered",
    description: "Registration line: the repository is not registered.",
  },
  registrationBody: {
    id: "app.gateway.ciTrusts.registrationBody",
    defaultMessage:
      "On an instance that enforces repository verification, the CI token broker refuses this trust until the repository's registration is verified. <link>View the registration</link>",
    description:
      "Expanded row explanation of an unverified or unregistered repository, with a link.",
  },
  repositoryManagedBody: {
    id: "app.gateway.ciTrusts.repositoryManagedBody",
    defaultMessage:
      "The .hypershell declaration of its repository manages this trust. Make changes in that declaration: the next import replaces a change made elsewhere.",
    description: "Expanded row explanation of a repository-managed trust.",
  },
  details: {
    id: "app.gateway.ciTrusts.details",
    defaultMessage: "Details of {trustName}",
    description:
      "Toggle that expands the details of one CI trust. trustName is data.",
  },
  workspace: {
    id: "app.gateway.ciTrusts.workspace",
    defaultMessage: "Workspace",
    description: "Expanded row label: the OpenShell workspace of the trust.",
  },
  exchangeEndpoint: {
    id: "app.gateway.ciTrusts.exchangeEndpoint",
    defaultMessage: "Exchange endpoint",
    description: "Expanded row label: the token exchange endpoint.",
  },
  workflowSnippet: {
    id: "app.gateway.ciTrusts.workflowSnippet",
    defaultMessage: "Workflow snippet",
    description: "Expanded row label: the CI snippet for the workflow.",
  },
  workflowSnippetPending: {
    id: "app.gateway.ciTrusts.workflowSnippetPending",
    defaultMessage: "The workflow snippet appears when the trust is ready.",
    description: "Expanded row text when the workflow hint is not set.",
  },
  copyWorkflowSnippet: {
    id: "app.gateway.ciTrusts.copyWorkflowSnippet",
    defaultMessage: "Copy the workflow snippet of {trustName}",
    description: "Accessible name of the workflow snippet copy action.",
  },
  statusDetail: {
    id: "app.gateway.ciTrusts.statusDetail",
    defaultMessage: "Status",
    description: "Expanded row label: explanation of the status.",
  },
  loading: {
    id: "app.gateway.ciTrusts.loading",
    defaultMessage: "Loading CI trusts",
    description: "Accessible name of the CI trusts loading indicator.",
  },
  loadError: {
    id: "app.gateway.ciTrusts.loadError",
    defaultMessage: "CI trusts could not be loaded",
    description: "Title of the CI trusts load error alert.",
  },
  loadErrorBody: {
    id: "app.gateway.ciTrusts.loadErrorBody",
    defaultMessage: "Try again. If the problem continues, refresh the page.",
    description: "Body of the CI trusts load error alert.",
  },
  noAccess: {
    id: "app.gateway.ciTrusts.noAccess",
    defaultMessage: "You cannot view the CI trusts of this gateway",
    description: "Title of the CI trusts no access alert.",
  },
  noAccessBody: {
    id: "app.gateway.ciTrusts.noAccessBody",
    defaultMessage: "Gateway owners, admins, and viewers can view CI trusts.",
    description: "Body of the CI trusts no access alert.",
  },
  emptyTitle: {
    id: "app.gateway.ciTrusts.emptyTitle",
    defaultMessage: "No CI trusts",
    description: "Title of the empty CI trusts state.",
  },
  emptyBody: {
    id: "app.gateway.ciTrusts.emptyBody",
    defaultMessage:
      "No CI trusts exist for this gateway. A CI trust lets CI runs of one repository get short-lived tokens for this gateway, with no stored secret.",
    description: "Body of the empty CI trusts state.",
  },
  readOnly: {
    id: "app.gateway.ciTrusts.readOnly",
    defaultMessage: "Gateway owners and admins create and delete CI trusts.",
    description: "Read-only alert and disabled create reason.",
  },
  brokerUnavailable: {
    id: "app.gateway.ciTrusts.brokerUnavailable",
    defaultMessage:
      "The CI token broker is not available on this HyperShell instance, so CI trusts cannot be created here.",
    description: "Broker unavailable alert and disabled create reason.",
  },
  noProviders: {
    id: "app.gateway.ciTrusts.noProviders",
    defaultMessage:
      "No CI provider is registered on this instance. A platform administrator registers CI providers.",
    description: "Disabled create reason when no CI provider exists.",
  },
  create: {
    id: "app.gateway.ciTrusts.create",
    defaultMessage: "Create CI trust",
    description: "Action that opens the create CI trust form.",
  },
  createTitle: {
    id: "app.gateway.ciTrusts.createTitle",
    defaultMessage: "Create CI trust",
    description: "Title of the create CI trust modal.",
  },
  creating: {
    id: "app.gateway.ciTrusts.creating",
    defaultMessage: "Creating CI trust",
    description: "Progress text of the create submit action.",
  },
  createSuccess: {
    id: "app.gateway.ciTrusts.createSuccess",
    defaultMessage: "CI trust {trustName} created",
    description: "Title of the create success alert. trustName is data.",
  },
  createSuccessBody: {
    id: "app.gateway.ciTrusts.createSuccessBody",
    defaultMessage:
      "CI can use the trust when it is ready. Expand its row to see the workflow snippet.",
    description: "Body of the create success alert.",
  },
  fieldProvider: {
    id: "app.gateway.ciTrusts.fieldProvider",
    defaultMessage: "CI provider",
    description: "Create form field: CI provider.",
  },
  fieldProviderPlaceholder: {
    id: "app.gateway.ciTrusts.fieldProviderPlaceholder",
    defaultMessage: "Select a CI provider",
    description: "Placeholder choice of the CI provider field.",
  },
  fieldProviderNotReady: {
    id: "app.gateway.ciTrusts.fieldProviderNotReady",
    defaultMessage:
      "The trust is not ready until a platform administrator finishes the setup of this CI provider.",
    description: "Helper text when the chosen provider is not ready.",
  },
  fieldName: {
    id: "app.gateway.ciTrusts.fieldName",
    defaultMessage: "Name",
    description: "Create form field: trust name.",
  },
  fieldNameHelp: {
    id: "app.gateway.ciTrusts.fieldNameHelp",
    defaultMessage: "Optional. When empty, HyperShell derives a name.",
    description: "Helper text of the Name field.",
  },
  fieldRepository: {
    id: "app.gateway.ciTrusts.fieldRepository",
    defaultMessage: "Repository",
    description: "Create form field: repository.",
  },
  fieldRepositoryHelp: {
    id: "app.gateway.ciTrusts.fieldRepositoryHelp",
    defaultMessage: "In the form owner/name.",
    description: "Helper text of the Repository field.",
  },
  fieldProjectPath: {
    id: "app.gateway.ciTrusts.fieldProjectPath",
    defaultMessage: "Project path",
    description: "Create form field: GitLab project path.",
  },
  fieldProjectPathHelp: {
    id: "app.gateway.ciTrusts.fieldProjectPathHelp",
    defaultMessage: "In the form group/project.",
    description: "Helper text of the Project path field.",
  },
  fieldRef: {
    id: "app.gateway.ciTrusts.fieldRef",
    defaultMessage: "Ref",
    description: "Create form field: git ref.",
  },
  fieldRefHelp: {
    id: "app.gateway.ciTrusts.fieldRefHelp",
    defaultMessage: "Optional, for example refs/heads/main.",
    description: "Helper text of the Ref field.",
  },
  fieldRefProtected: {
    id: "app.gateway.ciTrusts.fieldRefProtected",
    defaultMessage: "Require a protected ref",
    description: "Create form check box: require a protected ref.",
  },
  fieldWorkflow: {
    id: "app.gateway.ciTrusts.fieldWorkflow",
    defaultMessage: "Workflow",
    description: "Create form field: GitHub job_workflow_ref.",
  },
  fieldWorkflowHelp: {
    id: "app.gateway.ciTrusts.fieldWorkflowHelp",
    defaultMessage: "Optional, the full job_workflow_ref value.",
    description: "Helper text of the Workflow field.",
  },
  fieldEnvironment: {
    id: "app.gateway.ciTrusts.fieldEnvironment",
    defaultMessage: "Required environment",
    description: "Create form field: required CI environment.",
  },
  fieldEnvironmentHelp: {
    id: "app.gateway.ciTrusts.fieldEnvironmentHelp",
    defaultMessage:
      "Optional. The broker gives a token only to a job that runs in this environment. A GitHub Environment with required reviewers makes each run wait for approval.",
    description: "Helper text of the Required environment field.",
  },
  fieldEvents: {
    id: "app.gateway.ciTrusts.fieldEvents",
    defaultMessage: "Accepted events",
    description: "Create form field group: accepted GitHub events.",
  },
  eventsDefault: {
    id: "app.gateway.ciTrusts.eventsDefault",
    defaultMessage: "Default events (push, schedule, workflow_dispatch)",
    description:
      "Accepted events choice: the default list. Event names are literal.",
  },
  eventsChoose: {
    id: "app.gateway.ciTrusts.eventsChoose",
    defaultMessage: "Choose events",
    description: "Accepted events choice: the user lists the events.",
  },
  eventsInput: {
    id: "app.gateway.ciTrusts.eventsInput",
    defaultMessage: "Event name",
    description: "Accessible name of the event name text input.",
  },
  eventsInputHelp: {
    id: "app.gateway.ciTrusts.eventsInputHelp",
    defaultMessage:
      "Type a GitHub event name and press Enter or type a comma to add it.",
    description: "Helper text of the event name input.",
  },
  eventsListLabel: {
    id: "app.gateway.ciTrusts.eventsListLabel",
    defaultMessage: "Chosen events",
    description: "Accessible name of the chosen events label group.",
  },
  removeEvent: {
    id: "app.gateway.ciTrusts.removeEvent",
    defaultMessage: "Remove event {event}",
    description: "Accessible name of an event label remove control.",
  },
  eventAdded: {
    id: "app.gateway.ciTrusts.eventAdded",
    defaultMessage: "Added event {event}",
    description: "Live announcement after an event is added.",
  },
  eventRemoved: {
    id: "app.gateway.ciTrusts.eventRemoved",
    defaultMessage: "Removed event {event}",
    description: "Live announcement after an event is removed.",
  },
  fieldRole: {
    id: "app.gateway.ciTrusts.fieldRole",
    defaultMessage: "Role",
    description: "Create form field group: OpenShell role.",
  },
  roleUserDescription: {
    id: "app.gateway.ciTrusts.roleUserDescription",
    defaultMessage: "CI runs act as an OpenShell user of this gateway.",
    description: "Description of the openshell-user role choice.",
  },
  roleAdminDescription: {
    id: "app.gateway.ciTrusts.roleAdminDescription",
    defaultMessage: "CI runs act as an OpenShell admin of this gateway.",
    description: "Description of the openshell-admin role choice.",
  },
  errorRequired: {
    id: "app.gateway.ciTrusts.errorRequired",
    defaultMessage: "Enter a value.",
    description: "Inline error of an empty required field.",
  },
  errorProviderRequired: {
    id: "app.gateway.ciTrusts.errorProviderRequired",
    defaultMessage: "Select a CI provider.",
    description: "Inline error when no CI provider is selected.",
  },
  errorEventsEmpty: {
    id: "app.gateway.ciTrusts.errorEventsEmpty",
    defaultMessage: "Add at least one event, or choose Default events.",
    description: "Inline error of an empty chosen event list.",
  },
  errorEventsTooMany: {
    id: "app.gateway.ciTrusts.errorEventsTooMany",
    defaultMessage: "Choose at most 20 events.",
    description: "Inline error of more than 20 events.",
  },
  errorEventsDuplicate: {
    id: "app.gateway.ciTrusts.errorEventsDuplicate",
    defaultMessage: "The event {event} is listed twice.",
    description: "Inline error of a duplicate event. event is data.",
  },
  errorEventsInvalid: {
    id: "app.gateway.ciTrusts.errorEventsInvalid",
    defaultMessage:
      "The event {event} is not valid. Use 1 to 64 lowercase letters, digits, and underscores, starting with a letter.",
    description: "Inline error of a malformed event name. event is data.",
  },
  errorEventsPullRequestTarget: {
    id: "app.gateway.ciTrusts.errorEventsPullRequestTarget",
    defaultMessage: "pull_request_target runs can never get a token.",
    description:
      "Inline error when pull_request_target is chosen. The event name is literal.",
  },
  errorNameInUse: {
    id: "app.gateway.ciTrusts.errorNameInUse",
    defaultMessage: "This name is already in use.",
    description: "Inline Name error after a 409 conflict.",
  },
  errorDefaultNameInUse: {
    id: "app.gateway.ciTrusts.errorDefaultNameInUse",
    defaultMessage:
      "The name is already in use: the default name for this provider and role is in use, so enter a name.",
    description: "Inline Name error after a 409 conflict with an empty Name.",
  },
  errorFieldNotSupported: {
    id: "app.gateway.ciTrusts.errorFieldNotSupported",
    defaultMessage: "The CI provider does not support the subject key {key}.",
    description: "Form alert of a field_not_supported_by_provider refusal.",
  },
  errorRepositoryNotRegistered: {
    id: "app.gateway.ciTrusts.errorRepositoryNotRegistered",
    defaultMessage:
      "The repository must have a verified registration before a CI trust can name it. <link>View repository registrations</link>",
    description: "Form alert of a repository_not_registered refusal.",
  },
  errorInvalid: {
    id: "app.gateway.ciTrusts.errorInvalid",
    defaultMessage: "The CI trust was refused: {reason}",
    description: "Form alert of another 400 refusal. reason is data.",
  },
  errorCreateDenied: {
    id: "app.gateway.ciTrusts.errorCreateDenied",
    defaultMessage:
      "You can no longer create CI trusts on this gateway, or you cannot grant the selected role.",
    description: "Form alert of a 403 create refusal.",
  },
  errorCreateFailed: {
    id: "app.gateway.ciTrusts.errorCreateFailed",
    defaultMessage: "The CI trust could not be created. Try again.",
    description: "Form alert of another create failure.",
  },
  formErrorTitle: {
    id: "app.gateway.ciTrusts.formErrorTitle",
    defaultMessage: "The CI trust was not created",
    description: "Title of the create form alert.",
  },
  delete: {
    id: "app.gateway.ciTrusts.delete",
    defaultMessage: "Delete",
    description: "Row action that deletes a CI trust.",
  },
  rowActions: {
    id: "app.gateway.ciTrusts.rowActions",
    defaultMessage: "Actions for {trustName}",
    description: "Accessible name of a CI trust row actions menu.",
  },
  deleteTitle: {
    id: "app.gateway.ciTrusts.deleteTitle",
    defaultMessage: "Delete CI trust {trustName}?",
    description: "Title of the delete CI trust modal. trustName is data.",
  },
  deleteBody: {
    id: "app.gateway.ciTrusts.deleteBody",
    defaultMessage:
      "CI runs that match this trust stop getting tokens for this gateway.",
    description: "Body of the delete CI trust modal.",
  },
  deleteConfirm: {
    id: "app.gateway.ciTrusts.deleteConfirm",
    defaultMessage: "Delete CI trust",
    description: "Confirming action of the delete CI trust modal.",
  },
  deleting: {
    id: "app.gateway.ciTrusts.deleting",
    defaultMessage: "Deleting CI trust",
    description: "Progress text of the delete action.",
  },
  deleteSuccess: {
    id: "app.gateway.ciTrusts.deleteSuccess",
    defaultMessage: "CI trust {trustName} deleted",
    description: "Title of the delete success alert. trustName is data.",
  },
  deleteDenied: {
    id: "app.gateway.ciTrusts.deleteDenied",
    defaultMessage: "You can no longer delete CI trusts on this gateway.",
    description: "Alert of a 403 delete refusal.",
  },
  deleteFailed: {
    id: "app.gateway.ciTrusts.deleteFailed",
    defaultMessage: "The CI trust could not be deleted. Try again.",
    description: "Alert of another delete failure.",
  },
  closeAlert: {
    id: "app.gateway.ciTrusts.closeAlert",
    defaultMessage: "Close",
    description: "Accessible name of the close button of a result alert.",
  },
});
