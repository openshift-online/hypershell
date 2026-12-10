import { ResourceRefreshButton } from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  AlertActionLink,
  Content,
  EmptyState,
  EmptyStateBody,
  EmptyStateVariant,
  Flex,
  FlexItem,
  Pagination,
  Spinner,
  Stack,
  StackItem,
  Title,
} from "@patternfly/react-core";
import { Table, Tbody, Td, Th, Thead, Tr } from "@patternfly/react-table";
import { useState } from "react";
import { useIntl, type IntlShape } from "react-intl";
import { Link } from "react-router";

import {
  platformServiceAccountPageSizes,
  type PlatformServiceAccount,
  type PlatformServiceAccountGateway,
  type PlatformServiceAccountGatewayListRequest,
} from "../../application/platform-service-accounts/platform-service-account-types";
import {
  platformServiceAccountDetailMessages as detailMessages,
  platformServiceAccountGatewaysMessages as messages,
} from "./platform-service-account-detail-messages";
import { platformServiceAccountsMessages as sharedMessages } from "./platform-service-accounts-messages";
import {
  usePlatformServiceAccountGateways,
  usePlatformServiceAccountSoleOwnerGateways,
} from "./use-platform-service-account-detail";

/** Default page size of the Gateways tab (WEB-PSA-20). */
export const platformServiceAccountGatewaysDefaultPageSize = 20;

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
 * sortable and there is no search.
 */
export function PlatformServiceAccountGatewaysTab({
  account,
  gatewayHref,
}: {
  account: PlatformServiceAccount;
  gatewayHref: (gatewayId: string) => string;
}) {
  const intl = useIntl();
  const [request, setRequest] =
    useState<PlatformServiceAccountGatewayListRequest>({
      page: 1,
      size: platformServiceAccountGatewaysDefaultPageSize,
    });
  const gateways = usePlatformServiceAccountGateways(account.id, request, true);
  const soleOwner = usePlatformServiceAccountSoleOwnerGateways(
    account.id,
    true,
  );
  const isRefreshing =
    (gateways.isFetching && !gateways.isPending) ||
    (soleOwner.isFetching && !soleOwner.isPending);
  // A page after the last page (roles removed before a refresh) moves to the
  // last page instead of showing an empty table body (WEB-PSA-20).
  const visibleTotal = gateways.data?.total ?? 0;
  const lastPage = Math.max(1, Math.ceil(visibleTotal / request.size));
  const isPastLastPage =
    !gateways.isPlaceholderData &&
    gateways.data?.items.length === 0 &&
    visibleTotal > 0 &&
    request.page > lastPage;
  if (isPastLastPage) {
    // Adjusting state while rendering: the next render requests the last
    // page, and the condition no longer holds.
    setRequest({ ...request, page: lastPage });
  }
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
  const perPageOptions = platformServiceAccountPageSizes.map((value) => ({
    title: String(value),
    value,
  }));
  const pagination = (position: "bottom" | "top") => (
    <Pagination
      isCompact={position === "top"}
      itemCount={page.total}
      onPerPageSelect={(_event, size) => {
        setRequest({ page: 1, size });
      }}
      onSetPage={(_event, nextPage) => {
        setRequest((current) => ({ ...current, page: nextPage }));
      }}
      page={request.page}
      perPage={request.size}
      perPageOptions={perPageOptions}
      titles={{
        paginationAriaLabel: intl.formatMessage(
          position === "top"
            ? messages.paginationTop
            : messages.paginationBottom,
        ),
      }}
      variant={position}
      widgetId={`platform-service-account-gateways-${position}`}
    />
  );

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
          {pagination("top")}
          <Table
            aria-label={intl.formatMessage(messages.tableLabel, {
              accountName: account.name,
            })}
            variant="compact"
          >
            <Thead>
              <Tr>
                <Th>{intl.formatMessage(messages.columnGateway)}</Th>
                <Th>{intl.formatMessage(messages.columnRole)}</Th>
                <Th>{intl.formatMessage(messages.columnOwnership)}</Th>
              </Tr>
            </Thead>
            <Tbody>
              {page.items.map((gateway) => (
                <Tr key={gateway.id}>
                  <Td dataLabel={intl.formatMessage(messages.columnGateway)}>
                    <Link to={gatewayHref(gateway.id)}>{gateway.name}</Link>
                  </Td>
                  <Td dataLabel={intl.formatMessage(messages.columnRole)}>
                    {platformServiceAccountGatewayRoleLabel(intl, gateway.role)}
                  </Td>
                  <Td dataLabel={intl.formatMessage(messages.columnOwnership)}>
                    {ownershipLabel(intl, gateway)}
                  </Td>
                </Tr>
              ))}
            </Tbody>
          </Table>
          {pagination("bottom")}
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
