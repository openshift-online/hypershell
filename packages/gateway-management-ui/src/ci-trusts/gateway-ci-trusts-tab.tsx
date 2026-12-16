import {
  Alert,
  AlertActionCloseButton,
  Button,
  Content,
  DescriptionList,
  DescriptionListDescription,
  DescriptionListGroup,
  DescriptionListTerm,
  ExpandableSection,
  Flex,
  FlexItem,
  Spinner,
  Stack,
  StackItem,
  Title,
} from "@patternfly/react-core";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { type IntlShape, useIntl } from "react-intl";

import {
  ciTrustNeedsPolling,
  ciTrustRegistrationState,
  type CiTrustStatus,
  ciTrustStatus,
} from "../application/ci-trust-rules";
import {
  type CiTrustListRequest,
  type CiTrustOptions,
  ciTrustPageSizes,
  type CiTrustRecord,
  defaultCiTrustListRequest,
} from "../application/ci-trust-types";
import { GatewayOperationError } from "../application/gateway-types";
import { buildRepositorySourceLinks } from "../application/repository-source-links";
import { useGatewayLink, useGatewayUi } from "../gateway-ui-provider";
import { CommandBlock } from "../gateways/editable-command";
import type { GatewayStatusAppearance } from "../gateways/gateway-connections";
import { GatewayStatus } from "../gateways/gateway-status";
import { messages as commonMessages } from "../messages";
import { RepositorySourceFile } from "../shared/repository-source-file";
import { ResourceRefreshButton } from "../shared/resource-refresh-button";
import {
  ResourceTable,
  type ResourceTableColumn,
  type ResourceTableState,
} from "../shared/resource-table";
import { CiSubjectPresentation } from "./ci-subject-presentation";
import { CiTrustCreateDialog, ciForgeLabel } from "./ci-trust-create-dialog";
import {
  ciTrustListQueryKey,
  ciTrustOptionsQueryKey,
  ciTrustSettingUpPollMilliseconds,
  ciTrustStaleMilliseconds,
  repositoryLinkContextQueryKey,
  repositoryLinkContextStaleMilliseconds,
} from "./ci-trust-data";
import { ciTrustMessages as messages } from "./ci-trust-messages";
import { CiTrustRowActions } from "./ci-trust-row-actions";

const readOnlyReasonId = "ci-trusts-create-read-only";
const brokerReasonId = "ci-trusts-create-broker-unavailable";
const noProvidersReasonId = "ci-trusts-create-no-providers";

/** WEB-CIT-11: retry once, and never after 403 or 404. */
function retryOnce(failureCount: number, error: unknown): boolean {
  return (
    failureCount < 1 &&
    (!(error instanceof GatewayOperationError) ||
      (error.kind !== "denied" && error.kind !== "not-found"))
  );
}

const statusAppearance: Record<CiTrustStatus, GatewayStatusAppearance> = {
  "provider-not-ready": "warning",
  ready: "success",
  "setting-up": "pending",
  unknown: "unknown",
};

function statusLabel(intl: IntlShape, status: CiTrustStatus): string {
  switch (status) {
    case "ready":
      return intl.formatMessage(messages.statusReady);
    case "setting-up":
      return intl.formatMessage(messages.statusSettingUp);
    case "provider-not-ready":
      return intl.formatMessage(messages.statusProviderNotReady);
    case "unknown":
      return intl.formatMessage(messages.statusUnknown);
  }
}

function statusBody(intl: IntlShape, status: CiTrustStatus) {
  switch (status) {
    case "ready":
      return undefined;
    case "setting-up":
      return intl.formatMessage(messages.statusSettingUpBody);
    case "provider-not-ready":
      return intl.formatMessage(messages.statusProviderNotReadyBody);
    case "unknown":
      return intl.formatMessage(messages.statusUnknownBody);
  }
}

function TrustStatus({
  options,
  trust,
}: {
  options: CiTrustOptions | undefined;
  trust: CiTrustRecord;
}) {
  const intl = useIntl();
  const status = ciTrustStatus(trust, options);
  const registration = ciTrustRegistrationState(trust.repositoryRegistration);
  return (
    <Stack>
      <StackItem>
        <GatewayStatus
          appearance={statusAppearance[status]}
          label={statusLabel(intl, status)}
          status={status}
        />
      </StackItem>
      {registration.kind === "verified" ? null : (
        <StackItem>
          <GatewayStatus
            appearance={registration.kind === "unknown" ? "unknown" : "warning"}
            label={
              registration.kind === "unknown"
                ? registration.value
                : intl.formatMessage(
                    registration.kind === "repository-not-verified"
                      ? messages.registrationNotVerified
                      : messages.registrationNotRegistered,
                  )
            }
            status={registration.kind}
          />
        </StackItem>
      )}
    </Stack>
  );
}

function RegistrationLink({
  children,
  registeredRepositoryId,
}: {
  children: React.ReactNode;
  registeredRepositoryId: string | undefined;
}) {
  const link = useGatewayLink(
    registeredRepositoryId
      ? `/repositories/${encodeURIComponent(registeredRepositoryId)}`
      : "/repositories",
  );
  return (
    <Button component="a" isInline variant="link" {...link}>
      {children}
    </Button>
  );
}

/**
 * The source file links of an expanded repository-managed trust (WEB-CIT-06,
 * WEB-UIEX-10). It is rendered only while the row is expanded, so the tab
 * reads no `Repository` on load or for a collapsed row, and the rows of one
 * `Repository` share one request. While the read loads, after `403` or `404`,
 * and after any other failure, it shows nothing and the message stays.
 */
function TrustSourceFile({
  repositoryId,
  trust,
}: {
  repositoryId: string;
  trust: CiTrustRecord;
}) {
  const { gateways } = useGatewayUi();
  const context = useQuery({
    enabled: gateways.getRepositoryLinkContext !== undefined,
    queryFn: ({ signal }) => {
      if (!gateways.getRepositoryLinkContext) {
        throw new GatewayOperationError("unknown");
      }
      return gateways.getRepositoryLinkContext(repositoryId, signal);
    },
    queryKey: repositoryLinkContextQueryKey(repositoryId),
    retry: retryOnce,
    staleTime: repositoryLinkContextStaleMilliseconds,
  });
  if (!context.isSuccess) {
    return null;
  }
  const links = buildRepositorySourceLinks(context.data, {
    sourceCommitSha: trust.sourceCommitSha ?? "",
    sourcePath: trust.sourcePath ?? "",
  });
  return links.kind === "none" ? null : (
    <StackItem>
      <RepositorySourceFile links={links} />
    </StackItem>
  );
}

function TrustDetails({
  options,
  trust,
}: {
  options: CiTrustOptions | undefined;
  trust: CiTrustRecord;
}) {
  const intl = useIntl();
  const [isExpanded, setIsExpanded] = useState(false);
  const status = ciTrustStatus(trust, options);
  const body = statusBody(intl, status);
  const registration = ciTrustRegistrationState(trust.repositoryRegistration);
  const notAvailable = intl.formatMessage(commonMessages.notAvailable);
  return (
    <ExpandableSection
      isExpanded={isExpanded}
      onToggle={(_event, expanded) => {
        setIsExpanded(expanded);
      }}
      toggleText={intl.formatMessage(messages.details, {
        trustName: trust.name,
      })}
    >
      <Stack hasGutter>
        <StackItem>
          <DescriptionList isCompact>
            <DescriptionListGroup>
              <DescriptionListTerm>
                {intl.formatMessage(messages.workspace)}
              </DescriptionListTerm>
              <DescriptionListDescription>
                {trust.status.workspace ?? notAvailable}
              </DescriptionListDescription>
            </DescriptionListGroup>
            <DescriptionListGroup>
              <DescriptionListTerm>
                {intl.formatMessage(messages.exchangeEndpoint)}
              </DescriptionListTerm>
              <DescriptionListDescription>
                {trust.status.exchangeEndpoint ?? notAvailable}
              </DescriptionListDescription>
            </DescriptionListGroup>
            {body ? (
              <DescriptionListGroup>
                <DescriptionListTerm>
                  {intl.formatMessage(messages.statusDetail)}
                </DescriptionListTerm>
                <DescriptionListDescription>{body}</DescriptionListDescription>
              </DescriptionListGroup>
            ) : null}
            <DescriptionListGroup>
              <DescriptionListTerm>
                {intl.formatMessage(messages.workflowSnippet)}
              </DescriptionListTerm>
              <DescriptionListDescription>
                {trust.status.workflowHint ? (
                  <CommandBlock
                    copyAriaLabel={intl.formatMessage(
                      messages.copyWorkflowSnippet,
                      { trustName: trust.name },
                    )}
                    copyText={trust.status.workflowHint}
                  />
                ) : (
                  intl.formatMessage(messages.workflowSnippetPending)
                )}
              </DescriptionListDescription>
            </DescriptionListGroup>
          </DescriptionList>
        </StackItem>
        {registration.kind === "verified" ? null : (
          <StackItem>
            <Content component="p">
              {intl.formatMessage(messages.registrationBody, {
                link: (chunks) => (
                  <RegistrationLink
                    registeredRepositoryId={trust.registeredRepositoryId}
                  >
                    {chunks}
                  </RegistrationLink>
                ),
              })}
            </Content>
          </StackItem>
        )}
        {trust.repositoryId ? (
          <StackItem>
            <Content component="p">
              {intl.formatMessage(messages.repositoryManagedBody)}
            </Content>
          </StackItem>
        ) : null}
        {trust.repositoryId && isExpanded ? (
          <TrustSourceFile repositoryId={trust.repositoryId} trust={trust} />
        ) : null}
      </Stack>
    </ExpandableSection>
  );
}

function ProviderCell({
  options,
  trust,
}: {
  options: CiTrustOptions | undefined;
  trust: CiTrustRecord;
}) {
  const intl = useIntl();
  const provider = options?.providers.find(
    ({ id }) => id === trust.ciProviderId,
  );
  const notAvailable = intl.formatMessage(commonMessages.notAvailable);
  return (
    <Stack>
      <StackItem>{provider?.name ?? trust.ciProviderId}</StackItem>
      <StackItem>{ciForgeLabel(intl, provider?.forge, notAvailable)}</StackItem>
    </Stack>
  );
}

type TabNotice =
  | { kind: "created"; trustName: string }
  | { kind: "deleted"; trustName: string };

export interface GatewayCiTrustsTabProps {
  gatewayId: string;
  isActive?: boolean;
}

/**
 * The CI trusts tab of the gateway detail page (WEB-CIT-01 to WEB-CIT-14).
 * It lists the CI trusts of one gateway with server paging, and an owner or
 * admin creates and deletes trusts through the gateway operations port.
 */
export function GatewayCiTrustsTab({
  gatewayId,
  isActive = true,
}: GatewayCiTrustsTabProps) {
  const intl = useIntl();
  const { gateways } = useGatewayUi();
  const [request, setRequest] = useState<CiTrustListRequest>({
    ...defaultCiTrustListRequest,
  });
  const [isCreateOpen, setIsCreateOpen] = useState(false);
  const [notice, setNotice] = useState<TabNotice>();
  const createButtonRef = useRef<HTMLButtonElement | null>(null);
  const tableRegionRef = useRef<HTMLDivElement | null>(null);
  const isSupported =
    gateways.listCiTrusts !== undefined &&
    gateways.getCiTrustOptions !== undefined;

  const options = useQuery({
    enabled: isActive && isSupported,
    queryFn: ({ signal }) => {
      if (!gateways.getCiTrustOptions) {
        throw new GatewayOperationError("unknown");
      }
      return gateways.getCiTrustOptions(gatewayId, signal);
    },
    queryKey: ciTrustOptionsQueryKey(gatewayId),
    retry: retryOnce,
    staleTime: ciTrustStaleMilliseconds,
  });
  const noAccess =
    options.isError &&
    options.error instanceof GatewayOperationError &&
    options.error.kind === "not-found";
  const trusts = useQuery({
    enabled: isActive && isSupported && !noAccess,
    placeholderData: keepPreviousData,
    queryFn: ({ signal }) => {
      if (!gateways.listCiTrusts) {
        throw new GatewayOperationError("unknown");
      }
      return gateways.listCiTrusts(gatewayId, request, signal);
    },
    queryKey: ciTrustListQueryKey(gatewayId, request),
    refetchInterval: ({ state }) =>
      isActive && state.data?.items.some(ciTrustNeedsPolling)
        ? ciTrustSettingUpPollMilliseconds
        : false,
    refetchIntervalInBackground: false,
    retry: retryOnce,
    staleTime: ciTrustStaleMilliseconds,
  });

  const optionsData = options.data;
  const page = trusts.data;
  const canManage = optionsData?.canManage === true;
  const brokerAvailable = optionsData?.brokerAvailable === true;
  const hasProviders = (optionsData?.providers.length ?? 0) > 0;
  const createDisabledReason = !optionsData
    ? undefined
    : !canManage
      ? readOnlyReasonId
      : !brokerAvailable
        ? brokerReasonId
        : !hasProviders
          ? noProvidersReasonId
          : undefined;
  const canCreate = optionsData !== undefined && !createDisabledReason;
  // A host without the CI trust operations cannot load the tab: say so
  // instead of loading forever.
  const loadFailed =
    !isSupported ||
    (options.isError && !noAccess) ||
    (!noAccess && trusts.isError);

  const tableState: ResourceTableState = {
    page: request.page,
    pageSize: request.size,
    query: "",
    sortColumnId: "name",
    sortDirection: "asc",
  };

  const columns: readonly ResourceTableColumn<CiTrustRecord>[] = [
    {
      id: "name",
      label: intl.formatMessage(messages.columnName),
      render: (trust) => (
        <Stack>
          <StackItem>{trust.name}</StackItem>
          <StackItem>
            <TrustDetails options={optionsData} trust={trust} />
          </StackItem>
        </Stack>
      ),
      sortable: false,
      width: 25,
    },
    {
      id: "provider",
      label: intl.formatMessage(messages.columnProvider),
      render: (trust) => <ProviderCell options={optionsData} trust={trust} />,
      sortable: false,
    },
    {
      id: "subject",
      label: intl.formatMessage(messages.columnSubject),
      render: (trust) => <CiSubjectPresentation subject={trust.subject} />,
      sortable: false,
      width: 25,
    },
    {
      id: "role",
      label: intl.formatMessage(messages.columnRole),
      render: ({ role }) => role,
      sortable: false,
    },
    {
      id: "status",
      label: intl.formatMessage(messages.columnStatus),
      render: (trust) => <TrustStatus options={optionsData} trust={trust} />,
      sortable: false,
    },
    {
      id: "source",
      label: intl.formatMessage(messages.columnSource),
      render: ({ repositoryId }) =>
        intl.formatMessage(
          repositoryId ? messages.sourceRepository : messages.sourceDirect,
        ),
      sortable: false,
    },
  ];

  const refresh = () => {
    void options.refetch();
    if (!noAccess) {
      void trusts.refetch();
    }
  };

  const createButton = (
    <Button
      aria-describedby={createDisabledReason}
      isDisabled={!canCreate}
      onClick={() => {
        setNotice(undefined);
        setIsCreateOpen(true);
      }}
      ref={createButtonRef}
      variant="primary"
    >
      {intl.formatMessage(messages.create)}
    </Button>
  );

  return (
    <Stack hasGutter>
      <StackItem>
        <Flex
          alignItems={{ default: "alignItemsFlexStart" }}
          justifyContent={{ default: "justifyContentSpaceBetween" }}
        >
          <FlexItem>
            <Title headingLevel="h2" size="lg">
              {intl.formatMessage(messages.heading)}
            </Title>
            <Content component="p">
              {intl.formatMessage(messages.description)}
            </Content>
            <Content component="p">
              {intl.formatMessage(messages.defaultEventsDescription)}
            </Content>
          </FlexItem>
          <FlexItem>
            <ResourceRefreshButton
              ariaLabel={intl.formatMessage(messages.refresh)}
              isRefreshing={options.isFetching || trusts.isFetching}
              onRefresh={refresh}
            />
          </FlexItem>
        </Flex>
      </StackItem>
      {notice ? (
        <StackItem>
          <Alert
            actionClose={
              <AlertActionCloseButton
                aria-label={intl.formatMessage(messages.closeAlert)}
                onClose={() => {
                  setNotice(undefined);
                }}
              />
            }
            isInline
            isLiveRegion
            title={intl.formatMessage(
              notice.kind === "created"
                ? messages.createSuccess
                : messages.deleteSuccess,
              { trustName: notice.trustName },
            )}
            variant="success"
          >
            {notice.kind === "created"
              ? intl.formatMessage(messages.createSuccessBody)
              : null}
          </Alert>
        </StackItem>
      ) : null}
      {noAccess ? (
        <StackItem>
          <Alert
            isInline
            title={intl.formatMessage(messages.noAccess)}
            variant="info"
          >
            {intl.formatMessage(messages.noAccessBody)}
          </Alert>
        </StackItem>
      ) : null}
      {optionsData && !canManage ? (
        <StackItem>
          <Alert
            id={readOnlyReasonId}
            isInline
            title={intl.formatMessage(messages.readOnly)}
            variant="info"
          />
        </StackItem>
      ) : null}
      {optionsData && !optionsData.brokerAvailable ? (
        <StackItem>
          <Alert
            id={brokerReasonId}
            isInline
            title={intl.formatMessage(messages.brokerUnavailable)}
            variant="info"
          />
        </StackItem>
      ) : null}
      {optionsData && canManage && brokerAvailable && !hasProviders ? (
        <StackItem>
          <Alert
            id={noProvidersReasonId}
            isInline
            title={intl.formatMessage(messages.noProviders)}
            variant="info"
          />
        </StackItem>
      ) : null}
      {loadFailed ? (
        <StackItem>
          <Alert
            actionLinks={
              <Button isInline onClick={refresh} variant="link">
                {intl.formatMessage(commonMessages.retry)}
              </Button>
            }
            isInline
            title={intl.formatMessage(messages.loadError)}
            variant="danger"
          >
            {intl.formatMessage(messages.loadErrorBody)}
          </Alert>
        </StackItem>
      ) : null}
      {!noAccess && !loadFailed && (!page || !optionsData) ? (
        <StackItem>
          <Spinner aria-label={intl.formatMessage(messages.loading)} />
        </StackItem>
      ) : null}
      {!noAccess && page && optionsData ? (
        <StackItem>
          <div ref={tableRegionRef} tabIndex={-1}>
            <ResourceTable
              ariaLabel={intl.formatMessage(messages.tableLabel)}
              columns={columns}
              getRowKey={({ id }) => id}
              hasActiveFilters={false}
              id="gateway-ci-trusts"
              itemCount={page.total}
              labels={{
                actions: intl.formatMessage(commonMessages.actions),
                clearFilters: intl.formatMessage(commonMessages.clearFilters),
                emptyBody: intl.formatMessage(messages.emptyBody),
                emptyTitle: intl.formatMessage(messages.emptyTitle),
                noResultsBody: intl.formatMessage(messages.emptyBody),
                noResultsTitle: intl.formatMessage(messages.emptyTitle),
                resultsCountContext: intl.formatMessage(commonMessages.results),
                searchAriaLabel: intl.formatMessage(messages.tableLabel),
                searchPlaceholder: intl.formatMessage(messages.tableLabel),
              }}
              onStateChange={(next) => {
                setRequest({ page: next.page, size: next.pageSize });
              }}
              pageSizeOptions={ciTrustPageSizes}
              primaryAction={createButton}
              renderRowAction={
                canManage
                  ? (trust) =>
                      trust.repositoryId ? null : (
                        <CiTrustRowActions
                          gatewayId={gatewayId}
                          onDeleted={(deleted) => {
                            setNotice({
                              kind: "deleted",
                              trustName: deleted.name,
                            });
                            tableRegionRef.current?.focus();
                          }}
                          trust={trust}
                        />
                      )
                  : undefined
              }
              rows={page.items}
              showSearch={false}
              state={tableState}
            />
          </div>
        </StackItem>
      ) : null}
      {isCreateOpen && optionsData ? (
        <CiTrustCreateDialog
          gatewayId={gatewayId}
          onClose={() => {
            setIsCreateOpen(false);
            createButtonRef.current?.focus();
          }}
          onCreated={(trust) => {
            setIsCreateOpen(false);
            setNotice({ kind: "created", trustName: trust.name });
            createButtonRef.current?.focus();
          }}
          options={optionsData}
        />
      ) : null}
    </Stack>
  );
}
