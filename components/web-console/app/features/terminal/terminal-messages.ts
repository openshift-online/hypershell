import { defineMessages } from "react-intl";

/** Copy for the browser hsctl terminal (WEB-TERM, WEB-I18N-01). */
export const terminalMessages = defineMessages({
  openTerminal: {
    id: "app.terminal.trigger.open",
    defaultMessage: "Open hsctl terminal",
    description:
      "Accessible name of the masthead icon button while the terminal drawer is closed.",
  },
  closeTerminal: {
    id: "app.terminal.trigger.close",
    defaultMessage: "Close hsctl terminal",
    description:
      "Accessible name of the masthead icon button while the terminal drawer is open.",
  },
  regionLabel: {
    id: "app.terminal.region.label",
    defaultMessage: "hsctl terminal",
    description:
      "Accessible name of the terminal drawer region. hsctl is the HyperShell CLI and is not translated.",
  },
  title: {
    id: "app.terminal.title",
    defaultMessage: "hsctl terminal",
    description: "Heading of the terminal drawer.",
  },
  closePanel: {
    id: "app.terminal.panel.close",
    defaultMessage: "Close terminal",
    description: "Accessible name of the close button inside the drawer.",
  },
  dockRight: {
    id: "app.terminal.dock.right",
    defaultMessage: "Dock right",
    description: "Button that moves the terminal drawer to the right side.",
  },
  dockBottom: {
    id: "app.terminal.dock.bottom",
    defaultMessage: "Dock bottom",
    description: "Button that moves the terminal drawer to the bottom.",
  },
  resizeHandle: {
    id: "app.terminal.resize.label",
    defaultMessage: "Resize hsctl terminal",
    description:
      "Accessible name of the drag handle that changes the terminal drawer size.",
  },
  resizeValue: {
    id: "app.terminal.resize.value",
    defaultMessage: "{size} pixels",
    description:
      "Spoken value of the terminal resize handle. size is the drawer size in CSS pixels.",
  },
  signIn: {
    id: "app.terminal.signIn",
    defaultMessage: "Log in to use the hsctl terminal",
    description:
      "Link shown in the terminal drawer to a signed-out reader. It opens the console sign-in page and returns here.",
  },
  sessionUnavailableTitle: {
    id: "app.terminal.session.unavailable.title",
    defaultMessage: "Your console session can't be checked right now",
    description:
      "Title shown in the terminal drawer while the console session store is temporarily unavailable.",
  },
  sessionUnavailableBody: {
    id: "app.terminal.session.unavailable.body",
    defaultMessage:
      "The terminal keeps your history and any running command, and retries automatically.",
    description:
      "Body shown in the terminal drawer while the console session store is temporarily unavailable.",
  },
  cancelCommand: {
    id: "app.terminal.session.unavailable.cancel",
    defaultMessage: "Cancel command",
    description:
      "Action in the terminal drawer that cancels the running command while the console session cannot be checked.",
  },
  checkingSession: {
    id: "app.terminal.session.checking",
    defaultMessage: "Checking your console session",
    description:
      "Status shown in the terminal drawer while the console session is read.",
  },
  loading: {
    id: "app.terminal.runtime.loading",
    defaultMessage: "Loading hsctl",
    description: "Status while the hsctl browser runtime downloads and starts.",
  },
  loadingBytes: {
    id: "app.terminal.runtime.loadingBytes",
    defaultMessage: "Loading hsctl: {loaded} downloaded",
    description:
      "Status while the hsctl runtime downloads and its total size is unknown. loaded is a formatted size such as 2.4 MB.",
  },
  loadFailedTitle: {
    id: "app.terminal.runtime.loadFailed.title",
    defaultMessage: "Couldn't load hsctl",
    description:
      "Title of the error shown when the hsctl runtime fails to load.",
  },
  loadFailedBody: {
    id: "app.terminal.runtime.loadFailed.body",
    defaultMessage:
      "Check your connection and try again. You can still use hsctl in a local terminal.",
    description:
      "Body of the error shown when the hsctl runtime fails to load.",
  },
  unavailableBody: {
    id: "app.terminal.runtime.unavailable.body",
    defaultMessage:
      "This console build doesn't include the browser hsctl runtime. Use hsctl in a local terminal.",
    description:
      "Body of the error shown when the console was built without the hsctl runtime.",
  },
  retry: {
    id: "app.terminal.runtime.retry",
    defaultMessage: "Retry",
    description: "Button that tries to load the hsctl runtime again.",
  },
  inputLabel: {
    id: "app.terminal.input.label",
    defaultMessage: "hsctl command",
    description: "Accessible name of the terminal command input.",
  },
  inputNotReady: {
    id: "app.terminal.input.notReady",
    defaultMessage: "hsctl isn't ready to run commands.",
    description:
      "Accessible description of the terminal command input while the hsctl runtime is loading or could not be loaded.",
  },
  hereDocumentHelp: {
    id: "app.terminal.input.hereDocumentHelp",
    defaultMessage:
      "Enter here-document lines. A line with only {delimiter} ends them and runs the command. Press Ctrl+C to cancel.",
    description:
      "Accessible description of the terminal input while it collects here-document lines. delimiter is the word that ends them, for example EOF.",
  },
  recalledHereDocumentHelp: {
    id: "app.terminal.input.recalledHereDocumentHelp",
    defaultMessage:
      "Recalled command with here-document lines that end with {delimiter}. Press Enter to run it with these lines, or Ctrl+C to discard them.",
    description:
      "Accessible description of the terminal input after recalling a command that had here-document lines. delimiter is the word that ends them, for example EOF.",
  },
  pendingBlockLabel: {
    id: "app.terminal.pendingBlock.label",
    defaultMessage: "Here-document lines",
    description:
      "Accessible name of the block above the terminal input that shows the here-document lines of the current command.",
  },
  inputHelp: {
    id: "app.terminal.input.help",
    defaultMessage:
      "Enter an hsctl command, for example hsctl list gateways. Type clear to clear the log.",
    description: "Accessible description of the terminal command input.",
  },
  logLabel: {
    id: "app.terminal.log.label",
    defaultMessage: "hsctl output",
    description: "Accessible name of the terminal output log.",
  },
  runbookTag: {
    id: "app.terminal.log.runbookTag",
    defaultMessage: "[runbook]",
    description:
      "Tag shown before a command that a docs runbook cell ran. Keep the square brackets.",
  },
  stderrMarker: {
    id: "app.terminal.log.stderr",
    defaultMessage: "Error output:",
    description:
      "Screen-reader text before a line the command wrote to standard error.",
  },
  droppedLines: {
    id: "app.terminal.log.droppedLines",
    defaultMessage:
      "{count, plural, one {# older line was} other {# older lines were}} removed. The log keeps the latest {limit, number} lines.",
    description:
      "Notice at the top of the log after old lines are removed to respect the line limit.",
  },
  emptyLog: {
    id: "app.terminal.log.empty",
    defaultMessage:
      "Run hsctl commands with your console session. Commands that need a local file or login run only in a local terminal.",
    description: "Text shown in the log before any command has run.",
  },
  exitCode: {
    id: "app.terminal.notice.exitCode",
    defaultMessage: "Exit code {exitCode, number}",
    description: "Shown after the output of a command that failed.",
  },
  cancelled: {
    id: "app.terminal.notice.cancelled",
    defaultMessage: "Command cancelled.",
    description: "Shown after a running command is cancelled with Ctrl+C.",
  },
  interrupted: {
    id: "app.terminal.notice.interrupted",
    defaultMessage: "^C",
    description:
      "Shown after an unfinished input line when the user presses Ctrl+C with no running command. Keep as ^C.",
  },
  hereDocumentForms: {
    id: "app.terminal.notice.hereDocumentForms",
    defaultMessage:
      "This here-document form is not supported. Use one here-document per command, written as {singleQuoted}, {doubleQuoted}, or {unquoted}. {dash}, {hereString}, and a second here-document only work in a local terminal.",
    description:
      "Shown when an input line has an unsupported here-document operator. The values are shell operators shown as written: singleQuoted, doubleQuoted, and unquoted are the supported forms with the example delimiter EOF; dash and hereString are unsupported operators.",
  },
  hereDocumentExpansion: {
    id: "app.terminal.notice.hereDocumentExpansion",
    defaultMessage:
      "This here-document holds $, a backtick, or a backslash, which a shell would expand. Quote the delimiter, for example {example}, to send the lines as written.",
    description:
      "Shown when a here-document with an unquoted delimiter has characters a shell expands. The command does not run. example is a quoted here-document operator shown as written.",
  },
  hereDocumentTooLarge: {
    id: "app.terminal.notice.hereDocumentTooLarge",
    defaultMessage:
      "The here-document is larger than 256 KiB and was discarded. Use the installed hsctl for a larger manifest.",
    description:
      "Shown when here-document lines grow past the size limit. The lines are discarded and the command does not run. hsctl is the HyperShell CLI and is not translated.",
  },
  pasteMultipleCommands: {
    id: "app.terminal.notice.pasteMultipleCommands",
    defaultMessage:
      "The paste was not added: a paste holds at most one command. Paste each command on its own.",
    description:
      "Shown when pasted text holds a second command, for example after the end of a here-document. The input stays as it was.",
  },
  shellOperators: {
    id: "app.terminal.notice.shellOperators",
    defaultMessage:
      "Shell operators aren't supported. Pipes, redirection, ;, &, $( and backticks only work in a local terminal.",
    description:
      "Shown when an input line contains shell operators, which the browser terminal never runs.",
  },
  incompleteLine: {
    id: "app.terminal.notice.incompleteLine",
    defaultMessage:
      "The command has an unclosed quote or a trailing backslash.",
    description: "Shown when an input line cannot be split into words.",
  },
  notHsctl: {
    id: "app.terminal.notice.notHsctl",
    defaultMessage:
      "Only hsctl commands run here. Run {program} and other programs, such as openshell or kubectl, in a local terminal.",
    description:
      "Shown when the first word of a line is not hsctl or an hsctl command. program is the word the user typed.",
  },
  runtimeError: {
    id: "app.terminal.notice.runtimeError",
    defaultMessage: "hsctl stopped unexpectedly. Run the command again.",
    description: "Shown when the hsctl runtime fails while running a command.",
  },
  sessionExpired: {
    id: "app.terminal.notice.sessionExpired",
    defaultMessage: "Your console session expired. <link>Log in again</link>.",
    description:
      "Shown after a terminal command fails because the console session expired. The link opens sign-in and returns to this page.",
  },
  commandFinished: {
    id: "app.terminal.status.finished",
    defaultMessage: "Command finished with exit code {exitCode, number}.",
    description:
      "Polite screen-reader announcement when a terminal command finishes.",
  },
  commandCancelledStatus: {
    id: "app.terminal.status.cancelled",
    defaultMessage: "Command cancelled.",
    description:
      "Polite screen-reader announcement when a terminal command is cancelled.",
  },
  commandFailedStatus: {
    id: "app.terminal.status.runtimeError",
    defaultMessage: "Command stopped because hsctl failed.",
    description:
      "Polite screen-reader announcement when the hsctl runtime fails during a command.",
  },
  running: {
    id: "app.terminal.status.running",
    defaultMessage: "Running. Press Ctrl+C to cancel.",
    description: "Hint shown under the prompt while a command runs.",
  },
});
