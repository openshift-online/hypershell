/**
 * Test-only PromQL evaluator for the aggregation forms the BFF builds
 * (OBS-GMD-10). It evaluates instant vector selectors with `=`, `!=`, `=~`,
 * and `!~` matchers, and the aggregations `sum`, `max`, `min`, `count` with
 * optional `by (...)` against fixture series. Any other expression fails the
 * test, so a query form the evaluator cannot read is never silently passed.
 */

export interface FixtureSeries {
  labels: Record<string, string>;
  value: number;
}

export interface EvaluatedSample {
  labels: Record<string, string>;
  value: number;
}

type Token =
  | { kind: "ident"; value: string }
  | { kind: "string"; value: string }
  | { kind: "op"; value: string }
  | { kind: "punct"; value: string };

function tokenize(query: string): Token[] {
  const tokens: Token[] = [];
  let index = 0;
  while (index < query.length) {
    const char = query[index] ?? "";
    if (/\s/u.test(char)) {
      index += 1;
      continue;
    }
    if (/[a-zA-Z_:]/u.test(char)) {
      let end = index + 1;
      while (end < query.length && /[a-zA-Z0-9_:]/u.test(query[end] ?? "")) {
        end += 1;
      }
      tokens.push({ kind: "ident", value: query.slice(index, end) });
      index = end;
      continue;
    }
    if (char === '"') {
      let end = index + 1;
      let value = "";
      while (end < query.length && query[end] !== '"') {
        if (query[end] === "\\") {
          value += query[end + 1] ?? "";
          end += 2;
          continue;
        }
        value += query[end] ?? "";
        end += 1;
      }
      tokens.push({ kind: "string", value });
      index = end + 1;
      continue;
    }
    const twoChar = query.slice(index, index + 2);
    if (twoChar === "=~" || twoChar === "!=" || twoChar === "!~") {
      tokens.push({ kind: "op", value: twoChar });
      index += 2;
      continue;
    }
    if (char === "=") {
      tokens.push({ kind: "op", value: "=" });
      index += 1;
      continue;
    }
    if ("(){},".includes(char)) {
      tokens.push({ kind: "punct", value: char });
      index += 1;
      continue;
    }
    throw new Error(`promql-eval: unsupported character ${char} in ${query}`);
  }
  return tokens;
}

const aggregations = new Set(["sum", "max", "min", "count"]);

class Parser {
  private position = 0;

  constructor(
    private readonly tokens: Token[],
    private readonly query: string,
  ) {}

  parse(series: readonly FixtureSeries[]): EvaluatedSample[] {
    const result = this.expression(series);
    if (this.position !== this.tokens.length) {
      this.fail();
    }
    return result;
  }

  private fail(): never {
    throw new Error(`promql-eval: unsupported expression ${this.query}`);
  }

  private peek(): Token | undefined {
    return this.tokens[this.position];
  }

  private next(): Token {
    const token = this.tokens[this.position];
    if (!token) this.fail();
    this.position += 1;
    return token;
  }

  private expect(value: string): void {
    const token = this.next();
    if (token.value !== value) this.fail();
  }

  private labelList(): string[] {
    this.expect("(");
    const labels: string[] = [];
    while (this.peek()?.value !== ")") {
      const token = this.next();
      if (token.kind !== "ident") this.fail();
      labels.push(token.value);
      if (this.peek()?.value === ",") this.next();
    }
    this.expect(")");
    return labels;
  }

  private expression(series: readonly FixtureSeries[]): EvaluatedSample[] {
    const token = this.next();
    if (token.kind !== "ident") this.fail();
    if (aggregations.has(token.value) && this.peek()?.value !== "{") {
      let by: string[] | undefined;
      if (this.peek()?.value === "by") {
        this.next();
        by = this.labelList();
      }
      this.expect("(");
      const inner = this.expression(series);
      this.expect(")");
      if (this.peek()?.value === "by") {
        if (by) this.fail();
        this.next();
        by = this.labelList();
      }
      return aggregate(token.value, by ?? [], inner);
    }
    return this.selector(token.value, series);
  }

  private selector(
    metric: string,
    series: readonly FixtureSeries[],
  ): EvaluatedSample[] {
    const matchers: { label: string; op: string; value: string }[] = [
      { label: "__name__", op: "=", value: metric },
    ];
    if (this.peek()?.value === "{") {
      this.next();
      while (this.peek()?.value !== "}") {
        const label = this.next();
        const op = this.next();
        const value = this.next();
        if (
          label.kind !== "ident" ||
          op.kind !== "op" ||
          value.kind !== "string"
        ) {
          this.fail();
        }
        matchers.push({ label: label.value, op: op.value, value: value.value });
        if (this.peek()?.value === ",") this.next();
      }
      this.expect("}");
    }
    return series
      .filter((entry) =>
        matchers.every(({ label, op, value }) => {
          const actual = entry.labels[label] ?? "";
          switch (op) {
            case "=":
              return actual === value;
            case "!=":
              return actual !== value;
            case "=~":
              return new RegExp(`^(?:${value})$`, "u").test(actual);
            case "!~":
              return !new RegExp(`^(?:${value})$`, "u").test(actual);
            default:
              return false;
          }
        }),
      )
      .map((entry) => {
        const labels = { ...entry.labels };
        delete labels.__name__;
        return { labels, value: entry.value };
      });
  }
}

function aggregate(
  operator: string,
  by: readonly string[],
  samples: readonly EvaluatedSample[],
): EvaluatedSample[] {
  const groups = new Map<string, EvaluatedSample>();
  for (const sample of samples) {
    const labels = Object.fromEntries(
      by
        .filter((label) => sample.labels[label] !== undefined)
        .map((label) => [label, sample.labels[label] ?? ""]),
    );
    const key = JSON.stringify(by.map((label) => labels[label] ?? ""));
    const existing = groups.get(key);
    const value = operator === "count" ? 1 : sample.value;
    if (!existing) {
      groups.set(key, { labels, value });
      continue;
    }
    switch (operator) {
      case "sum":
      case "count":
        existing.value += value;
        break;
      case "max":
        existing.value = Math.max(existing.value, value);
        break;
      case "min":
        existing.value = Math.min(existing.value, value);
        break;
      default:
        throw new Error(`promql-eval: unsupported aggregation ${operator}`);
    }
  }
  return [...groups.values()];
}

/** Evaluate `query` against `series`, where each series names its metric in `__name__`. */
export function evaluatePromql(
  query: string,
  series: readonly FixtureSeries[],
): EvaluatedSample[] {
  return new Parser(tokenize(query), query).parse(series);
}

/** Evaluate a query that must return exactly one sample, and return its value. */
export function evaluatePromqlScalar(
  query: string,
  series: readonly FixtureSeries[],
): number {
  const result = evaluatePromql(query, series);
  if (result.length !== 1) {
    throw new Error(
      `promql-eval: expected one sample for ${query}, got ${String(result.length)}`,
    );
  }
  return result[0]?.value ?? Number.NaN;
}
