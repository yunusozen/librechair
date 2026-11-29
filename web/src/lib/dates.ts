/**
 * Date helpers. Conventions:
 * - "date" values are plain calendar days ("2027-04-12") and are never shifted by time zones.
 * - "date-time" values are ISO instants; they are displayed in the conference time zone.
 */

const LOCALE = "en-GB";

function dayToDate(day: string): Date {
  return new Date(`${day.slice(0, 10)}T00:00:00Z`);
}

/** "12 April 2027" for a calendar day. */
export function formatDay(day: string | null | undefined, opts: Intl.DateTimeFormatOptions = {}): string {
  if (!day) return "—";
  return new Intl.DateTimeFormat(LOCALE, { day: "numeric", month: "long", year: "numeric", timeZone: "UTC", ...opts }).format(dayToDate(day));
}

/** "12–14 April 2027" (or a single day when only one end is known). */
export function formatDayRange(start: string | null | undefined, end: string | null | undefined): string {
  if (start && end) {
    if (start === end) return formatDay(start);
    const f = new Intl.DateTimeFormat(LOCALE, { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });
    return f.formatRange(dayToDate(start), dayToDate(end));
  }
  if (start || end) return formatDay(start ?? end);
  return "Dates to be announced";
}

/** "15 March 2027, 23:59 GMT+3" in the given IANA zone. */
export function formatInstant(iso: string | null | undefined, timeZone: string): string {
  if (!iso) return "—";
  try {
    return new Intl.DateTimeFormat(LOCALE, {
      day: "numeric",
      month: "long",
      year: "numeric",
      hour: "2-digit",
      minute: "2-digit",
      timeZone,
      timeZoneName: "short",
    }).format(new Date(iso));
  } catch {
    return new Date(iso).toUTCString();
  }
}

/** Short absolute date-time without zone, e.g. for tables ("3 Feb 2027, 10:15") in the viewer's zone. */
export function formatTimestamp(iso: string | null | undefined): string {
  if (!iso) return "—";
  return new Intl.DateTimeFormat(LOCALE, { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" }).format(new Date(iso));
}

/** Countdown-ish text for a deadline: "closes in 12 days", "closes in 5 hours", "closed". */
export function deadlineText(iso: string | null | undefined, now = Date.now()): string | null {
  if (!iso) return null;
  const diff = new Date(iso).getTime() - now;
  if (diff <= 0) return "closed";
  const hours = Math.ceil(diff / 3_600_000);
  if (hours < 48) return hours <= 1 ? "closes within the hour" : `closes in ${hours} hours`;
  return `closes in ${Math.floor(diff / 86_400_000)} days`;
}

/** Offset (ms) of `timeZone` from UTC at the given instant. */
function zoneOffset(ms: number, timeZone: string): number {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone,
    hourCycle: "h23",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  }).formatToParts(new Date(ms));
  const get = (t: string) => Number(parts.find((p) => p.type === t)?.value);
  const asUtc = Date.UTC(get("year"), get("month") - 1, get("day"), get("hour"), get("minute"), get("second"));
  return asUtc - Math.floor(ms / 1000) * 1000;
}

/** ISO instant -> value for <input type="datetime-local"> showing wall-clock time in `timeZone`. */
export function isoToLocalInput(iso: string | null | undefined, timeZone: string): string {
  if (!iso) return "";
  const ms = new Date(iso).getTime();
  if (Number.isNaN(ms)) return "";
  let offset = 0;
  try {
    offset = zoneOffset(ms, timeZone);
  } catch {
    /* unknown zone: treat as UTC */
  }
  return new Date(ms + offset).toISOString().slice(0, 16);
}

/** <input type="datetime-local"> value interpreted as wall-clock time in `timeZone` -> ISO instant (or null if empty). */
export function localInputToIso(value: string | null | undefined, timeZone: string): string | null {
  if (!value) return null;
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(value);
  if (!m) return null;
  const wall = Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5]);
  try {
    let guess = wall - zoneOffset(wall, timeZone);
    guess = wall - zoneOffset(guess, timeZone); // second pass handles DST transitions
    return new Date(guess).toISOString();
  } catch {
    return new Date(wall).toISOString();
  }
}

/** Empty string -> null for optional calendar-day inputs. */
export function dayOrNull(value: string | null | undefined): string | null {
  return value ? value.slice(0, 10) : null;
}

/** Adds whole days (may be negative) to a calendar day. */
export function addDays(day: string, days: number): string {
  const d = dayToDate(day);
  d.setUTCDate(d.getUTCDate() + days);
  return d.toISOString().slice(0, 10);
}

/** Adds whole years to a calendar day (29 Feb rolls to 1 Mar). */
export function addYears(day: string, years: number): string {
  const d = dayToDate(day);
  d.setUTCFullYear(d.getUTCFullYear() + years);
  return d.toISOString().slice(0, 10);
}

/** Number of days from `a` to `b`. */
export function daysBetween(a: string, b: string): number {
  return Math.round((dayToDate(b).getTime() - dayToDate(a).getTime()) / 86_400_000);
}

const COMMON_ZONES = [
  "UTC",
  "Europe/Istanbul",
  "Europe/London",
  "Europe/Lisbon",
  "Europe/Paris",
  "Europe/Berlin",
  "Europe/Madrid",
  "Europe/Rome",
  "Europe/Amsterdam",
  "Europe/Athens",
  "Europe/Kyiv",
  "Europe/Moscow",
  "Africa/Cairo",
  "Africa/Lagos",
  "Africa/Johannesburg",
  "Asia/Dubai",
  "Asia/Tehran",
  "Asia/Karachi",
  "Asia/Kolkata",
  "Asia/Dhaka",
  "Asia/Bangkok",
  "Asia/Singapore",
  "Asia/Shanghai",
  "Asia/Seoul",
  "Asia/Tokyo",
  "Australia/Sydney",
  "Pacific/Auckland",
  "America/Sao_Paulo",
  "America/New_York",
  "America/Chicago",
  "America/Denver",
  "America/Los_Angeles",
  "America/Mexico_City",
  "America/Toronto",
];

/** Time zone choices: a curated common list plus every zone the browser knows. */
export function timeZoneOptions(current?: string): { common: string[]; all: string[] } {
  let all: string[] = [];
  try {
    all = Intl.supportedValuesOf("timeZone").filter((z) => !COMMON_ZONES.includes(z));
  } catch {
    /* older browser */
  }
  const common = [...COMMON_ZONES];
  if (current && !common.includes(current) && !all.includes(current)) common.push(current);
  return { common, all };
}
