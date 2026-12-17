import { defineMessages } from "react-intl";

/**
 * Copy of the repository registrations area (WEB-REPO-10). The file content,
 * the entry, the commit message, and the links are data of PLAT-DATA-45 and
 * are never localized.
 */
export const repositoryRegistrationMessages = defineMessages({
  navEntry: {
    id: "app.repositories.nav.entry",
    defaultMessage: "Repositories",
    description: "Primary navigation entry for repository registrations.",
  },
  pageTitle: {
    id: "app.repositories.page.title",
    defaultMessage: "Repositories",
    description:
      "Browser title and heading of the repository registrations collection page.",
  },
  pageDescription: {
    id: "app.repositories.page.description",
    defaultMessage:
      "See repository registrations and guide each one to Verified.",
    description:
      "Browser metadata description of the repository registrations collection page.",
  },
  detailPageTitle: {
    id: "app.repositories.page.detailTitle",
    defaultMessage: "Repository registration",
    description: "Browser title of the repository registration detail page.",
  },
  detailPageDescription: {
    id: "app.repositories.page.detailDescription",
    defaultMessage:
      "See the verification state of a repository registration and what to do next.",
    description:
      "Browser metadata description of the repository registration detail page.",
  },
  breadcrumbLoading: {
    id: "app.repositories.breadcrumb.loading",
    defaultMessage: "Loading registration",
    description: "Last breadcrumb item while the registration loads.",
  },
  breadcrumbNotFound: {
    id: "app.repositories.breadcrumb.notFound",
    defaultMessage: "Registration not found",
    description: "Last breadcrumb item when the registration does not exist.",
  },
  breadcrumbUnavailable: {
    id: "app.repositories.breadcrumb.unavailable",
    defaultMessage: "Registration",
    description:
      "Last breadcrumb item when the registration could not be loaded.",
  },
  accessCheckingSession: {
    id: "app.repositories.access.checkingSession",
    defaultMessage: "Checking your access",
    description: "Accessible name of the spinner while the session loads.",
  },
  accessDeniedTitle: {
    id: "app.repositories.access.deniedTitle",
    defaultMessage: "You do not have access to repository registrations",
    description:
      "Title of the access-denied state of the repository registrations area.",
  },
  accessDeniedBody: {
    id: "app.repositories.access.deniedBody",
    defaultMessage:
      "Gateway creators and platform admins can see and register repositories. Ask a platform admin for access.",
    description:
      "Body of the access-denied state of the repository registrations area.",
  },
  accessDeniedGatewaysLink: {
    id: "app.repositories.access.deniedGatewaysLink",
    defaultMessage: "Go to gateways",
    description: "Link from the access-denied state to the gateway list.",
  },
  intro: {
    id: "app.repositories.list.intro",
    defaultMessage:
      "A registration connects a repository to HyperShell. The repository proves that it controls the registration by committing a registration file. Register a repository here or with hsctl register repository. This list shows the registrations that you registered or own, and a platform administrator sees every registration.",
    description:
      "Intro text of the repository registrations collection page. It also says which registrations the list shows (PLAT-DATA-41).",
  },
  refresh: {
    id: "app.repositories.list.refresh",
    defaultMessage: "Refresh repository registrations",
    description: "Accessible name of the collection refresh control.",
  },
  tableLabel: {
    id: "app.repositories.list.tableLabel",
    defaultMessage: "Repository registrations",
    description: "Accessible name of the registrations table.",
  },
  columnName: {
    id: "app.repositories.list.column.name",
    defaultMessage: "Name",
    description: "Registrations table column header.",
  },
  columnRepository: {
    id: "app.repositories.list.column.repository",
    defaultMessage: "Repository",
    description: "Registrations table column header.",
  },
  columnState: {
    id: "app.repositories.list.column.state",
    defaultMessage: "State",
    description: "Registrations table column header.",
  },
  columnReason: {
    id: "app.repositories.list.column.reason",
    defaultMessage: "Reason",
    description: "Registrations table column header.",
  },
  columnRegistrant: {
    id: "app.repositories.list.column.registrant",
    defaultMessage: "Registrant",
    description: "Registrations table column header.",
  },
  columnCreated: {
    id: "app.repositories.list.column.created",
    defaultMessage: "Created",
    description: "Registrations table column header.",
  },
  columnActions: {
    id: "app.repositories.list.column.actions",
    defaultMessage: "Actions",
    description: "Accessible name of the table actions column.",
  },
  searchLabel: {
    id: "app.repositories.list.searchLabel",
    defaultMessage: "Search by name or URL",
    description:
      "Accessible name and placeholder of the registrations search input.",
  },
  stateFilterLabel: {
    id: "app.repositories.list.stateFilterLabel",
    defaultMessage: "Filter by state",
    description: "Accessible name of the state filter.",
  },
  stateFilterAll: {
    id: "app.repositories.list.stateFilterAll",
    defaultMessage: "All states",
    description: "State filter option that shows every state.",
  },
  chipState: {
    id: "app.repositories.list.chipState",
    defaultMessage: "State",
    description: "Category name of the state filter chip.",
  },
  activeFilters: {
    id: "app.repositories.list.activeFilters",
    defaultMessage: "Active filters",
    description: "Accessible name of the active filter chips group.",
  },
  removeFilter: {
    id: "app.repositories.list.removeFilter",
    defaultMessage: "Remove filter {value}",
    description: "Accessible name of the control that removes one filter chip.",
  },
  clearAllFilters: {
    id: "app.repositories.list.clearAllFilters",
    defaultMessage: "Clear all filters",
    description: "Action that clears the search and every filter.",
  },
  resultsCountContext: {
    id: "app.repositories.list.resultsCountContext",
    defaultMessage: "registrations",
    description: "Context word of the pagination results count.",
  },
  loading: {
    id: "app.repositories.list.loading",
    defaultMessage: "Loading repository registrations",
    description: "Title and spinner name while the list loads.",
  },
  emptyTitle: {
    id: "app.repositories.list.emptyTitle",
    defaultMessage: "No repository is registered",
    description:
      "Title of the empty collection state for a platform administrator and in no-auth development mode, who see every registration.",
  },
  emptyBody: {
    id: "app.repositories.list.emptyBody",
    defaultMessage:
      "Register a public GitHub repository to connect it to HyperShell. You can also register one with hsctl register repository.",
    description:
      "Body of the empty collection state for a platform administrator and in no-auth development mode.",
  },
  emptyOwnTitle: {
    id: "app.repositories.list.emptyOwnTitle",
    defaultMessage: "No registrations that you registered or own",
    description:
      "Title of the empty collection state for a user without platform:admin, who sees only the registrations that the user registered or owns (PLAT-DATA-41).",
  },
  emptyOwnBody: {
    id: "app.repositories.list.emptyOwnBody",
    defaultMessage:
      "Registrations of other people aren't listed. Register a public GitHub repository to connect it to HyperShell. You can also register one with hsctl register repository.",
    description:
      "Body of the empty collection state for a user without platform:admin.",
  },
  noResultsTitle: {
    id: "app.repositories.list.noResultsTitle",
    defaultMessage: "No registration matches",
    description: "Title of the filtered empty state.",
  },
  noResultsBody: {
    id: "app.repositories.list.noResultsBody",
    defaultMessage:
      "Change the search or the state filter, or clear all filters.",
    description: "Body of the filtered empty state.",
  },
  loadErrorTitle: {
    id: "app.repositories.list.loadErrorTitle",
    defaultMessage: "The registrations could not be loaded",
    description: "Title of the collection load error alert.",
  },
  loadErrorBody: {
    id: "app.repositories.list.loadErrorBody",
    defaultMessage:
      "Try again. If the problem continues, ask a platform admin.",
    description: "Body of the collection load error alert.",
  },
  retry: {
    id: "app.repositories.retry",
    defaultMessage: "Try again",
    description: "Retry action of a load error.",
  },
  unknownValue: {
    id: "app.repositories.value.unknown",
    defaultMessage: "Unknown",
    description: "Shown for a value that is not known.",
  },
  noneValue: {
    id: "app.repositories.value.none",
    defaultMessage: "None",
    description: "Shown for an empty value.",
  },
  neverValue: {
    id: "app.repositories.value.never",
    defaultMessage: "Never",
    description: "Shown when a registration never verified.",
  },
  registrantNone: {
    id: "app.repositories.value.registrantNone",
    defaultMessage: "None (created before verification)",
    description: "Shown when a registration has no registrant.",
  },
  stateUnknown: {
    id: "app.repositories.state.unknown",
    defaultMessage: "Unknown",
    description: "Fallback label of an unknown verification state.",
  },
  statePending: {
    id: "app.repositories.state.pending",
    defaultMessage: "Pending",
    description: "Verification state label.",
  },
  stateVerified: {
    id: "app.repositories.state.verified",
    defaultMessage: "Verified",
    description: "Verification state label.",
  },
  stateUnverified: {
    id: "app.repositories.state.unverified",
    defaultMessage: "Unverified",
    description: "Verification state label.",
  },
  stateSuperseded: {
    id: "app.repositories.state.superseded",
    defaultMessage: "Superseded",
    description: "Verification state label.",
  },
  stateExpired: {
    id: "app.repositories.state.expired",
    defaultMessage: "Expired",
    description: "Verification state label.",
  },
  reasonAwaitingProofLabel: {
    id: "app.repositories.reason.awaitingProof.label",
    defaultMessage: "Awaiting proof",
    description: "Short label of the verification reason AwaitingProof.",
  },
  reasonAwaitingProofExplanation: {
    id: "app.repositories.reason.awaitingProof.explanation",
    defaultMessage:
      "HyperShell has not found the registration file on the default branch yet.",
    description:
      "One-sentence explanation of the verification reason AwaitingProof.",
  },
  reasonRegistrationFileMissingLabel: {
    id: "app.repositories.reason.registrationFileMissing.label",
    defaultMessage: "File missing",
    description:
      "Short label of the verification reason RegistrationFileMissing.",
  },
  reasonRegistrationFileMissingExplanation: {
    id: "app.repositories.reason.registrationFileMissing.explanation",
    defaultMessage:
      "The default branch has no .hypershell/registration.yaml file.",
    description:
      "One-sentence explanation of the verification reason RegistrationFileMissing.",
  },
  reasonInvalidRegistrationFileLabel: {
    id: "app.repositories.reason.invalidRegistrationFile.label",
    defaultMessage: "Invalid file",
    description:
      "Short label of the verification reason InvalidRegistrationFile.",
  },
  reasonInvalidRegistrationFileExplanation: {
    id: "app.repositories.reason.invalidRegistrationFile.explanation",
    defaultMessage:
      "The registration file on the default branch is not a valid registration file.",
    description:
      "One-sentence explanation of the verification reason InvalidRegistrationFile.",
  },
  reasonRegistrationEntryMismatchLabel: {
    id: "app.repositories.reason.registrationEntryMismatch.label",
    defaultMessage: "Entry mismatch",
    description:
      "Short label of the verification reason RegistrationEntryMismatch.",
  },
  reasonRegistrationEntryMismatchExplanation: {
    id: "app.repositories.reason.registrationEntryMismatch.explanation",
    defaultMessage:
      "The registration file has no entry that matches this instance, repository ID, and challenge.",
    description:
      "One-sentence explanation of the verification reason RegistrationEntryMismatch.",
  },
  reasonNoValidOwnerLabel: {
    id: "app.repositories.reason.noValidOwner.label",
    defaultMessage: "No valid owner",
    description: "Short label of the verification reason NoValidOwner.",
  },
  reasonNoValidOwnerExplanation: {
    id: "app.repositories.reason.noValidOwner.explanation",
    defaultMessage:
      "None of the owners that the registration file lists can own this registration.",
    description:
      "One-sentence explanation of the verification reason NoValidOwner.",
  },
  reasonVerifiedLabel: {
    id: "app.repositories.reason.verified.label",
    defaultMessage: "Verified",
    description: "Short label of the verification reason Verified.",
  },
  reasonVerifiedExplanation: {
    id: "app.repositories.reason.verified.explanation",
    defaultMessage: "The repository verified this registration.",
    description:
      "One-sentence explanation of the verification reason Verified.",
  },
  reasonRepositoryHostNotSupportedLabel: {
    id: "app.repositories.reason.repositoryHostNotSupported.label",
    defaultMessage: "Host not supported",
    description:
      "Short label of the verification reason RepositoryHostNotSupported.",
  },
  reasonRepositoryHostNotSupportedExplanation: {
    id: "app.repositories.reason.repositoryHostNotSupported.explanation",
    defaultMessage: "Only repositories on github.com can verify.",
    description:
      "One-sentence explanation of the verification reason RepositoryHostNotSupported.",
  },
  reasonRepositoryNotPublicLabel: {
    id: "app.repositories.reason.repositoryNotPublic.label",
    defaultMessage: "Not public",
    description: "Short label of the verification reason RepositoryNotPublic.",
  },
  reasonRepositoryNotPublicExplanation: {
    id: "app.repositories.reason.repositoryNotPublic.explanation",
    defaultMessage:
      "The repository is not public or cannot be read anonymously.",
    description:
      "One-sentence explanation of the verification reason RepositoryNotPublic.",
  },
  reasonRepositoryNotFoundLabel: {
    id: "app.repositories.reason.repositoryNotFound.label",
    defaultMessage: "Not found",
    description: "Short label of the verification reason RepositoryNotFound.",
  },
  reasonRepositoryNotFoundExplanation: {
    id: "app.repositories.reason.repositoryNotFound.explanation",
    defaultMessage:
      "The forge does not find the repository by its recorded ID.",
    description:
      "One-sentence explanation of the verification reason RepositoryNotFound.",
  },
  reasonRepositoryUrlNotCanonicalLabel: {
    id: "app.repositories.reason.repositoryUrlNotCanonical.label",
    defaultMessage: "URL changed",
    description:
      "Short label of the verification reason RepositoryUrlNotCanonical.",
  },
  reasonRepositoryUrlNotCanonicalExplanation: {
    id: "app.repositories.reason.repositoryUrlNotCanonical.explanation",
    defaultMessage:
      "The repository was renamed or moved, so its URL is no longer current.",
    description:
      "One-sentence explanation of the verification reason RepositoryUrlNotCanonical.",
  },
  reasonRepositoryOwnerChangedLabel: {
    id: "app.repositories.reason.repositoryOwnerChanged.label",
    defaultMessage: "Owner changed",
    description:
      "Short label of the verification reason RepositoryOwnerChanged.",
  },
  reasonRepositoryOwnerChangedExplanation: {
    id: "app.repositories.reason.repositoryOwnerChanged.explanation",
    defaultMessage: "The repository moved to another owner.",
    description:
      "One-sentence explanation of the verification reason RepositoryOwnerChanged.",
  },
  reasonRepositoryAlreadyVerifiedLabel: {
    id: "app.repositories.reason.repositoryAlreadyVerified.label",
    defaultMessage: "Already verified",
    description:
      "Short label of the verification reason RepositoryAlreadyVerified.",
  },
  reasonRepositoryAlreadyVerifiedExplanation: {
    id: "app.repositories.reason.repositoryAlreadyVerified.explanation",
    defaultMessage: "Another registration of this repository is Verified.",
    description:
      "One-sentence explanation of the verification reason RepositoryAlreadyVerified.",
  },
  reasonPendingExpiredLabel: {
    id: "app.repositories.reason.pendingExpired.label",
    defaultMessage: "Expired",
    description: "Short label of the verification reason PendingExpired.",
  },
  reasonPendingExpiredExplanation: {
    id: "app.repositories.reason.pendingExpired.explanation",
    defaultMessage: "The registration stayed Pending for 14 days.",
    description:
      "One-sentence explanation of the verification reason PendingExpired.",
  },
  reasonUnknownExplanation: {
    id: "app.repositories.reason.unknown.explanation",
    defaultMessage: "The console does not know this reason.",
    description:
      "Explanation of a verification reason that the console does not know.",
  },
  reasonNoneLabel: {
    id: "app.repositories.reason.none.label",
    defaultMessage: "Unknown",
    description: "Shown when a registration has no verification reason.",
  },
  lastCheckObservedLabel: {
    id: "app.repositories.lastCheck.observed.label",
    defaultMessage: "Repository read",
    description: "Short label of the last check reason Observed.",
  },
  lastCheckObservedExplanation: {
    id: "app.repositories.lastCheck.observed.explanation",
    defaultMessage: "HyperShell read the repository.",
    description: "One-sentence explanation of the last check reason Observed.",
  },
  lastCheckForgeUnavailableLabel: {
    id: "app.repositories.lastCheck.forgeUnavailable.label",
    defaultMessage: "Forge unavailable",
    description: "Short label of the last check reason ForgeUnavailable.",
  },
  lastCheckForgeUnavailableExplanation: {
    id: "app.repositories.lastCheck.forgeUnavailable.explanation",
    defaultMessage: "HyperShell couldn't read the repository from the forge.",
    description:
      "One-sentence explanation of the last check reason ForgeUnavailable.",
  },
  lastCheckForgeCredentialRejectedLabel: {
    id: "app.repositories.lastCheck.forgeCredentialRejected.label",
    defaultMessage: "Forge credential rejected",
    description:
      "Short label of the last check reason ForgeCredentialRejected.",
  },
  lastCheckForgeCredentialRejectedExplanation: {
    id: "app.repositories.lastCheck.forgeCredentialRejected.explanation",
    defaultMessage:
      "The forge rejected the HyperShell forge credential, HyperShell couldn't read the repository without it, and a platform operator needs to replace the credential.",
    description:
      "One-sentence explanation of the last check reason ForgeCredentialRejected.",
  },
  lastCheckUnknownExplanation: {
    id: "app.repositories.lastCheck.unknown.explanation",
    defaultMessage: "The console doesn't know the outcome of this check.",
    description:
      "Explanation of a last check reason that the console does not know.",
  },
  lastCheckNoneLabel: {
    id: "app.repositories.lastCheck.none.label",
    defaultMessage: "Unknown",
    description: "Label of a last check that reports no reason.",
  },
  lastCheckTitle: {
    id: "app.repositories.lastCheck.title",
    defaultMessage: "Last check",
    description:
      "Label of the last check at the top of the Verification section and in the Details list.",
  },
  lastCheckNotYet: {
    id: "app.repositories.lastCheck.notYet",
    defaultMessage: "HyperShell hasn't checked the repository yet.",
    description:
      "Last check before HyperShell has checked the repository for the first time.",
  },
  lastCheckObservedText: {
    id: "app.repositories.lastCheck.observedText",
    defaultMessage: "HyperShell read the repository at {time}.",
    description:
      "Last check that read the repository. {time} is the localized date and time of the check.",
  },
  lastCheckStatus: {
    id: "app.repositories.lastCheck.status",
    defaultMessage: "{label} at {time}",
    description:
      "Status text of a last check that did not read the repository. {label} is the short label of the outcome, {time} the localized date and time of the check.",
  },
  lastCheckDetailsValue: {
    id: "app.repositories.lastCheck.detailsValue",
    defaultMessage: "{time} ({label})",
    description:
      "Value of the Last check item in the Details list. {time} is the localized date and time of the check, {label} the short label of its outcome.",
  },
  lastCheckRetry: {
    id: "app.repositories.lastCheck.retry",
    defaultMessage:
      "HyperShell tries again at the next check: a verification request, the hourly re-check, or the end of a forge rate-limit wait.",
    description:
      "When HyperShell checks the repository again after a failed check.",
  },
  lastCheckStateSource: {
    id: "app.repositories.lastCheck.stateSource",
    defaultMessage:
      "The state and the reason on this page come from the last check that read the repository.",
    description:
      "Says that a failed check did not change the state and the reason of the registration.",
  },
  detailRefresh: {
    id: "app.repositories.detail.refresh",
    defaultMessage: "Refresh registration {name}",
    description: "Accessible name of the detail refresh control.",
  },
  detailLoading: {
    id: "app.repositories.detail.loading",
    defaultMessage: "Loading registration",
    description: "Spinner name while the registration loads.",
  },
  notFoundTitle: {
    id: "app.repositories.detail.notFoundTitle",
    defaultMessage: "Registration not found",
    description: "Title of the not-found state.",
  },
  notFoundBody: {
    id: "app.repositories.detail.notFoundBody",
    defaultMessage:
      "The registration doesn't exist, was deleted, or isn't visible to you. Only its registrant, its owners, and platform administrators see a registration.",
    description:
      "Body of the not-found state. The same text is shown for every 404, so it doesn't reveal whether the registration exists (PLAT-DATA-41).",
  },
  notFoundLink: {
    id: "app.repositories.detail.notFoundLink",
    defaultMessage: "Go to repositories",
    description: "Link from the not-found state to the collection page.",
  },
  detailLoadErrorTitle: {
    id: "app.repositories.detail.loadErrorTitle",
    defaultMessage: "The registration could not be loaded",
    description: "Title of the detail load error alert.",
  },
  detailsTitle: {
    id: "app.repositories.detail.detailsTitle",
    defaultMessage: "Details",
    description: "Heading of the Details section.",
  },
  verificationTitle: {
    id: "app.repositories.detail.verificationTitle",
    defaultMessage: "Verification",
    description: "Heading of the Verification section.",
  },
  fieldRepositoryUrl: {
    id: "app.repositories.detail.field.repositoryUrl",
    defaultMessage: "Repository URL",
    description: "Details item label.",
  },
  fieldForgeRepository: {
    id: "app.repositories.detail.field.forgeRepository",
    defaultMessage: "Forge repository",
    description: "Details item label.",
  },
  forgeRepositoryUnread: {
    id: "app.repositories.detail.field.forgeRepositoryUnread",
    defaultMessage: "Unknown. HyperShell has not read the repository yet.",
    description: "Shown when the forge identity is not known.",
  },
  fieldDefaultBranch: {
    id: "app.repositories.detail.field.defaultBranch",
    defaultMessage: "Default branch",
    description: "Details item label.",
  },
  fieldProvider: {
    id: "app.repositories.detail.field.provider",
    defaultMessage: "Provider",
    description: "Details item label.",
  },
  fieldRegistrant: {
    id: "app.repositories.detail.field.registrant",
    defaultMessage: "Registrant",
    description: "Details item label.",
  },
  fieldOwners: {
    id: "app.repositories.detail.field.owners",
    defaultMessage: "Owners",
    description: "Details item label.",
  },
  ownersFromFile: {
    id: "app.repositories.detail.field.ownersFromFile",
    defaultMessage:
      "The owners come from the registration file once it verifies.",
    description: "Shown when a registration has no owners.",
  },
  fieldCreated: {
    id: "app.repositories.detail.field.created",
    defaultMessage: "Created",
    description: "Details item label.",
  },
  fieldVerified: {
    id: "app.repositories.detail.field.verified",
    defaultMessage: "Verified",
    description: "Details item label.",
  },
  fieldVerifiedCommit: {
    id: "app.repositories.detail.field.verifiedCommit",
    defaultMessage: "Verified commit",
    description: "Details item label.",
  },
  verifiedCommitDescription: {
    id: "app.repositories.detail.field.verifiedCommitDescription",
    defaultMessage: "Full commit {sha}",
    description: "Accessible description of the shortened verified commit.",
  },
  fieldImport: {
    id: "app.repositories.detail.field.import",
    defaultMessage: "Import",
    description: "Details item label.",
  },
  importVerifiedCommit: {
    id: "app.repositories.detail.import.verifiedCommit",
    defaultMessage: "Imports from the verified commit",
    description: "Import value for import_source verified_commit.",
  },
  importLegacy: {
    id: "app.repositories.detail.import.legacy",
    defaultMessage: "Imports as before verification",
    description: "Import value for import_source legacy.",
  },
  importNone: {
    id: "app.repositories.detail.import.none",
    defaultMessage: "Imports nothing",
    description: "Import value for import_source none.",
  },
  importBlocked: {
    id: "app.repositories.detail.import.blocked",
    defaultMessage: "Does not import",
    description: "Import value when import_allowed is false.",
  },
  fieldExpires: {
    id: "app.repositories.detail.field.expires",
    defaultMessage: "Expires",
    description: "Details item label.",
  },
  fieldLastRequest: {
    id: "app.repositories.detail.field.lastRequest",
    defaultMessage: "Last verification request",
    description: "Details item label.",
  },
  externalLinkName: {
    id: "app.repositories.detail.externalLink",
    defaultMessage: "{label} (opens in a new tab)",
    description: "Accessible name of a link that opens in a new tab.",
  },
  registrationFileLinkName: {
    id: "app.repositories.guidance.registrationFileLink",
    defaultMessage: "{label}: {path} (opens in a new tab)",
    description:
      "Accessible name of a link that creates, views, or edits the registration file on GitHub and opens in a new tab. label is the visible link text; path is the repository path of the registration file and is data.",
  },
  observeTitle: {
    id: "app.repositories.alert.observeTitle",
    defaultMessage: "Verification is not enforced on this instance.",
    description: "Title of the observe mode alert.",
  },
  observeBody: {
    id: "app.repositories.alert.observeBody",
    defaultMessage: "In the mode enforce, HyperShell would block:",
    description: "Lead-in of the list of what enforce would block.",
  },
  observeNothing: {
    id: "app.repositories.alert.observeNothing",
    defaultMessage:
      "In the mode enforce, this registration would block nothing.",
    description: "Observe alert body when enforce_would_block is empty.",
  },
  blockRepositoryNotVerified: {
    id: "app.repositories.alert.block.repositoryNotVerified",
    defaultMessage:
      "the import of this registration and the CI trusts that use it, because it is not Verified",
    description: "Meaning of enforce_would_block repository_not_verified.",
  },
  blockRepositoryHostNotSupported: {
    id: "app.repositories.alert.block.repositoryHostNotSupported",
    defaultMessage:
      "this registration, because HyperShell does not support the host of its URL",
    description:
      "Meaning of enforce_would_block repository_host_not_supported.",
  },
  blockRepositoryNotPublic: {
    id: "app.repositories.alert.block.repositoryNotPublic",
    defaultMessage:
      "this registration, because the repository is not public or does not exist",
    description: "Meaning of enforce_would_block repository_not_public.",
  },
  blockRepositoryUrlNotCanonical: {
    id: "app.repositories.alert.block.repositoryUrlNotCanonical",
    defaultMessage:
      "this registration, because its URL is not the current URL of the repository",
    description: "Meaning of enforce_would_block repository_url_not_canonical.",
  },
  blockRepositoryPendingLimit: {
    id: "app.repositories.alert.block.repositoryPendingLimit",
    defaultMessage:
      "the creation of this registration, because its registrant already has 10 Pending registrations",
    description: "Meaning of enforce_would_block repository_pending_limit.",
  },
  enforceTitle: {
    id: "app.repositories.alert.enforceTitle",
    defaultMessage: "This registration is not Verified",
    description: "Title of the enforce mode alert.",
  },
  enforceBody: {
    id: "app.repositories.alert.enforceBody",
    defaultMessage:
      "It imports nothing except during its grace import, and the CI token broker refuses its CI trusts and imported accounts.",
    description: "Body of the enforce mode alert.",
  },
  enforceExpires: {
    id: "app.repositories.alert.enforceExpires",
    defaultMessage: "A Pending registration expires at {time}.",
    description: "Expiry sentence of the enforce mode alert.",
  },
  closedSupersededTitle: {
    id: "app.repositories.alert.closedSupersededTitle",
    defaultMessage: "This registration was superseded",
    description: "Title of the Superseded alert.",
  },
  closedSupersededBody: {
    id: "app.repositories.alert.closedSupersededBody",
    defaultMessage:
      "Another registration of this repository verified first. This registration can no longer verify.",
    description: "Body of the Superseded alert.",
  },
  closedExpiredTitle: {
    id: "app.repositories.alert.closedExpiredTitle",
    defaultMessage: "This registration expired",
    description: "Title of the Expired alert.",
  },
  closedExpiredBody: {
    id: "app.repositories.alert.closedExpiredBody",
    defaultMessage:
      "It stayed Pending for 14 days. A new registration starts again.",
    description: "Body of the Expired alert.",
  },
  stepCreateFile: {
    id: "app.repositories.guidance.stepCreateFile",
    defaultMessage: "Create the registration file on GitHub.",
    description: "Title of step 1 of the add-the-file guidance.",
  },
  prefilledNote: {
    id: "app.repositories.guidance.prefilledNote",
    defaultMessage:
      "GitHub opens a new .hypershell/registration.yaml on the default branch with the file content filled in. Commit the file.",
    description: "Helper text of the new-file link in step 1.",
  },
  stepVerify: {
    id: "app.repositories.guidance.stepVerify",
    defaultMessage: "Request a verification.",
    description: "Title of step 2 of the add-the-file guidance.",
  },
  manualToggle: {
    id: "app.repositories.guidance.manualToggle",
    defaultMessage: "Add the file manually",
    description:
      "Toggle of the expandable section with the file content to copy by hand.",
  },
  manualText: {
    id: "app.repositories.guidance.manualText",
    defaultMessage:
      "Create .hypershell/registration.yaml on the default branch with this content, and commit it.",
    description: "Text of the manual alternative of the add-the-file guidance.",
  },
  openNewFile: {
    id: "app.repositories.guidance.openNewFile",
    defaultMessage: "Create the file on GitHub",
    description: "Link button that opens the new-file page.",
  },
  openEditFile: {
    id: "app.repositories.guidance.openEditFile",
    defaultMessage: "Edit the file on GitHub",
    description: "Link button that opens the edit page.",
  },
  openViewFile: {
    id: "app.repositories.guidance.openViewFile",
    defaultMessage: "View the file on GitHub",
    description:
      "Link that opens the registration file on GitHub, shown before the link that edits it.",
  },
  forkNote: {
    id: "app.repositories.guidance.forkNote",
    defaultMessage:
      "If you cannot push to the repository, GitHub proposes the change as a pull request from your fork. It verifies the registration only when it is merged.",
    description: "Note about the new-file link for a user without push access.",
  },
  ownersNote: {
    id: "app.repositories.guidance.ownersNote",
    defaultMessage:
      "The users that the entry lists become the owners of this registration. Before you commit it, you can change the list to 1 to 20 HyperShell usernames.",
    description: "Owners note of the registration guidance.",
  },
  existingFileToggle: {
    id: "app.repositories.guidance.existingFileToggle",
    defaultMessage: "The repository already has a registration file",
    description: "Toggle of the expandable section for an existing file.",
  },
  editText: {
    id: "app.repositories.guidance.editText",
    defaultMessage:
      "Put the entry into spec.registrations. Entries for other HyperShell instances stay, and an earlier entry for this instance is replaced.",
    description: "How to edit an existing registration file.",
  },
  invalidFileText: {
    id: "app.repositories.guidance.invalidFileText",
    defaultMessage: "The whole file must be a valid registration file.",
    description: "Extra edit text for InvalidRegistrationFile.",
  },
  noValidOwnerText: {
    id: "app.repositories.guidance.noValidOwnerText",
    defaultMessage:
      "None of the listed owners can own this registration. The list needs HyperShell usernames of people.",
    description: "Extra edit text for NoValidOwner.",
  },
  validFileToggle: {
    id: "app.repositories.guidance.validFileToggle",
    defaultMessage: "Example of a valid file",
    description: "Toggle of the expandable section with a valid file.",
  },
  copyFileContent: {
    id: "app.repositories.guidance.copyFileContent",
    defaultMessage: "Copy the file content",
    description: "Accessible name of the file content copy action.",
  },
  copyEntry: {
    id: "app.repositories.guidance.copyEntry",
    defaultMessage: "Copy the entry",
    description: "Accessible name of the entry copy action.",
  },
  hiddenText: {
    id: "app.repositories.guidance.hiddenText",
    defaultMessage:
      "Only the registrant and the owners see the file content of this registration.",
    description: "Guidance text of the Hidden kind.",
  },
  notReadYetText: {
    id: "app.repositories.guidance.notReadYetText",
    defaultMessage:
      "HyperShell has not read the repository yet, so the file content cannot be complete. Request a verification to read the repository.",
    description: "Guidance text of the Not read yet kind.",
  },
  disabledText: {
    id: "app.repositories.guidance.disabledText",
    defaultMessage: "Verification is disabled on this instance.",
    description: "Guidance text of the Disabled kind.",
  },
  verifiedText: {
    id: "app.repositories.guidance.verifiedText",
    defaultMessage: "The repository verified this registration.",
    description: "Guidance text of the Verified kind.",
  },
  verifiedOwners: {
    id: "app.repositories.guidance.verifiedOwners",
    defaultMessage: "Owners: {owners}",
    description: "Owners of a Verified registration.",
  },
  verifiedCommit: {
    id: "app.repositories.guidance.verifiedCommit",
    defaultMessage: "Verified commit: {sha}",
    description: "Verified commit of a Verified registration.",
  },
  verifiedFile: {
    id: "app.repositories.guidance.verifiedFile",
    defaultMessage: "The registration file {path} verified this registration.",
    description:
      "Names the registration file of a Verified registration before the link that views it. path is the file path, shown as code; it is data and is not translated.",
  },
  verifiedFileOwnersChange: {
    id: "app.repositories.guidance.verifiedFileOwnersChange",
    defaultMessage:
      "The owners are listed in the registration file {path}. To change them, change that file.",
    description:
      "Names the registration file of a Verified registration before the links that view and edit it. path is the file path, shown as code; it is data and is not translated.",
  },
  nextStepRepositoryHostNotSupported: {
    id: "app.repositories.guidance.nextStep.repositoryHostNotSupported",
    defaultMessage: "Only repositories on github.com can verify.",
    description:
      "Next step of the Repository problem guidance for RepositoryHostNotSupported.",
  },
  nextStepRepositoryNotPublic: {
    id: "app.repositories.guidance.nextStep.repositoryNotPublic",
    defaultMessage:
      "Only a public repository can verify. Make the repository public, then request a verification.",
    description:
      "Next step of the Repository problem guidance for RepositoryNotPublic.",
  },
  nextStepRepositoryNotFound: {
    id: "app.repositories.guidance.nextStep.repositoryNotFound",
    defaultMessage:
      "The forge does not find the repository by its recorded ID. Delete this registration, and register the repository again.",
    description:
      "Next step of the Repository problem guidance for RepositoryNotFound.",
  },
  nextStepRepositoryUrlNotCanonical: {
    id: "app.repositories.guidance.nextStep.repositoryUrlNotCanonical",
    defaultMessage:
      "The repository was renamed or moved. Register it with its current URL.",
    description:
      "Next step of the Repository problem guidance for RepositoryUrlNotCanonical.",
  },
  nextStepRepositoryOwnerChanged: {
    id: "app.repositories.guidance.nextStep.repositoryOwnerChanged",
    defaultMessage:
      "The repository moved to another owner. The new owner registers it again.",
    description:
      "Next step of the Repository problem guidance for RepositoryOwnerChanged.",
  },
  nextStepRepositoryAlreadyVerified: {
    id: "app.repositories.guidance.nextStep.repositoryAlreadyVerified",
    defaultMessage:
      "Another registration of the repository is Verified. This one cannot verify while that one exists.",
    description:
      "Next step of the Repository problem guidance for RepositoryAlreadyVerified.",
  },
  pullRequestOpen: {
    id: "app.repositories.pullRequest.open",
    defaultMessage:
      "Pull request {number} is open and adds the registration file.",
    description: "Inline status of an open pull request.",
  },
  pullRequestTitle: {
    id: "app.repositories.pullRequest.title",
    defaultMessage: "Title",
    description: "Label of the pull request title.",
  },
  pullRequestAuthor: {
    id: "app.repositories.pullRequest.author",
    defaultMessage: "Author",
    description: "Label of the pull request author.",
  },
  pullRequestMerge: {
    id: "app.repositories.pullRequest.merge",
    defaultMessage:
      "Merging it into the default branch verifies the registration at the next check. The pull request alone does not.",
    description: "What a pull request does.",
  },
  verifyNow: {
    id: "app.repositories.verify.action",
    defaultMessage: "Verify now",
    description: "Verify now button.",
  },
  verifyHourNote: {
    id: "app.repositories.verify.hourNote",
    defaultMessage:
      "Without a request, verification can take up to one hour after the file is committed.",
    description: "Note next to Verify now.",
  },
  verifyAccepted: {
    id: "app.repositories.verify.accepted",
    defaultMessage:
      "Verification requested. The result appears on this page within seconds.",
    description: "Live message after an accepted verification request.",
  },
  verifyWait: {
    id: "app.repositories.verify.wait",
    defaultMessage:
      "Next check possible in {seconds, plural, one {# second} other {# seconds}}",
    description: "Countdown while Verify now is disabled.",
  },
  verifyWaitStarted: {
    id: "app.repositories.verify.waitStarted",
    defaultMessage:
      "The next check is possible in {seconds, plural, one {# second} other {# seconds}}.",
    description: "Live announcement when the wait starts.",
  },
  verifyAvailable: {
    id: "app.repositories.verify.available",
    defaultMessage: "You can request a verification again.",
    description: "Live announcement when Verify now is available again.",
  },
  verifyClosed: {
    id: "app.repositories.verify.closed",
    defaultMessage: "This registration can no longer verify.",
    description: "Message after a 409 response.",
  },
  verifyUnavailable: {
    id: "app.repositories.verify.unavailable",
    defaultMessage: "Verification is disabled on this instance.",
    description: "Message after a 503 response.",
  },
  verifyDenied: {
    id: "app.repositories.verify.denied",
    defaultMessage:
      "Only the registrant, an owner, or a platform admin can request a verification.",
    description: "Message after a 403 response.",
  },
  verifyFailed: {
    id: "app.repositories.verify.failed",
    defaultMessage: "The verification request failed. Try again.",
    description: "Message after another failure.",
  },
  deleteAction: {
    id: "app.repositories.delete.action",
    defaultMessage: "Delete",
    description:
      "Delete action of a registration in the row menu and the detail page header.",
  },
  deleteGuidanceAction: {
    id: "app.repositories.delete.guidanceAction",
    defaultMessage: "Delete this registration",
    description:
      "Link-styled delete action in the next step for RepositoryNotFound.",
  },
  deleteRowActions: {
    id: "app.repositories.delete.rowActions",
    defaultMessage: "Actions for {name}",
    description: "Accessible name of a row action menu toggle.",
  },
  deleteTitle: {
    id: "app.repositories.delete.title",
    defaultMessage: "Permanently delete registration {name}?",
    description:
      "Title of the delete confirmation. {name} is the registration.",
  },
  deleteRepository: {
    id: "app.repositories.delete.repository",
    defaultMessage: "Repository",
    description: "Term for the repository path in the delete confirmation.",
  },
  deleteState: {
    id: "app.repositories.delete.state",
    defaultMessage: "State",
    description: "Term for the verification state in the delete confirmation.",
  },
  deletePermanent: {
    id: "app.repositories.delete.permanent",
    defaultMessage:
      "The delete cannot be undone. To use the repository again, register it again, and verify the new registration from the repository.",
    description: "What a delete means, in the delete confirmation.",
  },
  deleteImpactTitle: {
    id: "app.repositories.delete.impactTitle",
    defaultMessage: "What the delete removes",
    description: "Heading of the impact list in the delete confirmation.",
  },
  deleteImpactLoading: {
    id: "app.repositories.delete.impactLoading",
    defaultMessage: "Loading what the delete removes",
    description: "Accessible name of the spinner while the impact loads.",
  },
  deleteImpactError: {
    id: "app.repositories.delete.impactError",
    defaultMessage: "Could not load what the delete removes",
    description: "Alert title when the detail request of the impact fails.",
  },
  deleteImpactUnknown: {
    id: "app.repositories.delete.impactUnknown",
    defaultMessage:
      "The console cannot tell which imported resources the delete removes.",
    description: "Impact text when imported_resources is absent.",
  },
  deleteImpactNone: {
    id: "app.repositories.delete.impactNone",
    defaultMessage:
      "No resource was imported from this repository, so the delete removes only the registration.",
    description: "Impact text when no resource was imported.",
  },
  deleteImpactTotal: {
    id: "app.repositories.delete.impactTotal",
    defaultMessage:
      "{total, plural, one {The # resource imported from this repository is removed:} other {The # resources imported from this repository are removed:}}",
    description: "Impact text with the number of imported resources.",
  },
  deleteKindAgentRuntime: {
    id: "app.repositories.delete.kind.agentRuntime",
    defaultMessage:
      "{count, plural, one {# agent runtime} other {# agent runtimes}}",
    description: "Count of imported AgentRuntime resources.",
  },
  deleteKindCiTrust: {
    id: "app.repositories.delete.kind.ciTrust",
    defaultMessage: "{count, plural, one {# CI trust} other {# CI trusts}}",
    description: "Count of imported CITrust resources.",
  },
  deleteKindGateway: {
    id: "app.repositories.delete.kind.gateway",
    defaultMessage: "{count, plural, one {# gateway} other {# gateways}}",
    description: "Count of imported Gateway resources.",
  },
  deleteKindInferenceRoute: {
    id: "app.repositories.delete.kind.inferenceRoute",
    defaultMessage:
      "{count, plural, one {# inference route} other {# inference routes}}",
    description: "Count of imported InferenceRoute resources.",
  },
  deleteKindPlatformServiceAccount: {
    id: "app.repositories.delete.kind.platformServiceAccount",
    defaultMessage:
      "{count, plural, one {# platform service account} other {# platform service accounts}}",
    description: "Count of imported PlatformServiceAccount resources.",
  },
  deleteKindProviderBinding: {
    id: "app.repositories.delete.kind.providerBinding",
    defaultMessage:
      "{count, plural, one {# provider binding} other {# provider bindings}}",
    description: "Count of imported ProviderBinding resources.",
  },
  deleteKindProviderSpec: {
    id: "app.repositories.delete.kind.providerSpec",
    defaultMessage:
      "{count, plural, one {# provider spec} other {# provider specs}}",
    description: "Count of imported ProviderSpec resources.",
  },
  deleteKindSandboxTemplate: {
    id: "app.repositories.delete.kind.sandboxTemplate",
    defaultMessage:
      "{count, plural, one {# sandbox template} other {# sandbox templates}}",
    description: "Count of imported SandboxTemplate resources.",
  },
  deleteKindSecretSource: {
    id: "app.repositories.delete.kind.secretSource",
    defaultMessage:
      "{count, plural, one {# secret source} other {# secret sources}}",
    description: "Count of imported SecretSource resources.",
  },
  deleteKindOther: {
    id: "app.repositories.delete.kind.other",
    defaultMessage: "{kind}: {count, number}",
    description: "Count of imported resources of a Kind without a label.",
  },
  deleteGateways: {
    id: "app.repositories.delete.gateways",
    defaultMessage:
      "{count, plural, one {This gateway is removed from its cluster with its sandboxes:} other {These gateways are removed from their clusters with their sandboxes:}}",
    description: "Text before the names of the imported gateways.",
  },
  deleteGatewaysMore: {
    id: "app.repositories.delete.gatewaysMore",
    defaultMessage:
      "{count, plural, one {and # more gateway} other {and # more gateways}}",
    description: "Number of imported gateways that are not named.",
  },
  deletePlatformServiceAccounts: {
    id: "app.repositories.delete.platformServiceAccounts",
    defaultMessage:
      "{count, plural, one {CI jobs that use this platform service account stop working:} other {CI jobs that use these platform service accounts stop working:}}",
    description:
      "Text before the names of the imported platform service accounts.",
  },
  deletePlatformServiceAccountsMore: {
    id: "app.repositories.delete.platformServiceAccountsMore",
    defaultMessage:
      "{count, plural, one {and # more platform service account} other {and # more platform service accounts}}",
    description:
      "Number of imported platform service accounts that are not named.",
  },
  deleteCiTrustsEnforce: {
    id: "app.repositories.delete.ciTrustsEnforce",
    defaultMessage:
      "{count, plural, one {# CI trust is linked to this registration. It is refused and stops working.} other {# CI trusts are linked to this registration. They are refused and stop working.}}",
    description: "Linked CI trusts in the mode enforce.",
  },
  deleteCiTrustsObserve: {
    id: "app.repositories.delete.ciTrustsObserve",
    defaultMessage:
      "{count, plural, one {# CI trust is linked to this registration. It keeps working now, and the mode enforce would refuse it.} other {# CI trusts are linked to this registration. They keep working now, and the mode enforce would refuse them.}}",
    description: "Linked CI trusts in the mode observe.",
  },
  deleteTypedLabel: {
    id: "app.repositories.delete.typedLabel",
    defaultMessage: "Type the repository path to confirm",
    description: "Visible label of the typed confirmation field.",
  },
  deleteTypedHelp: {
    id: "app.repositories.delete.typedHelp",
    defaultMessage: "Type {path} exactly, letter case included.",
    description:
      "Help text under the typed confirmation field. {path} is the repository path.",
  },
  deleteConfirm: {
    id: "app.repositories.delete.confirm",
    defaultMessage: "Delete",
    description: "Confirm action of the delete confirmation.",
  },
  deleteRetry: {
    id: "app.repositories.delete.retry",
    defaultMessage: "Try again",
    description: "Confirm action after a failed delete.",
  },
  deleting: {
    id: "app.repositories.delete.deleting",
    defaultMessage: "Deleting the registration",
    description: "Accessible text of the confirm action while it submits.",
  },
  deleteCancel: {
    id: "app.repositories.delete.cancel",
    defaultMessage: "Cancel",
    description: "Safe action of the delete confirmation.",
  },
  deleteRefusedTitle: {
    id: "app.repositories.delete.refusedTitle",
    defaultMessage: "{name} cannot be deleted now because it is in use",
    description: "Warning title when delete_refusal is present.",
  },
  deleteInUseTitle: {
    id: "app.repositories.delete.inUseTitle",
    defaultMessage: "{name} was not deleted because it is in use",
    description: "Warning title after a 409 repository_in_use.",
  },
  deleteInUseNothingChanged: {
    id: "app.repositories.delete.inUseNothingChanged",
    defaultMessage: "Nothing changed.",
    description: "Text after a 409 repository_in_use.",
  },
  deleteInUseGuidance: {
    id: "app.repositories.delete.inUseGuidance",
    defaultMessage:
      "Remove those agent runtimes, or give those gateways another owner, first.",
    description: "What to do about a registration that is in use.",
  },
  deleteDeniedTitle: {
    id: "app.repositories.delete.deniedTitle",
    defaultMessage: "{name} was not deleted",
    description: "Danger title after a 403.",
  },
  deleteDeniedBody: {
    id: "app.repositories.delete.deniedBody",
    defaultMessage:
      "The owners of the registration and platform admins can delete it, and its registrant while it has no owners. Nothing changed.",
    description: "Danger text after a 403.",
  },
  deleteIncompleteTitle: {
    id: "app.repositories.delete.incompleteTitle",
    defaultMessage: "{name} was not deleted",
    description: "Danger title after a 503 repository_delete_incomplete.",
  },
  deleteIncompleteBody: {
    id: "app.repositories.delete.incompleteBody",
    defaultMessage:
      "The delete possibly removed some of its imported resources. Try again.",
    description: "Danger text after a 503 repository_delete_incomplete.",
  },
  deleteFailedTitle: {
    id: "app.repositories.delete.failedTitle",
    defaultMessage: "The delete request failed",
    description: "Danger title after any other delete failure.",
  },
  deleteFailedBody: {
    id: "app.repositories.delete.failedBody",
    defaultMessage: "{name} was not deleted. Try again.",
    description: "Danger text after any other delete failure.",
  },
  deleteUnknownTitle: {
    id: "app.repositories.delete.unknownTitle",
    defaultMessage: "The outcome is unknown",
    description: "Warning title when the delete got no response.",
  },
  deleteUnknownBody: {
    id: "app.repositories.delete.unknownBody",
    defaultMessage:
      "{name} may have been deleted. Delete again to check: a registration that is gone shows as already deleted.",
    description: "Warning text when the delete got no response.",
  },
  deletedToastTitle: {
    id: "app.repositories.delete.deletedToastTitle",
    defaultMessage: "Registration {name} deleted",
    description: "Success toast after a delete.",
  },
  deletedToastImportsBody: {
    id: "app.repositories.delete.deletedToastImportsBody",
    defaultMessage: "Its imported resources were removed.",
    description: "Success toast text when imported resources were removed.",
  },
  alreadyDeletedToastTitle: {
    id: "app.repositories.delete.alreadyDeletedToastTitle",
    defaultMessage: "Registration {name} was already deleted",
    description: "Info toast after a 404 delete.",
  },
  notifications: {
    id: "app.repositories.toast.region",
    defaultMessage: "Repository registration notifications",
    description: "Accessible name of the toast notification region.",
  },
  closeNotification: {
    id: "app.repositories.toast.close",
    defaultMessage: "Close notification",
    description: "Accessible name of the control that closes a toast.",
  },
  verifyNotAnswered: {
    id: "app.repositories.verify.notAnswered",
    defaultMessage:
      "HyperShell hasn't answered the verification request yet. This page shows the result when it arrives.",
    description:
      "Shown when the page stopped waiting for the answer to a verification request.",
  },
  verifyAnswerVerified: {
    id: "app.repositories.verify.answer.verified",
    defaultMessage:
      "HyperShell checked the repository. The registration is Verified.",
    description:
      "Announcement when the answer to a verification request is a Verified registration.",
  },
  verifyAnswerNotVerified: {
    id: "app.repositories.verify.answer.notVerified",
    defaultMessage:
      "HyperShell read the repository. The registration isn't Verified yet: {reason}.",
    description:
      "Announcement when the answer to a verification request read the repository and did not verify it. {reason} is the short label of the verification reason.",
  },
  verifyAnswerReadFailed: {
    id: "app.repositories.verify.answer.readFailed",
    defaultMessage: "HyperShell couldn't read the repository: {reason}.",
    description:
      "Announcement when the answer to a verification request is a failed check. {reason} is the short label of the last check reason.",
  },
  verifyAnswerUnknown: {
    id: "app.repositories.verify.answer.unknown",
    defaultMessage:
      "HyperShell answered the verification request. The console doesn't know the outcome of the check: {reason}.",
    description:
      "Announcement when the answer to a verification request has a last check reason that the console does not know. {reason} is the raw value.",
  },
});
