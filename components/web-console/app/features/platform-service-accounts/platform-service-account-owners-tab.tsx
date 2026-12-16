import {
  ResourceRefreshButton,
  ResourceTable,
  type ResourceTableColumn,
  type ResourceTableState,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  AlertActionLink,
  Button,
  Content,
  Dropdown,
  DropdownItem,
  DropdownList,
  Flex,
  FlexItem,
  HelperText,
  HelperTextItem,
  MenuToggle,
  Spinner,
  Stack,
  StackItem,
  Title,
} from "@patternfly/react-core";
import { EllipsisVIcon } from "@patternfly/react-icons";
import { useId, useState } from "react";
import { useIntl } from "react-intl";

import {
  isRepositoryManagedPlatformServiceAccount,
  platformServiceAccountOwnerLimit,
  type PlatformServiceAccount,
  type PlatformServiceAccountOwner,
} from "../../application/platform-service-accounts/platform-service-account-types";
import {
  AddPlatformServiceAccountOwnerDialog,
  platformServiceAccountPersonName,
  RemovePlatformServiceAccountOwnerDialog,
} from "./platform-service-account-owner-dialogs";
import { platformServiceAccountOwnerMessages as messages } from "./platform-service-account-owner-messages";
import { PlatformServiceAccountSourceFile } from "./platform-service-account-source-file";
import { platformServiceAccountListMessages as listMessages } from "./platform-service-accounts-list-messages";
import { platformServiceAccountsMessages as sharedMessages } from "./platform-service-accounts-messages";
import { usePlatformServiceAccountOwners } from "./use-platform-service-account-detail";

type OwnerSortField = "added" | "name" | "userId";

const sortFields: readonly OwnerSortField[] = ["name", "userId", "added"];

/** One page, with hidden pagination, holds every owner (WEB-PSA-18). */
const ownerPageSizes: readonly number[] = [platformServiceAccountOwnerLimit];

function compareOwners(
  left: PlatformServiceAccountOwner,
  right: PlatformServiceAccountOwner,
  field: OwnerSortField,
): number {
  switch (field) {
    case "added":
      return Date.parse(left.createdAt) - Date.parse(right.createdAt);
    case "userId":
      return left.username.localeCompare(right.username);
    case "name":
      return platformServiceAccountPersonName(left).localeCompare(
        platformServiceAccountPersonName(right),
      );
  }
}

function hasValidAddedTime(owner: PlatformServiceAccountOwner): boolean {
  return !Number.isNaN(Date.parse(owner.createdAt));
}

/**
 * Sorts the bounded owners list in the browser (WEB-PSA-18). An owner with an
 * unreadable added time sorts last in both directions, and equal values fall
 * back to the user ID so the order is stable.
 */
export function sortPlatformServiceAccountOwners(
  owners: readonly PlatformServiceAccountOwner[],
  field: OwnerSortField,
  direction: "asc" | "desc",
): PlatformServiceAccountOwner[] {
  const sign = direction === "asc" ? 1 : -1;
  return [...owners].sort((left, right) => {
    if (field === "added") {
      const leftValid = hasValidAddedTime(left);
      const rightValid = hasValidAddedTime(right);
      if (leftValid !== rightValid) {
        return leftValid ? -1 : 1;
      }
      if (!leftValid) {
        return left.username.localeCompare(right.username);
      }
    }
    return (
      sign * compareOwners(left, right, field) ||
      left.username.localeCompare(right.username)
    );
  });
}

function OwnerRowActions({
  isLastOwner,
  isRepositoryManaged,
  onRemove,
  owner,
}: {
  isLastOwner: boolean;
  /** Owners come from the repository declaration (WEB-PSA-25). */
  isRepositoryManaged: boolean;
  onRemove: () => void;
  owner: PlatformServiceAccountOwner;
}) {
  const intl = useIntl();
  const [isOpen, setIsOpen] = useState(false);
  return (
    <Dropdown
      isOpen={isOpen}
      onOpenChange={setIsOpen}
      onSelect={() => {
        setIsOpen(false);
      }}
      popperProps={{ position: "right" }}
      shouldFocusToggleOnSelect
      toggle={(toggleRef) => (
        <MenuToggle
          aria-label={intl.formatMessage(messages.rowActions, {
            ownerName: platformServiceAccountPersonName(owner),
          })}
          isExpanded={isOpen}
          onClick={() => {
            setIsOpen((open) => !open);
          }}
          ref={toggleRef}
          variant="plain"
        >
          <EllipsisVIcon aria-hidden />
        </MenuToggle>
      )}
    >
      <DropdownList>
        <DropdownItem
          description={
            isRepositoryManaged
              ? intl.formatMessage(sharedMessages.repositoryOwnersReason)
              : isLastOwner
                ? intl.formatMessage(messages.lastOwnerReason)
                : undefined
          }
          isAriaDisabled={isLastOwner || isRepositoryManaged}
          onClick={onRemove}
        >
          {intl.formatMessage(messages.removeOwner)}
        </DropdownItem>
      </DropdownList>
    </Dropdown>
  );
}

/** The Owners tab (WEB-PSA-18): bounded list, no paging, browser sort. */
export function PlatformServiceAccountOwnersTab({
  account,
  collectionHref,
  currentUser,
}: {
  account: PlatformServiceAccount;
  collectionHref: string;
  currentUser: { isPlatformAdmin: boolean; username?: string };
}) {
  const intl = useIntl();
  const limitReasonId = useId();
  const repositoryManaged = isRepositoryManagedPlatformServiceAccount(account);
  const owners = usePlatformServiceAccountOwners(account.id, true);
  const [sortField, setSortField] = useState<OwnerSortField>("name");
  const [sortDirection, setSortDirection] = useState<"asc" | "desc">("asc");
  const [isAddOpen, setIsAddOpen] = useState(false);
  const [removing, setRemoving] = useState<PlatformServiceAccountOwner>();

  const description = intl.formatMessage(
    repositoryManaged ? messages.repositoryDescription : messages.description,
  );

  const isOwn = (owner: PlatformServiceAccountOwner) =>
    currentUser.username !== undefined &&
    owner.username === currentUser.username;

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
          <Content component="p">{description}</Content>
          {repositoryManaged ? (
            <PlatformServiceAccountSourceFile account={account} />
          ) : null}
        </FlexItem>
        <FlexItem>
          <ResourceRefreshButton
            ariaLabel={intl.formatMessage(messages.refresh)}
            isRefreshing={owners.isFetching && !owners.isPending}
            onRefresh={() => owners.refetch()}
          />
        </FlexItem>
      </Flex>
    </StackItem>
  );

  if (owners.isPending) {
    return (
      <Stack hasGutter>
        {header}
        <StackItem>
          <Spinner aria-label={intl.formatMessage(messages.loading)} />
        </StackItem>
      </Stack>
    );
  }
  if (owners.isError) {
    return (
      <Stack hasGutter>
        {header}
        <StackItem>
          <Alert
            actionLinks={
              <AlertActionLink onClick={() => void owners.refetch()}>
                {intl.formatMessage(messages.retry)}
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

  const rows = sortPlatformServiceAccountOwners(
    owners.data,
    sortField,
    sortDirection,
  );
  // The repository declaration owns the owners of a repository-managed
  // account, so it has no last owner alert (WEB-PSA-18).
  const hasOneOwner = owners.data.length === 1 && !repositoryManaged;
  const onlyOwner = hasOneOwner ? owners.data[0] : undefined;
  const atLimit = owners.data.length >= platformServiceAccountOwnerLimit;
  // A repository-managed account takes its owners from the repository
  // declaration, so Add owner is disabled with that reason (WEB-PSA-25).
  const addDisabled = repositoryManaged || atLimit;
  const addOwnerAction = (
    <Flex
      alignItems={{ default: "alignItemsCenter" }}
      gap={{ default: "gapMd" }}
    >
      <FlexItem>
        <Button
          aria-describedby={addDisabled ? limitReasonId : undefined}
          isAriaDisabled={addDisabled}
          onClick={() => {
            setIsAddOpen(true);
          }}
          variant="primary"
        >
          {intl.formatMessage(messages.addOwner)}
        </Button>
      </FlexItem>
      {addDisabled ? (
        <FlexItem>
          <HelperText id={limitReasonId}>
            <HelperTextItem>
              {repositoryManaged
                ? intl.formatMessage(sharedMessages.repositoryOwnersReason)
                : intl.formatMessage(messages.ownerLimitReason, {
                    limit: platformServiceAccountOwnerLimit,
                  })}
            </HelperTextItem>
          </HelperText>
        </FlexItem>
      ) : null}
    </Flex>
  );
  // The owners list is bounded, so it is sorted in the browser by every data
  // column, and the sort stays in local state, not in the URL (WEB-PSA-18).
  const columns: ResourceTableColumn<PlatformServiceAccountOwner>[] = [
    {
      id: "name",
      label: intl.formatMessage(messages.columnName),
      render: (owner) => {
        const name = platformServiceAccountPersonName(owner);
        return isOwn(owner)
          ? intl.formatMessage(messages.ownMarker, { ownerName: name })
          : name;
      },
    },
    {
      id: "userId",
      label: intl.formatMessage(messages.columnUserId),
      render: (owner) => owner.username,
    },
    {
      id: "added",
      label: intl.formatMessage(messages.columnAdded),
      render: (owner) =>
        Number.isNaN(Date.parse(owner.createdAt))
          ? null
          : intl.formatDate(owner.createdAt, { dateStyle: "medium" }),
    },
  ];
  const tableState: ResourceTableState = {
    page: 1,
    pageSize: platformServiceAccountOwnerLimit,
    query: "",
    sortColumnId: sortField,
    sortDirection,
  };

  return (
    <Stack hasGutter>
      {header}
      {onlyOwner ? (
        <StackItem>
          <Alert
            isInline
            title={intl.formatMessage(messages.lastOwnerAlertTitle, {
              ownerName: platformServiceAccountPersonName(onlyOwner),
            })}
            variant="info"
          >
            {intl.formatMessage(messages.lastOwnerAlertBody)}
          </Alert>
        </StackItem>
      ) : null}
      <StackItem>
        <ResourceTable
          ariaLabel={intl.formatMessage(messages.tableLabel, {
            accountName: account.name,
          })}
          columns={columns}
          getRowKey={(owner) => owner.userId}
          hasActiveFilters={false}
          id="platform-service-account-owners"
          itemCount={rows.length}
          labels={{
            actions: intl.formatMessage(messages.columnActions),
            clearFilters: intl.formatMessage(listMessages.clearAllFilters),
            emptyBody: description,
            emptyTitle: intl.formatMessage(messages.title),
            noResultsBody: description,
            noResultsTitle: intl.formatMessage(messages.title),
            resultsCountContext: intl.formatMessage(
              listMessages.resultsCountContext,
            ),
            searchAriaLabel: intl.formatMessage(messages.title),
            searchPlaceholder: intl.formatMessage(messages.title),
          }}
          onStateChange={(next, reason) => {
            if (reason !== "sort") {
              return;
            }
            const field = sortFields.find(
              (candidate) => candidate === next.sortColumnId,
            );
            if (field !== undefined) {
              setSortField(field);
              setSortDirection(next.sortDirection);
            }
          }}
          pageSizeOptions={ownerPageSizes}
          primaryAction={addOwnerAction}
          renderRowAction={(owner) => (
            <OwnerRowActions
              isLastOwner={owners.data.length <= 1}
              isRepositoryManaged={repositoryManaged}
              onRemove={() => {
                setRemoving(owner);
              }}
              owner={owner}
            />
          )}
          rows={rows}
          showPagination={false}
          showSearch={false}
          state={tableState}
        />
      </StackItem>
      {isAddOpen ? (
        <AddPlatformServiceAccountOwnerDialog
          account={account}
          onClose={() => {
            setIsAddOpen(false);
          }}
        />
      ) : null}
      {removing ? (
        <RemovePlatformServiceAccountOwnerDialog
          account={account}
          collectionHref={collectionHref}
          isPlatformAdmin={currentUser.isPlatformAdmin}
          isSelf={isOwn(removing)}
          onClose={() => {
            setRemoving(undefined);
          }}
          owner={removing}
        />
      ) : null}
    </Stack>
  );
}
