import { Flex, FlexItem, Label } from "@patternfly/react-core";
import type { ReactNode } from "react";
import { useIntl } from "react-intl";

import { messages } from "../messages";

/**
 * A name followed by the compact "Service account" label that marks a platform
 * service account (WEB-ACC-02, WEB-GLIS-02). The label is text, so screen
 * readers announce it together with the name.
 */
export function ServiceAccountName({ children }: { children: ReactNode }) {
  const intl = useIntl();
  return (
    <Flex
      alignItems={{ default: "alignItemsCenter" }}
      display={{ default: "inlineFlex" }}
      flexWrap={{ default: "wrap" }}
      spaceItems={{ default: "spaceItemsSm" }}
    >
      <FlexItem>{children}</FlexItem>
      <FlexItem>
        <Label isCompact>
          {intl.formatMessage(messages.serviceAccountMarker)}
        </Label>
      </FlexItem>
    </Flex>
  );
}

/**
 * The "Created by" value of a gateway: the creator name, with the service
 * account marker only when `createdByServiceAccountId` is present (never from
 * the shape of the name), or the not-available fallback (WEB-GLIS-02,
 * WEB-GLIS-09).
 */
export function GatewayCreatedBy({
  createdBy,
  createdByServiceAccountId,
}: {
  createdBy?: string;
  createdByServiceAccountId?: string;
}) {
  const intl = useIntl();
  const name = createdBy?.trim();
  if (!name) {
    return <>{intl.formatMessage(messages.notAvailable)}</>;
  }
  return createdByServiceAccountId ? (
    <ServiceAccountName>{name}</ServiceAccountName>
  ) : (
    <>{name}</>
  );
}
