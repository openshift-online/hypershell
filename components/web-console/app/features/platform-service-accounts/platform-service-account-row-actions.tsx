import {
  Divider,
  Dropdown,
  DropdownItem,
  DropdownList,
  MenuToggle,
} from "@patternfly/react-core";
import { EllipsisVIcon } from "@patternfly/react-icons";
import { useState } from "react";
import { useIntl } from "react-intl";
import { useNavigate } from "react-router";

import type { PlatformServiceAccount } from "../../application/platform-service-accounts/platform-service-account-types";
import { platformServiceAccountActionAvailability } from "./platform-service-account-actions";
import type { PlatformServiceAccountDialogRequest } from "./platform-service-account-dialogs";
import { platformServiceAccountListMessages as messages } from "./platform-service-accounts-list-messages";

/** Row action menu with the actions of WEB-PSA-08, Delete last. */
export function PlatformServiceAccountRowActions({
  account,
  detailHref,
  onEnable,
  onRequest,
}: {
  account: PlatformServiceAccount;
  detailHref: (id: string) => string;
  onEnable: (account: PlatformServiceAccount) => void;
  onRequest: (request: PlatformServiceAccountDialogRequest) => void;
}) {
  const intl = useIntl();
  const navigate = useNavigate();
  const [isOpen, setIsOpen] = useState(false);
  const availability = platformServiceAccountActionAvailability(account);
  const unavailableReason = intl.formatMessage(
    account.status === "provisioning"
      ? messages.availableAfterProvisioning
      : messages.unavailableInStatus,
  );
  const reasonUnless = (available: boolean) =>
    available ? undefined : unavailableReason;
  const toggleDescription = !availability.canToggle
    ? unavailableReason
    : availability.enableCancelsPendingDisable
      ? intl.formatMessage(messages.enableCancelsPendingDisable)
      : undefined;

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
            name: account.name,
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
          description={reasonUnless(availability.canEdit)}
          isAriaDisabled={!availability.canEdit}
          onClick={() => {
            onRequest({ account, kind: "edit" });
          }}
        >
          {intl.formatMessage(messages.actionEdit)}
        </DropdownItem>
        <DropdownItem
          onClick={() => {
            void navigate(`${detailHref(account.id)}?tab=owners`);
          }}
        >
          {intl.formatMessage(messages.actionManageOwners)}
        </DropdownItem>
        <DropdownItem
          description={reasonUnless(availability.canRegenerate)}
          isAriaDisabled={!availability.canRegenerate}
          onClick={() => {
            onRequest({ account, kind: "regenerate" });
          }}
        >
          {intl.formatMessage(messages.actionRegenerate)}
        </DropdownItem>
        <DropdownItem
          description={toggleDescription}
          isAriaDisabled={!availability.canToggle}
          onClick={() => {
            if (availability.toggleAction === "enable") {
              onEnable(account);
            } else {
              onRequest({ account, kind: "disable" });
            }
          }}
        >
          {intl.formatMessage(
            availability.toggleAction === "enable"
              ? messages.actionEnable
              : messages.actionDisable,
          )}
        </DropdownItem>
        <Divider component="li" />
        <DropdownItem
          description={reasonUnless(availability.canDelete)}
          isAriaDisabled={!availability.canDelete}
          isDanger
          onClick={() => {
            onRequest({ account, kind: "delete" });
          }}
        >
          {intl.formatMessage(messages.actionDelete)}
        </DropdownItem>
      </DropdownList>
    </Dropdown>
  );
}
