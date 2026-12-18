import { Spinner } from "@patternfly/react-core";

import styles from "./workspace-list.module.css";

/**
 * A workspace that HyperShell is still adding the row's subject to. The list
 * shows it first, once, with an inline spinner (`inline-status` pattern).
 */
export interface PendingWorkspace {
  name: string;
  /** The spinner's accessible name, which names the subject. */
  spinnerLabel: string;
}

interface WorkspaceListProps {
  emptyLabel: string;
  pendingWorkspace?: PendingWorkspace;
  workspaces: readonly string[];
}

export function WorkspaceList({
  emptyLabel,
  pendingWorkspace,
  workspaces,
}: WorkspaceListProps) {
  const others = workspaces.filter(
    (workspace) => workspace !== pendingWorkspace?.name,
  );
  if (!pendingWorkspace && others.length === 0) {
    return <>{emptyLabel}</>;
  }

  return (
    <ul className={styles.workspaceList}>
      {pendingWorkspace ? (
        <li key={pendingWorkspace.name}>
          {pendingWorkspace.name}
          <Spinner
            aria-label={pendingWorkspace.spinnerLabel}
            className={styles.pendingSpinner}
            isInline
          />
        </li>
      ) : null}
      {others
        .sort((workspace, nextWorkspace) =>
          workspace.localeCompare(nextWorkspace),
        )
        .map((workspace) => (
          <li key={workspace}>{workspace}</li>
        ))}
    </ul>
  );
}
