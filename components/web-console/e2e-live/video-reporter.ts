import { writeFileSync } from "node:fs";
import type {
  Reporter,
  Suite,
  TestCase,
  TestResult,
} from "@playwright/test/reporter";

export default class VideoReporter implements Reporter {
  private tests: TestCase[] = [];

  onBegin(_config: unknown, suite: Suite) {
    this.tests = suite.allTests();
  }

  onEnd() {
    const videos = this.tests.flatMap((test) =>
      test.results.flatMap((result: TestResult) =>
        result.status === "skipped"
          ? []
          : result.attachments
              .filter(
                (attachment) => attachment.name === "video" && attachment.path,
              )
              .map((attachment) => attachment.path),
      ),
    );
    const destination = process.env.E2E_VIDEO_MANIFEST;
    if (destination) writeFileSync(destination, JSON.stringify(videos));
  }
}
