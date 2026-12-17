import { createIntl } from "react-intl";
import { describe, expect, it } from "vitest";

import {
  dateTimeFormatOptions,
  dateTimeWithSecondsFormatOptions,
  formatDate,
  formatDateTime,
  formatDateTimeWithSeconds,
  parseDateValue,
} from "./date-format";

const intl = createIntl({ locale: "en", timeZone: "UTC" });

// Some ICU versions put a narrow no-break space before the day period.
const normalizeSpaces = (value: string) => value.replace(/\s/gu, " ");

describe("shared date format (WEB-I18N-01)", () => {
  // Verifies: WEB-I18N-01
  it("formats a date-only value as the localized medium date", () => {
    expect(formatDate(intl, "2026-10-05T21:35:00Z")).toBe("Oct 5, 2026");
    expect(formatDate(intl, new Date("2026-10-05T21:35:00Z"))).toBe(
      "Oct 5, 2026",
    );
  });

  // Verifies: WEB-I18N-01.01
  it("formats a time of day with its time zone", () => {
    const value = formatDateTime(intl, "2026-10-05T21:35:00Z");
    expect(normalizeSpaces(value)).toBe("Oct 5, 2026, 9:35 PM UTC");
  });

  // Verifies: WEB-I18N-01.04
  it("adds seconds to the shared format and keeps the time zone", () => {
    expect(dateTimeWithSecondsFormatOptions).toEqual({
      ...dateTimeFormatOptions,
      second: "2-digit",
    });
    const instant = "2026-10-05T21:35:25Z";
    expect(normalizeSpaces(formatDateTimeWithSeconds(intl, instant))).toBe(
      "Oct 5, 2026, 9:35:25 PM UTC",
    );
    // A value without a recorded seconds reason stays at minute precision.
    expect(normalizeSpaces(formatDateTime(intl, instant))).toBe(
      "Oct 5, 2026, 9:35 PM UTC",
    );
  });

  // Verifies: WEB-I18N-01.02
  it.each([undefined, null, "", "not-a-date"])(
    "shows Unknown for the missing or invalid value %s",
    (value) => {
      expect(formatDate(intl, value)).toBe("Unknown");
      expect(formatDateTime(intl, value)).toBe("Unknown");
      expect(formatDateTimeWithSeconds(intl, value)).toBe("Unknown");
    },
  );

  it("parses only valid dates", () => {
    expect(parseDateValue("not-a-date")).toBeUndefined();
    expect(parseDateValue(0)?.toISOString()).toBe("1970-01-01T00:00:00.000Z");
  });
});
