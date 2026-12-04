export const LIFE_PULSE_CALENDAR_MAX_FILES = 4;
export const LIFE_PULSE_CALENDAR_MAX_FILE_BYTES = 1 << 20;
export const LIFE_PULSE_CALENDAR_MAX_TOTAL_BYTES = 4 << 20;
export const LIFE_PULSE_CALENDAR_MAX_EVENTS_PER_FILE = 100;
export const LIFE_PULSE_CALENDAR_MAX_TOTAL_EVENTS = 400;

export type LifePulseCalendarStatus = "confirmed" | "tentative" | "cancelled" | "unknown";

export type LifePulseCalendarEvent = {
  id: string;
  title: string;
  location: string;
  startsAt: string;
  endsAt: string;
  sourceDigest: string;
  uidFingerprint: string;
  sequence: number | null;
  status: LifePulseCalendarStatus;
  recurring: boolean;
  transparent?: boolean;
  sourceProvider?: "google_calendar";
  startDate: string;
  startTime: string;
  timeZone: string;
  durationMinutes: number | null;
  eligibleForPlan: boolean;
  planEligibilityReason: string;
};

export type ParsedLifePulseCalendarFile = {
  digest: string;
  sizeBytes: number;
  events: LifePulseCalendarEvent[];
};

export type LifePulseCalendarFileLike = {
  size: number;
  arrayBuffer(): Promise<ArrayBuffer>;
};

export type LifePulseCalendarDigest = (bytes: Uint8Array) => Promise<string>;

type CalendarProperty = { name: string; value: string; parameters: Map<string, string> };
type MutableCalendarEvent = {
  title?: string;
  location?: string;
  startsAt?: string;
  endsAt?: string;
  uid?: string;
  sequence?: number;
  status: LifePulseCalendarStatus;
  statusSeen?: boolean;
  recurring: boolean;
  allDay?: boolean;
  endAllDay?: boolean;
  transparent: boolean;
  transparencySeen?: boolean;
};

export async function parseLifePulseCalendarFiles(
  files: readonly LifePulseCalendarFileLike[],
  existingFiles: readonly ParsedLifePulseCalendarFile[] = [],
  digestBytes: LifePulseCalendarDigest = sha256Hex,
  displayTimeZone = Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC",
): Promise<ParsedLifePulseCalendarFile[]> {
  if (files.length === 0) return [];
  if (existingFiles.length + files.length > LIFE_PULSE_CALENDAR_MAX_FILES) {
    throw new Error(`Choose no more than ${LIFE_PULSE_CALENDAR_MAX_FILES} calendar files.`);
  }

  const incomingBytes = files.reduce((sum, file) => sum + file.size, 0);
  const existingBytes = existingFiles.reduce((sum, file) => sum + file.sizeBytes, 0);
  if (files.some((file) => !Number.isSafeInteger(file.size) || file.size <= 0 || file.size > LIFE_PULSE_CALENDAR_MAX_FILE_BYTES)) {
    throw new Error("Each calendar file must contain between 1 byte and 1 MiB.");
  }
  if (incomingBytes + existingBytes > LIFE_PULSE_CALENDAR_MAX_TOTAL_BYTES) {
    throw new Error("The selected calendar files exceed the 4 MiB total limit.");
  }

  const seenDigests = new Set(existingFiles.map((file) => file.digest));
  const parsedFiles: ParsedLifePulseCalendarFile[] = [];
  let totalEvents = existingFiles.reduce((sum, file) => sum + file.events.length, 0);
  for (const file of files) {
    const bytes = new Uint8Array(await file.arrayBuffer());
    if (bytes.byteLength !== file.size) throw new Error("A calendar file changed while it was being read.");
    const digest = await digestBytes(bytes);
    if (!/^[0-9a-f]{64}$/u.test(digest)) throw new Error("A calendar file could not be fingerprinted safely.");
    if (seenDigests.has(digest)) throw new Error("That calendar file is already loaded. Duplicate file contents are not added.");
    seenDigests.add(digest);

    let text: string;
    try {
      text = new TextDecoder("utf-8", { fatal: true }).decode(bytes);
    } catch {
      throw new Error("Calendar files must be valid UTF-8 iCalendar text.");
    }
    const events = await parseICalendarText(text, digest, displayTimeZone);
    if (events.length > LIFE_PULSE_CALENDAR_MAX_EVENTS_PER_FILE) {
      throw new Error(`Each calendar file may contain no more than ${LIFE_PULSE_CALENDAR_MAX_EVENTS_PER_FILE} events.`);
    }
    totalEvents += events.length;
    if (totalEvents > LIFE_PULSE_CALENDAR_MAX_TOTAL_EVENTS) {
      throw new Error(`The selected calendars may contain no more than ${LIFE_PULSE_CALENDAR_MAX_TOTAL_EVENTS} events in total.`);
    }
    parsedFiles.push({ digest, sizeBytes: bytes.byteLength, events });
  }
  return parsedFiles;
}

function sha256Hex(bytes: Uint8Array): Promise<string> {
  if (!globalThis.crypto?.subtle) throw new Error("Secure local calendar fingerprinting is unavailable in this browser.");
  const digestInput = new ArrayBuffer(bytes.byteLength);
  new Uint8Array(digestInput).set(bytes);
  return globalThis.crypto.subtle.digest("SHA-256", digestInput).then((digest) =>
    Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("")
  );
}

async function parseICalendarText(text: string, sourceDigest: string, displayTimeZone: string): Promise<LifePulseCalendarEvent[]> {
  if (text.includes("\0")) throw new Error("Calendar files cannot contain NUL characters.");
  const logicalLines: string[] = [];
  for (const line of text.replace(/^\uFEFF/u, "").split(/\r\n|\n|\r/u)) {
    if (line.startsWith(" ") || line.startsWith("\t")) {
      if (logicalLines.length === 0) throw new Error("The calendar file has an invalid folded line.");
      logicalLines[logicalLines.length - 1] += line.slice(1);
    } else {
      logicalLines.push(line);
    }
    if (logicalLines.length > 20000 || logicalLines.at(-1)!.length > 32768) {
      throw new Error("The calendar file exceeds a safe parsing limit.");
    }
  }

  const stack: string[] = [];
  const events: LifePulseCalendarEvent[] = [];
  let currentEvent: MutableCalendarEvent | null = null;
  let sawCalendar = false;
  let closedCalendar = false;
  for (const line of logicalLines) {
    if (line === "") continue;
    const property = parseCalendarProperty(line);
    if (property.name === "BEGIN") {
      const component = property.value.toUpperCase();
      if (stack.length === 0) {
        if (component !== "VCALENDAR" || sawCalendar || closedCalendar) throw new Error("The file must contain one iCalendar VCALENDAR.");
        sawCalendar = true;
      } else if (stack.at(-1) === "VEVENT") {
        if (component === "VEVENT" || component === "VCALENDAR") throw new Error("The calendar file has a nested event or calendar.");
      } else if (component === "VCALENDAR") {
        throw new Error("The calendar file has a nested calendar.");
      }
      if (component === "VEVENT") {
        if (stack.at(-1) !== "VCALENDAR") throw new Error("Calendar events must be direct children of VCALENDAR.");
        currentEvent = { status: "confirmed", recurring: false, transparent: false };
      }
      stack.push(component);
      continue;
    }
    if (property.name === "END") {
      const component = property.value.toUpperCase();
      if (stack.at(-1) !== component) throw new Error("The calendar file has mismatched component boundaries.");
      stack.pop();
      if (component === "VEVENT") {
        if (!currentEvent?.title && currentEvent?.status !== "cancelled") throw new Error("Every calendar event needs a summary.");
        if (currentEvent?.allDay !== undefined && currentEvent?.endAllDay !== undefined && currentEvent.allDay !== currentEvent.endAllDay) {
          throw new Error("A calendar event must use the same date or date-time form for DTSTART and DTEND.");
        }
        const startsAt = currentEvent.startsAt ?? "";
        const startParts = parseCalendarPlanStart(startsAt, displayTimeZone);
        const startEpoch = calendarValueEpoch(startsAt, displayTimeZone);
        const endEpoch = calendarValueEpoch(currentEvent.endsAt ?? "", displayTimeZone);
        if (currentEvent.allDay && startEpoch !== null && endEpoch !== null && endEpoch <= startEpoch) {
          throw new Error("An all-day calendar event must have a positive date interval; DTEND is exclusive.");
        }
        const durationMinutes = !currentEvent.allDay && startEpoch !== null && endEpoch !== null && endEpoch > startEpoch
          ? Math.min(1440, Math.max(1, Math.round((endEpoch - startEpoch) / 60_000)))
          : null;
        const uidFingerprint = currentEvent.uid ? await sha256Hex(new TextEncoder().encode(currentEvent.uid)) : "";
        const eligibility = calendarPlanEligibility(currentEvent, startParts);
        events.push({
          id: `${sourceDigest}:${events.length + 1}`,
          title: currentEvent.title ?? "Canceled event",
          location: currentEvent.location ?? "",
          startsAt,
          endsAt: currentEvent.endsAt ?? "",
          sourceDigest,
          uidFingerprint,
          sequence: currentEvent.sequence ?? 0,
          status: currentEvent.status,
          recurring: currentEvent.recurring,
          transparent: currentEvent.transparent,
          startDate: startParts?.date ?? "",
          startTime: startParts?.time ?? "",
          timeZone: startParts?.timeZone ?? "",
          durationMinutes,
          eligibleForPlan: eligibility === "",
          planEligibilityReason: eligibility,
        });
        currentEvent = null;
        if (events.length > LIFE_PULSE_CALENDAR_MAX_EVENTS_PER_FILE) {
          throw new Error(`Each calendar file may contain no more than ${LIFE_PULSE_CALENDAR_MAX_EVENTS_PER_FILE} events.`);
        }
      } else if (component === "VCALENDAR") {
        closedCalendar = true;
      }
      continue;
    }
    if (stack.at(-1) === "VEVENT") projectEventProperty(property, currentEvent!);
  }
  if (!sawCalendar || !closedCalendar || stack.length !== 0 || currentEvent !== null) {
    throw new Error("The calendar file is incomplete or is not a valid iCalendar calendar.");
  }
  const uidCounts = new Map<string, number>();
  for (const event of events) {
    if (event.uidFingerprint) uidCounts.set(event.uidFingerprint, (uidCounts.get(event.uidFingerprint) ?? 0) + 1);
  }
  return events.map((event) => !event.uidFingerprint || uidCounts.get(event.uidFingerprint) === 1
    ? event
    : { ...event, eligibleForPlan: false, planEligibilityReason: "This file contains more than one revision with the same event identifier." });
}

function parseCalendarPlanStart(value: string, displayTimeZone: string): { date: string; time: string; timeZone: string } | null {
  const dateOnly = /^(\d{4}-\d{2}-\d{2})$/u.exec(value);
  if (dateOnly) return { date: dateOnly[1], time: "", timeZone: "All day" };
  const dateTime = /^(\d{4}-\d{2}-\d{2}) (\d{2}:\d{2}) (UTC|local time|[\p{L}\p{N}_./+-]{1,100})$/u.exec(value);
  if (!dateTime) return null;
  const [, sourceDate, sourceTime, sourceTimeZone] = dateTime;
  const epoch = calendarValueEpoch(value, displayTimeZone);
  if (sourceTimeZone === "local time") return { date: sourceDate, time: sourceTime, timeZone: displayTimeZone };
  if (epoch === null) return { date: sourceDate, time: sourceTime, timeZone: sourceTimeZone };
  const local = formatCalendarInstant(epoch, displayTimeZone);
  return local ? { ...local, timeZone: displayTimeZone } : { date: sourceDate, time: sourceTime, timeZone: sourceTimeZone };
}

function calendarValueEpoch(value: string, localTimeZone: string): number | null {
  const dateOnly = /^(\d{4})-(\d{2})-(\d{2})$/u.exec(value);
  if (dateOnly) {
    const [, year, month, day] = dateOnly;
    const utc = Date.UTC(Number(year), Number(month) - 1, Number(day));
    const parsed = new Date(utc);
    return parsed.getUTCFullYear() === Number(year) && parsed.getUTCMonth() === Number(month) - 1 && parsed.getUTCDate() === Number(day) ? utc : null;
  }
  const match = /^(\d{4})-(\d{2})-(\d{2}) (\d{2}):(\d{2}) (UTC|local time|[\p{L}\p{N}_./+-]{1,100})$/u.exec(value);
  if (!match) return null;
  const [, year, month, day, hour, minute, sourceTimeZone] = match;
  const desiredLocal = Date.UTC(Number(year), Number(month) - 1, Number(day), Number(hour), Number(minute));
  if (sourceTimeZone === "UTC") return desiredLocal;
  const timeZone = sourceTimeZone === "local time" ? localTimeZone : sourceTimeZone;
  try {
    const formatter = new Intl.DateTimeFormat("en-US", {
      timeZone,
      year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23",
    });
    let candidate = desiredLocal;
    for (let attempt = 0; attempt < 4; attempt += 1) {
      const parts = Object.fromEntries(formatter.formatToParts(new Date(candidate)).map((part) => [part.type, part.value]));
      const observed = Date.UTC(Number(parts.year), Number(parts.month) - 1, Number(parts.day), Number(parts.hour), Number(parts.minute), Number(parts.second));
      const correction = desiredLocal - observed;
      if (correction === 0) return candidate;
      candidate += correction;
    }
  } catch {
    return null;
  }
  return null;
}

function formatCalendarInstant(epoch: number, timeZone: string): { date: string; time: string } | null {
  try {
    const parts = Object.fromEntries(new Intl.DateTimeFormat("en-US", {
      timeZone, year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
    }).formatToParts(new Date(epoch)).map((part) => [part.type, part.value]));
    return { date: `${parts.year}-${parts.month}-${parts.day}`, time: `${parts.hour}:${parts.minute}` };
  } catch {
    return null;
  }
}

function calendarPlanEligibility(event: MutableCalendarEvent, start: { date: string; time: string; timeZone: string } | null): string {
  if (!event.uid) return "The calendar event has no stable UID to cite across revisions.";
  if (event.recurring) return "Recurring calendar entries are not supported for a single-event plan proposal.";
  if (event.status === "cancelled") return "The calendar marks this event canceled.";
  if (event.status !== "confirmed") return "Only confirmed calendar events can be proposed into Today.";
  if (!start) return "The event has no supported start date or time.";
  if (start.timeZone === "All day") {
    if (event.transparent) return "";
    return "All-day occupancy is not modeled in Today. This entry may block the full date; review the source and do not assume the day is available.";
  }
  if (event.transparent) return "This timed calendar entry is transparent and remains a source note; only transparent all-day entries can be added as date-only plan notes.";
  if (start.time && !isValidCalendarTimeZone(start.timeZone)) return "The event time zone cannot be converted to the browser’s local planning time zone safely.";
  return "";
}

function isValidCalendarTimeZone(value: string): boolean {
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: value });
    return true;
  } catch {
    return false;
  }
}

function parseCalendarProperty(line: string): CalendarProperty {
  let quoted = false;
  let colonIndex = -1;
  for (let index = 0; index < line.length; index += 1) {
    if (line[index] === '"') quoted = !quoted;
    else if (line[index] === ":" && !quoted) {
      colonIndex = index;
      break;
    }
  }
  if (colonIndex <= 0) throw new Error("The calendar file contains a malformed property line.");
  const header = line.slice(0, colonIndex);
  const [rawName, ...rawParameters] = header.split(";");
  if (!/^[A-Za-z0-9-]{1,64}$/u.test(rawName)) throw new Error("The calendar file contains an invalid property name.");
  const parameters = new Map<string, string>();
  for (const rawParameter of rawParameters) {
    const separator = rawParameter.indexOf("=");
    if (separator <= 0) continue;
    const name = rawParameter.slice(0, separator).toUpperCase();
    if (!/^[A-Z0-9-]{1,64}$/u.test(name)) continue;
    let value = rawParameter.slice(separator + 1).trim();
    if (value.startsWith('"') && value.endsWith('"')) value = value.slice(1, -1);
    if (name === "TZID" || name === "VALUE") parameters.set(name, value);
  }
  return { name: rawName.toUpperCase(), value: line.slice(colonIndex + 1), parameters };
}

function projectEventProperty(property: CalendarProperty, event: MutableCalendarEvent): void {
  if (property.name === "UID") {
    if (event.uid !== undefined) throw new Error("A calendar event contains more than one UID.");
    event.uid = projectCalendarText(property.value, 512);
    if (!event.uid) throw new Error("A calendar event UID cannot be empty.");
    return;
  }
  if (property.name === "SEQUENCE") {
    if (event.sequence !== undefined) throw new Error("A calendar event contains more than one sequence number.");
    if (!/^(0|[1-9]\d{0,8})$/u.test(property.value.trim())) throw new Error("A calendar event has an invalid sequence number.");
    event.sequence = Number(property.value.trim());
    return;
  }
  if (property.name === "STATUS") {
    const status = property.value.trim().toUpperCase();
    if (event.statusSeen) throw new Error("A calendar event contains more than one status.");
    event.statusSeen = true;
    event.status = status === "CONFIRMED" ? "confirmed" : status === "TENTATIVE" ? "tentative" : status === "CANCELLED" ? "cancelled" : "unknown";
    return;
  }
  if (property.name === "TRANSP") {
    if (event.transparencySeen) throw new Error("A calendar event contains more than one transparency value.");
    event.transparencySeen = true;
    const transparency = property.value.trim().toUpperCase();
    if (transparency !== "OPAQUE" && transparency !== "TRANSPARENT") throw new Error("A calendar event has an unsupported transparency value.");
    event.transparent = transparency === "TRANSPARENT";
    return;
  }
  if (["RRULE", "RDATE", "EXDATE", "RECURRENCE-ID"].includes(property.name)) {
    event.recurring = true;
    return;
  }
  if (property.name === "SUMMARY") {
    if (event.title !== undefined) throw new Error("A calendar event contains more than one summary.");
    event.title = projectCalendarText(property.value, 200);
    if (!event.title) throw new Error("Every calendar event needs a summary.");
    return;
  }
  if (property.name === "LOCATION") {
    if (event.location !== undefined) throw new Error("A calendar event contains more than one location.");
    event.location = projectCalendarText(property.value, 200);
    return;
  }
  if (property.name === "DTSTART" || property.name === "DTEND") {
    const key = property.name === "DTSTART" ? "startsAt" : "endsAt";
    if (event[key] !== undefined) throw new Error(`A calendar event contains more than one ${property.name}.`);
    event[key] = projectCalendarDateTime(property.value, property.parameters.get("TZID") ?? "");
    const valueDate = property.parameters.get("VALUE")?.toUpperCase() === "DATE";
    const isDate = /^\d{8}$/u.test(property.value.trim());
    if (valueDate !== isDate) throw new Error("A calendar VALUE=DATE property must contain a date, not a date-time.");
    if (property.name === "DTSTART") event.allDay = isDate;
    else event.endAllDay = isDate;
  }
}

function projectCalendarText(rawValue: string, maxLength: number): string {
  const value = rawValue
    .replace(/\\[nN]/gu, "\n")
    .replace(/\\([,;\\])/gu, "$1")
    .replace(/[\r\n\u0000-\u001f\u007f-\u009f]/gu, " ")
    .replace(/\s+/gu, " ")
    .trim();
  if (Array.from(value).length > maxLength) throw new Error("A calendar event title or location exceeds 200 characters.");
  return value;
}

function projectCalendarDateTime(rawValue: string, timeZone: string): string {
  const value = rawValue.trim();
  const dateMatch = /^(\d{4})(\d{2})(\d{2})$/u.exec(value);
  if (dateMatch) {
    const [, year, month, day] = dateMatch;
    validateCalendarDate(Number(year), Number(month), Number(day), 0, 0, 0);
    return `${year}-${month}-${day}`;
  }
  const dateTimeMatch = /^(\d{4})(\d{2})(\d{2})T(\d{2})(\d{2})(\d{2})?(Z)?$/u.exec(value);
  if (!dateTimeMatch) throw new Error("Calendar event dates must use a supported iCalendar date or date-time value.");
  const [, year, month, day, hour, minute, seconds = "00", utc = ""] = dateTimeMatch;
  validateCalendarDate(Number(year), Number(month), Number(day), Number(hour), Number(minute), Number(seconds));
  if (timeZone && !/^[\p{L}\p{N}_./+-]{1,100}$/u.test(timeZone)) throw new Error("A calendar event has an invalid time-zone label.");
  const zoneLabel = utc ? " UTC" : timeZone ? ` ${timeZone}` : " local time";
  return `${year}-${month}-${day} ${hour}:${minute}${zoneLabel}`;
}

function validateCalendarDate(year: number, month: number, day: number, hour: number, minute: number, second: number): void {
  const date = new Date(0);
  date.setUTCFullYear(year, month - 1, day);
  date.setUTCHours(hour, minute, second, 0);
  if (date.getUTCFullYear() !== year || date.getUTCMonth() !== month - 1 || date.getUTCDate() !== day ||
    date.getUTCHours() !== hour || date.getUTCMinutes() !== minute || date.getUTCSeconds() !== second) {
    throw new Error("A calendar event contains an invalid date or time.");
  }
}
