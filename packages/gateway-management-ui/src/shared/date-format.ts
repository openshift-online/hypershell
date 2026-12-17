import { type IntlShape } from "react-intl";

import { messages } from "../messages";

/**
 * The console date and time format (WEB-I18N-01,
 * `patterns/foundations/content-and-data.md`). Every date goes through `Intl`
 * so the pseudo-locale and right-to-left locales work.
 */
export const dateFormatOptions: Intl.DateTimeFormatOptions = {
  dateStyle: "medium",
};

/**
 * `Intl` does not accept `timeZoneName` together with `dateStyle`, so a value
 * with a time of day names the medium date components explicitly.
 */
export const dateTimeFormatOptions: Intl.DateTimeFormatOptions = {
  day: "numeric",
  hour: "numeric",
  minute: "2-digit",
  month: "short",
  timeZoneName: "short",
  year: "numeric",
};

/**
 * The date-and-time format with seconds: the same options plus
 * `second: "2-digit"`. Use it only where the owning spec records why users
 * must tell apart values within the same minute (WEB-I18N-01), for example the
 * gateway Created value (WEB-GLIS-02).
 */
export const dateTimeWithSecondsFormatOptions: Intl.DateTimeFormatOptions = {
  ...dateTimeFormatOptions,
  second: "2-digit",
};

export type DateInput = Date | number | string | null | undefined;

/** Parses a date value, or returns `undefined` when it is missing or invalid. */
export function parseDateValue(value: DateInput): Date | undefined {
  if (value === null || value === undefined || value === "") {
    return undefined;
  }
  const date = value instanceof Date ? value : new Date(value);
  return Number.isNaN(date.getTime()) ? undefined : date;
}

/**
 * Formats a date-only value as the localized medium date, for example
 * `Oct 5, 2026`. A missing or invalid value is the localized Unknown value.
 */
export function formatDate(intl: IntlShape, value: DateInput): string {
  const date = parseDateValue(value);
  return date === undefined
    ? intl.formatMessage(messages.unknownValue)
    : intl.formatDate(date, dateFormatOptions);
}

/**
 * Formats a value with a time of day as the localized medium date and time
 * with the time zone, for example `Oct 5, 2026, 9:35 PM UTC`. A missing or
 * invalid value is the localized Unknown value.
 */
export function formatDateTime(intl: IntlShape, value: DateInput): string {
  const date = parseDateValue(value);
  return date === undefined
    ? intl.formatMessage(messages.unknownValue)
    : intl.formatDate(date, dateTimeFormatOptions);
}

/**
 * Formats a value with a time of day as the localized medium date and time to
 * the second with the time zone, for example `Oct 5, 2026, 9:35:25 PM UTC`.
 * A missing or invalid value is the localized Unknown value.
 */
export function formatDateTimeWithSeconds(
  intl: IntlShape,
  value: DateInput,
): string {
  const date = parseDateValue(value);
  return date === undefined
    ? intl.formatMessage(messages.unknownValue)
    : intl.formatDate(date, dateTimeWithSecondsFormatOptions);
}
