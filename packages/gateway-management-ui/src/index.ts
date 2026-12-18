export {
  GatewayUiProvider,
  useGatewayUi,
  type GatewayNavigationOptions,
  type GatewayUiNavigation,
} from "./gateway-ui-provider";
export type {
  GatewayAccessCapabilities,
  GatewayAccessDefaultWorkspace,
  GatewayAccessGrantInput,
  GatewayAccessServiceAccountLookup,
  GatewayAccessSubjectType,
  GatewayAccessGrantRecord,
  GatewayAccessListRequest,
  GatewayAccessPage,
  GatewayAccessRole,
  GatewayAccessSortField,
  GatewayClusterType,
  GatewayControlPlane,
  GatewayDirectoryUser,
  GatewayFailureCode,
  GatewayFailureKind,
  GatewayGrantablePlatformServiceAccount,
  GatewayGrantablePlatformServiceAccountPage,
  GatewayInvocationContext,
  GatewayListRequest,
  GatewayOperations,
  GatewayPage as GatewayPageResult,
  GatewayPlacement,
  GatewayPlacementAvailability,
  GatewayPlacementAvailabilityItem,
  GatewayPlacementIntent,
  GatewayPlacementOptions,
  GatewayPlatformServiceAccountStatus,
  GatewayProvisionInput,
  ProvisioningCondition,
  ProvisioningConditionStatus,
  GatewayRecord,
  GatewaySortDirection,
  GatewaySortField,
  GatewayWorkflowRuntime,
  OpenShellGatewayServiceAccountCapabilities,
  OpenShellGatewayServiceAccountConnection,
  OpenShellGatewayServiceAccountCreateInput,
  OpenShellGatewayServiceAccountCreateResult,
  OpenShellGatewayServiceAccountCredential,
  OpenShellGatewayServiceAccountDetail,
  OpenShellGatewayServiceAccountExpirationPolicy,
  OpenShellGatewayServiceAccountListRequest,
  OpenShellGatewayServiceAccountPage,
  OpenShellGatewayServiceAccountRecord,
  OpenShellGatewayServiceAccountRole,
  OpenShellGatewayServiceAccountSortField,
  OpenShellGatewayServiceAccountStatus,
  WorkspaceVisibility,
} from "./application/gateway-types";
export { externalLinkUrls } from "./application/external-links";
export {
  buildRegistrationFileLinks,
  buildRepositorySourceLinks,
  encodeForgeComponent,
  encodeForgePath,
  registrationFilePath,
  repositoryImportRoot,
} from "./application/repository-source-links";
export type {
  RegistrationFileLinkInput,
  RegistrationFileLinks,
  RepositoryLinkContext,
  RepositoryResourceSource,
  RepositorySourceLinks,
} from "./application/repository-source-links";
export {
  RepositorySourceFile,
  type RepositorySourceFileProps,
} from "./shared/repository-source-file";
export {
  repositoryLinkContextQueryKey,
  repositoryLinkContextStaleMilliseconds,
} from "./ci-trusts/ci-trust-data";
export {
  kataRuntimeSelector,
  kindPlacementSelector,
  defaultGatewayAccessListRequest,
  defaultOpenShellGatewayServiceAccountListRequest,
  defaultGatewayListRequest,
  gatewayAccessPageSizes,
  gatewayCollectionSearchMaxLength,
  gatewayListPageSizes,
  gatewayListSearchMaxLength,
  GatewayOperationError,
  grantablePlatformServiceAccountPageSize,
  grantablePlatformServiceAccountStatuses,
  openShellGatewayServiceAccountPageSizes,
} from "./application/gateway-types";
export {
  gatewayProbeCatalog,
  type GatewayAction,
  type GatewayProbe,
  type GatewayProbeName,
  type GatewayProbeOutcome,
  type GatewayProbePublisher,
} from "./application/gateway-probes";
export {
  createGatewayOperations,
  type GatewayOperationDependencies,
} from "./application/gateway-operations";
export { normalizeGatewayPlacementClusterIds } from "./application/gateway-placement";
export {
  GatewayCreatePage,
  type GatewayCreatePageProps,
} from "./gateways/gateway-create";
export {
  aggregateGatewayDisplayStatusCounts,
  gatewayCanonicalPhaseStrings,
  gatewayCanonicalPhases,
  gatewayPhaseCountsToDisplayStatusCounts,
  gatewayListQueryKey,
  gatewayListQueryRoot,
  gatewayPlacementBatchQueryKey,
  gatewayPlacementDetailQueryKey,
  gatewayPlacementQueryKey,
  gatewayQueryKey,
  resolveGatewayDisplayStatus,
  toGatewayConnection,
  type GatewayDisplayStatusCounts,
} from "./gateways/gateway-data";
export type { GatewayConnection } from "./gateways/gateway-connections";
export {
  GatewayPage,
  GatewaysPage,
  gatewayDetailTabs,
  toGatewayDetailAttention,
  toGatewayDetailTab,
  type GatewayDetailAttention,
  type GatewayDetailTab,
  type GatewayPageProps,
  type GatewaysPageProps,
} from "./pages/gateway-pages";
export { messages as gatewayMessages } from "./messages";
export {
  buildClientCredentialsScript,
  buildOpenShellServiceAccountScript,
  serviceAccountGatewayAlias,
} from "./service-accounts/service-account-commands";
export { AccessPage, type AccessPageProps } from "./access/access-page";
export {
  ServiceAccountsPage,
  type ServiceAccountsPageProps,
} from "./service-accounts/service-accounts-page";
export type {
  ServiceAccountLeaveDecision,
  ServiceAccountLeaveGuard,
} from "./service-accounts/service-account-create-dialog";
export {
  fetchGatewayMetrics,
  gatewayMetricsQueryKey,
  gatewayPhases,
  emptyGatewayPhaseCounts,
  type GatewayPhaseCounts,
  type GatewayMetrics,
} from "./metrics/gateway-metrics-data";
export { GatewayMetricsDashboard } from "./metrics/gateway-metrics-dashboard";
export type {
  EffectivePolicy,
  GatewayEffectivePolicies,
  PolicyBound,
  PolicyFinding,
  PolicyFindingCounts,
  PolicyFindingOutcome,
  PolicyFleetDefaults,
  PolicyMode,
  PolicyModeReason,
  PolicyRenderedRule,
  PolicyResourceKey,
  PolicyRolloutCondition,
} from "./application/policy-types";
export {
  additionalRules,
  fleetDefaultFor,
  formatCpuMillis,
  formatMemoryBytes,
  formatPolicyFieldValue,
  parseCount,
  parseCpuMillis,
  parseMemoryBytes,
  policyBoundSide,
  policyResourceFields,
  policyResourceForField,
  rowBounds,
  type PolicyBoundSide,
  type PolicyRowBound,
} from "./policies/policy-quantities";
export { CedarCodeBlock, CedarSource } from "./policies/cedar-code-block";
export {
  cedarKeywords,
  cedarLiterals,
  cedarVariables,
  tokenizeCedar,
  type CedarToken,
  type CedarTokenKind,
} from "./policies/cedar-highlight";
export {
  formatPolicyTime,
  PolicyCedarRule,
  policyFindingDetail,
  PolicyModeChain,
  PolicyModeExplanationPopover,
  PolicyModeLabel,
  policyModeReasonText,
  PolicyModeWithReason,
  policyOperationText,
  PolicyOutcomeLabel,
  policyResourceLabel,
  policyRuleResources,
  PolicyRulesTable,
  PolicySourceLabel,
} from "./policies/policy-presentation";
export { policyMessages } from "./policies/policy-messages";
export {
  gatewayEffectivePoliciesQueryKey,
  gatewayEffectivePoliciesQueryRoot,
  gatewayEffectivePoliciesStaleMilliseconds,
} from "./policies/policy-data";
export { GatewayStatus } from "./gateways/gateway-status";
export {
  chartCategoricalColor,
  chartCategoricalColors,
  chartNeutralColor,
  chartStatusColor,
  chartStatusColors,
  gatewayStatusAppearance,
  StatusIcon,
  type GatewayStatusAppearance,
} from "./status";
export {
  dateFormatOptions,
  dateTimeFormatOptions,
  dateTimeWithSecondsFormatOptions,
  formatDate,
  formatDateTime,
  formatDateTimeWithSeconds,
  parseDateValue,
  type DateInput,
} from "./shared/date-format";

// Shared collection and dialog building blocks reused by host areas such as
// platform service accounts (WEB-PKG-04, WEB-PSA-22).
export {
  ResourceTable,
  type GatewayCollectionStateChangeReason,
  type ResourceTableColumn,
  type ResourceTableState,
  type ResourceTableStateChangeReason,
} from "./shared/resource-table";
export { ResourceRefreshButton } from "./shared/resource-refresh-button";
export { detailTabPanelClassName } from "./shared/detail-tab-panel";
export { AlertModalHeader } from "./shared/alert-modal-header";
export { modalMenuAppendTo } from "./shared/modal-menu";
export {
  useDialogTypeahead,
  type DialogTypeaheadOption,
  type DialogTypeaheadOptionKind,
} from "./shared/dialog-typeahead";
export { useDebouncedValue } from "./shared/use-debounced-value";
export { useRetry, type RetryAction } from "./shared/use-retry";
export { SecretValueField } from "./shared/secret-value-field";

// Shared connection commands and presentation reused by the console docs
// runbooks (WEB-UDOC-06, WEB-UDOC-10): one command block, one highlighter, and
// one set of command builders across the console.
export { CommandBlock } from "./gateways/editable-command";
export {
  buildGatewayAddCommand,
  buildGatewaySelectCommand,
  buildOpenShellInstallCommand,
  buildSandboxDriverConfigJson,
  isGatewayReadyToConnect,
  sandboxResourceDefaults,
  shellArgument,
} from "./gateways/gateway-connections";
export {
  gatewayNeedsStatusPolling,
  gatewayStatusPollMilliseconds,
} from "./gateways/gateway-data";
export {
  useConsoleWaitTracker,
  type ConsoleWaitTracker,
} from "./gateways/console-wait-tracker";
export type {
  CiForge,
  CiSubjectEntry,
  CiSubjectKey,
  CiSubjectValue,
  CiTrustCreateInput,
  CiTrustListRequest,
  CiTrustOptions,
  CiTrustPage,
  CiTrustProvider,
  CiTrustRecord,
  CiTrustStatusFields,
  CiTrustSubjectInput,
} from "./application/ci-trust-types";
export {
  ciSubjectKeys,
  ciTrustPageSizes,
  defaultCiTrustListRequest,
} from "./application/ci-trust-types";
export {
  CiSubjectPresentation,
  ciSubjectLines,
  ciSubjectMessages,
  type CiSubjectLine,
} from "./ci-trusts/ci-subject-presentation";
export {
  GatewayCiTrustsTab,
  type GatewayCiTrustsTabProps,
} from "./ci-trusts/gateway-ci-trusts-tab";
export { ciTrustMessages } from "./ci-trusts/ci-trust-messages";
