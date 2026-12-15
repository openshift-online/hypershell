/*
 * Import status of a repository registration (WEB-REPO-17, PLAT-PSA-27
 * "Status format"). One function splits the read-only `status` of the
 * `Repository` into lines, recognizes the form `<subject>: <reason>: <detail>`,
 * and gives each line its severity and the key of its explanation. It has no
 * React dependency, and its output is API data: it is never localized and
 * never enters a probe, log, URL, or query key (WEB-REPO-09).
 */

/** The severity of an import problem; no line is healthy or information. */
export type RepositoryImportProblemSeverity = "danger" | "warning";

/**
 * The key of the label and the explanation of a recognized line. An
 * `import_error` has two explanations: one for the content line (subject
 * `Repository`) and one for a failed call of the import (another subject).
 * `unknown` is a reason that the console does not know (WEB-REPO-05).
 */
export type RepositoryImportReasonKey =
  | "event_not_allowed"
  | "field_not_supported_by_provider"
  | "foreign_repository"
  | "import_error_call"
  | "import_error_content"
  | "invalid_content"
  | "invalid_manifest"
  | "invalid_owner"
  | "name_taken"
  | "not_default_branch_root"
  | "prune_refused"
  | "repository_not_verified"
  | "unknown";

export interface RecognizedRepositoryImportProblem {
  detail: string;
  /** The `<Kind>` of the subject. */
  kind: string;
  /** The whole line, as the value carries it. */
  line: string;
  /** The `<name>` of the subject; absent for a subject with no name. */
  name?: string;
  reason: string;
  reasonKey: RepositoryImportReasonKey;
  recognized: true;
  severity: RepositoryImportProblemSeverity;
}

export interface UnrecognizedRepositoryImportProblem {
  /** The whole line, kept as text. */
  line: string;
  recognized: false;
  severity: "warning";
}

export type RepositoryImportProblem =
  | RecognizedRepositoryImportProblem
  | UnrecognizedRepositoryImportProblem;

const IMPORT_ERROR = "import_error";
const CONTENT_SUBJECT_KIND = "Repository";
const SEPARATOR = ": ";

const kindPattern = /^[A-Za-z][A-Za-z0-9]*$/;
const namePattern = /^[^\s:/]+$/;
const reasonPattern = /^[a-z][a-z0-9_]*$/;
const blankPattern = /^\s*$/;

const knownReasons: ReadonlySet<string> = new Set([
  "event_not_allowed",
  "field_not_supported_by_provider",
  "foreign_repository",
  "invalid_content",
  "invalid_manifest",
  "invalid_owner",
  "name_taken",
  "not_default_branch_root",
  "prune_refused",
  "repository_not_verified",
]);

function reasonKeyOf(
  subject: { kind: string; name?: string },
  reason: string,
): RepositoryImportReasonKey {
  if (reason === IMPORT_ERROR) {
    return subject.kind === CONTENT_SUBJECT_KIND && subject.name === undefined
      ? "import_error_content"
      : "import_error_call";
  }
  return knownReasons.has(reason)
    ? (reason as RepositoryImportReasonKey)
    : "unknown";
}

function parseSubject(
  subject: string,
): { kind: string; name?: string } | undefined {
  const slash = subject.indexOf("/");
  const kind = slash === -1 ? subject : subject.slice(0, slash);
  if (!kindPattern.test(kind)) {
    return undefined;
  }
  if (slash === -1) {
    return { kind };
  }
  const name = subject.slice(slash + 1);
  return namePattern.test(name) ? { kind, name } : undefined;
}

/** Parses one line that is not blank (WEB-REPO-17, "Lines", step 2 and 3). */
export function parseRepositoryImportLine(
  line: string,
): RepositoryImportProblem {
  const unrecognized: UnrecognizedRepositoryImportProblem = {
    line,
    recognized: false,
    severity: "warning",
  };
  const subjectEnd = line.indexOf(SEPARATOR);
  if (subjectEnd === -1) {
    return unrecognized;
  }
  const subject = parseSubject(line.slice(0, subjectEnd));
  if (subject === undefined) {
    return unrecognized;
  }
  const reasonStart = subjectEnd + SEPARATOR.length;
  const reasonEnd = line.indexOf(SEPARATOR, reasonStart);
  if (reasonEnd === -1) {
    return unrecognized;
  }
  const reason = line.slice(reasonStart, reasonEnd);
  const detail = line.slice(reasonEnd + SEPARATOR.length);
  if (!reasonPattern.test(reason) || detail === "") {
    return unrecognized;
  }
  return {
    detail,
    kind: subject.kind,
    line,
    ...(subject.name === undefined ? {} : { name: subject.name }),
    reason,
    reasonKey: reasonKeyOf(subject, reason),
    recognized: true,
    severity: reason === IMPORT_ERROR ? "danger" : "warning",
  };
}

/**
 * Every line of the import status that is not blank, in the order of the
 * value (WEB-REPO-17, "Lines"). An empty value has no line.
 */
export function parseRepositoryImportStatus(
  value: string,
): RepositoryImportProblem[] {
  return value
    .split("\n")
    .map((line) => (line.endsWith("\r") ? line.slice(0, -1) : line))
    .filter((line) => !blankPattern.test(line))
    .map(parseRepositoryImportLine);
}

/**
 * The highest severity of the lines (WEB-REPO-18), or `undefined` when the
 * value has no line.
 */
export function repositoryImportStatusSeverity(
  problems: readonly RepositoryImportProblem[],
): RepositoryImportProblemSeverity | undefined {
  if (problems.length === 0) {
    return undefined;
  }
  return problems.some((problem) => problem.severity === "danger")
    ? "danger"
    : "warning";
}
