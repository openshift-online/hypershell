import { useEffect, useState } from "react";

const MINUTE_MS = 60000;

/**
 * WEB-OPS-10: whole minutes since the last successful refresh, for the shared
 * update label. The clock is read in an effect, not during render, and ticks
 * once a minute. Returns undefined before the first successful load.
 */
export function useUpdatedMinutesAgo(
  lastSuccessfulRefresh: Date | undefined,
): number | undefined {
  const [currentTime, setCurrentTime] = useState(0);

  useEffect(() => {
    const updateCurrentTime = () => {
      setCurrentTime(Date.now());
    };
    const timeoutId = window.setTimeout(updateCurrentTime, 0);
    const intervalId = window.setInterval(updateCurrentTime, MINUTE_MS);
    return () => {
      window.clearTimeout(timeoutId);
      window.clearInterval(intervalId);
    };
  }, []);

  if (lastSuccessfulRefresh === undefined || currentTime === 0) {
    return undefined;
  }

  return Math.max(
    0,
    Math.floor((currentTime - lastSuccessfulRefresh.getTime()) / MINUTE_MS),
  );
}
