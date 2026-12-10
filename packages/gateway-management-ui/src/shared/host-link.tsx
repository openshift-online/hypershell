import { Button } from "@patternfly/react-core";
import type { ReactNode } from "react";

import { useGatewayLink, useGatewayUi } from "../gateway-ui-provider";

function InlineLink({ children, href }: { children: ReactNode; href: string }) {
  const link = useGatewayLink(href);
  return (
    <Button component="a" isInline variant="link" {...link}>
      {children}
    </Button>
  );
}

/** Links to the host's platform service accounts area (WEB-PSA-02), or plain
 * text when the host supplies no route for it. */
export function PlatformServiceAccountsLink({
  children,
}: {
  children: ReactNode;
}) {
  const { navigation } = useGatewayUi();
  return navigation.platformServiceAccountsHref ? (
    <InlineLink href={navigation.platformServiceAccountsHref}>
      {children}
    </InlineLink>
  ) : (
    <>{children}</>
  );
}

/** Links to one platform service account's page (WEB-PSA-02) when the caller
 * may open it, otherwise plain text, so the console never links to a page that
 * would answer "not found" (WEB-ACC-02). */
export function PlatformServiceAccountLink({
  canView,
  children,
  serviceAccountId,
}: {
  canView: boolean;
  children: ReactNode;
  serviceAccountId: string;
}) {
  const { navigation } = useGatewayUi();
  return canView && navigation.platformServiceAccountDetailHref ? (
    <InlineLink
      href={navigation.platformServiceAccountDetailHref(serviceAccountId)}
    >
      {children}
    </InlineLink>
  ) : (
    <>{children}</>
  );
}
