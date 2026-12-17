/**
 * The shared typed URL-state module of the web console (WEB-DATA-05).
 *
 * A route or feature declares each of its URL search parameters, with its
 * name, accepted values, and default, as a schema of typed parameters. The
 * module reads that state with one parser for each kind of value and writes it
 * back, omitting defaults and keeping every parameter it does not own.
 *
 * - A missing, unknown, malformed, or over-long value falls back to the
 *   parameter's default; an over-long text value is never shortened.
 * - A collection on a detail page, or one of several collections on a page,
 *   uses prefixed parameter names (`<prefix>-<name>`).
 * - A search or filter change, or a page correction, replaces the history
 *   entry; a tab, sort, page, or page-size change adds one.
 */

/** Largest page a page parameter accepts (WEB-DATA-05). */
export const urlStateMaxPage = 999_999_999;

/** Longest text any text parameter may declare (WEB-DATA-05). */
export const urlStateMaxTextLength = 128;

/** One declared URL search parameter and its typed parser. */
export interface UrlStateParameter<Value> {
  readonly defaultValue: Value;
  readonly name: string;
  /** Returns the default for a missing, unknown, malformed, or long value. */
  readonly parse: (raw: string | null) => Value;
  /** The text written to the URL; equal to the default's text when omitted. */
  readonly serialize: (value: Value) => string;
}

// The schema maps state keys to declared parameters. `any` is needed so a
// schema can hold parameters of different value types.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type UrlStateSchema = Readonly<Record<string, UrlStateParameter<any>>>;

/** The typed state that a schema reads. */
export type UrlStateOf<Schema extends UrlStateSchema> = {
  [Key in keyof Schema]: Schema[Key] extends UrlStateParameter<infer Value>
    ? Value
    : never;
};

/**
 * Why collection or tab state changed; it decides the history entry.
 * `page-correction` is a move from a page past the end of a collection to its
 * last page, which the user did not ask for.
 */
export type UrlStateChangeReason =
  "filter" | "page" | "page-correction" | "page-size" | "sort" | "tab";

function isOneOf<Value extends string>(
  values: readonly Value[],
  candidate: string | null,
): candidate is Value {
  return (
    candidate !== null && (values as readonly string[]).includes(candidate)
  );
}

/** A tab, sort field, sort direction, or filter with a default value. */
export function enumParameter<Value extends string>(
  name: string,
  values: readonly Value[],
  defaultValue: Value,
): UrlStateParameter<Value> {
  return {
    defaultValue,
    name,
    parse: (raw) => (isOneOf(values, raw) ? raw : defaultValue),
    serialize: (value) => value,
  };
}

/** A filter whose default is "all", written as no parameter. */
export function optionalEnumParameter<Value extends string>(
  name: string,
  values: readonly Value[],
): UrlStateParameter<Value | undefined> {
  return {
    defaultValue: undefined,
    name,
    parse: (raw) => (isOneOf(values, raw) ? raw : undefined),
    serialize: (value) => value ?? "",
  };
}

/** A page: an integer from 1 to 999999999, with the default 1. */
export function pageParameter(name: string): UrlStateParameter<number> {
  return {
    defaultValue: 1,
    name,
    // At most nine digits, so every accepted page is at most urlStateMaxPage.
    parse: (raw) =>
      raw !== null && /^[1-9]\d{0,8}$/u.test(raw) ? Number(raw) : 1,
    serialize: (value) => String(value),
  };
}

/** A page size: one of the collection's declared options. */
export function pageSizeParameter<Size extends number>(
  name: string,
  options: readonly Size[],
  defaultValue: Size,
): UrlStateParameter<Size> {
  return {
    defaultValue,
    name,
    parse: (raw) => {
      if (raw === null || !/^[1-9]\d{0,3}$/u.test(raw)) {
        return defaultValue;
      }
      const size = Number(raw);
      return options.find((option) => option === size) ?? defaultValue;
    },
    serialize: (value) => String(value),
  };
}

function checkedMaxLength(maxLength: number): number {
  if (
    !Number.isInteger(maxLength) ||
    maxLength < 1 ||
    maxLength > urlStateMaxTextLength
  ) {
    throw new RangeError(
      `A URL text parameter declares at most ${String(urlStateMaxTextLength)} characters.`,
    );
  }
  return maxLength;
}

// A global or sticky pattern keeps state between tests, so drop those flags.
// A pattern must anchor itself (`^...$`) to test the whole value.
function textMatcher(pattern: RegExp | undefined): (raw: string) => boolean {
  if (pattern === undefined) {
    return () => true;
  }
  const stateless = new RegExp(
    pattern.source,
    pattern.flags.replace(/[gy]/gu, ""),
  );
  return (raw) => stateless.test(raw);
}

/**
 * Search text with the default "" (no search). Text longer than `maxLength`,
 * or text that does not match `pattern`, falls back to the default and is
 * never shortened, so every request URL stays bounded (UIS-PERF-02 rule 1).
 */
export function textParameter(
  name: string,
  maxLength: number,
  pattern?: RegExp,
): UrlStateParameter<string> {
  const limit = checkedMaxLength(maxLength);
  const matches = textMatcher(pattern);
  return {
    defaultValue: "",
    name,
    parse: (raw) =>
      raw !== null && raw.length <= limit && matches(raw) ? raw : "",
    serialize: (value) => value,
  };
}

/**
 * A text selection whose default is "none", such as a typeahead selection.
 * An empty, over-long, or malformed value selects the default.
 */
export function optionalTextParameter(
  name: string,
  maxLength: number,
  pattern?: RegExp,
): UrlStateParameter<string | undefined> {
  const limit = checkedMaxLength(maxLength);
  const matches = textMatcher(pattern);
  return {
    defaultValue: undefined,
    name,
    parse: (raw) =>
      raw !== null && raw.length > 0 && raw.length <= limit && matches(raw)
        ? raw
        : undefined,
    serialize: (value) => value ?? "",
  };
}

/** A parameter with the collection prefix: `<prefix>-<name>`. */
function prefixedParameter<Value>(
  prefix: string,
  parameter: UrlStateParameter<Value>,
): UrlStateParameter<Value> {
  return { ...parameter, name: `${prefix}-${parameter.name}` };
}

/**
 * The schema of one collection on a detail page, or of one of several
 * collections on a page, with every parameter name prefixed.
 */
export function prefixUrlStateSchema<Schema extends UrlStateSchema>(
  prefix: string,
  schema: Schema,
): Schema {
  const prefixed: Record<string, UrlStateParameter<unknown>> = {};
  for (const [key, parameter] of Object.entries(schema)) {
    prefixed[key] = prefixedParameter(
      prefix,
      parameter as UrlStateParameter<unknown>,
    );
  }
  return prefixed as unknown as Schema;
}

/** Reads the typed state; every invalid value falls back to its default. */
export function readUrlState<Schema extends UrlStateSchema>(
  schema: Schema,
  params: URLSearchParams,
): UrlStateOf<Schema> {
  const state: Record<string, unknown> = {};
  for (const [key, parameter] of Object.entries(schema)) {
    state[key] = (parameter as UrlStateParameter<unknown>).parse(
      params.get(parameter.name),
    );
  }
  return state as unknown as UrlStateOf<Schema>;
}

/**
 * Writes the typed state to a copy of `previous`. A value equal to its default
 * is omitted. Every parameter that the schema does not own is kept.
 */
export function writeUrlState<Schema extends UrlStateSchema>(
  schema: Schema,
  previous: URLSearchParams,
  state: UrlStateOf<Schema>,
): URLSearchParams {
  const next = new URLSearchParams(previous);
  const values = state as unknown as Record<string, unknown>;
  for (const [key, parameter] of Object.entries(schema)) {
    const typed = parameter as UrlStateParameter<unknown>;
    const text = typed.serialize(values[key]);
    if (text === "" || text === typed.serialize(typed.defaultValue)) {
      next.delete(typed.name);
    } else {
      next.set(typed.name, text);
    }
  }
  return next;
}

/** True when an owned parameter is present but does not read back as is. */
export function hasInvalidUrlState(
  schema: UrlStateSchema,
  params: URLSearchParams,
): boolean {
  const normalized = writeUrlState(
    schema,
    params,
    readUrlState(schema, params),
  );
  return Object.values(schema).some(
    (parameter) =>
      normalized.get(parameter.name) !== params.get(parameter.name),
  );
}

/**
 * The history option for a change (WEB-DATA-05): a search or filter change
 * replaces the current entry, so typing adds no entry per keystroke; a tab,
 * sort, page, or page-size change adds an entry, so Back returns to it. A page
 * correction also replaces the entry, so Back does not return to a page past
 * the end.
 */
export function urlStateNavigateOptions(reason: UrlStateChangeReason): {
  replace: boolean;
} {
  return { replace: reason === "filter" || reason === "page-correction" };
}

/** The last page of `total` rows at `size` rows per page, at least 1. */
export function lastUrlStatePage(total: number, size: number): number {
  if (total <= 0 || size <= 0) {
    return 1;
  }
  return Math.min(urlStateMaxPage, Math.ceil(total / size));
}
