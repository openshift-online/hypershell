import { useQuery } from "@tanstack/react-query";

import { sessionGateway } from "../../composition/session-composition";
import type { BrowserSession } from "../../adapters/session/session-adapter";

export const sessionQueryKey = ["session"] as const;

const sessionStaleTimeMs = 300_000;

/**
 * Reads the BFF browser session resource. Identity is stable for a session, so
 * it is cached generously; re-authentication on expiry is handled by the API
 * transport, not by polling this resource. While the BFF session store is
 * unavailable (SEC-OIDC-16), the result is never fresh and is re-read after the
 * server's `Retry-After` delay so the console recovers on its own.
 */
export function useSession() {
  return useQuery<BrowserSession>({
    queryFn: ({ signal }) => sessionGateway.getSession(signal),
    queryKey: sessionQueryKey,
    refetchInterval: (query) => {
      const unavailable = query.state.data?.unavailable;
      return unavailable ? unavailable.retryAfterSeconds * 1000 : false;
    },
    staleTime: (query) =>
      query.state.data?.unavailable ? 0 : sessionStaleTimeMs,
  });
}
