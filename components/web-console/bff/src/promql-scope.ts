/**
 * Adds fixed label matchers to every series selector of a PromQL expression.
 *
 * The fleet metrics source (OBS-GMD-09) holds the series of several HyperShell
 * instances. The BFF scopes each fleet query to its own instance by adding the
 * instance matcher to every series selector, including each operand of `or` and
 * of binary expressions. The matcher is applied where the query is sent, so a
 * route cannot omit it and request input cannot change it.
 *
 * This is a small tokenizer for the PromQL that the BFF builds, not a full
 * parser: it recognizes series selectors (`metric`, `metric{...}`, `{...}`) and
 * skips function and aggregation names, label lists after `by`, `without`,
 * `on`, `ignoring`, `group_left`, and `group_right`, string literals, numbers,
 * and range or subquery brackets.
 */

const labelListKeywords = new Set([
  "by",
  "without",
  "on",
  "ignoring",
  "group_left",
  "group_right",
]);

const nonSelectorKeywords = new Set([
  "and",
  "or",
  "unless",
  "bool",
  "offset",
  "atan2",
  "inf",
  "nan",
]);

const aggregationOperators = new Set([
  "sum",
  "min",
  "max",
  "avg",
  "group",
  "stddev",
  "stdvar",
  "count",
  "count_values",
  "bottomk",
  "topk",
  "quantile",
  "limitk",
  "limit_ratio",
]);

const labelNamePattern = /^[a-zA-Z_][a-zA-Z0-9_]*$/u;

function isIdentifierStart(char: string): boolean {
  return /[a-zA-Z_:]/u.test(char);
}

function isIdentifierPart(char: string): boolean {
  return /[a-zA-Z0-9_:]/u.test(char);
}

/** Index just past the string literal that starts at `start`. */
function skipString(query: string, start: number): number {
  const quote = query[start];
  let index = start + 1;
  while (index < query.length) {
    const char = query[index];
    if (char === "\\" && quote !== "`") {
      index += 2;
      continue;
    }
    if (char === quote) {
      return index + 1;
    }
    index += 1;
  }
  throw new Error("Unterminated string in PromQL query");
}

/** Index of the bracket that closes the one at `start`, skipping strings. */
function matchingBracket(query: string, start: number): number {
  const open = query[start];
  const close = open === "{" ? "}" : open === "[" ? "]" : ")";
  let depth = 0;
  let index = start;
  while (index < query.length) {
    const char = query[index];
    if (char === '"' || char === "'" || char === "`") {
      index = skipString(query, index);
      continue;
    }
    if (char === open) depth += 1;
    if (char === close) {
      depth -= 1;
      if (depth === 0) return index;
    }
    index += 1;
  }
  throw new Error("Unbalanced brackets in PromQL query");
}

function nextNonSpace(query: string, start: number): number {
  let index = start;
  while (index < query.length && /\s/u.test(query[index] ?? "")) index += 1;
  return index;
}

/** Return the selector block with the scope matchers added. */
function scopedBlock(block: string, matchers: string): string {
  const inner = block.slice(1, -1).trim();
  return inner ? `{${inner},${matchers}}` : `{${matchers}}`;
}

/**
 * Validate one `label="value"` matcher. Only equality matchers with a quoted
 * value are accepted, so a scope matcher cannot widen a query.
 */
function validateMatcher(matcher: string): void {
  const separator = matcher.indexOf("=");
  const label = matcher.slice(0, separator);
  const value = matcher.slice(separator + 1);
  if (
    separator <= 0 ||
    !labelNamePattern.test(label) ||
    !/^"(?:[^"\\]|\\.)*"$/u.test(value)
  ) {
    throw new Error("Invalid PromQL scope matcher");
  }
}

export function addSeriesMatchers(
  query: string,
  matchers: readonly string[],
): string {
  if (matchers.length === 0) return query;
  for (const matcher of matchers) validateMatcher(matcher);
  const scope = matchers.join(",");

  let output = "";
  let index = 0;
  while (index < query.length) {
    const char = query[index] ?? "";

    if (char === '"' || char === "'" || char === "`") {
      const end = skipString(query, index);
      output += query.slice(index, end);
      index = end;
      continue;
    }

    if (char === "[") {
      // Range and subquery durations hold no series selector.
      const end = matchingBracket(query, index) + 1;
      output += query.slice(index, end);
      index = end;
      continue;
    }

    if (char === "{") {
      // A selector with no metric name, for example `{__name__="up"}`.
      const end = matchingBracket(query, index) + 1;
      output += scopedBlock(query.slice(index, end), scope);
      index = end;
      continue;
    }

    if (/[0-9.]/u.test(char)) {
      // Numbers and durations (`0.95`, `1e-12`, `5m` after `offset`).
      let end = index + 1;
      while (end < query.length && /[0-9a-zA-Z_.+-]/u.test(query[end] ?? "")) {
        const previous = query[end - 1] ?? "";
        const current = query[end] ?? "";
        if ((current === "+" || current === "-") && !/[eE]/u.test(previous)) {
          break;
        }
        end += 1;
      }
      output += query.slice(index, end);
      index = end;
      continue;
    }

    if (isIdentifierStart(char)) {
      let end = index + 1;
      while (end < query.length && isIdentifierPart(query[end] ?? "")) {
        end += 1;
      }
      const identifier = query.slice(index, end);
      const lower = identifier.toLowerCase();
      const next = nextNonSpace(query, end);
      const nextChar = query[next] ?? "";

      if (labelListKeywords.has(lower)) {
        output += query.slice(index, next);
        index = next;
        if (nextChar === "(") {
          const close = matchingBracket(query, next) + 1;
          output += query.slice(next, close);
          index = close;
        }
        continue;
      }

      if (
        nonSelectorKeywords.has(lower) ||
        aggregationOperators.has(lower) ||
        nextChar === "("
      ) {
        output += identifier;
        index = end;
        continue;
      }

      // A metric name: scope its selector block, or add one.
      if (nextChar === "{") {
        const close = matchingBracket(query, next) + 1;
        output += identifier + scopedBlock(query.slice(next, close), scope);
        index = close;
      } else {
        output += `${identifier}{${scope}}`;
        index = end;
      }
      continue;
    }

    output += char;
    index += 1;
  }
  return output;
}
