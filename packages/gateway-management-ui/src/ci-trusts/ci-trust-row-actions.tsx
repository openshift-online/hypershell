import {
  Alert,
  Button,
  Dropdown,
  DropdownItem,
  DropdownList,
  MenuToggle,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  ModalVariant,
} from "@patternfly/react-core";
import { EllipsisVIcon } from "@patternfly/react-icons";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useId, useState } from "react";
import { useIntl } from "react-intl";

import { ciTrustRefusal } from "../application/ci-trust-rules";
import type { CiTrustRecord } from "../application/ci-trust-types";
import { useGatewayUi } from "../gateway-ui-provider";
import { messages as commonMessages } from "../messages";
import { ciTrustListQueryRoot, ciTrustOptionsQueryKey } from "./ci-trust-data";
import { ciTrustMessages as messages } from "./ci-trust-messages";

/**
 * The destructive confirmation of WEB-CIT-10. Success and 404 close the modal
 * and refetch the list; 403 keeps it open and refetches the options; another
 * failure keeps it open with the confirming action available again.
 */
function CiTrustDeleteDialog({
  gatewayId,
  onClose,
  onDeleted,
  trust,
}: {
  gatewayId: string;
  onClose: () => void;
  onDeleted: (trust: CiTrustRecord) => void;
  trust: CiTrustRecord;
}) {
  const intl = useIntl();
  const { gateways } = useGatewayUi();
  const queryClient = useQueryClient();
  const descriptionId = useId();
  const titleId = useId();
  const [failure, setFailure] = useState<"denied" | "failed">();
  const refetchList = () =>
    queryClient.invalidateQueries({
      queryKey: ciTrustListQueryRoot(gatewayId),
    });
  const mutation = useMutation({
    mutationFn: async () => {
      if (!gateways.deleteCiTrust) {
        throw new Error("CI trusts are unavailable");
      }
      await gateways.deleteCiTrust(trust.id);
    },
    onError: async (error) => {
      const refusal = ciTrustRefusal(error);
      if (refusal.kind === "not-found") {
        // The trust is already gone: treat it as deleted.
        onClose();
        await refetchList();
        return;
      }
      if (refusal.kind === "denied") {
        setFailure("denied");
        await queryClient.invalidateQueries({
          queryKey: ciTrustOptionsQueryKey(gatewayId),
        });
        return;
      }
      setFailure("failed");
    },
    onSuccess: async () => {
      onDeleted(trust);
      await refetchList();
    },
    retry: false,
  });
  const isBusy = mutation.isPending;

  return (
    <Modal
      aria-describedby={descriptionId}
      aria-labelledby={titleId}
      isOpen
      onClose={isBusy ? undefined : onClose}
      variant={ModalVariant.small}
    >
      <ModalHeader
        labelId={titleId}
        title={intl.formatMessage(messages.deleteTitle, {
          trustName: trust.name,
        })}
        titleIconVariant="warning"
      />
      <ModalBody>
        <p id={descriptionId}>{intl.formatMessage(messages.deleteBody)}</p>
        {failure ? (
          <Alert
            isInline
            title={intl.formatMessage(
              failure === "denied"
                ? messages.deleteDenied
                : messages.deleteFailed,
            )}
            variant="danger"
          />
        ) : null}
      </ModalBody>
      <ModalFooter>
        <Button
          isDisabled={isBusy || failure === "denied"}
          isLoading={isBusy}
          onClick={() => {
            setFailure(undefined);
            mutation.mutate();
          }}
          spinnerAriaValueText={intl.formatMessage(messages.deleting)}
          variant="danger"
        >
          {intl.formatMessage(messages.deleteConfirm)}
        </Button>
        <Button isDisabled={isBusy} onClick={onClose} variant="link">
          {intl.formatMessage(commonMessages.cancel)}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

/** The actions menu of a directly created CI trust (WEB-CIT-10). */
export function CiTrustRowActions({
  gatewayId,
  onDeleted,
  trust,
}: {
  gatewayId: string;
  onDeleted: (trust: CiTrustRecord) => void;
  trust: CiTrustRecord;
}) {
  const intl = useIntl();
  const [isMenuOpen, setIsMenuOpen] = useState(false);
  const [isDeleteOpen, setIsDeleteOpen] = useState(false);
  return (
    <>
      <Dropdown
        isOpen={isMenuOpen}
        onOpenChange={setIsMenuOpen}
        onSelect={() => {
          setIsMenuOpen(false);
        }}
        popperProps={{ position: "right" }}
        shouldFocusToggleOnSelect
        toggle={(toggleRef) => (
          <MenuToggle
            aria-label={intl.formatMessage(messages.rowActions, {
              trustName: trust.name,
            })}
            isExpanded={isMenuOpen}
            onClick={() => {
              setIsMenuOpen((open) => !open);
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
            isDanger
            onClick={() => {
              setIsDeleteOpen(true);
            }}
          >
            {intl.formatMessage(messages.delete)}
          </DropdownItem>
        </DropdownList>
      </Dropdown>
      {isDeleteOpen ? (
        <CiTrustDeleteDialog
          gatewayId={gatewayId}
          onClose={() => {
            setIsDeleteOpen(false);
          }}
          onDeleted={(deleted) => {
            setIsDeleteOpen(false);
            onDeleted(deleted);
          }}
          trust={trust}
        />
      ) : null}
    </>
  );
}
