import {
  createContext,
  type MouseEvent,
  type PropsWithChildren,
  useContext,
} from "react";

import type { GatewayOperations } from "./application/gateway-types";

export interface GatewayNavigationOptions {
  replace?: boolean;
  state?: unknown;
}

export interface GatewayUiNavigation {
  collectionHref: string;
  createHref: string;
  detailHref: (gatewayId: string) => string;
  navigate: (
    href: string,
    options?: GatewayNavigationOptions,
  ) => Promise<void> | void;
  /** The host's platform service accounts area (WEB-PSA-02). When absent,
   * references to it render as plain text. */
  platformServiceAccountDetailHref?: (serviceAccountId: string) => string;
  platformServiceAccountsHref?: string;
}

/** The signed-in user, supplied by the host so the package can recognize a
 * caller acting on their own access row. Optional: when absent (e.g. no-auth
 * mode) self-recognition is simply skipped. */
export interface GatewayUiCurrentUser {
  /** OIDC subject, used to match the caller's own policy audit findings. */
  subject?: string;
  username?: string;
  isPlatformAdmin?: boolean;
}

export interface GatewayUiServices {
  currentUser?: GatewayUiCurrentUser;
  gateways: GatewayOperations;
  navigation: GatewayUiNavigation;
}

const GatewayUiContext = createContext<GatewayUiServices | undefined>(
  undefined,
);

export function GatewayUiProvider({
  children,
  currentUser,
  gateways,
  navigation,
}: PropsWithChildren<GatewayUiServices>) {
  return (
    <GatewayUiContext.Provider value={{ currentUser, gateways, navigation }}>
      {children}
    </GatewayUiContext.Provider>
  );
}

export function useGatewayUi(): GatewayUiServices {
  const services = useContext(GatewayUiContext);
  if (!services) {
    throw new Error("Gateway UI must be rendered within GatewayUiProvider");
  }

  return services;
}

export function useGatewayLink(href: string) {
  const { navigation } = useGatewayUi();

  return {
    href,
    onClick: (event: MouseEvent<HTMLElement>) => {
      if (
        event.defaultPrevented ||
        event.button !== 0 ||
        event.metaKey ||
        event.ctrlKey ||
        event.shiftKey ||
        event.altKey
      ) {
        return;
      }

      event.preventDefault();
      void navigation.navigate(href);
    },
  };
}
