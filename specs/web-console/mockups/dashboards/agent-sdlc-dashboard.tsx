import {
  Alert,
  Card,
  CardBody,
  CardTitle,
  Content,
  EmptyState,
  EmptyStateBody,
  EmptyStateVariant,
  Flex,
  Label,
  PageSection,
  Title,
} from "@patternfly/react-core";
import ClockIcon from "@patternfly/react-icons/dist/esm/icons/clock-icon";

import {
  chartCategoricalColor,
  chartStatusColor,
} from "../common/chart-colors";
import {
  DashboardLoadError,
  DashboardLoading,
} from "../common/dashboard-states";
import {
  HealthStatus,
  type HealthStatusAppearance,
} from "../common/health-status";
import { MockupShell } from "../shell/mockup-template";

// Illustrative design mockup for the Agent SDLC visibility tab
// (agent-sdlc-visibility-dashboard.spec). This is a design spike, NOT a visual
// spec: the production page defers to PatternFly 6 and the fleet-dashboard-ui
// conventions. It communicates the information architecture - aging board, rework
// meter, escalation lane, and release-by-hub-cluster matrix.

/** The page state a story renders (SDLC-VIS-19: loading, stale, empty lane). */
export type AgentSdlcMockupState =
  | "default"
  | "emptyLane"
  | "loadError"
  | "loading"
  | "stale";

const SUBTLE = "var(--pf-t--global--text--color--subtle)";
const BORDER = "var(--pf-t--global--border--color--default)";
const CARD_BACKGROUND =
  "var(--pf-t--global--background--color--primary--default)";
const TRACK_BACKGROUND =
  "var(--pf-t--global--background--color--secondary--default)";

type MockCard = {
  readonly ref: string;
  readonly title: string;
  readonly age: string;
  /** 0..1 position down the aging track. */
  readonly aging: number;
  readonly rework?: { readonly count: number; readonly threshold: number };
};

const COLUMNS: readonly {
  readonly key: string;
  readonly label: string;
  readonly sle: number;
  readonly cards: readonly MockCard[];
}[] = [
  {
    key: "intake",
    label: "Intake",
    sle: 0.4,
    cards: [
      { ref: "#612", title: "Trace sampling knob", age: "4h", aging: 0.15 },
    ],
  },
  {
    key: "workable",
    label: "Workable",
    sle: 0.5,
    cards: [
      { ref: "#618", title: "Gateway drain timeout", age: "9h", aging: 0.35 },
    ],
  },
  {
    key: "spec",
    label: "Spec",
    sle: 0.6,
    cards: [
      {
        ref: "#565",
        title: "Agent SDLC tab",
        age: "1d",
        aging: 0.3,
        rework: { count: 1, threshold: 3 },
      },
      {
        ref: "#559",
        title: "Funnel auth gate",
        age: "2d",
        aging: 0.55,
        rework: { count: 2, threshold: 3 },
      },
    ],
  },
  {
    key: "spec-approved",
    label: "Spec approved",
    sle: 0.4,
    cards: [
      { ref: "#525", title: "Declarative import", age: "6h", aging: 0.2 },
    ],
  },
  {
    key: "code",
    label: "Code",
    sle: 0.65,
    cards: [
      {
        ref: "#558",
        title: "Sync-retry count",
        age: "3d",
        aging: 0.5,
        rework: { count: 4, threshold: 10 },
      },
    ],
  },
  {
    key: "code-approved",
    label: "Code approved",
    sle: 0.35,
    cards: [
      { ref: "#555", title: "Gate pane visibility", age: "5h", aging: 0.18 },
    ],
  },
];

function reworkAppearance(
  count: number,
  threshold: number,
): HealthStatusAppearance | undefined {
  if (count >= threshold - 1) {
    return "danger";
  }
  if (count / threshold >= 2 / 3) {
    return "warning";
  }
  return undefined;
}

function ReworkBar({ count, threshold }: { count: number; threshold: number }) {
  const ratio = count / threshold;
  const appearance = reworkAppearance(count, threshold);
  const text = `${String(count)} of ${String(threshold)} rejections`;
  return (
    <div style={{ marginTop: 4 }}>
      <div
        style={{
          height: 6,
          borderRadius: 3,
          background: TRACK_BACKGROUND,
          overflow: "hidden",
        }}
      >
        <div
          style={{
            width: `${String(ratio * 100)}%`,
            height: "100%",
            background: appearance
              ? chartStatusColor(appearance)
              : chartCategoricalColor(0),
          }}
        />
      </div>
      <Content component="small">
        {appearance ? (
          <HealthStatus appearance={appearance} label={text} />
        ) : (
          text
        )}
      </Content>
    </div>
  );
}

function AgingColumn({ column }: { column: (typeof COLUMNS)[number] }) {
  return (
    <div style={{ flex: "1 1 180px", minWidth: 180 }}>
      <div
        style={{
          display: "flex",
          justifyContent: "space-between",
          fontWeight: 700,
          marginBottom: 4,
        }}
      >
        <span>{column.label}</span>
        <Label isCompact>{column.cards.length}</Label>
      </div>
      <div
        style={{
          position: "relative",
          minHeight: 260,
          border: `1px solid ${BORDER}`,
          borderRadius: 6,
          padding: 4,
        }}
      >
        <div
          style={{
            position: "absolute",
            left: 0,
            right: 0,
            top: `${String(column.sle * 90)}%`,
            borderTop: `2px dashed ${chartStatusColor("warning")}`,
          }}
        />
        <span
          style={{
            position: "absolute",
            right: 4,
            top: `${String(column.sle * 90)}%`,
            transform: "translateY(-50%)",
            fontSize: 10,
            color: SUBTLE,
          }}
        >
          SLE
        </span>
        {column.cards.map((card) => (
          <div
            key={card.ref}
            style={{
              position: "absolute",
              left: 4,
              right: 4,
              top: `${String(card.aging * 90)}%`,
              border: `1px solid ${BORDER}`,
              borderRadius: 6,
              padding: 6,
              background: CARD_BACKGROUND,
            }}
          >
            <div style={{ fontWeight: 600, fontSize: 12 }}>
              {`${card.ref} ${card.title}`}
            </div>
            <Content component="small">
              <span
                style={{ display: "inline-flex", alignItems: "center", gap: 4 }}
              >
                <ClockIcon />
                {`In phase ${card.age}`}
              </span>
            </Content>
            {card.rework ? (
              <ReworkBar
                count={card.rework.count}
                threshold={card.rework.threshold}
              />
            ) : null}
          </div>
        ))}
      </div>
    </div>
  );
}

const ESCALATIONS: readonly {
  readonly appearance: HealthStatusAppearance;
  readonly reason: string;
  readonly ref: string;
  readonly title: string;
}[] = [
  {
    appearance: "danger",
    reason: "Blocked",
    ref: "#540",
    title: "Keycloak realm drift",
  },
  {
    appearance: "pending",
    reason: "Needs input",
    ref: "#533",
    title: "Unclear SLO target",
  },
  {
    appearance: "warning",
    reason: "Past SLE",
    ref: "#501",
    title: "Mesh handshake retry",
  },
];

function EscalationLane({ isEmpty }: { isEmpty: boolean }) {
  if (isEmpty) {
    return (
      <EmptyState
        headingLevel="h3"
        titleText="No escalations"
        variant={EmptyStateVariant.sm}
      >
        <EmptyStateBody>
          No work is blocked, waiting for input, or past its SLE.
        </EmptyStateBody>
      </EmptyState>
    );
  }
  return (
    <Flex gap={{ default: "gapSm" }} flexWrap={{ default: "wrap" }}>
      {ESCALATIONS.map((item) => (
        <div
          key={item.ref}
          style={{
            flex: "1 1 260px",
            border: `1px solid ${BORDER}`,
            borderRadius: 6,
            padding: 8,
          }}
        >
          <HealthStatus appearance={item.appearance} label={item.reason} />
          <div style={{ fontWeight: 600, fontSize: 12, marginTop: 4 }}>
            {`${item.ref} ${item.title}`}
          </div>
        </div>
      ))}
    </Flex>
  );
}

function AgentSdlcBody({ state }: { state: AgentSdlcMockupState }) {
  if (state === "loading") {
    return <DashboardLoading label="Loading Agent SDLC data" />;
  }
  if (state === "loadError") {
    return (
      <DashboardLoadError
        body="The SDLC source hasn't refreshed yet. Try again."
        title="Agent SDLC data is unavailable"
      />
    );
  }
  return (
    <>
      {state === "stale" ? (
        <Alert
          isInline
          style={{ marginBottom: 12 }}
          title="Agent SDLC data may be out of date"
          variant="warning"
        >
          The last refresh failed. Showing data from 25 minutes ago.
        </Alert>
      ) : null}
      <Card>
        <CardTitle>Aging work-in-progress</CardTitle>
        <CardBody>
          <Flex gap={{ default: "gapSm" }} flexWrap={{ default: "wrap" }}>
            {COLUMNS.map((column) => (
              <AgingColumn key={column.key} column={column} />
            ))}
          </Flex>
        </CardBody>
      </Card>

      <Card style={{ marginTop: 12 }}>
        <CardTitle>Escalation lane</CardTitle>
        <CardBody>
          <EscalationLane isEmpty={state === "emptyLane"} />
        </CardBody>
      </Card>
    </>
  );
}

export function AgentSdlcDashboardPageSurface({
  state = "default",
}: {
  state?: AgentSdlcMockupState;
}) {
  return (
    <>
      <PageSection data-page-region="header" hasBodyWrapper={false}>
        <Content>
          <Title headingLevel="h1" size="2xl">
            Agent SDLC
          </Title>
          <p>
            Where every execution record sits in the label-driven funnel, how
            long it has waited, what is stalled, and which issue shipped in
            which bundle onto which hub cluster.
          </p>
        </Content>
      </PageSection>
      <PageSection
        data-page-region="body"
        hasBodyWrapper={false}
        isFilled
        variant="secondary"
      >
        <AgentSdlcBody state={state} />
      </PageSection>
    </>
  );
}

export function AgentSdlcDashboardMockup({
  state = "default",
}: {
  state?: AgentSdlcMockupState;
}) {
  return (
    <MockupShell activeSection="dashboard">
      <AgentSdlcDashboardPageSurface state={state} />
    </MockupShell>
  );
}
