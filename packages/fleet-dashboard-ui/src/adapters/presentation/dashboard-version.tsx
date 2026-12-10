// The dashboard's own version, in small muted text to the right of the page
// title (SDLC-VIS-07): the short commit SHA only. Hovering it shows the full SHA
// and the compile time with its time zone. Renders
// nothing until the stamp loads, and nothing if it fails to load: the version
// is a footnote, never an error panel.

import { Tooltip } from "@patternfly/react-core";
import { useIntl } from "react-intl";

import { buildEpochMs, shortVersion } from "../../domain/version";
import { messages } from "../../messages";
import { useVersion } from "../query/hooks";
import styles from "./dashboard-version.module.css";

export function DashboardVersion(): React.ReactElement | null {
  const intl = useIntl();
  const query = useVersion();
  const stamp = query.data?.data;
  if (!stamp) {
    return null;
  }
  const built = buildEpochMs(stamp.buildTime);
  const tooltip = built
    ? intl.formatMessage(messages.versionTooltipBuilt, {
        version: stamp.version,
        buildTime: intl.formatDate(built, {
          dateStyle: "full",
          timeStyle: "long",
        }),
      })
    : intl.formatMessage(messages.versionTooltip, { version: stamp.version });
  return (
    <Tooltip content={tooltip}>
      <span className={styles.version}>{shortVersion(stamp.version)}</span>
    </Tooltip>
  );
}
