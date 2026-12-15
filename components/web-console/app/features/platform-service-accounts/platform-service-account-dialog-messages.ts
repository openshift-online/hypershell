import { defineMessages } from "react-intl";

/** Copy for the platform service account dialogs (WEB-PSA-09 to WEB-PSA-15). */
export const platformServiceAccountDialogMessages = defineMessages({
  cancel: {
    id: "app.platformServiceAccounts.dialog.cancel",
    defaultMessage: "Cancel",
    description: "Safe action that closes a dialog without a change.",
  },
  close: {
    id: "app.platformServiceAccounts.dialog.close",
    defaultMessage: "Close",
    description: "Action that closes an informational dialog.",
  },
  retry: {
    id: "app.platformServiceAccounts.dialog.retry",
    defaultMessage: "Retry",
    description: "Action that repeats a failed request.",
  },
  createTitle: {
    id: "app.platformServiceAccounts.dialog.createTitle",
    defaultMessage: "Create platform service account",
    description: "Title of the create modal.",
  },
  createDescription: {
    id: "app.platformServiceAccounts.dialog.createDescription",
    defaultMessage:
      "A platform service account belongs to the platform, not to one gateway.",
    description: "Description of the create modal.",
  },
  createSubmit: {
    id: "app.platformServiceAccounts.dialog.createSubmit",
    defaultMessage: "Create",
    description: "Submit action of the create modal.",
  },
  creating: {
    id: "app.platformServiceAccounts.dialog.creating",
    defaultMessage: "Creating the platform service account",
    description: "Screen reader text of the create progress indicator.",
  },
  createCapabilities: {
    id: "app.platformServiceAccounts.dialog.createCapabilities",
    defaultMessage:
      "The new account can provision gateways and owns the gateways it provisions. It can't access an existing gateway until a gateway owner or admin grants it access. You become its first owner. Owners can manage the account, but they can't access its gateways.",
    description:
      "Explanation below the create form of what the account can do.",
  },
  fieldName: {
    id: "app.platformServiceAccounts.dialog.fieldName",
    defaultMessage: "Name",
    description: "Label of the Name field.",
  },
  fieldNameHelp: {
    id: "app.platformServiceAccounts.dialog.fieldNameHelp",
    defaultMessage:
      "Up to 128 characters. Must be unique across platform service accounts, ignoring letter case.",
    description: "Constraint shown under the Name field.",
  },
  fieldDescription: {
    id: "app.platformServiceAccounts.dialog.fieldDescription",
    defaultMessage: "Description",
    description: "Label of the Description field.",
  },
  fieldDescriptionHelp: {
    id: "app.platformServiceAccounts.dialog.fieldDescriptionHelp",
    defaultMessage: "Optional. Up to 1024 characters.",
    description: "Constraint shown under the Description field.",
  },
  fieldCostCenter: {
    id: "app.platformServiceAccounts.dialog.fieldCostCenter",
    defaultMessage: "Cost center",
    description: "Label of the Cost center field.",
  },
  fieldCostCenterHelp: {
    id: "app.platformServiceAccounts.dialog.fieldCostCenterHelp",
    defaultMessage:
      "Optional. Groups the costs of every gateway this account owns in cost reports. Use 1 to 64 characters: letters, digits, periods (.), underscores (_), and hyphens (-).",
    description: "Purpose and format rule shown under the Cost center field.",
  },
  costCenterLookupLink: {
    id: "app.platformServiceAccounts.dialog.costCenterLookupLink",
    defaultMessage: "Find a cost center",
    description: "Visible text of the external cost center lookup link.",
  },
  costCenterLookupLinkLabel: {
    id: "app.platformServiceAccounts.dialog.costCenterLookupLinkLabel",
    defaultMessage: "Find a cost center (opens in a new tab)",
    description: "Accessible name of the external cost center lookup link.",
  },
  errorNameRequired: {
    id: "app.platformServiceAccounts.dialog.errorNameRequired",
    defaultMessage: "Enter a name.",
    description: "Error when the Name field is empty.",
  },
  errorNameTooLong: {
    id: "app.platformServiceAccounts.dialog.errorNameTooLong",
    defaultMessage: "Use at most 128 characters.",
    description: "Error when the name is longer than 128 characters.",
  },
  errorNameExists: {
    id: "app.platformServiceAccounts.dialog.errorNameExists",
    defaultMessage:
      "This name is already used by another platform service account. Names are compared ignoring letter case.",
    description: "Error when the API reports that the name is already used.",
  },
  errorDescriptionTooLong: {
    id: "app.platformServiceAccounts.dialog.errorDescriptionTooLong",
    defaultMessage: "Use at most 1024 characters.",
    description: "Error when the description is longer than 1024 characters.",
  },
  errorCostCenterFormat: {
    id: "app.platformServiceAccounts.dialog.errorCostCenterFormat",
    defaultMessage:
      "Use 1 to 64 characters: letters, digits, periods (.), underscores (_), and hyphens (-).",
    description:
      "Error when the cost center has a character that is not allowed.",
  },
  errorSummaryTitle: {
    id: "app.platformServiceAccounts.dialog.errorSummaryTitle",
    defaultMessage:
      "{count, plural, one {Fix # field} other {Fix # fields}} before you continue",
    description: "Title of the danger alert that lists the invalid fields.",
  },
  errorValidationTitle: {
    id: "app.platformServiceAccounts.dialog.errorValidationTitle",
    defaultMessage: "The entries weren't accepted",
    description: "Title of the form alert for an API validation message.",
  },
  errorDeniedTitle: {
    id: "app.platformServiceAccounts.dialog.errorDeniedTitle",
    defaultMessage: "You don't have permission",
    description: "Title of the alert when the API refuses with 403.",
  },
  errorAccountGoneTitle: {
    id: "app.platformServiceAccounts.dialog.errorAccountGoneTitle",
    defaultMessage: "The account no longer exists",
    description: "Title of the alert when the API returns 404.",
  },
  createFailedTitle: {
    id: "app.platformServiceAccounts.dialog.createFailedTitle",
    defaultMessage: "Nothing was created",
    description: "Title of the alert when create fails with a server error.",
  },
  createFailedBody: {
    id: "app.platformServiceAccounts.dialog.createFailedBody",
    defaultMessage:
      "The platform service account couldn't be created. Your entries are kept, so you can try again.",
    description: "Body of the alert when create fails with a server error.",
  },
  createUnknownTitle: {
    id: "app.platformServiceAccounts.dialog.createUnknownTitle",
    defaultMessage: "The account may have been created",
    description: "Title of the warning when create got no response.",
  },
  createUnknownBody: {
    id: "app.platformServiceAccounts.dialog.createUnknownBody",
    defaultMessage:
      "The request got no response, so the account may have been created without its secret being shown. Check the platform service accounts list. If the account exists, replace its secret with Regenerate secret.",
    description: "Body of the warning when create got no response.",
  },
  secretTitleCreated: {
    id: "app.platformServiceAccounts.dialog.secretTitleCreated",
    defaultMessage: "Platform service account {name} created",
    description: "Title of the secret dialog after a create.",
  },
  secretTitleRegenerated: {
    id: "app.platformServiceAccounts.dialog.secretTitleRegenerated",
    defaultMessage: "New client secret for {name}",
    description: "Title of the secret dialog after a regenerate.",
  },
  secretAlertTitle: {
    id: "app.platformServiceAccounts.dialog.secretAlertTitle",
    defaultMessage: "Save the client secret before you close this dialog",
    description: "Title of the info alert in the secret dialog.",
  },
  secretAlertBody: {
    id: "app.platformServiceAccounts.dialog.secretAlertBody",
    defaultMessage:
      "This is the only time HyperShell shows the client secret. Use it with the client ID to log in.",
    description: "Body of the info alert in the secret dialog.",
  },
  secretAlertRegenerated: {
    id: "app.platformServiceAccounts.dialog.secretAlertRegenerated",
    defaultMessage:
      "The previous secret has stopped working. Update anything that still uses it.",
    description: "Extra alert text in the secret dialog after a regenerate.",
  },
  clientId: {
    id: "app.platformServiceAccounts.dialog.clientId",
    defaultMessage: "Client ID",
    description: "Label of the client ID value.",
  },
  clientIdFor: {
    id: "app.platformServiceAccounts.dialog.clientIdFor",
    defaultMessage: "Client ID for {name}",
    description:
      "Accessible name of the client ID value of the named platform service account.",
  },
  copyClientId: {
    id: "app.platformServiceAccounts.dialog.copyClientId",
    defaultMessage: "Copy client ID for {name}",
    description:
      "Accessible name of the control that copies the client ID of the named platform service account.",
  },
  copied: {
    id: "app.platformServiceAccounts.dialog.copied",
    defaultMessage: "Copied",
    description: "Feedback after a value was copied.",
  },
  clientSecret: {
    id: "app.platformServiceAccounts.dialog.clientSecret",
    defaultMessage: "Client secret",
    description: "Heading above the client secret field.",
  },
  loginSection: {
    id: "app.platformServiceAccounts.dialog.loginSection",
    defaultMessage: "Log in with hsctl",
    description: "Toggle text of the hsctl login section.",
  },
  loginSteps: {
    id: "app.platformServiceAccounts.dialog.loginSteps",
    defaultMessage:
      "Save the client secret to a file that only you can read, then run this command. Replace the API URL with the HyperShell API URL. hsctl refuses a client secret on the command line.",
    description: "Instructions of the hsctl login section.",
  },
  loginCopy: {
    id: "app.platformServiceAccounts.dialog.loginCopy",
    defaultMessage: "Copy the hsctl login command",
    description: "Accessible name of the copy control of the login command.",
  },
  ciSection: {
    id: "app.platformServiceAccounts.dialog.ciSection",
    defaultMessage: "Use in a CI job",
    description: "Toggle text of the CI job section.",
  },
  ciSteps: {
    id: "app.platformServiceAccounts.dialog.ciSteps",
    defaultMessage:
      "Store the client secret in your CI secret store. In the job, set HSCTL_URL, HSCTL_CLIENT_ID, and HSCTL_CLIENT_SECRET from it, then run hsctl commands.",
    description: "Instructions of the CI job section.",
  },
  ciCopy: {
    id: "app.platformServiceAccounts.dialog.ciCopy",
    defaultMessage: "Copy the CI job commands",
    description: "Accessible name of the copy control of the CI commands.",
  },
  apiUrlField: {
    id: "app.platformServiceAccounts.dialog.apiUrlField",
    defaultMessage: "HyperShell API URL (editable)",
    description: "Accessible name of the editable API URL in a command.",
  },
  done: {
    id: "app.platformServiceAccounts.dialog.done",
    defaultMessage: "Done",
    description: "Only action of the secret dialog.",
  },
  editTitle: {
    id: "app.platformServiceAccounts.dialog.editTitle",
    defaultMessage: "Edit {name}",
    description: "Title of the edit modal.",
  },
  editCostCenterInfo: {
    id: "app.platformServiceAccounts.dialog.editCostCenterInfo",
    defaultMessage:
      "A cost center change applies from now on. Costs already reported stay under the previous cost center.",
    description: "Info alert in the edit modal about cost center changes.",
  },
  editSave: {
    id: "app.platformServiceAccounts.dialog.editSave",
    defaultMessage: "Save",
    description: "Submit action of the edit modal.",
  },
  saving: {
    id: "app.platformServiceAccounts.dialog.saving",
    defaultMessage: "Saving the platform service account",
    description: "Screen reader text of the save progress indicator.",
  },
  editNothingChanged: {
    id: "app.platformServiceAccounts.dialog.editNothingChanged",
    defaultMessage: "Nothing was changed",
    description: "Alert title when an edit was refused.",
  },
  editFailedBody: {
    id: "app.platformServiceAccounts.dialog.editFailedBody",
    defaultMessage:
      "The platform service account couldn't be saved. Your entries are kept, so you can try again.",
    description: "Alert body when an edit fails with a server error.",
  },
  editedToast: {
    id: "app.platformServiceAccounts.dialog.editedToast",
    defaultMessage: "Platform service account {name} updated",
    description: "Success toast after an edit.",
  },
  regenerateTitle: {
    id: "app.platformServiceAccounts.dialog.regenerateTitle",
    defaultMessage: "Regenerate the secret of {name}?",
    description: "Title of the regenerate confirmation.",
  },
  regenerateStops: {
    id: "app.platformServiceAccounts.dialog.regenerateStops",
    defaultMessage:
      "The current secret stops working immediately. There is no overlap period.",
    description: "Regenerate confirmation: the old secret stops at once.",
  },
  regenerateFails: {
    id: "app.platformServiceAccounts.dialog.regenerateFails",
    defaultMessage:
      "Anything that uses it, such as a CI job, fails until it is updated with the new secret.",
    description: "Regenerate confirmation: users of the old secret fail.",
  },
  regenerateUnchanged: {
    id: "app.platformServiceAccounts.dialog.regenerateUnchanged",
    defaultMessage:
      "The client ID, owners, and gateway access don't change. Access tokens issued earlier keep working until they expire.",
    description: "Regenerate confirmation: what stays the same.",
  },
  regenerateConfirm: {
    id: "app.platformServiceAccounts.dialog.regenerateConfirm",
    defaultMessage: "Regenerate secret",
    description: "Danger confirm action of the regenerate confirmation.",
  },
  regenerating: {
    id: "app.platformServiceAccounts.dialog.regenerating",
    defaultMessage: "Regenerating the secret",
    description: "Screen reader text of the regenerate progress indicator.",
  },
  regenerateNotMutable: {
    id: "app.platformServiceAccounts.dialog.regenerateNotMutable",
    defaultMessage: "The account's current status doesn't allow a new secret.",
    description:
      "Alert when regenerate returns 409 service_account_not_mutable.",
  },
  regenerateFailedTitle: {
    id: "app.platformServiceAccounts.dialog.regenerateFailedTitle",
    defaultMessage: "The secret wasn't changed",
    description: "Alert title when regenerate fails with a server error.",
  },
  regenerateFailedBody: {
    id: "app.platformServiceAccounts.dialog.regenerateFailedBody",
    defaultMessage: "The current secret still works. Try again.",
    description: "Alert body when regenerate fails with a server error.",
  },
  disableTitle: {
    id: "app.platformServiceAccounts.dialog.disableTitle",
    defaultMessage: "Disable {name}?",
    description: "Title of the disable confirmation.",
  },
  disableBody: {
    id: "app.platformServiceAccounts.dialog.disableBody",
    defaultMessage:
      "A disabled account can't get new tokens. Tokens issued earlier keep working on gateways until they expire, and its gateways keep running. Its owners, gateway access, and client secret stay unchanged, so you can enable it again without a new secret.",
    description: "Body of the disable confirmation.",
  },
  disableRepositoryBody: {
    id: "app.platformServiceAccounts.dialog.disableRepositoryBody",
    defaultMessage:
      "A disabled account can't get new tokens. CI runs of the declaring repository get no new tokens for it. Tokens issued earlier keep working on gateways until they expire, and its gateways keep running. Its owners, gateway access, and federated credentials stay unchanged. The repository import doesn't enable it again, so only an owner or a platform administrator can enable it.",
    description:
      "Body of the disable confirmation for a repository-managed account.",
  },
  disableConfirm: {
    id: "app.platformServiceAccounts.dialog.disableConfirm",
    defaultMessage: "Disable",
    description: "Primary confirm action of the disable confirmation.",
  },
  disabling: {
    id: "app.platformServiceAccounts.dialog.disabling",
    defaultMessage: "Disabling the account",
    description: "Screen reader text of the disable progress indicator.",
  },
  changeNotMutable: {
    id: "app.platformServiceAccounts.dialog.changeNotMutable",
    defaultMessage: "The account's current status doesn't allow this change.",
    description: "Message when disable or enable returns 409 not mutable.",
  },
  changeFailedTitle: {
    id: "app.platformServiceAccounts.dialog.changeFailedTitle",
    defaultMessage: "The change wasn't made",
    description: "Alert title when disable or enable fails.",
  },
  changeFailedBody: {
    id: "app.platformServiceAccounts.dialog.changeFailedBody",
    defaultMessage: "Try again in a moment.",
    description: "Alert body when disable or enable fails with a server error.",
  },
  disabledToastTitle: {
    id: "app.platformServiceAccounts.dialog.disabledToastTitle",
    defaultMessage: "Platform service account {name} disabled",
    description: "Success toast title after a disable.",
  },
  disabledToastBody: {
    id: "app.platformServiceAccounts.dialog.disabledToastBody",
    defaultMessage: "It can't get new tokens until it's enabled again.",
    description: "Success toast body after a disable.",
  },
  disableAcceptedTitle: {
    id: "app.platformServiceAccounts.dialog.disableAcceptedTitle",
    defaultMessage: "Disabling {name} was accepted",
    description: "Info toast title when a disable returns 202.",
  },
  enabledToastTitle: {
    id: "app.platformServiceAccounts.dialog.enabledToastTitle",
    defaultMessage: "Platform service account {name} enabled",
    description: "Success toast title after an enable.",
  },
  enabledToastBody: {
    id: "app.platformServiceAccounts.dialog.enabledToastBody",
    defaultMessage: "It can get tokens again with its existing client secret.",
    description: "Success toast body after an enable.",
  },
  enabledRepositoryToastBody: {
    id: "app.platformServiceAccounts.dialog.enabledRepositoryToastBody",
    defaultMessage:
      "CI runs that match its federated credentials can get tokens again.",
    description:
      "Success toast body after enabling a repository-managed account.",
  },
  enableAcceptedTitle: {
    id: "app.platformServiceAccounts.dialog.enableAcceptedTitle",
    defaultMessage: "Enabling {name} was accepted",
    description: "Info toast title when an enable returns 202.",
  },
  changeAcceptedBody: {
    id: "app.platformServiceAccounts.dialog.changeAcceptedBody",
    defaultMessage: "The change is still being applied.",
    description: "Info toast body when disable or enable returns 202.",
  },
  enableFailedTitle: {
    id: "app.platformServiceAccounts.dialog.enableFailedTitle",
    defaultMessage: "{name} not enabled",
    description: "Danger toast title when an enable fails.",
  },
  deleteTitle: {
    id: "app.platformServiceAccounts.dialog.deleteTitle",
    defaultMessage: "Permanently delete {name}?",
    description: "Title of the deletion modals.",
  },
  deleteChecking: {
    id: "app.platformServiceAccounts.dialog.deleteChecking",
    defaultMessage: "Checking the gateways of this account",
    description: "Spinner name while the delete checks run.",
  },
  deleteCheckFailedTitle: {
    id: "app.platformServiceAccounts.dialog.deleteCheckFailedTitle",
    defaultMessage: "Couldn't check the gateways of this account",
    description: "Alert title when a delete check request fails.",
  },
  deleteCheckFailedBody: {
    id: "app.platformServiceAccounts.dialog.deleteCheckFailedBody",
    defaultMessage:
      "The account can't be deleted until the check succeeds. Try again.",
    description: "Alert body when a delete check request fails.",
  },
  deletePermanent: {
    id: "app.platformServiceAccounts.dialog.deletePermanent",
    defaultMessage:
      "Deleting {name} is permanent. It removes the client secret and stops anything that uses the account. This can't be undone.",
    description: "Body of the deletion modals.",
  },
  deleteAccessTitle: {
    id: "app.platformServiceAccounts.dialog.deleteAccessTitle",
    defaultMessage:
      "{name} loses access to {count, plural, one {# gateway} other {# gateways}}",
    description:
      "Warning alert title in the deletion modal with gateway access.",
  },
  deleteAccessBody: {
    id: "app.platformServiceAccounts.dialog.deleteAccessBody",
    defaultMessage: "The gateways and their other members aren't affected.",
    description:
      "Warning alert body in the deletion modal with gateway access.",
  },
  deleteConfirm: {
    id: "app.platformServiceAccounts.dialog.deleteConfirm",
    defaultMessage: "Delete",
    description: "Danger confirm action of the deletion modals.",
  },
  deleting: {
    id: "app.platformServiceAccounts.dialog.deleting",
    defaultMessage: "Deleting the account",
    description: "Screen reader text of the delete progress indicator.",
  },
  deleteFailedTitle: {
    id: "app.platformServiceAccounts.dialog.deleteFailedTitle",
    defaultMessage: "Nothing was deleted",
    description: "Alert title when delete fails with a server error.",
  },
  deleteFailedBody: {
    id: "app.platformServiceAccounts.dialog.deleteFailedBody",
    defaultMessage: "The account still exists. Try again.",
    description: "Alert body when delete fails with a server error.",
  },
  deletedToastTitle: {
    id: "app.platformServiceAccounts.dialog.deletedToastTitle",
    defaultMessage: "Platform service account {name} deleted",
    description: "Success toast title after a delete.",
  },
  deletedToastBody: {
    id: "app.platformServiceAccounts.dialog.deletedToastBody",
    defaultMessage: "Its client secret and gateway access were removed.",
    description: "Success toast body after a delete.",
  },
  deleteAcceptedTitle: {
    id: "app.platformServiceAccounts.dialog.deleteAcceptedTitle",
    defaultMessage: "{name} is being deleted",
    description: "Info toast title when a delete returns 202.",
  },
  deleteAcceptedBody: {
    id: "app.platformServiceAccounts.dialog.deleteAcceptedBody",
    defaultMessage: "The deletion is in progress.",
    description: "Info toast body when a delete returns 202.",
  },
  blockedTitle: {
    id: "app.platformServiceAccounts.dialog.blockedTitle",
    defaultMessage: "{name} can't be deleted yet",
    description: "Title of the Delete blocked modal.",
  },
  blockedBody: {
    id: "app.platformServiceAccounts.dialog.blockedBody",
    defaultMessage:
      "{count, plural, one {{name} is the only owner of # gateway. Deleting it would leave that gateway without an owner.} other {{name} is the only owner of # gateways. Deleting it would leave those gateways without an owner.}}",
    description: "Body of the Delete blocked modal.",
  },
  blockedGuidance: {
    id: "app.platformServiceAccounts.dialog.blockedGuidance",
    defaultMessage:
      "Add another owner to each gateway, or delete the gateway. For a gateway you can't view or don't own, ask a platform administrator to add an owner.",
    description: "Guidance in the Delete blocked modal.",
  },
  moreVisibleGateways: {
    id: "app.platformServiceAccounts.dialog.moreVisibleGateways",
    defaultMessage:
      "{count, plural, one {# more gateway is} other {# more gateways are}} not listed.",
    description: "Count of further visible gateways not listed in a dialog.",
  },
  viewGatewaysTab: {
    id: "app.platformServiceAccounts.dialog.viewGatewaysTab",
    defaultMessage: "View all gateways of {name}",
    description: "Link to the Gateways tab of the account.",
  },
  hiddenGateways: {
    id: "app.platformServiceAccounts.dialog.hiddenGateways",
    defaultMessage:
      "{count, plural, one {# gateway is} other {# gateways are}} not viewable to you.",
    description: "Count of gateways the user cannot view.",
  },
  gatewaysTableLabel: {
    id: "app.platformServiceAccounts.dialog.gatewaysTableLabel",
    defaultMessage: "Gateways of {name}",
    description: "Accessible name of the gateway table in a delete dialog.",
  },
  columnGateway: {
    id: "app.platformServiceAccounts.dialog.columnGateway",
    defaultMessage: "Gateway",
    description: "Column header for the gateway name in a delete dialog.",
  },
  columnRole: {
    id: "app.platformServiceAccounts.dialog.columnRole",
    defaultMessage: "Role of the account",
    description: "Column header for the account's role in a delete dialog.",
  },
  unknownOutcomeTitle: {
    id: "app.platformServiceAccounts.dialog.unknownOutcomeTitle",
    defaultMessage: "The outcome is unknown",
    description:
      "Title of the warning when an edit, regenerate, disable, enable, or delete got no response.",
  },
  editUnknownBody: {
    id: "app.platformServiceAccounts.dialog.editUnknownBody",
    defaultMessage:
      "The request got no response, so the changes may have been saved. Check the account before you try again.",
    description: "Body of the warning when an edit got no response.",
  },
  regenerateUnknownBody: {
    id: "app.platformServiceAccounts.dialog.regenerateUnknownBody",
    defaultMessage:
      "The request got no response, so the secret may have been replaced and the current secret may no longer work. Check the account. If clients can't log in, regenerate the secret again.",
    description: "Body of the warning when regenerate got no response.",
  },
  changeUnknownBody: {
    id: "app.platformServiceAccounts.dialog.changeUnknownBody",
    defaultMessage:
      "The request got no response, so the change may have been made. Check the account status before you try again.",
    description: "Body of the warning when disable or enable got no response.",
  },
  deleteUnknownBody: {
    id: "app.platformServiceAccounts.dialog.deleteUnknownBody",
    defaultMessage:
      "The request got no response, so the account may have been deleted. Check the platform service accounts list before you try again.",
    description: "Body of the warning when delete got no response.",
  },
  errorSummaryEntry: {
    id: "app.platformServiceAccounts.dialog.errorSummaryEntry",
    defaultMessage: "{field}: {error}",
    description:
      "One entry of the form error summary: the field label and its error. The entry links to the field.",
  },
});
