import { defineMessages } from "react-intl";

/** Copy for the Owners tab and the owner dialogs (WEB-PSA-18, WEB-PSA-19). */
export const platformServiceAccountOwnerMessages = defineMessages({
  title: {
    id: "app.platformServiceAccounts.owners.title",
    defaultMessage: "Owners",
    description: "Heading of the Owners tab section.",
  },
  description: {
    id: "app.platformServiceAccounts.owners.description",
    defaultMessage:
      "Owners can edit the account, regenerate its secret, disable it, and delete it. Owning an account gives no access to its gateways. An account always keeps at least one owner.",
    description: "Description of the Owners tab section.",
  },
  repositoryDescription: {
    id: "app.platformServiceAccounts.owners.repositoryDescription",
    defaultMessage:
      "The owners come from the repository declaration and change only there. Owners can disable and enable the account. Owning an account gives no access to its gateways.",
    description:
      "Description of the Owners tab section for a repository-managed account.",
  },
  refresh: {
    id: "app.platformServiceAccounts.owners.refresh",
    defaultMessage: "Refresh owners",
    description: "Accessible name of the Owners tab refresh control.",
  },
  loading: {
    id: "app.platformServiceAccounts.owners.loading",
    defaultMessage: "Loading owners",
    description: "Screen reader label of the spinner while owners load.",
  },
  loadError: {
    id: "app.platformServiceAccounts.owners.loadError",
    defaultMessage: "Couldn't load the owners",
    description: "Title of the inline alert when owners fail to load.",
  },
  retry: {
    id: "app.platformServiceAccounts.owners.retry",
    defaultMessage: "Retry",
    description: "Action that requests the owners again.",
  },
  tableLabel: {
    id: "app.platformServiceAccounts.owners.tableLabel",
    defaultMessage: "Owners of {accountName}",
    description: "Accessible name of the owners table.",
  },
  columnName: {
    id: "app.platformServiceAccounts.owners.columnName",
    defaultMessage: "Name",
    description: "Column header for the owner name.",
  },
  columnUserId: {
    id: "app.platformServiceAccounts.owners.columnUserId",
    defaultMessage: "User ID",
    description: "Column header for the owner username.",
  },
  columnAdded: {
    id: "app.platformServiceAccounts.owners.columnAdded",
    defaultMessage: "Added",
    description: "Column header for the date the person became an owner.",
  },
  columnActions: {
    id: "app.platformServiceAccounts.owners.columnActions",
    defaultMessage: "Actions",
    description: "Screen reader header of the row action column.",
  },
  ownMarker: {
    id: "app.platformServiceAccounts.owners.ownMarker",
    defaultMessage: "{ownerName} (you)",
    description: "Owner name of the signed-in user's own row.",
  },
  addOwner: {
    id: "app.platformServiceAccounts.owners.addOwner",
    defaultMessage: "Add owner",
    description: "Toolbar action that opens the Add owner modal.",
  },
  ownerLimitReason: {
    id: "app.platformServiceAccounts.owners.ownerLimitReason",
    defaultMessage: "An account can have at most {limit} owners.",
    description: "Reason Add owner is disabled at the owner maximum.",
  },
  rowActions: {
    id: "app.platformServiceAccounts.owners.rowActions",
    defaultMessage: "Actions for {ownerName}",
    description: "Accessible name of an owner row action menu.",
  },
  removeOwner: {
    id: "app.platformServiceAccounts.owners.removeOwner",
    defaultMessage: "Remove owner",
    description: "Row action and confirm action that removes an owner.",
  },
  lastOwnerReason: {
    id: "app.platformServiceAccounts.owners.lastOwnerReason",
    defaultMessage: "An account must keep at least one owner.",
    description: "Reason Remove owner is disabled for the last owner.",
  },
  lastOwnerAlertTitle: {
    id: "app.platformServiceAccounts.owners.lastOwnerAlertTitle",
    defaultMessage: "{ownerName} is the only owner",
    description: "Title of the info alert when the account has one owner.",
  },
  lastOwnerAlertBody: {
    id: "app.platformServiceAccounts.owners.lastOwnerAlertBody",
    defaultMessage: "Add another owner before you remove them.",
    description: "Body of the info alert when the account has one owner.",
  },
  addTitle: {
    id: "app.platformServiceAccounts.owners.addTitle",
    defaultMessage: "Add an owner to {accountName}",
    description: "Title of the Add owner modal.",
  },
  personLabel: {
    id: "app.platformServiceAccounts.owners.personLabel",
    defaultMessage: "Person",
    description: "Label of the person field in the Add owner modal.",
  },
  personPlaceholder: {
    id: "app.platformServiceAccounts.owners.personPlaceholder",
    defaultMessage: "Find people by name or user ID",
    description: "Placeholder of the person typeahead.",
  },
  personHelp: {
    id: "app.platformServiceAccounts.owners.personHelp",
    defaultMessage:
      "Owners can edit the account, regenerate its secret, disable it, and delete it. Owning it gives no access to its gateways. Service accounts can't be owners.",
    description: "Helper text of the person field.",
  },
  personRequired: {
    id: "app.platformServiceAccounts.owners.personRequired",
    defaultMessage: "Select an owner.",
    description:
      "Helper text next to the person field of the Add owner modal while no person is selected, which keeps the Add owner button disabled.",
  },
  directoryLoading: {
    id: "app.platformServiceAccounts.owners.directoryLoading",
    defaultMessage: "Searching the directory",
    description: "Typeahead option shown while the directory search runs.",
  },
  directoryNoResults: {
    id: "app.platformServiceAccounts.owners.directoryNoResults",
    defaultMessage: "No people found",
    description: "Typeahead option shown when the search finds nobody.",
  },
  directoryError: {
    id: "app.platformServiceAccounts.owners.directoryError",
    defaultMessage: "Couldn't search the directory",
    description: "Alert title when the directory search fails.",
  },
  directoryClear: {
    id: "app.platformServiceAccounts.owners.directoryClear",
    defaultMessage: "Clear person search",
    description: "Accessible name of the control that clears the search.",
  },
  submitAdd: {
    id: "app.platformServiceAccounts.owners.submitAdd",
    defaultMessage: "Add owner",
    description: "Submit action of the Add owner modal.",
  },
  adding: {
    id: "app.platformServiceAccounts.owners.adding",
    defaultMessage: "Adding owner",
    description: "Progress text of the Add owner submit action.",
  },
  cancel: {
    id: "app.platformServiceAccounts.owners.cancel",
    defaultMessage: "Cancel",
    description: "Action that closes an owner modal without a change.",
  },
  addedToast: {
    id: "app.platformServiceAccounts.owners.addedToast",
    defaultMessage: "{personName} is now an owner of {accountName}",
    description: "Success toast after an owner is added.",
  },
  alreadyOwnerToast: {
    id: "app.platformServiceAccounts.owners.alreadyOwnerToast",
    defaultMessage: "{personName} is already an owner of {accountName}",
    description: "Info toast when the person was already an owner.",
  },
  serviceAccountCannotOwn: {
    id: "app.platformServiceAccounts.owners.serviceAccountCannotOwn",
    defaultMessage: "Service accounts can't be owners.",
    description: "Error when the selected person is a service account.",
  },
  userNotFound: {
    id: "app.platformServiceAccounts.owners.userNotFound",
    defaultMessage: "The person must exist in the directory.",
    description: "Error when the selected person is not in the directory.",
  },
  ownerLimitError: {
    id: "app.platformServiceAccounts.owners.ownerLimitError",
    defaultMessage: "An account can have at most {limit} owners.",
    description: "Error when the account already has the most owners.",
  },
  directoryUnavailable: {
    id: "app.platformServiceAccounts.owners.directoryUnavailable",
    defaultMessage: "The directory isn't available. Try again later.",
    description: "Error when the directory service is not available.",
  },
  addError: {
    id: "app.platformServiceAccounts.owners.addError",
    defaultMessage: "Couldn't add the owner. Try again.",
    description: "Error for any other Add owner failure.",
  },
  removeTitle: {
    id: "app.platformServiceAccounts.owners.removeTitle",
    defaultMessage: "Remove {personName} as an owner of {accountName}?",
    description: "Title of the Remove owner confirmation.",
  },
  removeBody: {
    id: "app.platformServiceAccounts.owners.removeBody",
    defaultMessage:
      "{personName} will no longer be able to manage {accountName}. The account itself and its gateway access don't change.",
    description: "Body of the Remove owner confirmation.",
  },
  removeSelfTitle: {
    id: "app.platformServiceAccounts.owners.removeSelfTitle",
    defaultMessage: "Remove yourself as an owner of {accountName}?",
    description: "Title of the Remove owner confirmation for oneself.",
  },
  removeSelfBody: {
    id: "app.platformServiceAccounts.owners.removeSelfBody",
    defaultMessage:
      "You are removing your own ability to manage {accountName}. The account itself and its gateway access don't change.",
    description: "Warning of the Remove owner confirmation for oneself.",
  },
  removeSelfLeavesList: {
    id: "app.platformServiceAccounts.owners.removeSelfLeavesList",
    defaultMessage:
      "{accountName} will no longer appear in your list of platform service accounts.",
    description: "Extra warning for a user who is not a platform admin.",
  },
  removing: {
    id: "app.platformServiceAccounts.owners.removing",
    defaultMessage: "Removing owner",
    description: "Progress text of the Remove owner confirm action.",
  },
  removedToast: {
    id: "app.platformServiceAccounts.owners.removedToast",
    defaultMessage: "{personName} is no longer an owner of {accountName}",
    description: "Success toast after an owner is removed.",
  },
  removedSelfToast: {
    id: "app.platformServiceAccounts.owners.removedSelfToast",
    defaultMessage: "You are no longer an owner of {accountName}",
    description: "Success toast after the user removed themselves.",
  },
  lastOwnerError: {
    id: "app.platformServiceAccounts.owners.lastOwnerError",
    defaultMessage: "An account must keep at least one owner.",
    description: "Error when the server refuses to remove the last owner.",
  },
  removeError: {
    id: "app.platformServiceAccounts.owners.removeError",
    defaultMessage: "Couldn't remove the owner. Try again.",
    description: "Error for any other Remove owner failure.",
  },
});
