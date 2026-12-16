import {
  ResourceRefreshButton,
  ResourceTable,
  type ResourceTableColumn,
  type ResourceTableState,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  AlertActionLink,
  Content,
  EmptyState,
  EmptyStateBody,
  EmptyStateVariant,
  Flex,
  FlexItem,
  Spinner,
  Stack,
  StackItem,
  Title,
} from "@patternfly/react-core";
import { useEffect } from "react";
import { useIntl, type IntlShape } from "react-intl";
import { Link } from "react-router";

import {
  platformServiceAccountPageSizes,
  type PlatformServiceAccount,
  type PlatformServiceAccountGateway,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { lastUrlStatePage } from "../../lib/url-state";
import {
  platformServiceAccountDetailMessages as detailMessages,
  platformServiceAccountGatewaysMessages as messages,
} from "./platform-service-account-detail-messages";
import type { PlatformServiceAccountGatewaysPaging } from "./platform-service-account-url-state";
import { platformServiceAccountListMessages as listMessages } from "./platform-service-accounts-list-messages";
import { platformServiceAccountsMessages as sharedMessages } from "./platform-service-accounts-messages";
import {
  usePlatformServiceAccountGateways,
  usePlatformServiceAccountSoleOwnerGateways,
} from "./use-platform-service-account-detail";

/**
 * Why the Gateways tab paging changed. A page or page-size change adds a
 * history entry; a correction of a page after the last page replaces it
 * (WEB-DATA-05, WEB-PSA-20).
 */
export type PlatformServiceAccountGatewaysPagingChangeReason =
  "page" | "page-correction" | "page-size";

export interface PlatformServiceAccountGatewaysTabProps {
  account: PlatformServiceAccount;
  gatewayHref: (gatewayId: string) => string;
  onPagingChange: (
    next: PlatformServiceAccountGatewaysPaging,
    reason: PlatformServiceAccountGatewaysPagingChangeReason,
  ) => void;
  /** The page and page size from the URL (WEB-PSA-02). */
  paging: PlatformServiceAccountGatewaysPaging;
}

/** The account's role on a gateway, in the access list vocabulary. */
export function platformServiceAccountGatewayRoleLabel(
  intl: IntlShape,
  role: PlatformServiceAccountGateway["role"],
): string {
  switch (role) {
    case "owner":
      return intl.formatMessage(sharedMessages.roleOwner);
    case "admin":
      return intl.formatMessage(sharedMessages.roleAdmin);
    case "user":
      return intl.formatMessage(sharedMessages.roleUser);
  }
}

function ownershipLabel(
  intl: IntlShape,
  gateway: PlatformServiceAccountGateway,
): string {
  if (gateway.soleOwner) {
    return intl.formatMessage(messages.ownershipSole);
  }
  if (gateway.role === "owner") {
    return intl.formatMessage(messages.ownershipShared);
  }
  return intl.formatMessage(messages.ownershipNone);
}

/**
 * The Gateways tab (WEB-PSA-20): one API page of visible gateways, a hidden
 * count, and the sole-owner notice. The API orders the list, so no column is
 * sortable and there is no search. The page and page size come from the URL
 * (WEB-PSA-02).
 */
export function PlatformServiceAccountGatewaysTab({
  account,
  gatewayHref,
  onPagingChange,
  paging,
}: PlatformServiceAccountGatewaysTabProps) {
  const intl = useIntl();
  const gateways = usePlatformServiceAccountGateways(account.id, paging, true);
  const soleOwner = usePlatformServiceAccountSoleOwnerGateways(
    account.id,
    true,
  );
  const isRefreshing =
    (gateways.isFetching && !gateways.isPending) ||
    (soleOwner.isFetching && !soleOwner.isPending);
  // A page after the last page (roles removed before a refresh, or a shared
  // link) moves to the last page instead of showing an empty table body. The
  // correction replaces the history entry (WEB-PSA-20). It waits for a refetch
  // to settle, as the gateway User access and Service accounts tables do.
  const visibleTotal = gateways.data?.total ?? 0;
  const lastPage = lastUrlStatePage(visibleTotal, paging.size);
  const isPastLastPage =
    !gateways.isPlaceholderData &&
    !gateways.isFetching &&
    gateways.data?.items.length === 0 &&
    visibleTotal > 0 &&
    paging.page > lastPage;
  const { size } = paging;
  useEffect(() => {
    if (isPastLastPage) {
      onPagingChange({ page: lastPage, size }, "page-correction");
    }
  }, [isPastLastPage, lastPage, onPagingChange, size]);
  // While the corrected page loads, the earlier empty page is placeholder
  // data; show loading rather than an empty table body.
  const isLoadingBehindEmptyPage =
    gateways.isPlaceholderData &&
    gateways.data.items.length === 0 &&
    visibleTotal > 0;

  const header = (
    <StackItem>
      <Flex
        alignItems={{ default: "alignItemsFlexStart" }}
        flexWrap={{ default: "nowrap" }}
        justifyContent={{ default: "justifyContentSpaceBetween" }}
      >
        <FlexItem>
          <Title headingLevel="h2" size="lg">
            {intl.formatMessage(messages.title)}
          </Title>
          <Content component="p">
            {intl.formatMessage(messages.description)}
          </Content>
        </FlexItem>
        <FlexItem>
          <ResourceRefreshButton
            ariaLabel={intl.formatMessage(messages.refresh)}
            isRefreshing={isRefreshing}
            onRefresh={() =>
              Promise.all([gateways.refetch(), soleOwner.refetch()])
            }
          />
        </FlexItem>
      </Flex>
    </StackItem>
  );

  if (gateways.isPending || isPastLastPage || isLoadingBehindEmptyPage) {
    return (
      <Stack hasGutter>
        {header}
        <StackItem>
          <Spinner aria-label={intl.formatMessage(messages.loading)} />
        </StackItem>
      </Stack>
    );
  }
  if (gateways.isError) {
    return (
      <Stack hasGutter>
        {header}
        <StackItem>
          <Alert
            actionLinks={
              <AlertActionLink onClick={() => void gateways.refetch()}>
                {intl.formatMessage(detailMessages.retry)}
              </AlertActionLink>
            }
            isInline
            title={intl.formatMessage(messages.loadError)}
            variant="danger"
          />
        </StackItem>
      </Stack>
    );
  }

  const page = gateways.data;
  const soleOwnerCount = soleOwner.data
    ? soleOwner.data.total + soleOwner.data.hiddenCount
    : 0;
  // The API returns the gateways in one fixed order and accepts no sort, so
  // no column is sortable (WEB-PSA-20, Approved Departures).
  const columns: ResourceTableColumn<PlatformServiceAccountGateway>[] = [
    {
      id: "gateway",
      label: intl.formatMessage(messages.columnGateway),
      render: (gateway) => (
        <Link to={gatewayHref(gateway.id)}>{gateway.name}</Link>
      ),
      sortable: false,
    },
    {
      id: "role",
      label: intl.formatMessage(messages.columnRole),
      render: (gateway) =>
        platformServiceAccountGatewayRoleLabel(intl, gateway.role),
      sortable: false,
    },
    {
      id: "ownership",
      label: intl.formatMessage(messages.columnOwnership),
      render: (gateway) => ownershipLabel(intl, gateway),
      sortable: false,
    },
  ];
  // No sort column: the table marks no header as sorted.
  const tableState: ResourceTableState = {
    page: paging.page,
    pageSize: paging.size,
    query: "",
    sortColumnId: "",
    sortDirection: "asc",
  };
  const tableLabel = intl.formatMessage(messages.tableLabel, {
    accountName: account.name,
  });

  return (
    <Stack hasGutter>
      {header}
      {soleOwner.isError && soleOwner.data === undefined ? (
        <StackItem>
          <Alert
            actionLinks={
              <AlertActionLink onClick={() => void soleOwner.refetch()}>
                {intl.formatMessage(detailMessages.retry)}
              </AlertActionLink>
            }
            isInline
            title={intl.formatMessage(messages.soleOwnerLoadError, {
              accountName: account.name,
            })}
            variant="warning"
          >
            {intl.formatMessage(messages.soleOwnerLoadErrorBody)}
          </Alert>
        </StackItem>
      ) : null}
      {soleOwnerCount > 0 && soleOwner.data ? (
        <StackItem>
          <Alert
            isInline
            title={intl.formatMessage(messages.soleOwnerTitle, {
              accountName: account.name,
              count: soleOwnerCount,
            })}
            variant="info"
          >
            <p>{intl.formatMessage(messages.soleOwnerBody)}</p>
            {soleOwner.data.hiddenCount > 0 ? (
              <p>
                {intl.formatMessage(messages.soleOwnerHidden, {
                  count: soleOwner.data.hiddenCount,
                })}
              </p>
            ) : null}
          </Alert>
        </StackItem>
      ) : null}
      {page.total > 0 ? (
        <StackItem>
          <ResourceTable
            ariaLabel={tableLabel}
            columns={columns}
            getRowKey={(gateway) => gateway.id}
            hasActiveFilters={false}
            id="platform-service-account-gateways"
            itemCount={page.total}
            labels={{
              actions: intl.formatMessage(listMessages.columnActions),
              clearFilters: intl.formatMessage(listMessages.clearAllFilters),
              emptyBody: intl.formatMessage(messages.emptyBody),
              emptyTitle: intl.formatMessage(messages.emptyTitle),
              noResultsBody: intl.formatMessage(messages.emptyBody),
              noResultsTitle: intl.formatMessage(messages.emptyTitle),
              resultsCountContext: intl.formatMessage(
                listMessages.resultsCountContext,
              ),
              searchAriaLabel: tableLabel,
              searchPlaceholder: tableLabel,
            }}
            onStateChange={(next, reason) => {
              onPagingChange(
                {
                  page: next.page,
                  size:
                    platformServiceAccountPageSizes.find(
                      (option) => option === next.pageSize,
                    ) ?? paging.size,
                },
                reason === "page-size" ? "page-size" : "page",
              );
            }}
            pageSizeOptions={platformServiceAccountPageSizes}
            rows={page.items}
            showSearch={false}
            state={tableState}
          />
        </StackItem>
      ) : null}
      {page.hiddenCount > 0 ? (
        <StackItem>
          <Content component="p">
            {intl.formatMessage(
              page.total > 0 ? messages.hiddenCount : messages.hiddenOnly,
              { count: page.hiddenCount },
            )}
          </Content>
        </StackItem>
      ) : null}
      {page.total === 0 && page.hiddenCount === 0 ? (
        <StackItem>
          <EmptyState
            headingLevel="h3"
            titleText={intl.formatMessage(messages.emptyTitle)}
            variant={EmptyStateVariant.sm}
          >
            <EmptyStateBody>
              {intl.formatMessage(messages.emptyBody)}
            </EmptyStateBody>
          </EmptyState>
        </StackItem>
      ) : null}
    </Stack>
  );
}
