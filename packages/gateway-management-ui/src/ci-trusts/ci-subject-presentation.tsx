import { List, ListItem } from "@patternfly/react-core";
import {
  defineMessages,
  type IntlShape,
  type MessageDescriptor,
  useIntl,
} from "react-intl";

import {
  ciSubjectKeys,
  type CiSubjectEntry,
  type CiSubjectKey,
} from "../application/ci-trust-types";

/** Copy of the shared subject presentation (WEB-CIT-03, WEB-PSA-25). */
export const ciSubjectMessages = defineMessages({
  repository: {
    id: "app.ciSubject.repository",
    defaultMessage: "Repository",
    description: "Claim label of the CI subject key repository.",
  },
  projectPath: {
    id: "app.ciSubject.projectPath",
    defaultMessage: "Project path",
    description: "Claim label of the CI subject key project_path.",
  },
  ref: {
    id: "app.ciSubject.ref",
    defaultMessage: "Ref",
    description: "Claim label of the CI subject key ref.",
  },
  environment: {
    id: "app.ciSubject.environment",
    defaultMessage: "Environment",
    description: "Claim label of the CI subject key environment.",
  },
  workflowRef: {
    id: "app.ciSubject.workflowRef",
    defaultMessage: "Workflow",
    description: "Claim label of the CI subject key workflow_ref.",
  },
  refProtected: {
    id: "app.ciSubject.refProtected",
    defaultMessage: "Protected ref",
    description: "Claim label of the CI subject key ref_protected.",
  },
  events: {
    id: "app.ciSubject.events",
    defaultMessage: "Events",
    description: "Claim label of the CI subject key events.",
  },
  yes: {
    id: "app.ciSubject.yes",
    defaultMessage: "Yes",
    description: "Value of a true boolean CI subject key.",
  },
  no: {
    id: "app.ciSubject.no",
    defaultMessage: "No",
    description: "Value of a false boolean CI subject key.",
  },
  entry: {
    id: "app.ciSubject.entry",
    defaultMessage: "{label}: {value}",
    description:
      "One CI subject line: the claim label and its value. The value is data and is not translated.",
  },
  requiresEnvironment: {
    id: "app.ciSubject.requiresEnvironment",
    defaultMessage: "Requires environment {environment}",
    description:
      "CI subject line for the environment key: the CI job must run in the named environment. environment is data and is not translated.",
  },
});

const subjectLabels: Record<CiSubjectKey, MessageDescriptor> = {
  environment: ciSubjectMessages.environment,
  events: ciSubjectMessages.events,
  project_path: ciSubjectMessages.projectPath,
  ref: ciSubjectMessages.ref,
  ref_protected: ciSubjectMessages.refProtected,
  repository: ciSubjectMessages.repository,
  workflow_ref: ciSubjectMessages.workflowRef,
};

function knownSubjectKey(key: string): CiSubjectKey | undefined {
  return ciSubjectKeys.find((known) => known === key);
}

function subjectOrder(key: string): number {
  const known = knownSubjectKey(key);
  return known === undefined
    ? ciSubjectKeys.length
    : ciSubjectKeys.indexOf(known);
}

export interface CiSubjectLine {
  key: string;
  text: string;
}

function valueText(intl: IntlShape, entry: CiSubjectEntry): string {
  if (typeof entry.value === "boolean") {
    return intl.formatMessage(
      entry.value ? ciSubjectMessages.yes : ciSubjectMessages.no,
    );
  }
  if (typeof entry.value === "string") {
    return entry.value;
  }
  // Event names are data: API order, untranslated, joined with the localized
  // list separator (WEB-CIT-03).
  return intl.formatList(entry.value, { style: "short", type: "unit" });
}

/**
 * The Subject lines of WEB-CIT-03 and WEB-PSA-25: the known keys in the order
 * of PLAT-DATA-25, then any unknown key in API order with its key name as the
 * label. Booleans are a localized yes or no, the environment says that it is
 * required, and events are literal names.
 */
export function ciSubjectLines(
  intl: IntlShape,
  subject: readonly CiSubjectEntry[],
): CiSubjectLine[] {
  return subject
    .map((entry, index) => ({ entry, index }))
    .sort(
      (left, right) =>
        subjectOrder(left.entry.key) - subjectOrder(right.entry.key) ||
        left.index - right.index,
    )
    .map(({ entry }) => {
      const known = knownSubjectKey(entry.key);
      if (known === "environment" && typeof entry.value === "string") {
        return {
          key: entry.key,
          text: intl.formatMessage(ciSubjectMessages.requiresEnvironment, {
            environment: entry.value,
          }),
        };
      }
      return {
        key: entry.key,
        text: intl.formatMessage(ciSubjectMessages.entry, {
          label:
            known === undefined
              ? entry.key
              : intl.formatMessage(subjectLabels[known]),
          value: valueText(intl, entry),
        }),
      };
    });
}

/**
 * The one shared subject presentation of a CI trust (WEB-CIT-03) and a
 * federated credential (WEB-PSA-25): one selectable text line per key that
 * the subject sets. Values are never links.
 */
export function CiSubjectPresentation({
  subject,
}: {
  subject: readonly CiSubjectEntry[];
}) {
  const intl = useIntl();
  return (
    <List isPlain>
      {ciSubjectLines(intl, subject).map((line) => (
        <ListItem key={line.key}>{line.text}</ListItem>
      ))}
    </List>
  );
}
