import { defineMessages } from "react-intl";

/** Copy for the platform service account collection page (WEB-PSA-03 to 08). */
export const platformServiceAccountListMessages = defineMessages({
  intro: {
    id: "app.platformServiceAccounts.list.intro",
    defaultMessage:
      "Platform service accounts belong to the platform, not to one gateway. They can provision gateways and work on any gateway they are granted access to. For automation on a single gateway, use that gateway's <link>service accounts</link>.",
    description:
      "Intro text of the collection page. The link opens the gateway list, where each gateway has a Service accounts tab.",
  },
  refresh: {
    id: "app.platformServiceAccounts.list.refresh",
    defaultMessage: "Refresh platform service accounts",
    description: "Accessible name of the control that refetches the list.",
  },
  tableLabel: {
    id: "app.platformServiceAccounts.list.tableLabel",
    defaultMessage: "Platform service accounts",
    description: "Accessible name of the platform service account table.",
  },
  columnName: {
    id: "app.platformServiceAccounts.list.columnName",
    defaultMessage: "Name",
    description: "Column header for the account name.",
  },
  columnStatus: {
    id: "app.platformServiceAccounts.list.columnStatus",
    defaultMessage: "Status",
    description: "Column header for the account status.",
  },
  columnCostCenter: {
    id: "app.platformServiceAccounts.list.columnCostCenter",
    defaultMessage: "Cost center",
    description: "Column header for the account cost center.",
  },
  columnOwners: {
    id: "app.platformServiceAccounts.list.columnOwners",
    defaultMessage: "Owners",
    description: "Column header for the account owners (platform admin only).",
  },
  columnCreated: {
    id: "app.platformServiceAccounts.list.columnCreated",
    defaultMessage: "Created",
    description: "Column header for the account creation date.",
  },
  columnActions: {
    id: "app.platformServiceAccounts.list.columnActions",
    defaultMessage: "Actions",
    description: "Screen reader header of the row action column.",
  },
  searchLabel: {
    id: "app.platformServiceAccounts.list.searchLabel",
    defaultMessage: "Search by name, client ID, or subject",
    description: "Accessible name and placeholder of the search input.",
  },
  resultsCountContext: {
    id: "app.platformServiceAccounts.list.resultsCountContext",
    defaultMessage: "platform service accounts",
    description: "Context read after the search results count.",
  },
  statusFilterLabel: {
    id: "app.platformServiceAccounts.list.statusFilterLabel",
    defaultMessage: "Filter by status",
    description: "Accessible name of the status filter.",
  },
  statusFilterAll: {
    id: "app.platformServiceAccounts.list.statusFilterAll",
    defaultMessage: "All statuses",
    description: "Status filter option that shows every status.",
  },
  costCenterFilterLabel: {
    id: "app.platformServiceAccounts.list.costCenterFilterLabel",
    defaultMessage: "Filter by exact cost center",
    description:
      "Accessible name of the cost center filter, which matches the exact value.",
  },
  costCenterFilterPlaceholder: {
    id: "app.platformServiceAccounts.list.costCenterFilterPlaceholder",
    defaultMessage: "Exact cost center",
    description: "Placeholder of the cost center filter.",
  },
  activeFilters: {
    id: "app.platformServiceAccounts.list.activeFilters",
    defaultMessage: "Active filters",
    description: "Accessible name of the group of active filter chips.",
  },
  chipSearch: {
    id: "app.platformServiceAccounts.list.chipSearch",
    defaultMessage: "Search",
    description: "Category name of the search filter chip.",
  },
  chipStatus: {
    id: "app.platformServiceAccounts.list.chipStatus",
    defaultMessage: "Status",
    description: "Category name of the status filter chip.",
  },
  chipCostCenter: {
    id: "app.platformServiceAccounts.list.chipCostCenter",
    defaultMessage: "Cost center",
    description: "Category name of the cost center filter chip.",
  },
  removeFilter: {
    id: "app.platformServiceAccounts.list.removeFilter",
    defaultMessage: "Remove filter {value}",
    description: "Accessible name of the control that removes one filter chip.",
  },
  clearAllFilters: {
    id: "app.platformServiceAccounts.list.clearAllFilters",
    defaultMessage: "Clear all filters",
    description: "Action that removes the search and every filter.",
  },
  createAction: {
    id: "app.platformServiceAccounts.list.createAction",
    defaultMessage: "Create platform service account",
    description: "Primary action that opens the create modal.",
  },
  loading: {
    id: "app.platformServiceAccounts.list.loading",
    defaultMessage: "Loading platform service accounts",
    description: "Title and spinner name while the first list request runs.",
  },
  emptyTitle: {
    id: "app.platformServiceAccounts.list.emptyTitle",
    defaultMessage: "No platform service accounts yet",
    description: "Title of the first-use empty state.",
  },
  emptyBody: {
    id: "app.platformServiceAccounts.list.emptyBody",
    defaultMessage:
      "Create a platform service account for automation, such as a CI job, that provisions gateways or works across gateways. It keeps working when people change teams.",
    description: "Body of the first-use empty state.",
  },
  noResultsTitle: {
    id: "app.platformServiceAccounts.list.noResultsTitle",
    defaultMessage: "No platform service accounts match",
    description: "Title of the filtered empty state.",
  },
  noResultsBody: {
    id: "app.platformServiceAccounts.list.noResultsBody",
    defaultMessage:
      "Change or clear the search and filters. The cost center filter matches the exact value.",
    description: "Body of the filtered empty state.",
  },
  loadErrorTitle: {
    id: "app.platformServiceAccounts.list.loadErrorTitle",
    defaultMessage: "Platform service accounts could not be loaded",
    description: "Title of the inline alert when the list request fails.",
  },
  loadErrorBody: {
    id: "app.platformServiceAccounts.list.loadErrorBody",
    defaultMessage:
      "Your platform service accounts are not affected. Try again in a moment.",
    description: "Body of the inline alert when the list request fails.",
  },
  retry: {
    id: "app.platformServiceAccounts.list.retry",
    defaultMessage: "Retry",
    description: "Action that requests the list again after a failure.",
  },
  rowActions: {
    id: "app.platformServiceAccounts.list.rowActions",
    defaultMessage: "Actions for {name}",
    description: "Accessible name of a row action menu toggle.",
  },
  actionEdit: {
    id: "app.platformServiceAccounts.list.actionEdit",
    defaultMessage: "Edit",
    description: "Row action that opens the edit modal.",
  },
  actionManageOwners: {
    id: "app.platformServiceAccounts.list.actionManageOwners",
    defaultMessage: "Manage owners",
    description: "Row action that opens the Owners tab of the detail page.",
  },
  actionRegenerate: {
    id: "app.platformServiceAccounts.list.actionRegenerate",
    defaultMessage: "Regenerate secret",
    description: "Row action that replaces the client secret.",
  },
  actionDisable: {
    id: "app.platformServiceAccounts.list.actionDisable",
    defaultMessage: "Disable",
    description: "Row action that disables the account.",
  },
  actionEnable: {
    id: "app.platformServiceAccounts.list.actionEnable",
    defaultMessage: "Enable",
    description: "Row action that enables the account.",
  },
  actionDelete: {
    id: "app.platformServiceAccounts.list.actionDelete",
    defaultMessage: "Delete",
    description: "Row action that deletes the account.",
  },
  availableAfterProvisioning: {
    id: "app.platformServiceAccounts.list.availableAfterProvisioning",
    defaultMessage: "Available when provisioning finishes",
    description: "Reason a row action is disabled while provisioning.",
  },
  unavailableInStatus: {
    id: "app.platformServiceAccounts.list.unavailableInStatus",
    defaultMessage: "Not available in the current status",
    description:
      "Reason a row action is disabled for a failed or unknown status.",
  },
  enableCancelsPendingDisable: {
    id: "app.platformServiceAccounts.list.enableCancelsPendingDisable",
    defaultMessage: "Cancels the disable that is still being applied",
    description:
      "Description of Enable when a disable of the account is still pending.",
  },
});
