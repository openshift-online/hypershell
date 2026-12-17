// The dashboard's own build stamp (SDLC-VIS-07): the source commit SHA and the
// build time, both "unknown" in a local build without a stamp.

export interface BuildVersion {
  readonly version: string;
  readonly buildTime: string;
}

export const UNKNOWN_VERSION: BuildVersion = {
  version: "unknown",
  buildTime: "unknown",
};

const COMMIT_SHA = /^[0-9a-f]{8,40}$/i;

/** The compile time in epoch milliseconds, or null when the build has no valid stamp. */
export function buildEpochMs(buildTime: string): number | null {
  if (buildTime === UNKNOWN_VERSION.buildTime) {
    return null;
  }
  const ms = Date.parse(buildTime);
  return Number.isNaN(ms) ? null : ms;
}

/** The short form shown in the masthead: 7 characters of a commit SHA, else the value as is. */
export function shortVersion(version: string): string {
  return COMMIT_SHA.test(version) ? version.slice(0, 7) : version;
}
