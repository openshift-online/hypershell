import { useState } from "react";

/** The state of a Retry action for a query that failed before it had data. */
export interface RetryAction {
  /** Whether a Retry refetch is in flight. */
  isRetrying: boolean;
  /** Starts the refetch and tracks it until it settles. */
  retry: () => void;
}

/**
 * Tracks a Retry refetch of a query that failed before it had data.
 *
 * TanStack Query resets a query that has no data to `pending`, with no error,
 * as soon as a refetch starts. A page that chose its state from the query
 * alone would then replace the failure with the first-load spinner, and the
 * Retry action would unmount. While `isRetrying` is true, the page keeps its
 * recoverable state on screen with Retry disabled, and the state that the
 * settled request selects replaces it (patterns/error-recovery.md,
 * WEB-GLIS-30).
 */
export function useRetry(refetch: () => Promise<unknown>): RetryAction {
  const [isRetrying, setIsRetrying] = useState(false);
  return {
    isRetrying,
    retry: () => {
      setIsRetrying(true);
      // refetch resolves with the settled result, even when it fails.
      void refetch().finally(() => {
        setIsRetrying(false);
      });
    },
  };
}
