/*
 * Messages between the page and the dedicated hsctl worker (WEB-TERM-10).
 * The worker holds the `hsctl` WebAssembly module; the page sends it only an
 * asset location pair, argv arrays, and here-document bodies (WEB-TERM-15),
 * and receives text results.
 */

export type HsctlWorkerRequest =
  | {
      readonly type: "load";
      readonly wasmExecUrl: string;
      readonly wasmUrl: string;
    }
  | {
      readonly argv: readonly string[];
      readonly id: number;
      /** The here-document body, given to the command as standard input. */
      readonly stdin?: string;
      readonly type: "run";
    };

export type HsctlWorkerLoadStage =
  "bridge" | "download" | "instantiate" | "wasm-exec";

export type HsctlWorkerResponse =
  | { readonly type: "loaded" }
  | { readonly stage: HsctlWorkerLoadStage; readonly type: "load-failed" }
  | {
      readonly loadedBytes: number;
      readonly totalBytes: number | null;
      readonly type: "progress";
    }
  | {
      readonly exitCode: number;
      readonly id: number;
      readonly mutated: boolean;
      readonly stderr: string;
      readonly stdout: string;
      readonly type: "result";
    }
  | { readonly id: number; readonly type: "run-failed" }
  /** The Go program exited; the worker can run no more commands. */
  | { readonly type: "exited" };

const responseTypes: ReadonlySet<string> = new Set([
  "exited",
  "load-failed",
  "loaded",
  "progress",
  "result",
  "run-failed",
]);

/**
 * Narrows an untrusted worker message to the protocol by its `type` only. The
 * worker is a same-origin script the console built; callers read the other
 * fields defensively.
 */
export function isHsctlWorkerResponse(
  value: unknown,
): value is HsctlWorkerResponse {
  return (
    typeof value === "object" &&
    value !== null &&
    typeof (value as { type?: unknown }).type === "string" &&
    responseTypes.has((value as { type: string }).type)
  );
}
