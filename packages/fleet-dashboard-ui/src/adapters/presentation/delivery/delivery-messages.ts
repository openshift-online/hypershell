// Delivery tab copy (fleet-dashboard-delivery-pipeline.spec). Every entry has an
// explicit id, default message, and description. No fleet identity: environment
// groups, instances, and bundle names are data.

import { defineMessages } from "react-intl";

export const deliveryMessages = defineMessages({
  tabTitle: {
    id: "fleet.delivery.tab",
    defaultMessage: "Delivery",
    description:
      "Top-level Glass tab that follows changes from merge to every environment (FLT-DLV-01).",
  },
  asOf: {
    id: "fleet.delivery.asOf",
    defaultMessage: "Data as of {time}",
    description: "When the delivery data was generated.",
  },
  refreshing: {
    id: "fleet.delivery.refreshing",
    defaultMessage: "Refreshing...",
    description:
      "Shown in place of the data time while the delivery data is read again.",
  },
  loadingTitle: {
    id: "fleet.delivery.source.loading.title",
    defaultMessage: "Loading delivery data",
    description:
      "Informational alert title while sources load after a restart.",
  },
  loadingBody: {
    id: "fleet.delivery.source.loading.body",
    defaultMessage:
      "{sources} {count, plural, one {is} other {are}} still loading after a restart. Data arrives in about a minute.",
    description:
      "Informational alert body naming the sources still loading after a restart.",
  },
  nowLoading: {
    id: "fleet.delivery.now.loading",
    defaultMessage:
      "Loading - {sources} {count, plural, one {is} other {are}} still loading",
    description:
      "Pipeline now: sources still loading after a restart (FLT-DLV-13.04).",
  },
  refresh: {
    id: "fleet.delivery.refresh",
    defaultMessage: "Refresh",
    description: "Accessible name of the Delivery refresh button.",
  },
  loading: {
    id: "fleet.delivery.loading",
    defaultMessage: "Loading delivery data",
    description: "Delivery loading state.",
  },
  notConfiguredTitle: {
    id: "fleet.delivery.notConfigured.title",
    defaultMessage: "Delivery source not configured",
    description: "Empty state when the delivery plane is off (FLT-DLV-01.02).",
  },
  notConfiguredBody: {
    id: "fleet.delivery.notConfigured.body",
    defaultMessage:
      "Set the bundle registry repository for this dashboard to follow changes from merge to every environment. The other tabs are not affected.",
    description:
      "Empty state body when the delivery plane is off (FLT-DLV-01.02).",
  },
  errorTitle: {
    id: "fleet.delivery.error.title",
    defaultMessage: "Unable to load delivery data",
    description: "Danger alert title when /api/delivery fails (FLT-DLV-13).",
  },
  errorBody: {
    id: "fleet.delivery.error.body",
    defaultMessage:
      "The delivery data could not be loaded. Try refreshing the page.",
    description: "Danger alert body when /api/delivery fails (FLT-DLV-13).",
  },
  noChangesTitle: {
    id: "fleet.delivery.noChanges.title",
    defaultMessage: "No changes to show",
    description:
      "Empty state when the change list cannot be built (FLT-DLV-13).",
  },
  noChangesBody: {
    id: "fleet.delivery.noChanges.body",
    defaultMessage: "The application repository has not been read yet.",
    description:
      "Empty state body when the application repository never succeeded (FLT-DLV-13).",
  },
  // Sources (FLT-DLV-13).
  sourceUpstream: {
    id: "fleet.delivery.source.upstream",
    defaultMessage: "Application repository",
    description: "Name of the application repository source.",
  },
  sourceRegistry: {
    id: "fleet.delivery.source.registry",
    defaultMessage: "Bundle registry",
    description: "Name of the release bundle registry source.",
  },
  sourceGitops: {
    id: "fleet.delivery.source.gitops",
    defaultMessage: "GitOps repository",
    description: "Name of the GitOps repository source.",
  },
  sourcePromotion: {
    id: "fleet.delivery.source.promotion",
    defaultMessage: "Promotion data",
    description: "Name of the promotion source.",
  },
  sourceHistory: {
    id: "fleet.delivery.source.history",
    defaultMessage: "Promotion history",
    description: "Name of the per-environment promotion history source.",
  },
  sourceQueue: {
    id: "fleet.delivery.source.queue",
    defaultMessage: "Merge queue",
    description: "Name of the merge queue source (FLT-DLV-26).",
  },
  queueStages: {
    id: "fleet.delivery.source.queueStages",
    defaultMessage: "The merge queue",
    description:
      "Names what the merge queue source feeds, in a source alert (FLT-DLV-26).",
  },
  historyStages: {
    id: "fleet.delivery.source.historyStages",
    defaultMessage: "Promotion times and attempts",
    description:
      "Names what the promotion history source feeds, in a source alert (FLT-DLV-13).",
  },
  failedAttempts: {
    id: "fleet.delivery.failedAttempts",
    defaultMessage:
      "{count, plural, one {# failed attempt} other {# failed attempts}}",
    description:
      "A Passed environment group that needed more than one bundle (FLT-DLV-18).",
  },
  outcomeReplaced: {
    id: "fleet.delivery.outcome.replaced",
    defaultMessage: "Replaced",
    description:
      "A promotion that a newer one replaced before its gates finished (FLT-DLV-18).",
  },
  attempt: {
    id: "fleet.delivery.attempt",
    defaultMessage: "{outcome}: {bundle} ({gitops}), promoted {time}",
    description:
      "One promotion in an environment's history: outcome, bundle, GitOps update, time.",
  },
  attemptNoGitops: {
    id: "fleet.delivery.attempt.noGitops",
    defaultMessage: "{outcome}: {bundle}, promoted {time}",
    description:
      "One promotion in an environment's history when its GitOps update is unknown.",
  },
  attemptGitops: {
    id: "fleet.delivery.attempt.gitops",
    defaultMessage: "GitOps #{number}",
    description: "The GitOps update pull request of one promotion.",
  },
  attemptGateFailed: {
    id: "fleet.delivery.attempt.gateFailed",
    defaultMessage: "{gate} failed",
    description: "Why a promotion failed.",
  },
  attemptGateRunning: {
    id: "fleet.delivery.attempt.gateRunning",
    defaultMessage: "{gate} was running",
    description:
      "The gate that was still running when a promotion was replaced.",
  },
  attemptGateRunningNow: {
    id: "fleet.delivery.attempt.gateRunningNow",
    defaultMessage: "{gate} is running",
    description: "The gate that is running on the active promotion.",
  },
  promotionHistoryLabel: {
    id: "fleet.delivery.promotionHistory",
    defaultMessage: "Promotions in {env}",
    description: "Accessible name of an environment's promotion history list.",
  },
  sourceNeverTitle: {
    id: "fleet.delivery.source.never.title",
    defaultMessage: "{source} unavailable",
    description: "Warning alert title for a source that has never been read.",
  },
  sourceNeverBody: {
    id: "fleet.delivery.source.never.body",
    defaultMessage:
      "{stages} show Unknown until it can be read. Other stages are current.",
    description: "Warning alert body for a source that has never been read.",
  },
  sourceStaleTitle: {
    id: "fleet.delivery.source.stale.title",
    defaultMessage: "{source} data is from {time}",
    description: "Warning alert title for a stale source.",
  },
  sourceStaleBody: {
    id: "fleet.delivery.source.stale.body",
    defaultMessage:
      "{stages} show their last known state. Other stages are current.",
    description: "Warning alert body for a stale source.",
  },
  environmentStages: {
    id: "fleet.delivery.source.environmentStages",
    defaultMessage: "Environment stages",
    description: "Names the environment-group stages in a source alert.",
  },
  omitted: {
    id: "fleet.delivery.omitted",
    defaultMessage:
      "{count, plural, one {# older undelivered change is} other {# older undelivered changes are}} not shown.",
    description: "Count of undelivered changes beyond the window (FLT-DLV-02).",
  },
  changeOutsideWindow: {
    id: "fleet.delivery.changeOutsideWindow",
    defaultMessage: "The selected change is outside the current window.",
    description:
      "Info alert for a change parameter not in the payload (FLT-DLV-14).",
  },
  // Stages (FLT-DLV-03).
  stageMerged: {
    id: "fleet.delivery.stage.merged",
    defaultMessage: "Merged",
    description: "Stage column: the change merged to main.",
  },
  stageBuild: {
    id: "fleet.delivery.stage.build",
    defaultMessage: "Build",
    description: "Stage column: component image builds.",
  },
  stagePolicy: {
    id: "fleet.delivery.stage.policy",
    defaultMessage: "Policy check",
    description: "Stage column: release policy evaluation.",
  },
  stageRelease: {
    id: "fleet.delivery.stage.release",
    defaultMessage: "Release",
    description: "Stage column: release bundle publication.",
  },
  stageGitops: {
    id: "fleet.delivery.stage.gitops",
    defaultMessage: "Renovate",
    description: "Stage column: the bundle reaching the GitOps main branch.",
  },
  // States (FLT-DLV-04).
  stateNotStarted: {
    id: "fleet.delivery.state.notStarted",
    defaultMessage: "Not started",
    description: "Stage state: an earlier stage has not finished.",
  },
  stateWaiting: {
    id: "fleet.delivery.state.waiting",
    defaultMessage: "Waiting",
    description: "Stage state: waiting on a named condition.",
  },
  stateRunning: {
    id: "fleet.delivery.state.running",
    defaultMessage: "Running",
    description: "Stage state: in progress.",
  },
  statePassed: {
    id: "fleet.delivery.state.passed",
    defaultMessage: "Passed",
    description: "Stage state: finished successfully.",
  },
  stateFailed: {
    id: "fleet.delivery.state.failed",
    defaultMessage: "Failed",
    description: "Stage state: finished unsuccessfully.",
  },
  stateNotNeeded: {
    id: "fleet.delivery.state.notNeeded",
    defaultMessage: "Not needed",
    description: "Stage state: does not apply to this change.",
  },
  stateUnknown: {
    id: "fleet.delivery.state.unknown",
    defaultMessage: "Unknown",
    description: "Stage state: the source is unavailable.",
  },
  stateReleasingInferred: {
    id: "fleet.delivery.state.releasingInferred",
    defaultMessage: "Releasing (inferred)",
    description:
      "Release stage label while the managed release is not observable (FLT-DLV-06).",
  },
  overdue: {
    id: "fleet.delivery.overdue",
    defaultMessage: "Overdue",
    description:
      "Warning on a stage running longer than the slowest of its last 5 runs plus 5 minutes (FLT-DLV-04).",
  },
  // Reasons.
  reasonNoComponentChanged: {
    id: "fleet.delivery.reason.noComponentChanged",
    defaultMessage: "No component changed",
    description: "Build and policy check do not apply (FLT-DLV-05).",
  },
  reasonBuildReplaced: {
    id: "fleet.delivery.reason.buildReplaced",
    defaultMessage: "Replaced by a newer build",
    description: "The build was cancelled because a newer push replaced it.",
  },
  reasonWaitingBuilds: {
    id: "fleet.delivery.reason.waitingBuilds",
    defaultMessage: "Waiting for builds to start",
    description:
      "The change just merged and has no build check run yet (FLT-DLV-05.06).",
  },
  reasonWaitingPolicy: {
    id: "fleet.delivery.reason.waitingPolicy",
    defaultMessage: "Waiting for the policy check to start",
    description: "Policy check has not started yet.",
  },
  reasonOutsideBundle: {
    id: "fleet.delivery.reason.outsideBundle",
    defaultMessage: "Ships outside the bundle",
    description:
      "Every component the change built is not in the release bundle (FLT-DLV-06.06).",
  },
  reasonNextBundle: {
    id: "fleet.delivery.reason.nextBundle",
    defaultMessage: "Rides the next bundle",
    description: "A change with no build ships with the next release bundle.",
  },
  reasonWaitingBundlePR: {
    id: "fleet.delivery.reason.waitingBundlePR",
    defaultMessage: "Waiting for Renovate",
    description:
      "GitOps update waiting for the automated pull request (FLT-DLV-07).",
  },
  reasonWaitingHydration: {
    id: "fleet.delivery.reason.waitingHydration",
    defaultMessage: "Waiting for hydration",
    description: "Environment group waiting for the hydrator (FLT-DLV-08).",
  },
  reasonWaitingEnvs: {
    id: "fleet.delivery.reason.waitingEnvs",
    defaultMessage: "Waiting for {envs}",
    description:
      "Environment group waiting for the environments it depends on (FLT-DLV-08).",
  },
  reasonRebuiltIn: {
    id: "fleet.delivery.reason.rebuiltIn",
    defaultMessage: "Rebuilt in {change}",
    description:
      "Failed builds superseded by a later commit's builds (FLT-DLV-05).",
  },
  partlyReleased: {
    id: "fleet.delivery.partlyReleased",
    defaultMessage: "{done} of {total} components released",
    description: "A partly shipped change's Release stage (FLT-DLV-06).",
  },
  partlyShipped: {
    id: "fleet.delivery.partlyShipped",
    defaultMessage: "Partly: {done} of {total} components",
    description: "A later stage of a partly shipped change (FLT-DLV-22).",
  },
  missingBuilding: {
    id: "fleet.delivery.missing.building",
    defaultMessage: "{component} building",
    description: "A component not in a bundle yet: its build runs.",
  },
  missingPolicy: {
    id: "fleet.delivery.missing.policy",
    defaultMessage: "{component} in policy check",
    description: "A component not in a bundle yet: its policy check runs.",
  },
  missingReleasing: {
    id: "fleet.delivery.missing.releasing",
    defaultMessage: "{component} releasing (inferred)",
    description: "A component not in a bundle yet: its bundle is releasing.",
  },
  missingFailed: {
    id: "fleet.delivery.missing.failed",
    defaultMessage: "{component} failed",
    description: "A component not in a bundle yet: its build or check failed.",
  },
  restartsWhen: {
    id: "fleet.delivery.restartsWhen",
    defaultMessage: "restarts when the {components} bundle lands",
    description:
      "A newer bundle will restart the group's gate (FLT-DLV-10, FLT-DLV-22).",
  },
  bundleOf: {
    id: "fleet.delivery.bundleOf",
    defaultMessage: "{components} bundle",
    description: "A bundle named by the components it changed.",
  },
  reasonGateRunning: {
    id: "fleet.delivery.reason.gateRunning",
    defaultMessage: "{gate} running",
    description:
      "An environment group's gate check is in progress (FLT-DLV-08).",
  },
  reasonGateFailed: {
    id: "fleet.delivery.reason.gateFailed",
    defaultMessage: "{gate} failed",
    description: "An environment group's gate check failed (FLT-DLV-08).",
  },
  gateAnalysis: {
    id: "fleet.delivery.gate.analysis",
    defaultMessage: "Release analysis",
    description: "Name of the release analysis gate.",
  },
  gateHealth: {
    id: "fleet.delivery.gate.health",
    defaultMessage: "Health check",
    description: "Name of the health check gate.",
  },
  partial: {
    id: "fleet.delivery.partial",
    defaultMessage: "{done} of {total}",
    description: "Environments in a group that run the change (FLT-DLV-08).",
  },
  pullRequest: {
    id: "fleet.delivery.pullRequest",
    defaultMessage: "PR #{number}",
    description: "Pull request reference.",
  },
  checksRunning: {
    id: "fleet.delivery.checks.running",
    defaultMessage: "checks running",
    description: "The bundle pull request's checks are running.",
  },
  checksPassed: {
    id: "fleet.delivery.checks.passed",
    defaultMessage: "checks passed",
    description: "The bundle pull request's checks passed.",
  },
  checksFailed: {
    id: "fleet.delivery.checks.failed",
    defaultMessage: "checks failed",
    description: "The bundle pull request's checks failed.",
  },
  // Durations.
  durationLessThanMinute: {
    id: "fleet.delivery.duration.lessThanMinute",
    defaultMessage: "under 1 min",
    description: "A duration under one minute.",
  },
  durationMinutes: {
    id: "fleet.delivery.duration.minutes",
    defaultMessage: "{minutes} min",
    description: "A duration in minutes.",
  },
  durationHours: {
    id: "fleet.delivery.duration.hours",
    defaultMessage: "{hours} h {minutes} min",
    description: "A duration in hours and minutes.",
  },
  durationDays: {
    id: "fleet.delivery.duration.days",
    defaultMessage: "{days} d {hours} h",
    description: "A duration in days and hours.",
  },
  // Now and next (FLT-DLV-10).
  now: {
    id: "fleet.delivery.nowNext.now",
    defaultMessage: "Now",
    description: "Label of the current stage in a Now and next row.",
  },
  next: {
    id: "fleet.delivery.nowNext.next",
    defaultMessage: "Next",
    description: "Label of the following stage in a Now and next row.",
  },
  nowText: {
    id: "fleet.delivery.nowNext.nowText",
    defaultMessage: "{stage}: {state}{detail}{elapsed}{typical}",
    description:
      "Now text: stage, state, optional detail, elapsed and typical time.",
  },
  nowBuilding: {
    id: "fleet.delivery.nowNext.building",
    defaultMessage: "Building {components}{elapsed}{typical}",
    description: "Now text while components build (FLT-DLV-10.01).",
  },
  nowWaitingBuilds: {
    id: "fleet.delivery.nowNext.waitingBuilds",
    defaultMessage: "Waiting for builds to start{elapsed}",
    description: "Now text before the builds start (FLT-DLV-05.06).",
  },
  nowBuildFailed: {
    id: "fleet.delivery.nowNext.buildFailed",
    defaultMessage: "Build failed: {components}{at}",
    description: "Now text for a failed build.",
  },
  usually: {
    id: "fleet.delivery.nowNext.usually",
    defaultMessage: "usually {duration}",
    description: "Typical duration of a stage.",
  },
  nextStageAt: {
    id: "fleet.delivery.nowNext.nextStageAt",
    defaultMessage: "{stage} - usually about {time}",
    description: "Next text with an expected time (FLT-DLV-10).",
  },
  nextRestartBuild: {
    id: "fleet.delivery.nowNext.restartBuild",
    defaultMessage:
      "Re-run the failed pipeline, or merge a change to the same component",
    description:
      "Next text after a failed build or policy check. Builds run only for changes under their component's paths (FLT-DLV-10).",
  },
  nextBundleRestart: {
    id: "fleet.delivery.nowNext.bundleRestart",
    defaultMessage: "Restarts the {gate} when the {bundle} lands",
    description:
      "Next text: a newer bundle will restart a gate (FLT-DLV-10.07).",
  },
  nextAbout: {
    id: "fleet.delivery.nowNext.about",
    defaultMessage: "{text} - about {time}",
    description: "A Next text with an expected time.",
  },
  nextRestartGate: {
    id: "fleet.delivery.nowNext.restartGate",
    defaultMessage: "A passing re-check or a new change resumes promotion",
    description: "Next text after a failed environment gate.",
  },
  nextOutside: {
    id: "fleet.delivery.nowNext.outside",
    defaultMessage: "Ships outside the bundle when this stage passes",
    description:
      "Next text when the current stage is the last one before an outside-bundle change ships by its own route.",
  },
  nextThenOutside: {
    id: "fleet.delivery.nowNext.thenOutside",
    defaultMessage: "{text}, then ships outside the bundle",
    description:
      "Next text of an outside-bundle change: the next stage, then its own route.",
  },
  nextNone: {
    id: "fleet.delivery.nowNext.none",
    defaultMessage: "Delivered when this stage passes",
    description: "Next text when the current stage is the last one.",
  },
  // Table (FLT-DLV-03).
  tableTitle: {
    id: "fleet.delivery.table.title",
    defaultMessage: "Changes on main",
    description: "Heading of the change table.",
  },
  byAuthor: {
    id: "fleet.delivery.byAuthor",
    defaultMessage: "by {author}",
    description: "Change author.",
  },
  // Drawer (FLT-DLV-11).
  stepRange: {
    id: "fleet.delivery.drawer.stepRange",
    defaultMessage: "{start} to {end} - {duration}",
    description: "A finished stage's start, end, and duration.",
  },
  drawerChecks: {
    id: "fleet.delivery.drawer.checks",
    defaultMessage: "Builds and policy checks",
    description: "Drawer section: per-component checks.",
  },
  checkLine: {
    id: "fleet.delivery.drawer.checkLine",
    defaultMessage: "Build: {build}. Policy check: {policy}.",
    description: "One component's build and policy check states.",
  },
  viewCheckRuns: {
    id: "fleet.delivery.drawer.viewCheckRuns",
    defaultMessage: "View check runs",
    description: "Link to a component's GitHub check runs.",
  },
  noChecks: {
    id: "fleet.delivery.drawer.noChecks",
    defaultMessage: "No component was built for this change.",
    description: "Drawer text when there are no builds.",
  },
  drawerBundle: {
    id: "fleet.delivery.drawer.bundle",
    defaultMessage: "Bundle",
    description: "Drawer section: the first bundle.",
  },
  bundleUnknown: {
    id: "fleet.delivery.drawer.bundleUnknown",
    defaultMessage: "Unknown until the bundle sources can be read.",
    description:
      "Drawer text when the Release stage is Unknown, so the bundle holding the change cannot be known.",
  },
  bundleNone: {
    id: "fleet.delivery.drawer.bundleNone",
    defaultMessage: "No bundle contains this change yet.",
    description: "Drawer text before a bundle contains the change.",
  },
  bundleOutside: {
    id: "fleet.delivery.drawer.bundleOutside",
    defaultMessage:
      "Ships outside the bundle, so no bundle will contain this change.",
    description:
      "Drawer text when the change built only components no bundle lists (FLT-DLV-06.08).",
  },
  bundleAlias: {
    id: "fleet.delivery.drawer.alias",
    defaultMessage: "Version",
    description: "Bundle version term.",
  },
  bundleTag: {
    id: "fleet.delivery.drawer.tag",
    defaultMessage: "Tag",
    description: "Bundle tag term.",
  },
  bundleDigest: {
    id: "fleet.delivery.drawer.digest",
    defaultMessage: "Digest",
    description: "Bundle digest term.",
  },
  bundlePublished: {
    id: "fleet.delivery.drawer.published",
    defaultMessage: "Published",
    description: "Bundle publication term.",
  },
  bundleLocked: {
    id: "fleet.delivery.drawer.locked",
    defaultMessage: "In the GitOps release lock",
    description: "The bundle is locked.",
  },
  bundlePending: {
    id: "fleet.delivery.drawer.pending",
    defaultMessage: "Not in the GitOps release lock yet",
    description: "The bundle is pending.",
  },
  downloads: {
    id: "fleet.delivery.drawer.downloads",
    defaultMessage: "Downloads",
    description: "Link to the bundle's GitHub release.",
  },
  downloadsPending: {
    id: "fleet.delivery.drawer.downloadsPending",
    defaultMessage: "Downloads not published yet",
    description:
      "The bundle's GitHub release is a draft or missing (FLT-DLV-06).",
  },
  gitopsUpdate: {
    id: "fleet.delivery.drawer.gitopsUpdate",
    defaultMessage: "Renovate pull request",
    description: "Term for the GitOps update pull request.",
  },
  openNode: {
    id: "fleet.delivery.drawer.openNode",
    defaultMessage: "Open {env} on Fleet Map",
    description: "Accessible name of an environment link.",
  },
  viewCommit: {
    id: "fleet.delivery.drawer.viewCommit",
    defaultMessage: "View commit",
    description: "Link to the change's commit.",
  },
  viewPR: {
    id: "fleet.delivery.drawer.viewPR",
    defaultMessage: "View pull request",
    description: "Link to the change's pull request.",
  },
  lookCommitWithPr: {
    id: "fleet.delivery.look.commitWithPr",
    defaultMessage: "{sha} (#{pr})",
    description:
      "A publisher-path commit with its pull request number (FLT-DLV-20).",
  },
  nowOverdue: {
    id: "fleet.delivery.nowNext.overdue",
    defaultMessage: "Overdue",
    description:
      "Added after the Now text when the stage is Overdue (FLT-DLV-04).",
  },
  nextOverdue: {
    id: "fleet.delivery.nowNext.nextOverdue",
    defaultMessage: "{stage} - no arrival time while a stage is overdue",
    description: "Next text while a stage is Overdue (FLT-DLV-10.06).",
  },
  progressPercent: {
    id: "fleet.delivery.progress.percent",
    defaultMessage: "{percent}% complete",
    description: "Percent complete of a change's delivery (FLT-DLV-19).",
  },
  progressLabel: {
    id: "fleet.delivery.progress.label",
    defaultMessage: "Delivery progress of {change}",
    description: "Accessible name of a change's progress bar (FLT-DLV-19).",
  },
  progressLabelPercent: {
    id: "fleet.delivery.progress.labelPercent",
    defaultMessage: "Delivery progress of {change}: {percent}% complete",
    description:
      "Accessible name of a change's progress bar with its percent (FLT-DLV-19).",
  },
  arrivalRange: {
    id: "fleet.delivery.arrival.range",
    defaultMessage: "{early} to {late}",
    description:
      "Expected arrival range before the bundle is published (FLT-DLV-10).",
  },
  arrivalTime: {
    id: "fleet.delivery.arrival.time",
    defaultMessage: "about {time}",
    description: "Expected arrival after the bundle is published (FLT-DLV-10).",
  },
  whereToLook: {
    id: "fleet.delivery.look.trigger",
    defaultMessage: "Where to look",
    description: "Opens hints for an Overdue or Failed stage (FLT-DLV-20).",
  },
  whereToLookTitle: {
    id: "fleet.delivery.look.title",
    defaultMessage: "Where to look: {stage}",
    description: "Heading of the Where to look popup (FLT-DLV-20).",
  },
  lookBuildFailed: {
    id: "fleet.delivery.look.buildFailed",
    defaultMessage:
      "Re-run the failed pipeline, or merge a change to the same component.",
    description: "What restarts a failed build (FLT-DLV-20.02).",
  },
  lookBuildWhy: {
    id: "fleet.delivery.look.buildWhy",
    defaultMessage:
      "A component builds only for changes under its own paths, so an unrelated change does not rebuild it.",
    description: "Why a later unrelated change does not fix a failed build.",
  },
  lookChecksRunning: {
    id: "fleet.delivery.look.checksRunning",
    defaultMessage:
      "These runs have taken longer than any of their last 5 runs:",
    description: "Lead-in for Overdue check runs (FLT-DLV-20).",
  },
  lookViewCheckRun: {
    id: "fleet.delivery.look.viewCheckRun",
    defaultMessage: "View check run",
    description: "Link to a check run.",
  },
  lookImageCheck: {
    id: "fleet.delivery.look.imageCheck",
    defaultMessage: "Image check",
    description:
      "Term for the check run that confirms the Konflux images are published (FLT-DLV-20).",
  },
  lookViewImageCheck: {
    id: "fleet.delivery.look.viewImageCheck",
    defaultMessage: "View image check",
    description: "Link to the image check run (FLT-DLV-20).",
  },
  lookReleaseSummary: {
    id: "fleet.delivery.look.releaseSummary",
    defaultMessage:
      "The release has run longer than any of the last 5 releases.",
    description: "Lead-in of the Release popup (FLT-DLV-20).",
  },
  lookNotLoaded: {
    id: "fleet.delivery.look.notLoaded",
    defaultMessage: "Release details load on the next refresh.",
    description: "Release diagnostics are not in the payload yet.",
  },
  lookLastGood: {
    id: "fleet.delivery.look.lastGood",
    defaultMessage: "Last good release",
    description: "The newest published bundle.",
  },
  lookLastGoodValue: {
    id: "fleet.delivery.look.lastGoodValue",
    defaultMessage: "{bundle}, published {time}",
    description: "The newest published bundle and its time.",
  },
  lookKonflux: {
    id: "fleet.delivery.look.konflux",
    defaultMessage: "Konflux",
    description: "Term for the Konflux release log link.",
  },
  lookOpenLog: {
    id: "fleet.delivery.look.openLog",
    defaultMessage: "Open the release log",
    description: "Link to the Konflux release log.",
  },
  lookPublisherChanges: {
    id: "fleet.delivery.look.publisherChanges",
    defaultMessage: "Publisher changes",
    description:
      "Commits that touched the bundle publisher since the last good release.",
  },
  lookNoPublisherChanges: {
    id: "fleet.delivery.look.noPublisherChanges",
    defaultMessage: "None since the last good release",
    description: "No commit touched the bundle publisher.",
  },
  lookReadFailed: {
    id: "fleet.delivery.look.readFailed",
    defaultMessage: "Could not be read",
    description: "A release diagnostic read failed.",
  },
  lookReleaseApp: {
    id: "fleet.delivery.look.releaseApp",
    defaultMessage: "Release app",
    description: "Term for the release GitHub App link.",
  },
  lookReleaseAppText: {
    id: "fleet.delivery.look.releaseAppText",
    defaultMessage: "Pending permission requests block publication",
    description:
      "Why to check the release app; the dashboard cannot read pending permissions.",
  },
  lookCheckApp: {
    id: "fleet.delivery.look.checkApp",
    defaultMessage: "Check the app's permissions",
    description: "Link to the release GitHub App's settings.",
  },
  lookRegistryTag: {
    id: "fleet.delivery.look.registryTag",
    defaultMessage: "Registry tag",
    description: "Newest bundle tag in the registry.",
  },
  lookGithubRelease: {
    id: "fleet.delivery.look.githubRelease",
    defaultMessage: "GitHub release",
    description: "Newest published GitHub release tag.",
  },
  lookTagsDiffer: {
    id: "fleet.delivery.look.tagsDiffer",
    defaultMessage: "Differs from the registry",
    description: "The registry and GitHub release tags differ.",
  },
  lookBundlePR: {
    id: "fleet.delivery.look.bundlePR",
    defaultMessage: "Renovate pull request",
    description: "Term for the GitOps update pull request.",
  },
  lookNoBundlePR: {
    id: "fleet.delivery.look.noBundlePR",
    defaultMessage: "No Renovate pull request proposes this bundle yet",
    description: "The GitOps update pull request does not exist yet.",
  },
  lookAnalysis: {
    id: "fleet.delivery.look.analysis",
    defaultMessage: "Analysis",
    description: "Link to an environment's analysis check run.",
  },
  lookArgo: {
    id: "fleet.delivery.look.argo",
    defaultMessage: "Argo CD",
    description: "Link to an environment's Argo CD application.",
  },
  outsideBundle: {
    id: "fleet.delivery.drawer.outsideBundle",
    defaultMessage: "Ships outside the bundle",
    description:
      "A component that no release bundle lists (FLT-DLV-05, FLT-DLV-06).",
  },
  // Pipeline now (FLT-DLV-22, FLT-DLV-23).
  pipelineNowTitle: {
    id: "fleet.delivery.now.title",
    defaultMessage: "Pipeline now",
    description: "Title of the Pipeline now panel.",
  },
  nowHeads: {
    id: "fleet.delivery.now.heads",
    defaultMessage: "Heads",
    description: "Pipeline now: the heads of both repositories.",
  },
  nowAppMain: {
    id: "fleet.delivery.now.appMain",
    defaultMessage: "Application main",
    description: "Pipeline now: the application repository's main head.",
  },
  nowGitopsMain: {
    id: "fleet.delivery.now.gitopsMain",
    defaultMessage: "GitOps main",
    description: "Pipeline now: the GitOps repository's main head.",
  },
  nowAppHead: {
    id: "fleet.delivery.now.appHead",
    defaultMessage: "{change} {title}, merged {time}",
    description: "The application main head.",
  },
  nowGitopsHead: {
    id: "fleet.delivery.now.gitopsHead",
    defaultMessage: "Bundle {bundle}, published {published}",
    description: "The bundle GitOps main locks.",
  },
  nowGitopsLocked: {
    id: "fleet.delivery.now.gitopsLocked",
    defaultMessage: "Bundle {bundle}, published {published}, locked {locked}",
    description: "The bundle GitOps main locks, with its lock time.",
  },
  nowGitopsSameAs: {
    id: "fleet.delivery.now.gitopsSameAs",
    defaultMessage: "Same as {bundle} - no new code",
    description:
      "Under the GitOps head: the locked bundle is a re-cut of the named bundle, with the same component revisions.",
  },
  nowInFlight: {
    id: "fleet.delivery.now.inFlight",
    defaultMessage: "In flight",
    description: "Pipeline now: what is in flight.",
  },
  nowNothingInFlight: {
    id: "fleet.delivery.now.nothingInFlight",
    defaultMessage: "Nothing in flight",
    description: "Pipeline now: nothing builds, releases, or gates.",
  },
  nowNext: {
    id: "fleet.delivery.now.next",
    defaultMessage: "Next",
    description: "Pipeline now: the expected next events.",
  },
  nowNothingExpected: {
    id: "fleet.delivery.now.nothingExpected",
    defaultMessage: "Nothing expected",
    description: "Pipeline now: no next event.",
  },
  nowCheckRunning: {
    id: "fleet.delivery.now.checkRunning",
    defaultMessage: "{component} - {elapsed}, on {change}",
    description: "A build or policy check running on main.",
  },
  nowReleasingInferred: {
    id: "fleet.delivery.now.releasingInferred",
    defaultMessage: "{bundle} releasing (inferred) - built {built}{policy}",
    description: "An inferred bundle in flight (FLT-DLV-22).",
  },
  nowPolicyPassedAt: {
    id: "fleet.delivery.now.policyPassedAt",
    defaultMessage: ", policy check passed {time}",
    description: "Suffix: when the policy check passed.",
  },
  nowPendingBundle: {
    id: "fleet.delivery.now.pendingBundle",
    defaultMessage: "{bundle} published {time}, waiting for Renovate",
    description: "A published bundle not locked on GitOps main yet.",
  },
  nowBundlePr: {
    id: "fleet.delivery.now.bundlePr",
    defaultMessage: "Renovate pull request #{number}{checks}",
    description: "The open bundle update pull request.",
  },
  nowGate: {
    id: "fleet.delivery.now.gate",
    defaultMessage: "{gate} - {elapsed}{attempt}",
    description: "An environment's running gate.",
  },
  nowGateOn: {
    id: "fleet.delivery.now.gateOn",
    defaultMessage: "{gate} - {elapsed}{attempt}, on {bundle}",
    description: "An environment's running gate, with its bundle.",
  },
  nowAttempt: {
    id: "fleet.delivery.now.attempt",
    defaultMessage: ", attempt {n} of {of}",
    description: "The running gate's attempt (FLT-DLV-23).",
  },
  nowWaitingPromotions: {
    id: "fleet.delivery.now.waitingPromotions",
    defaultMessage:
      "Promotions of {bundle} open, waiting for their dependencies",
    description: "Environments with a newer bundle proposed.",
  },
  nowGatesPassed: {
    id: "fleet.delivery.now.gatesPassed",
    defaultMessage: "Gates passed {time}",
    description: "An environment whose gates passed.",
  },
  nowHealthy: {
    id: "fleet.delivery.now.healthy",
    defaultMessage: "Healthy",
    description: "An environment whose gates passed, time unknown.",
  },
  nowGateFailed: {
    id: "fleet.delivery.now.gateFailed",
    defaultMessage: "{gate} failed",
    description: "An environment whose gate failed.",
  },
  nowWaitingFor: {
    id: "fleet.delivery.now.waitingFor",
    defaultMessage: "Waiting for {envs}",
    description: "An environment waiting for its dependencies.",
  },
  nowProposed: {
    id: "fleet.delivery.now.proposed",
    defaultMessage: "{bundle} proposed",
    description: "An environment with a newer bundle proposed.",
  },
  nextRestart: {
    id: "fleet.delivery.now.nextRestart",
    defaultMessage: "{group} promotes it; the {envs} gate restarts",
    description: "Next event: a newer bundle restarts running gates.",
  },
  nextPromote: {
    id: "fleet.delivery.now.nextPromote",
    defaultMessage: "{group} promotes after {after} passes",
    description: "Next event: waiting environments promote.",
  },
  nowUnknown: {
    id: "fleet.delivery.now.unknown",
    defaultMessage: "Cannot tell {answers}: {sources} unavailable",
    description: "Pipeline now: answers a source outage hides (FLT-DLV-23).",
  },
  nowAnswerHeads: {
    id: "fleet.delivery.now.answerHeads",
    defaultMessage: "the heads",
    description: "The Heads answer of the Pipeline now panel.",
  },
  nowAnswerInFlight: {
    id: "fleet.delivery.now.answerInFlight",
    defaultMessage: "what is in flight",
    description: "The In flight answer of the Pipeline now panel.",
  },
  nowAnswerNext: {
    id: "fleet.delivery.now.answerNext",
    defaultMessage: "what happens next",
    description: "The Next answer of the Pipeline now panel.",
  },
  queueTitle: {
    id: "fleet.delivery.queue.title",
    defaultMessage: "Merge queue",
    description: "Pipeline now: merge queue table label (FLT-DLV-26).",
  },
  queuePr: {
    id: "fleet.delivery.queue.pr",
    defaultMessage: "Pull request",
    description: "Merge queue column: the queued pull request.",
  },
  queueState: {
    id: "fleet.delivery.queue.state",
    defaultMessage: "State",
    description: "Merge queue column: the pull request's queue state.",
  },
  queueSince: {
    id: "fleet.delivery.queue.since",
    defaultMessage: "In queue",
    description:
      "Merge queue column: time since the pull request entered the queue.",
  },
  queueBy: {
    id: "fleet.delivery.queue.by",
    defaultMessage: "{title} by {author}",
    description: "Merge queue: the pull request's title and author.",
  },
  queueEmpty: {
    id: "fleet.delivery.queue.empty",
    defaultMessage: "No pull requests in the merge queue.",
    description: "Merge queue: nothing is queued (FLT-DLV-26.05).",
  },
  queueUnknown: {
    id: "fleet.delivery.queue.unknown",
    defaultMessage: "The merge queue is unknown: it has not been read yet.",
    description: "Merge queue: the source never succeeded (FLT-DLV-26).",
  },
  queueOmitted: {
    id: "fleet.delivery.queue.omitted",
    defaultMessage:
      "{count, plural, one {# more pull request is} other {# more pull requests are}} queued and not shown.",
    description: "Merge queue: queued pull requests past the listed ones.",
  },
  queueChecking: {
    id: "fleet.delivery.queue.checking",
    defaultMessage: "Checking",
    description: "Merge queue state: the queue is testing this pull request.",
  },
  queueQueued: {
    id: "fleet.delivery.queue.queued",
    defaultMessage: "Queued",
    description: "Merge queue state: waiting for its turn.",
  },
  queueWaiting: {
    id: "fleet.delivery.queue.waiting",
    defaultMessage: "Waiting for conditions",
    description: "Merge queue state: the queue conditions do not match yet.",
  },
  queueDequeued: {
    id: "fleet.delivery.queue.dequeued",
    defaultMessage: "Dequeued",
    description: "Merge queue state: the queue removed it.",
  },
  queueUnknownState: {
    id: "fleet.delivery.queue.unknownState",
    defaultMessage: "Unknown",
    description: "Merge queue state: no merge queue check run was found.",
  },
  trainTitle: {
    id: "fleet.delivery.train.title",
    defaultMessage: "Bundle train",
    description: "Bundle train table column and label (FLT-DLV-22).",
  },
  trainPublished: {
    id: "fleet.delivery.train.published",
    defaultMessage: "Published",
    description: "Bundle train column.",
  },
  trainChanged: {
    id: "fleet.delivery.train.changed",
    defaultMessage: "Changed",
    description: "Bundle train column.",
  },
  trainWhere: {
    id: "fleet.delivery.train.where",
    defaultMessage: "Where",
    description: "Bundle train column.",
  },
  trainReleasing: {
    id: "fleet.delivery.train.releasing",
    defaultMessage: "Releasing (inferred)",
    description: "An inferred bundle's publication.",
  },
  trainSame: {
    id: "fleet.delivery.train.same",
    defaultMessage: "Same components",
    description: "A bundle whose only change is its release name.",
  },
  trainActive: {
    id: "fleet.delivery.train.active",
    defaultMessage: "Active in {envs}",
    description: "Where a train bundle is active.",
  },
  trainProposed: {
    id: "fleet.delivery.train.proposed",
    defaultMessage: "proposed in {envs}",
    description: "Where a train bundle is proposed.",
  },
  trainReplaced: {
    id: "fleet.delivery.train.replaced",
    defaultMessage: "Replaced in {envs} while its gate ran",
    description: "Where a promotion of the bundle was replaced.",
  },
  trainRestarts: {
    id: "fleet.delivery.train.restarts",
    defaultMessage: "Will restart the {envs} gate",
    description: "A bundle expected to restart running gates.",
  },
  trainNowhere: {
    id: "fleet.delivery.train.nowhere",
    defaultMessage: "Not promoted yet",
    description: "A train bundle not active or proposed anywhere.",
  },
  envColumn: {
    id: "fleet.delivery.now.envColumn",
    defaultMessage: "Environment",
    description: "Environments now column.",
  },
  groupColumn: {
    id: "fleet.delivery.now.groupColumn",
    defaultMessage: "Group",
    description: "Environments now column.",
  },
  runsColumn: {
    id: "fleet.delivery.now.runsColumn",
    defaultMessage: "Runs",
    description: "Environments now column: the bundle it runs.",
  },
  stateColumn: {
    id: "fleet.delivery.now.stateColumn",
    defaultMessage: "State",
    description: "Environments now column.",
  },
  environmentsNow: {
    id: "fleet.delivery.now.environments",
    defaultMessage: "Environments now",
    description: "Accessible name of the environments now table.",
  },
  // FLT-DLV-03, FLT-DLV-11: the strip of change panels.
  stripLabel: {
    id: "fleet.delivery.strip.label",
    defaultMessage: "Changes on main, newest first",
    description:
      "Accessible name of the sideways-scrolling strip of change panels.",
  },
  panelDelivered: {
    id: "fleet.delivery.panel.delivered",
    defaultMessage: "Delivered {time} - {total} from merge",
    description:
      "Change panel: the change runs everywhere; time and total from merge.",
  },
  panelDeliveredNoTime: {
    id: "fleet.delivery.panel.deliveredNoTime",
    defaultMessage: "Delivered",
    description:
      "Change panel: the change runs everywhere; no delivery time known.",
  },
  panelOutside: {
    id: "fleet.delivery.panel.outside",
    defaultMessage: "Done here - ships outside the bundle",
    description:
      "Change panel: every stage finished and the change ships outside the bundle (FLT-DLV-06.08).",
  },
  panelAllStages: {
    id: "fleet.delivery.panel.allStages",
    defaultMessage: "Every stage finished",
    description: "Change panel: not delivered, but every stage finished.",
  },
  stepOpened: {
    id: "fleet.delivery.step.opened",
    defaultMessage: "opened {time}",
    description: "Renovate step: when the Renovate pull request opened.",
  },
  stepEnv: {
    id: "fleet.delivery.step.env",
    defaultMessage: "{env}: {state}",
    description: "Environment-group step: one environment and its state.",
  },
  envNotDeployed: {
    id: "fleet.delivery.env.notDeployed",
    defaultMessage: "Not deployed",
    description:
      "An environment where a later bundle replaced the change's first bundle (FLT-DLV-18).",
  },
  envReplacedBy: {
    id: "fleet.delivery.env.replacedBy",
    defaultMessage: "replaced by {bundle} {time}",
    description:
      "The later bundle that replaced the change's first bundle in an environment, and when it was promoted (FLT-DLV-18).",
  },
  envDeployed: {
    id: "fleet.delivery.env.deployed",
    defaultMessage: "{bundle} deployed {time}",
    description:
      "The change's first bundle and when it was deployed to an environment (FLT-DLV-18).",
  },
  bundleVersionPublished: {
    id: "fleet.delivery.bundle.versionPublished",
    defaultMessage: "{version} - published {time}",
    description: "Bundle details: version and publication time.",
  },
  bundleLockedAt: {
    id: "fleet.delivery.bundle.lockedAt",
    defaultMessage: "Locked {time}",
    description: "Bundle details: when GitOps main locked the bundle.",
  },
  // FLT-DLV-23: the Next answer of the Pipeline now panel.
  nextExpecting: {
    id: "fleet.delivery.now.nextExpecting",
    defaultMessage: "Expecting bundle for {changes}",
    description:
      "Pipeline now Next: changes merged whose bundle is not published yet.",
  },
  nextBuilds: {
    id: "fleet.delivery.now.nextBuilds",
    defaultMessage: "Waiting for builds to start for {changes}",
    description:
      "Pipeline now Next: changes just merged whose builds have not started (FLT-DLV-23.07).",
  },
  nextRenovate: {
    id: "fleet.delivery.now.nextRenovate",
    defaultMessage: "{bundle} - {state}",
    description:
      "Pipeline now Next: a published bundle and its Renovate state.",
  },
  nextLockedAbout: {
    id: "fleet.delivery.now.nextLockedAbout",
    defaultMessage: "{text} - locked about {time}",
    description:
      "Pipeline now Next: expected time GitOps main locks the bundle.",
  },
  renovateWaiting: {
    id: "fleet.delivery.renovate.waiting",
    defaultMessage: "Waiting for Renovate",
    description: "Renovate state: no pull request proposes the bundle yet.",
  },
  renovateRunning: {
    id: "fleet.delivery.renovate.running",
    defaultMessage: "PR #{number} open, checks running",
    description: "Renovate state: the pull request is open and its checks run.",
  },
  renovatePassed: {
    id: "fleet.delivery.renovate.passed",
    defaultMessage: "PR #{number} checks passed",
    description: "Renovate state: the pull request's checks passed.",
  },
  renovateFailed: {
    id: "fleet.delivery.renovate.failed",
    defaultMessage: "PR #{number} checks failed",
    description: "Renovate state: the pull request's checks failed.",
  },
  releaseDetails: {
    id: "fleet.delivery.releaseDetails.trigger",
    defaultMessage: "Release details",
    description:
      "Opens the steps from the builds to the published bundle (FLT-DLV-27).",
  },
  releaseDetailsTitle: {
    id: "fleet.delivery.releaseDetails.title",
    defaultMessage: "Release details",
    description: "Heading of the Release details popup (FLT-DLV-27).",
  },
  releaseDetailsStep: {
    id: "fleet.delivery.releaseDetails.step",
    defaultMessage: "Step",
    description: "Release details column: the step.",
  },
  releaseDetailsState: {
    id: "fleet.delivery.releaseDetails.state",
    defaultMessage: "State",
    description: "Release details column: the step's state.",
  },
  releaseDetailsTime: {
    id: "fleet.delivery.releaseDetails.time",
    defaultMessage: "Time",
    description: "Release details column: start and finish clock times.",
  },
  releaseDetailsTook: {
    id: "fleet.delivery.releaseDetails.took",
    defaultMessage: "Took",
    description:
      "Release details column: duration, or elapsed time while running.",
  },
  releaseDetailsUsually: {
    id: "fleet.delivery.releaseDetails.usually",
    defaultMessage: "Usually",
    description:
      "Release details column: the median of the step's last 5 runs.",
  },
  releaseStepBuild: {
    id: "fleet.delivery.releaseDetails.build",
    defaultMessage: "Build {component}",
    description: "Release details row: one component build.",
  },
  releaseStepImagePolicy: {
    id: "fleet.delivery.releaseDetails.imagePolicy",
    defaultMessage: "Policy check {component}",
    description: "Release details row: one component's policy check.",
  },
  releaseStepGroupPolicy: {
    id: "fleet.delivery.releaseDetails.groupPolicy",
    defaultMessage: "Group policy check",
    description:
      "Release details row: the policy check of the group Snapshot the release is cut from.",
  },
  releaseStepManagedRelease: {
    id: "fleet.delivery.releaseDetails.managedRelease",
    defaultMessage: "Konflux release",
    description: "Release details row: the Konflux managed release.",
  },
  releaseStepNotBlocking: {
    id: "fleet.delivery.releaseDetails.notBlocking",
    defaultMessage: "Does not block the release",
    description:
      "Note on a component policy check when the group policy check decides the release.",
  },
  releaseStepInferred: {
    id: "fleet.delivery.releaseDetails.inferred",
    defaultMessage: "Times inferred: Konflux release runs are not readable",
    description:
      "Note on the Konflux release row: its start and finish are inferred.",
  },
  releaseStepView: {
    id: "fleet.delivery.releaseDetails.view",
    defaultMessage: "View",
    description: "Link to the step's check run.",
  },
  releaseStepTimeRange: {
    id: "fleet.delivery.releaseDetails.timeRange",
    defaultMessage: "{start} - {finish}",
    description: "Start and finish clock times of a step.",
  },
  releaseStepElapsed: {
    id: "fleet.delivery.releaseDetails.elapsed",
    defaultMessage: "{duration} so far",
    description: "Elapsed time of a running step.",
  },
});
