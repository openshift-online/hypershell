import {
  ChartArea,
  ChartDonut,
  ChartDonutUtilization,
  ChartGroup,
  ChartLegend,
  ChartLine,
  ChartThemeColor,
} from "@patternfly/react-charts/victory";
import {
  Card,
  CardBody,
  Content,
  Divider,
  Label,
  Title,
} from "@patternfly/react-core";
import {
  EllipsisVIcon,
  GripVerticalIcon,
  TrendDownIcon,
  TrendUpIcon,
} from "@patternfly/react-icons";
import {
  GridLayout,
  WidgetDrawer,
  type ExtendedTemplateConfig,
  type Variants,
  type WidgetMapping,
} from "@patternfly/widgetized-dashboard";
import "@patternfly/widgetized-dashboard/dist/esm/styles.css";
import "./dashboard-widget.css";
import { chartCategoricalColor, chartNeutralColor } from "./chart-colors";
import { DashboardMetricUnavailable } from "./dashboard-states";
import { HealthStatusIcon } from "./health-status";
import {
  Children,
  cloneElement,
  isValidElement,
  useMemo,
  useState,
  useEffect,
  useRef,
} from "react";

export type DashboardSummaryTone = "positive" | "negative";

export type DashboardSummaryTrend = Readonly<{
  direction: "up" | "down";
  tone: DashboardSummaryTone;
}>;

export type DashboardSummaryItem = Readonly<{
  indicator?: "attention";
  label: string;
  trend?: DashboardSummaryTrend;
  value: string;
}>;

function DashboardSummaryRow({ item }: { item: DashboardSummaryItem }) {
  const TrendIcon =
    item.trend?.direction === "down" ? TrendDownIcon : TrendUpIcon;
  const trendColor =
    item.trend?.tone === "negative"
      ? "var(--pf-t--global--icon--color--status--danger--default)"
      : "var(--pf-t--global--icon--color--status--success--default)";

  return (
    <div
      style={{
        alignItems: "center",
        display: "flex",
        fontSize: 12,
        justifyContent: "space-between",
      }}
    >
      <span>{item.label}</span>
      <strong style={{ alignItems: "center", display: "flex", gap: 4 }}>
        <span
          style={{
            display: "inline-flex",
            justifyContent: "center",
            width: 20,
          }}
        >
          {item.indicator === "attention" ? (
            <HealthStatusIcon
              accessibleName="Attention required"
              appearance="danger"
            />
          ) : item.trend ? (
            <span style={{ color: trendColor }}>
              <TrendIcon />
            </span>
          ) : null}
        </span>
        <span style={{ textAlign: "right", whiteSpace: "nowrap" }}>
          {item.value}
        </span>
      </strong>
    </div>
  );
}

export function DashboardSummaryList({
  children,
  footnote,
  gap = 16,
  items,
}: {
  children?: React.ReactNode;
  footnote?: React.ReactNode;
  gap?: number;
  items: readonly DashboardSummaryItem[];
}) {
  return (
    <div style={{ display: "grid", gap }}>
      {items.map((item) => (
        <DashboardSummaryRow item={item} key={item.label} />
      ))}
      {children}
      {footnote ? <Content component="small">{footnote}</Content> : null}
    </div>
  );
}

export function MockupWidgetizedLayout({
  template,
  widgetMapping,
  children,
  columns = { xl: 4, lg: 4, md: 4, sm: 1 },
}: {
  template?: ExtendedTemplateConfig;
  widgetMapping?: WidgetMapping;
  children?: React.ReactNode;
  columns?: Record<Variants, number>;
}) {
  const childWidgets = Children.toArray(children);
  const resolvedTemplate =
    template ??
    ({
      xl: childWidgets.map((_, index) => ({
        h: 4,
        i: `mockup-widget-${index}`,
        title: `Mockup widget ${index + 1}`,
        w: 1,
        x: index % 4,
        y: Math.floor(index / 4) * 4,
        widgetType: `mockup-widget-${index}`,
      })),
      lg: childWidgets.map((_, index) => ({
        h: 4,
        i: `mockup-widget-${index}`,
        title: `Mockup widget ${index + 1}`,
        w: 1,
        x: index % 4,
        y: Math.floor(index / 4) * 4,
        widgetType: `mockup-widget-${index}`,
      })),
      md: childWidgets.map((_, index) => ({
        h: 4,
        i: `mockup-widget-${index}`,
        title: `Mockup widget ${index + 1}`,
        w: 1,
        x: index % 4,
        y: Math.floor(index / 4) * 4,
        widgetType: `mockup-widget-${index}`,
      })),
      sm: childWidgets.map((_, index) => ({
        h: 4,
        i: `mockup-widget-${index}`,
        title: `Mockup widget ${index + 1}`,
        w: 1,
        x: 0,
        y: index * 4,
        widgetType: `mockup-widget-${index}`,
      })),
    } satisfies ExtendedTemplateConfig);
  const resolvedMapping =
    widgetMapping ??
    (Object.fromEntries(
      childWidgets.map((child, index) => {
        const widgetType =
          template?.xl[index]?.widgetType ?? `mockup-widget-${index}`;
        const widgetProps = isValidElement<{
          adminOnly?: boolean;
          title?: string;
          icon?: React.ReactNode;
        }>(child)
          ? child.props
          : undefined;
        const title = widgetProps?.title ?? `Mockup widget ${index + 1}`;
        const content = isValidElement<{ showHeader?: boolean }>(child)
          ? cloneElement(child, { showHeader: false })
          : child;
        return [
          widgetType,
          {
            config: {
              icon: widgetProps?.icon,
              title,
              ...(widgetProps?.adminOnly
                ? { wrapperProps: { className: "mockup-widget-system" } }
                : {}),
            },
            defaults: { h: 4, maxH: 6, minH: 2, w: 1 },
            renderWidget: () => content,
          },
        ];
      }),
    ) as unknown as WidgetMapping);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [droppingWidgetType, setDroppingWidgetType] = useState<string>();
  const activeWidgetTypes = useMemo(
    () => [
      ...new Set(
        (
          Object.values(
            resolvedTemplate,
          ) as ExtendedTemplateConfig[keyof ExtendedTemplateConfig][]
        )
          .flat()
          .map((item) => item.widgetType),
      ),
    ],
    [resolvedTemplate],
  );

  return (
    <WidgetDrawer
      currentlyUsedWidgets={activeWidgetTypes}
      isOpen={drawerOpen}
      onOpenChange={setDrawerOpen}
      onWidgetDragEnd={() => setDroppingWidgetType(undefined)}
      onWidgetDragStart={setDroppingWidgetType}
      widgetMapping={resolvedMapping}
    >
      <GridLayout
        columns={columns}
        droppingWidgetType={droppingWidgetType}
        onDrawerExpandChange={setDrawerOpen}
        resizeWidgetConfig={{}}
        template={resolvedTemplate}
        widgetMapping={resolvedMapping}
      />
    </WidgetDrawer>
  );
}

export function DashboardWidget({
  title,
  icon,
  children,
  style,
  adminOnly = false,
  showHeader = true,
}: {
  title: string;
  icon?: React.ReactNode;
  children: React.ReactNode;
  style?: React.CSSProperties;
  adminOnly?: boolean;
  showHeader?: boolean;
}) {
  return (
    <Card
      isFullHeight
      style={{
        border: showHeader ? undefined : "0",
        borderRadius: showHeader ? undefined : "0",
        boxShadow: showHeader ? undefined : "none",
        overflow: "hidden",
        ...style,
      }}
    >
      {showHeader ? (
        <div
          style={{
            alignItems: "center",
            background:
              "var(--pf-t--global--background--color--secondary--default)",
            borderBottom:
              "1px solid var(--pf-t--global--border--color--default)",
            boxSizing: "border-box",
            display: "flex",
            flex: "0 0 40px",
            height: 40,
            justifyContent: "space-between",
            minHeight: 40,
            padding: "0 14px",
          }}
        >
          <span style={{ alignItems: "center", display: "flex", gap: 8 }}>
            {icon}
            <Content
              style={{
                fontSize: 13,
                fontWeight: 600,
                lineHeight: "40px",
                margin: 0,
              }}
            >
              {title}
            </Content>
            {adminOnly ? (
              <Label isCompact color="orange">
                System
              </Label>
            ) : null}
          </span>
          <span style={{ display: "flex", gap: 14 }}>
            <EllipsisVIcon />
            <GripVerticalIcon />
          </span>
        </div>
      ) : null}
      <CardBody style={{ boxSizing: "border-box", padding: 16 }}>
        {children}
      </CardBody>
    </Card>
  );
}
export function DashboardSparkline({
  caption = "Last 7 days",
  data = [22, 28, 32, 36, 42, 48, 51, 58, 64, 70, 76, 84],
}: {
  caption?: string;
  data?: number[];
}) {
  const containerRef = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(220);

  useEffect(() => {
    const node = containerRef.current;
    if (!node) {
      return;
    }

    const observer = new ResizeObserver((entries) => {
      const nextWidth = entries[0]?.contentRect.width;
      if (nextWidth && nextWidth > 0) {
        setWidth(nextWidth);
      }
    });
    observer.observe(node);

    return () => {
      observer.disconnect();
    };
  }, []);

  return (
    <div ref={containerRef} style={{ width: "100%" }}>
      <ChartGroup
        ariaTitle="Trend"
        height={56}
        padding={{ bottom: 1, left: 2, right: 2, top: 1 }}
        themeColor={ChartThemeColor.blue}
        width={width}
      >
        <ChartArea data={data.map((y, x) => ({ x, y }))} />
      </ChartGroup>
      <small style={{ display: "block", textAlign: "center" }}>{caption}</small>
    </div>
  );
}

export function DashboardTrendChart({
  caption,
  series,
}: {
  caption: string;
  series: Array<{
    color: string;
    data: Array<{ x: number; y?: number }>;
    name: string;
  }>;
}) {
  return (
    <div style={{ width: "100%" }}>
      <ChartGroup
        ariaTitle={caption}
        height={110}
        padding={{ bottom: 10, left: 30, right: 10, top: 10 }}
        width={300}
      >
        {series.map((item) => (
          <ChartLine
            data={item.data}
            key={item.name}
            name={item.name}
            style={{ data: { stroke: item.color, strokeWidth: 2 } }}
          />
        ))}
      </ChartGroup>
      <div style={{ display: "flex", gap: 12, justifyContent: "center" }}>
        {series.map((item) => (
          <small key={item.name}>
            <span style={{ color: item.color }}>●</span> {item.name}
          </small>
        ))}
      </div>
      <small style={{ display: "block", textAlign: "center" }}>{caption}</small>
    </div>
  );
}
export type DashboardDonutSize = "compact" | "default";

export type DashboardDonutSegment = Readonly<{
  color: string;
  label: string;
  value: number;
}>;

// Mirrors the production `StatusDonutChart` sizes: every donut always shows
// the label as a subtitle below the ring.
const DASHBOARD_DONUT_LAYOUT = {
  compact: {
    height: 146,
    padding: { bottom: 28, left: 4, right: 115, top: 4 },
  },
  default: {
    height: 165,
    padding: { bottom: 25, left: 8, right: 145, top: 20 },
  },
} as const satisfies Record<
  DashboardDonutSize,
  {
    height: number;
    padding: { bottom: number; left: number; right: number; top: number };
  }
>;

function DashboardDonutChart({
  ariaDesc,
  ariaTitle,
  label,
  segments,
  size,
  value,
}: {
  ariaDesc: string;
  ariaTitle: string;
  label: string;
  segments: readonly DashboardDonutSegment[];
  size: DashboardDonutSize;
  value: string;
}) {
  const containerRef = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(275);
  const layout = DASHBOARD_DONUT_LAYOUT[size];

  useEffect(() => {
    const node = containerRef.current;
    if (!node) {
      return;
    }

    const observer = new ResizeObserver((entries) => {
      const nextWidth = entries[0]?.contentRect.width;
      if (nextWidth && nextWidth > 0) {
        setWidth(nextWidth);
      }
    });
    observer.observe(node);

    return () => {
      observer.disconnect();
    };
  }, []);

  return (
    <div
      ref={containerRef}
      style={{ height: layout.height, minWidth: 0, width: "100%" }}
    >
      <ChartDonut
        ariaDesc={ariaDesc}
        ariaTitle={ariaTitle}
        colorScale={segments.map((segment) => segment.color)}
        constrainToVisibleArea
        data={segments.map((segment) => ({
          x: segment.label,
          y: segment.value,
        }))}
        height={layout.height}
        labels={({ datum }: { datum: { x: string; y: number } }) =>
          `${datum.x}: ${datum.y}`
        }
        legendComponent={<ChartLegend rowGutter={4} />}
        legendData={segments.map((segment) => ({
          name: `${segment.label}: ${segment.value}`,
        }))}
        legendOrientation="vertical"
        legendPosition="right"
        padding={layout.padding}
        subTitle={label}
        subTitlePosition="bottom"
        title={value}
        width={width}
      />
    </div>
  );
}

/**
 * A status donut widget body that mirrors the production `StatusDonutChart`.
 * Zero-count segments are dropped. Without `segments` the metric is
 * unavailable; when every segment is zero only the total and label are shown.
 */
export function DashboardDonut({
  ariaDesc,
  ariaTitle,
  label,
  segments,
  size = "compact",
  value,
}: {
  ariaDesc: string;
  ariaTitle: string;
  label: string;
  segments?: readonly DashboardDonutSegment[];
  size?: DashboardDonutSize;
  value: string;
}) {
  if (!segments || segments.length === 0) {
    return <DashboardMetricUnavailable reason="no-data" />;
  }

  const visibleSegments = segments.filter((segment) => segment.value > 0);
  if (visibleSegments.length === 0) {
    return (
      <div
        style={{
          alignItems: "center",
          display: "flex",
          flexDirection: "column",
          gap: "var(--pf-t--global--spacer--xs)",
          justifyContent: "center",
          minHeight: "8.125rem",
        }}
      >
        <Title headingLevel="h3" size="4xl">
          {value}
        </Title>
        <Title headingLevel="h4" size="md">
          {label}
        </Title>
      </div>
    );
  }

  return (
    <DashboardDonutChart
      ariaDesc={ariaDesc}
      ariaTitle={ariaTitle}
      label={label}
      segments={visibleSegments}
      size={size}
      value={value}
    />
  );
}
export function DashboardUtilization({
  value,
  total,
  unit,
  color = chartCategoricalColor(0),
}: {
  value: number;
  total: number;
  unit: string;
  color?: string;
}) {
  return (
    <div
      style={{
        alignItems: "center",
        display: "flex",
        gap: 14,
        justifyContent: "center",
        padding: "14px 0",
      }}
    >
      <ChartDonutUtilization
        ariaTitle={`${value} ${unit} of ${total} ${unit}`}
        colorScale={[color, chartNeutralColor]}
        data={{ x: unit, y: Math.round((value / total) * 100) }}
        height={130}
        labels={() => `${Math.round((value / total) * 100)}%`}
        padding={{ bottom: 10, left: 16, right: 10, top: 10 }}
        width={130}
      />
      <div>
        <strong style={{ display: "block", fontSize: 16 }}>
          {value} {unit}
        </strong>
        <small>
          of {total} {unit}
        </small>
      </div>
    </div>
  );
}
export function WidgetDivider() {
  return <Divider />;
}
