import { mkdir, rm } from "node:fs/promises";
import { dirname, join } from "node:path";

import { chromium, type Browser } from "@playwright/test";
import type {
  FullConfig,
  Reporter,
  TestCase,
  TestResult,
} from "@playwright/test/reporter";
import {
  ALL_FORMATS,
  EncodedPacketSink,
  EncodedVideoPacketSource,
  FilePathSource,
  FilePathTarget,
  Input,
  Output,
  WebMOutputFormat,
} from "mediabunny";

// Joins the run's test videos into one reel (E2E_VIDEO_REEL): for each test,
// in run order, a short title card and then the test's own video, slowed down.
//
// The test videos are spliced, not re-recorded: their encoded VP8 frames are
// copied into one WebM file with mediabunny, and the slow-down only stretches
// the frame timestamps, so nothing is decoded or re-encoded. Only the title
// cards are new video: Chromium renders each card and Playwright records it,
// all cards at once, which takes a few seconds in total.

const origin = "http://video-reel.invalid";
const cardViewport = { width: 1280, height: 720 };
const cardMilliseconds = 3_000;
// The first moments of a Playwright recording show the blank page before the
// card renders; the card clip starts after them.
const cardLeadInSeconds = 0.5;
// Gap after the last frame of a clip, so that frame is shown before the next
// clip starts (Matroska frames often carry no duration).
const minimumFrameSeconds = 1 / 25;

export type VideoReelMode = "all" | "failed";

export interface VideoReelOptions {
  /** Which tests go into the reel. Default "all". */
  readonly mode?: VideoReelMode;
  /** Playback rate of the test videos. Default 0.75. */
  readonly speed?: number;
  /** Output file. Default: `console-reel.webm` in the project outputDir. */
  readonly outputFile?: string;
}

interface Clip {
  readonly testId: string;
  readonly title: string;
  readonly suite: string;
  readonly passed: boolean;
  readonly status: TestResult["status"];
  readonly durationMs: number;
  readonly retry: number;
  readonly videos: readonly string[];
}

interface CardText {
  readonly position: string;
  readonly suite: string;
  readonly title: string;
  readonly outcome: string;
  readonly outcomeColor: string;
  readonly note: string;
}

interface Segment {
  readonly path: string;
  /** Multiplier for the clip's timestamps: 1 for a card, 1 / speed for a test. */
  readonly stretch: number;
  /** Seconds to skip at the start of the clip. */
  readonly skipSeconds: number;
}

function cardText(clip: Clip, index: number, total: number, speed: number) {
  const seconds = (clip.durationMs / 1_000).toFixed(1);
  const retry = clip.retry > 0 ? `, retry ${String(clip.retry)}` : "";
  const failure = clip.status === "timedOut" ? "Timed out" : "Failed";
  return {
    position: `Test ${String(index + 1)} of ${String(total)}`,
    suite: clip.suite,
    title: clip.title,
    outcome: clip.passed
      ? `Passed in ${seconds}s${retry}`
      : `${failure} after ${seconds}s${retry}`,
    outcomeColor: clip.passed ? "#3d7317" : "#b1380b",
    note: `Video at ${String(speed * 100)}% speed`,
  } satisfies CardText;
}

async function videoSize(path: string) {
  const input = new Input({
    formats: ALL_FORMATS,
    source: new FilePathSource(path),
  });
  try {
    const track = await input.getPrimaryVideoTrack();
    if (track === null) throw new Error(`${path} has no video track`);
    return {
      width: await track.getDisplayWidth(),
      height: await track.getDisplayHeight(),
    };
  } finally {
    input.dispose();
  }
}

async function recordCard(
  browser: Browser,
  card: CardText,
  size: { width: number; height: number },
  dir: string,
) {
  const context = await browser.newContext({
    viewport: cardViewport,
    recordVideo: { dir, size },
  });
  try {
    const page = await context.newPage();
    await page.route(`${origin}/**`, (route) =>
      route.fulfill({
        contentType: "text/html",
        body: '<!doctype html><meta charset="utf-8"><title>Video reel</title><body style="margin:0;background:#151515"></body>',
      }),
    );
    await page.goto(`${origin}/`);
    // DOM APIs and textContent only: test titles are never parsed as HTML.
    await page.evaluate((text) => {
      Object.assign(document.body.style, {
        height: "100vh",
        display: "flex",
        flexDirection: "column",
        justifyContent: "center",
        padding: "0 96px",
        boxSizing: "border-box",
        color: "#ffffff",
        fontFamily: "system-ui, -apple-system, 'Segoe UI', sans-serif",
      });
      const line = (value: string, style: Partial<CSSStyleDeclaration>) => {
        const element = document.createElement("div");
        element.textContent = value;
        Object.assign(element.style, style);
        document.body.append(element);
      };
      line(text.position, { fontSize: "22px", color: "#a3a3a3" });
      line(text.suite, {
        fontSize: "22px",
        color: "#a3a3a3",
        marginTop: "8px",
      });
      line(text.title, {
        fontSize: "48px",
        fontWeight: "600",
        lineHeight: "1.2",
        margin: "24px 0",
      });
      line(text.outcome, {
        fontSize: "26px",
        fontWeight: "600",
        background: text.outcomeColor,
        alignSelf: "flex-start",
        padding: "6px 16px",
        borderRadius: "999px",
      });
      line(text.note, {
        fontSize: "20px",
        color: "#a3a3a3",
        marginTop: "32px",
      });
    }, card);
    await page.waitForTimeout(cardMilliseconds);
    const video = page.video();
    await context.close();
    if (video === null) throw new Error("Chromium did not record a title card");
    return await video.path();
  } catch (error) {
    await context.close();
    throw error;
  }
}

async function splice(segments: readonly Segment[], outputFile: string) {
  const output = new Output({
    format: new WebMOutputFormat(),
    target: new FilePathTarget(outputFile),
  });
  const source = new EncodedVideoPacketSource("vp8");
  output.addVideoTrack(source);
  await output.start();
  let offset = 0;
  let isFirstPacket = true;
  try {
    for (const segment of segments) {
      const input = new Input({
        formats: ALL_FORMATS,
        source: new FilePathSource(segment.path),
      });
      try {
        const track = await input.getPrimaryVideoTrack();
        if (track === null) {
          throw new Error(`${segment.path} has no video track`);
        }
        const codec = await track.getCodec();
        if (codec !== "vp8") {
          throw new Error(
            `${segment.path} is ${codec ?? "an unknown codec"}, expected vp8`,
          );
        }
        const decoderConfig = await track.getDecoderConfig();
        const sink = new EncodedPacketSink(track);
        const first = await sink.getFirstPacket();
        if (first === null) continue;
        // Start at a key frame, so the clip decodes on its own.
        const start =
          segment.skipSeconds > 0
            ? ((await sink.getKeyPacket(
                first.timestamp + segment.skipSeconds,
              )) ?? first)
            : first;
        let end = offset;
        for await (const packet of sink.packets(start)) {
          const timestamp =
            offset + (packet.timestamp - start.timestamp) * segment.stretch;
          const duration = packet.duration * segment.stretch;
          await source.add(
            packet.clone({ timestamp, duration }),
            isFirstPacket && decoderConfig ? { decoderConfig } : undefined,
          );
          isFirstPacket = false;
          end = Math.max(
            end,
            timestamp + Math.max(duration, minimumFrameSeconds),
          );
        }
        offset = end;
      } finally {
        input.dispose();
      }
    }
    await output.finalize();
  } catch (error) {
    await output.cancel();
    throw error;
  }
}

export default class VideoReelReporter implements Reporter {
  private readonly clips: Clip[] = [];
  private readonly options: VideoReelOptions;
  private outputDir = "";

  constructor(options: VideoReelOptions = {}) {
    this.options = options;
  }

  onBegin(config: FullConfig) {
    this.outputDir = config.projects[0]?.outputDir ?? config.rootDir;
  }

  onTestEnd(test: TestCase, result: TestResult) {
    const passed = result.status === test.expectedStatus;
    if (this.options.mode === "failed" && passed) return;
    const videos = result.attachments
      .filter((attachment) => attachment.name === "video")
      .map((attachment) => attachment.path)
      .filter((path): path is string => path !== undefined);
    if (videos.length === 0) return;
    // titlePath is [project, file, ...describes, title]; the card shows the
    // file and any describe blocks.
    const titles = test.titlePath().filter(Boolean);
    this.clips.push({
      testId: test.id,
      title: test.title,
      suite: titles.slice(1, -1).join(" > "),
      passed,
      status: result.status,
      durationMs: result.duration,
      retry: result.retry,
      videos,
    });
  }

  async onEnd() {
    const mode = this.options.mode ?? "all";
    if (this.clips.length === 0) {
      console.log(
        mode === "failed"
          ? "Video reel: no failed tests, so no reel."
          : "Video reel: no test videos were recorded.",
      );
      return;
    }
    const speed = this.options.speed ?? 0.75;
    const outputFile =
      this.options.outputFile ?? join(this.outputDir, "console-reel.webm");
    const cardDir = join(dirname(outputFile), ".video-reel-cards");
    const firstVideo = this.clips[0]?.videos[0];
    if (firstVideo === undefined) return;

    await rm(cardDir, { recursive: true, force: true });
    await mkdir(cardDir, { recursive: true });
    const browser = await chromium.launch();
    try {
      const size = await videoSize(firstVideo);
      const cards = await Promise.all(
        this.clips.map((clip, index) =>
          recordCard(
            browser,
            cardText(clip, index, this.clips.length, speed),
            size,
            cardDir,
          ),
        ),
      );
      const segments = this.clips.flatMap((clip, index): Segment[] => [
        {
          path: cards[index] ?? "",
          stretch: 1,
          skipSeconds: cardLeadInSeconds,
        },
        ...clip.videos.map((path) => ({
          path,
          stretch: 1 / speed,
          skipSeconds: 0,
        })),
      ]);
      await splice(segments, outputFile);
      const tests = new Set(this.clips.map((clip) => clip.testId)).size;
      const attempts = this.clips.length;
      const kind = mode === "failed" ? "failed test" : "test";
      const retries =
        attempts > tests ? ` (${String(attempts)} attempts with retries)` : "";
      console.log(
        `Video reel: ${String(tests)} ${kind}${tests === 1 ? "" : "s"}${retries} at ${String(speed * 100)}% speed: ${outputFile}`,
      );
    } finally {
      await browser.close();
      await rm(cardDir, { recursive: true, force: true });
    }
  }

  printsToStdio() {
    return false;
  }
}
