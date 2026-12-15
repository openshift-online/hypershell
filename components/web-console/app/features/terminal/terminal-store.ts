import {
  analyzeCommandLine,
  type CommandLineAnalysis,
} from "../../application/terminal/hsctl-command-line";
import {
  bodyLineByteLength,
  hereDocumentBody,
  hereDocumentBodyByteLimit,
  needsQuotedDelimiter,
  planPaste,
  recalledHereDocumentByteLimit,
  utf8ByteLength,
} from "../../application/terminal/here-document";
import {
  appendTerminalHereDocument,
  appendTerminalNotice,
  appendTerminalOutput,
  clearTerminalHistory,
  emptyTerminalHistory,
  splitOutputLines,
  startTerminalEntry,
  startTerminalNoticeEntry,
  terminalHistoryLineLimit,
  type TerminalHistory,
  type TerminalNotice,
  type TerminalOutputStream,
} from "../../application/terminal/terminal-history";
import type {
  HsctlLoadProgress,
  TerminalOperations,
} from "../../application/terminal/terminal-operations";
import type {
  TerminalRefusalReason,
  TerminalRuntimeFailureKind,
} from "../../application/terminal/terminal-probes";

/** Lines kept for Up/Down recall; older lines drop off (the log is bounded too). */
export const maxRecalledCommands = 500;

/*
 * In-memory terminal state for one page session (WEB-TERM-07). The store is a
 * plain object read by React through `useSyncExternalStore`, so runbook entry
 * handles stay valid after any number of renders. Nothing here is written to
 * browser storage, a cache, or a URL.
 */

export type TerminalRuntimeStatus =
  | {
      readonly kind: "failed";
      readonly failureKind: TerminalRuntimeFailureKind;
    }
  | { readonly kind: "idle" }
  | { readonly kind: "loading"; readonly progress: HsctlLoadProgress | null }
  | { readonly kind: "ready" };

/**
 * `unavailable` means the BFF session store is down (SEC-OIDC-16): the session
 * is unknown rather than signed out, so it keeps the history and any running
 * command, and offers no sign-in (WEB-TERM-07).
 */
export type TerminalSessionStatus =
  "signed-in" | "signed-out" | "unavailable" | "unknown";

export interface TerminalSessionState {
  /** Stable identity (for example the OIDC subject) while signed in. */
  readonly identity?: string;
  readonly status: TerminalSessionStatus;
}

export type TerminalAnnouncement =
  | { readonly kind: "cancelled"; readonly serial: number }
  /**
   * A paste was refused or discarded a too-large here-document; nothing ran,
   * so no command completion announces it (WEB-TERM-15).
   */
  | {
      readonly kind: "paste-refused";
      readonly reason: "multiple-commands" | "too-large";
      readonly serial: number;
    }
  | {
      readonly exitCode: number;
      readonly kind: "finished";
      readonly serial: number;
    }
  | { readonly kind: "runtime-error"; readonly serial: number };

/** A here-document body kept with its command for recall (WEB-TERM-07). */
export interface RecalledHereDocumentBody {
  readonly bodyBytes: number;
  readonly bodyLines: readonly string[];
  readonly delimiter: string;
}

/** One ArrowUp/ArrowDown recall entry: a command line and its body, if any. */
export interface TerminalRecallEntry {
  readonly hereDocument: RecalledHereDocumentBody | null;
  readonly line: string;
}

/**
 * Here-document input state (WEB-TERM-15). `collecting` shows the `>`
 * continuation prompt with the command line and body lines in a pending
 * block. `recalled` shows a recalled body and its delimiter line above the
 * command line in the input.
 */
export type TerminalHereDocumentState =
  | {
      readonly kind: "collecting";
      readonly argv: readonly string[];
      readonly bodyBytes: number;
      readonly bodyLines: readonly string[];
      readonly commandLine: string;
      readonly delimiter: string;
      readonly quoted: boolean;
    }
  | {
      readonly kind: "recalled";
      readonly body: RecalledHereDocumentBody;
    };

/** What the input shows after a paste, or that the paste was refused. */
export type TerminalPasteOutcome =
  | { readonly kind: "edit"; readonly cursor: number; readonly value: string }
  | { readonly kind: "refused" };

export interface TerminalPaste {
  readonly selectionEnd: number;
  readonly selectionStart: number;
  readonly text: string;
  readonly value: string;
}

export interface TerminalSnapshot {
  readonly announcement: TerminalAnnouncement | null;
  /** Typed commands, oldest first, for ArrowUp/ArrowDown recall. */
  readonly commandHistory: readonly TerminalRecallEntry[];
  /** Null when no here-document is being collected or recalled. */
  readonly hereDocument: TerminalHereDocumentState | null;
  readonly history: TerminalHistory;
  readonly isOpen: boolean;
  readonly running: { readonly entryId: string } | null;
  readonly runtime: TerminalRuntimeStatus;
  readonly scrollRequest: {
    readonly entryId: string;
    readonly serial: number;
  } | null;
  readonly session: TerminalSessionState;
}

export interface RunbookEntryHandle {
  readonly entryId: string;
  appendOutput(lines: readonly string[], stream?: TerminalOutputStream): void;
  finish(outcome: { exitCode: number }): void;
}

export interface TerminalStoreOptions {
  /** Line limit; tests and stories may lower it. */
  lineLimit?: number;
  /** Called when a command may have changed gateway state (WEB-TERM-07). */
  onGatewayStateMayHaveChanged: () => void;
  operations: TerminalOperations;
}

export interface TerminalStore {
  clear: () => void;
  close: () => void;
  getSnapshot: () => TerminalSnapshot;
  /**
   * Ctrl+C with no running command prints the line and `^C`; at the
   * continuation prompt it prints the pending block first and discards the
   * here-document (WEB-TERM-15).
   */
  interrupt: (line: string) => void;
  /** Ctrl+C with a running command cancels it (CLI-WASM-02). */
  cancelRunning: () => void;
  open: (options?: { entryId?: string }) => void;
  /**
   * Pastes text that holds a line break at the selection (WEB-TERM-04,
   * WEB-TERM-15). Never runs a command.
   */
  paste: (paste: TerminalPaste) => TerminalPasteOutcome;
  /** ArrowUp/ArrowDown showed this entry, or the unsent draft (null). */
  recall: (entry: TerminalRecallEntry | null) => void;
  retryLoad: () => void;
  setSession: (session: TerminalSessionState) => void;
  startRunbookEntry: (command: string) => RunbookEntryHandle;
  /**
   * Runs one input line, or adds it to the here-document being collected;
   * returns false when a command is already running.
   */
  submit: (line: string) => boolean;
  subscribe: (listener: () => void) => () => void;
}

const refusals: Partial<
  Record<
    CommandLineAnalysis["kind"],
    { notice: TerminalNotice; reason: TerminalRefusalReason }
  >
> = {
  incomplete: {
    notice: { kind: "incomplete-line" },
    reason: "incomplete-line",
  },
  "shell-operator": {
    notice: { kind: "shell-operators" },
    reason: "shell-operator",
  },
  "unsupported-here-document": {
    notice: { kind: "here-document-forms" },
    reason: "unsupported-here-document",
  },
};

/**
 * Adds a command to the recall list (WEB-TERM-07): at most
 * `maxRecalledCommands` entries, whose here-document bodies hold at most
 * `recalledHereDocumentByteLimit` bytes in total. The same command as the
 * newest entry is not added again.
 */
export function addRecallEntry(
  entries: readonly TerminalRecallEntry[],
  entry: TerminalRecallEntry,
): readonly TerminalRecallEntry[] {
  const newest = entries.at(-1);
  if (
    newest?.line === entry.line &&
    newest.hereDocument?.delimiter === entry.hereDocument?.delimiter &&
    hereDocumentBody(newest.hereDocument?.bodyLines ?? []) ===
      hereDocumentBody(entry.hereDocument?.bodyLines ?? [])
  ) {
    return entries;
  }
  const next = [...entries, entry].slice(-maxRecalledCommands);
  let bodyBytes = 0;
  for (const kept of next) {
    bodyBytes += kept.hereDocument?.bodyBytes ?? 0;
  }
  let first = 0;
  while (bodyBytes > recalledHereDocumentByteLimit && first < next.length) {
    bodyBytes -= next[first]?.hereDocument?.bodyBytes ?? 0;
    first += 1;
  }
  return first === 0 ? next : next.slice(first);
}

function bodyByteLength(bodyLines: readonly string[]): number {
  return utf8ByteLength(hereDocumentBody(bodyLines));
}

/**
 * The session the terminal state belongs to, or null while the session is
 * unknown. History and the unsent line are cleared when it changes.
 */
export function identityKey(session: TerminalSessionState): string | null {
  // Neither state proves a sign-out or a new identity, so neither clears.
  if (session.status === "unknown" || session.status === "unavailable") {
    return null;
  }
  return session.status === "signed-in"
    ? `signed-in:${session.identity ?? ""}`
    : "signed-out";
}

export function createTerminalStore({
  lineLimit = terminalHistoryLineLimit,
  onGatewayStateMayHaveChanged,
  operations,
}: TerminalStoreOptions): TerminalStore {
  const listeners = new Set<() => void>();
  let serial = 0;
  let lastIdentity: string | null = null;
  // Bumped on identity change, so results of commands from an earlier
  // identity are not written into the new identity's history.
  let generation = 0;
  let snapshot: TerminalSnapshot = {
    announcement: null,
    commandHistory: [],
    hereDocument: null,
    history: emptyTerminalHistory,
    isOpen: false,
    running: null,
    runtime: { kind: "idle" },
    scrollRequest: null,
    session: { status: "unknown" },
  };

  function update(next: Partial<TerminalSnapshot>) {
    snapshot = { ...snapshot, ...next };
    for (const listener of listeners) {
      listener();
    }
  }

  function nextSerial() {
    serial += 1;
    return serial;
  }

  function loadRuntime() {
    if (
      snapshot.session.status !== "signed-in" ||
      snapshot.runtime.kind === "loading" ||
      snapshot.runtime.kind === "ready"
    ) {
      return;
    }
    update({ runtime: { kind: "loading", progress: null } });
    const loadGeneration = generation;
    void operations
      .loadRuntime((progress) => {
        if (snapshot.runtime.kind === "loading") {
          update({ runtime: { kind: "loading", progress } });
        }
      })
      .then((outcome) => {
        if (loadGeneration !== generation) {
          return;
        }
        update({
          runtime:
            outcome.outcome === "succeeded"
              ? { kind: "ready" }
              : { failureKind: outcome.failureKind, kind: "failed" },
        });
      });
  }

  function appendOutput(
    history: TerminalHistory,
    entryId: string,
    text: string,
    stream: TerminalOutputStream,
  ) {
    return appendTerminalOutput(
      history,
      entryId,
      splitOutputLines(text),
      stream,
      lineLimit,
    );
  }

  async function runCommand(
    entryId: string,
    argv: readonly string[],
    stdin?: string,
  ) {
    const runGeneration = generation;
    const outcome = await operations.runCommand(argv, stdin);
    if (runGeneration !== generation) {
      // Any command of the earlier identity may have changed gateway state.
      onGatewayStateMayHaveChanged();
      return;
    }
    let history = snapshot.history;
    let announcement: TerminalAnnouncement;
    if (outcome.kind === "finished") {
      history = appendOutput(history, entryId, outcome.result.stdout, "stdout");
      history = appendOutput(history, entryId, outcome.result.stderr, "stderr");
      if (outcome.result.exitCode !== 0) {
        history = appendTerminalNotice(
          history,
          entryId,
          { exitCode: outcome.result.exitCode, kind: "exit-code" },
          lineLimit,
        );
      }
      if (outcome.sessionExpired) {
        history = appendTerminalNotice(
          history,
          entryId,
          { kind: "session-expired" },
          lineLimit,
        );
      }
      announcement = {
        exitCode: outcome.result.exitCode,
        kind: "finished",
        serial: nextSerial(),
      };
    } else {
      history = appendTerminalNotice(
        history,
        entryId,
        { kind: outcome.kind === "cancelled" ? "cancelled" : "runtime-error" },
        lineLimit,
      );
      announcement = { kind: outcome.kind, serial: nextSerial() };
    }
    // Cancelling or a runtime failure discards the worker (CLI-WASM-02). The
    // runtime loads again through the normal progress and Retry UI
    // (WEB-TERM-09) before the next command can run. A cancel during the
    // session check after a finished command discards it too.
    const runtimeDiscarded =
      outcome.kind !== "finished" || outcome.runtimeDiscarded;
    update({
      announcement,
      history,
      running: null,
      ...(runtimeDiscarded ? { runtime: { kind: "idle" } as const } : {}),
    });
    if (runtimeDiscarded && snapshot.isOpen) {
      loadRuntime();
    }
    // A cancelled command, or one whose runtime failed, may already have sent
    // a state-changing request.
    if (outcome.kind !== "finished" || outcome.result.mutated) {
      onGatewayStateMayHaveChanged();
    }
  }

  /** Logs a refused line with its notice and publishes the refusal reason. */
  function refuseLine(
    line: string,
    refusal: { notice: TerminalNotice; reason: TerminalRefusalReason },
    next: Partial<TerminalSnapshot>,
  ) {
    const started = startTerminalEntry(
      snapshot.history,
      "typed",
      line,
      lineLimit,
    );
    operations.refuseCommand(refusal.reason);
    update({
      ...next,
      history: appendTerminalNotice(
        started.history,
        started.entryId,
        refusal.notice,
        lineLimit,
      ),
    });
  }

  /**
   * Discards a here-document whose body grew past the limit, says so, and
   * returns to the `$` prompt (WEB-TERM-15). The command line stays in the
   * recall list without the body.
   */
  function discardTooLarge(commandLine: string, fromPaste: boolean) {
    refuseLine(
      commandLine,
      {
        notice: { kind: "here-document-too-large" },
        reason: "here-document-too-large",
      },
      {
        commandHistory: addRecallEntry(snapshot.commandHistory, {
          hereDocument: null,
          line: commandLine,
        }),
        hereDocument: null,
        ...(fromPaste
          ? {
              announcement: {
                kind: "paste-refused",
                reason: "too-large",
                serial: nextSerial(),
              } as const,
            }
          : {}),
      },
    );
  }

  /**
   * Runs a command whose here-document is complete, after the checks of
   * WEB-TERM-15. The log shows the command line, the body lines, and the
   * delimiter line as one entry.
   */
  function runHereDocument(document: {
    argv: readonly string[];
    bodyLines: readonly string[];
    commandLine: string;
    delimiter: string;
    quoted: boolean;
  }) {
    const bodyBytes = bodyByteLength(document.bodyLines);
    if (bodyBytes > hereDocumentBodyByteLimit) {
      discardTooLarge(document.commandLine, false);
      return;
    }
    const commandHistory = addRecallEntry(snapshot.commandHistory, {
      hereDocument: {
        bodyBytes,
        bodyLines: document.bodyLines,
        delimiter: document.delimiter,
      },
      line: document.commandLine,
    });
    const started = startTerminalEntry(
      snapshot.history,
      "typed",
      document.commandLine,
      lineLimit,
    );
    const history = appendTerminalHereDocument(
      started.history,
      started.entryId,
      [...document.bodyLines, document.delimiter],
      lineLimit,
    );
    if (needsQuotedDelimiter(document, document.bodyLines)) {
      // Kept in the recall list with its body, so the reader can recall it
      // and quote the delimiter.
      operations.refuseCommand("here-document-expansion");
      update({
        commandHistory,
        hereDocument: null,
        history: appendTerminalNotice(
          history,
          started.entryId,
          { kind: "here-document-expansion" },
          lineLimit,
        ),
      });
      return;
    }
    update({
      announcement: null,
      commandHistory,
      hereDocument: null,
      history,
      running: { entryId: started.entryId },
    });
    void runCommand(
      started.entryId,
      document.argv,
      hereDocumentBody(document.bodyLines),
    );
  }

  const store: TerminalStore = {
    cancelRunning() {
      if (snapshot.running !== null) {
        operations.cancelCommand();
      }
    },
    clear() {
      update({ history: clearTerminalHistory(snapshot.history) });
    },
    close() {
      if (!snapshot.isOpen) {
        return;
      }
      update({ isOpen: false, scrollRequest: null });
      operations.drawerClosed();
    },
    getSnapshot() {
      return snapshot;
    },
    interrupt(line) {
      const hereDocument = snapshot.hereDocument;
      const collecting =
        hereDocument?.kind === "collecting" ? hereDocument : null;
      const started = startTerminalEntry(
        snapshot.history,
        "typed",
        collecting?.commandLine ?? line,
        lineLimit,
      );
      const history =
        collecting === null
          ? started.history
          : appendTerminalHereDocument(
              started.history,
              started.entryId,
              [...collecting.bodyLines, line],
              lineLimit,
            );
      update({
        hereDocument: null,
        history: appendTerminalNotice(
          history,
          started.entryId,
          { kind: "interrupted" },
          lineLimit,
        ),
      });
    },
    open(options) {
      // Only an explicit entry scrolls; a plain open follows new output.
      const scrollRequest =
        options?.entryId === undefined
          ? null
          : { entryId: options.entryId, serial: nextSerial() };
      if (snapshot.isOpen) {
        update({ scrollRequest });
        return;
      }
      update({ isOpen: true, scrollRequest });
      operations.drawerOpened(snapshot.session.status === "signed-in");
      loadRuntime();
    },
    paste({ selectionEnd, selectionStart, text, value }) {
      const hereDocument = snapshot.hereDocument;
      const collecting =
        hereDocument?.kind === "collecting" ? hereDocument : null;
      const plan = planPaste(
        value,
        selectionStart,
        selectionEnd,
        text,
        collecting,
      );
      if (plan.kind !== "line" && snapshot.running !== null) {
        // Enter is refused while a command runs, so a paste that would open
        // or change a here-document is refused the same way (WEB-TERM-15).
        return { kind: "refused" };
      }
      switch (plan.kind) {
        case "line":
          return { cursor: plan.cursor, kind: "edit", value: plan.value };
        case "refused": {
          const started = startTerminalNoticeEntry(
            snapshot.history,
            { kind: "paste-multiple-commands" },
            lineLimit,
          );
          operations.refuseCommand("paste-multiple-commands");
          update({
            announcement: {
              kind: "paste-refused",
              reason: "multiple-commands",
              serial: nextSerial(),
            },
            history: started.history,
          });
          return { kind: "refused" };
        }
        case "too-large":
          discardTooLarge(
            plan.commandLine ?? collecting?.commandLine ?? "",
            true,
          );
          return { cursor: 0, kind: "edit", value: "" };
        case "body": {
          if (collecting !== null) {
            let bodyBytes = collecting.bodyBytes;
            for (const bodyLine of plan.bodyLines) {
              bodyBytes += bodyLineByteLength(bodyLine);
            }
            update({
              hereDocument: {
                ...collecting,
                bodyBytes,
                bodyLines: [...collecting.bodyLines, ...plan.bodyLines],
              },
            });
          } else {
            const analysis = analyzeCommandLine(plan.commandLine ?? "");
            if (analysis.kind !== "run" || analysis.hereDocument === null) {
              return { kind: "refused" };
            }
            let bodyBytes = 0;
            for (const bodyLine of plan.bodyLines) {
              bodyBytes += bodyLineByteLength(bodyLine);
            }
            update({
              hereDocument: {
                argv: analysis.argv,
                bodyBytes,
                bodyLines: plan.bodyLines,
                commandLine: plan.commandLine ?? "",
                delimiter: analysis.hereDocument.delimiter,
                kind: "collecting",
                quoted: analysis.hereDocument.quoted,
              },
            });
          }
          return {
            cursor: plan.input.length,
            kind: "edit",
            value: plan.input,
          };
        }
      }
    },
    recall(entry) {
      if (snapshot.hereDocument?.kind === "collecting") {
        return;
      }
      const hereDocument =
        entry?.hereDocument === null || entry === null
          ? null
          : ({ body: entry.hereDocument, kind: "recalled" } as const);
      if (hereDocument !== null || snapshot.hereDocument !== null) {
        update({ hereDocument });
      }
    },
    retryLoad() {
      if (snapshot.runtime.kind === "failed") {
        update({ runtime: { kind: "idle" } });
        loadRuntime();
      }
    },
    setSession(session) {
      const key = identityKey(session);
      const changed =
        key !== null && lastIdentity !== null && key !== lastIdentity;
      if (key !== null) {
        lastIdentity = key;
      }
      if (changed) {
        // Sign-out or a different identity: drop the in-memory history and
        // stop any command that belongs to the earlier identity.
        generation += 1;
        const wasRunning = snapshot.running !== null;
        if (wasRunning) {
          // Cancelling discards the worker, so the runtime must load again
          // through the normal progress and Retry flow.
          operations.cancelCommand();
        }
        update({
          announcement: null,
          commandHistory: [],
          hereDocument: null,
          history: clearTerminalHistory(snapshot.history),
          running: null,
          runtime:
            wasRunning || snapshot.runtime.kind === "loading"
              ? { kind: "idle" }
              : snapshot.runtime,
          scrollRequest: null,
          session,
        });
      } else if (
        session.status !== snapshot.session.status ||
        session.identity !== snapshot.session.identity
      ) {
        update({ session });
      }
      if (snapshot.isOpen) {
        loadRuntime();
      }
    },
    startRunbookEntry(command) {
      const started = startTerminalEntry(
        snapshot.history,
        "runbook",
        command,
        lineLimit,
      );
      const entryId = started.entryId;
      const entryGeneration = generation;
      update({ history: started.history });
      let finished = false;
      return {
        appendOutput(lines, stream = "stdout") {
          if (finished || entryGeneration !== generation) {
            return;
          }
          update({
            history: appendTerminalOutput(
              snapshot.history,
              entryId,
              lines,
              stream,
              lineLimit,
            ),
          });
        },
        entryId,
        finish({ exitCode }) {
          if (finished || entryGeneration !== generation) {
            return;
          }
          finished = true;
          if (exitCode !== 0) {
            update({
              history: appendTerminalNotice(
                snapshot.history,
                entryId,
                { exitCode, kind: "exit-code" },
                lineLimit,
              ),
            });
          }
        },
      };
    },
    submit(line) {
      if (snapshot.running !== null) {
        return false;
      }
      const hereDocument = snapshot.hereDocument;
      if (hereDocument?.kind === "collecting") {
        if (line === hereDocument.delimiter) {
          runHereDocument(hereDocument);
          return true;
        }
        const bodyBytes = hereDocument.bodyBytes + bodyLineByteLength(line);
        if (bodyBytes > hereDocumentBodyByteLimit) {
          discardTooLarge(hereDocument.commandLine, false);
          return true;
        }
        update({
          hereDocument: {
            ...hereDocument,
            bodyBytes,
            bodyLines: [...hereDocument.bodyLines, line],
          },
        });
        return true;
      }
      const analysis = analyzeCommandLine(line);
      if (hereDocument?.kind === "recalled") {
        // Enter on a recalled command runs it with the recalled body while
        // the line still opens a here-document with the same delimiter word;
        // otherwise the body is discarded and the line runs as typed.
        update({ hereDocument: null });
        if (
          analysis.kind === "run" &&
          analysis.hereDocument?.delimiter === hereDocument.body.delimiter
        ) {
          runHereDocument({
            argv: analysis.argv,
            bodyLines: hereDocument.body.bodyLines,
            commandLine: line,
            delimiter: analysis.hereDocument.delimiter,
            quoted: analysis.hereDocument.quoted,
          });
          return true;
        }
      }
      if (analysis.kind === "empty") {
        return true;
      }
      if (analysis.kind === "run" && analysis.hereDocument !== null) {
        // Collect the body at the continuation prompt; the line enters the
        // log and the recall list when the here-document completes.
        update({
          hereDocument: {
            argv: analysis.argv,
            bodyBytes: 0,
            bodyLines: [],
            commandLine: line,
            delimiter: analysis.hereDocument.delimiter,
            kind: "collecting",
            quoted: analysis.hereDocument.quoted,
          },
        });
        return true;
      }
      const commandHistory = addRecallEntry(snapshot.commandHistory, {
        hereDocument: null,
        line,
      });
      if (analysis.kind === "clear") {
        update({
          commandHistory,
          history: clearTerminalHistory(snapshot.history),
        });
        return true;
      }
      if (analysis.kind !== "run") {
        refuseLine(
          line,
          analysis.kind === "not-hsctl"
            ? {
                notice: { kind: "not-hsctl", program: analysis.program },
                reason: "not-hsctl",
              }
            : (refusals[analysis.kind] ?? {
                notice: { kind: "shell-operators" },
                reason: "shell-operator",
              }),
          { commandHistory },
        );
        return true;
      }
      const started = startTerminalEntry(
        snapshot.history,
        "typed",
        line,
        lineLimit,
      );
      // Clearing the polite status first makes an identical completion
      // message for the next command a new announcement (WEB-TERM-12).
      update({
        announcement: null,
        commandHistory,
        history: started.history,
        running: { entryId: started.entryId },
      });
      void runCommand(started.entryId, analysis.argv);
      return true;
    },
    subscribe(listener) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
  };
  return store;
}
