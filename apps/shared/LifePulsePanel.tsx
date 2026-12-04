import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import "./life-pulse.css";
import { readProtectedAcceptedPlan, verifyProtectedOwnerSession, type AcceptedPlanSnapshot } from "./accepted-plan-persistence";
import { readProtectedHouseholdPlan, type HouseholdPlanSnapshot } from "./household-plan-persistence";
import { parseLifePulseCalendarFiles, type LifePulseCalendarEvent, type ParsedLifePulseCalendarFile } from "./life-pulse-calendar";
import { GoogleCalendarSourcePanel, type GoogleCalendarCoverage } from "./GoogleCalendarSourcePanel";
import { forgetProtectedLifePulsePreferences, loadProtectedLifePulsePreferences, saveProtectedLifePulsePreferences, type LifePulsePreferenceSnapshot } from "./life-pulse-preferences";
import { SYNTHETIC_FINANCIAL_ACTIVITY_SNAPSHOT } from "./financial-account-activity-demo";
import {
  loadLifePulsePlaidItemIndex,
  loadLifePulsePlaidTransactionContext,
  revalidateLifePulsePlaidTransactionContexts,
  type LifePulsePlaidItem,
  type LifePulsePlaidTransactionContext,
} from "./life-pulse-plaid-context";
import { mergeGoogleCalendarEvents } from "./google-calendar";

export const LIFE_PULSE_CATEGORIES = [
  { id: "sports", label: "Sports" },
  { id: "politics", label: "Politics and public issues" },
  { id: "news", label: "News and current events" },
  { id: "local", label: "Local and community" },
  { id: "world", label: "World news" },
  { id: "business", label: "Business and money" },
  { id: "technology", label: "Technology" },
  { id: "science", label: "Science" },
  { id: "culture", label: "Culture" },
  { id: "entertainment", label: "Pop culture and entertainment" },
  { id: "health", label: "Health and wellbeing" },
  { id: "food", label: "Food and dining" },
  { id: "arts", label: "Arts and books" },
  { id: "education", label: "Education" },
  { id: "travel", label: "Travel" },
  { id: "environment", label: "Environment" },
  { id: "weather", label: "Weather" },
  { id: "public-safety", label: "Public safety" },
  { id: "consumer", label: "Consumer and products" },
  { id: "hobbies", label: "Hobbies and recreation" },
  { id: "other", label: "Something else" },
] as const;

type LifePulsePanelProps = {
  onCalendarEventsChange?: (events: LifePulseCalendarEvent[] | null) => void;
  onGoogleCalendarDisconnected?: () => void;
  focusCalendarOnMount?: boolean;
  compactCalendarView?: boolean;
  onReturnToConnections?: () => void;
};

export const LIFE_PULSE_CONTEXT_DOMAINS = [
  { id: "work-learning", label: "Work and career" },
  { id: "education-learning", label: "Education and learning" },
  { id: "family-relationships", label: "Family and relationships" },
  { id: "goals-projects", label: "Goals and projects" },
  { id: "home-household", label: "Home and household" },
  { id: "travel-places", label: "Travel and places" },
  { id: "people-community", label: "People and community" },
  { id: "money-shopping", label: "Money and purchases" },
  { id: "health-wellbeing", label: "Health and wellbeing" },
  { id: "hobbies-recreation", label: "Hobbies and recreation" },
  { id: "sports-fandom", label: "Sports and fandom" },
  { id: "politics-civic-life", label: "Politics and civic life" },
  { id: "news-current-events", label: "News and current events" },
  { id: "culture-entertainment", label: "Culture and pop culture" },
  { id: "local-neighborhood", label: "Local and neighborhood" },
  { id: "pets-caregiving", label: "Pets and caregiving" },
  { id: "daily-routines", label: "Daily routines" },
  { id: "personal-preferences", label: "Personal interests and preferences" },
  { id: "other", label: "Other context" },
] as const;

export type LifePulseTopic = { category: string; term: string };
export const LIFE_PULSE_TOPIC_LIMIT = 32;
export const LIFE_PULSE_QUERY_URL_LIMIT = 4096;
export const LIFE_PULSE_CONTEXT_NOTE_LIMIT = 32;
export type LifePulseContextNote = {
  domain: string;
  lifeAreaLabel?: string;
  text: string;
  label?: string;
  searchPhrase?: string;
  source?: { recordType?: "passport" | "accepted-plan" | "household-plan" | "gmail" | "continuity"; itemID: string; version: number; storeID: string; revision: number; sourceID?: string; sourceSHA256?: string }
    | { recordType: "plaid-sandbox"; itemID: string; version: number; transactionIndex: number; tokenGeneration: number; projectionSHA256: string };
};
export type LifePulseProtectedContextItem = {
  id: string;
  kind: "note" | "plan" | "goal" | "trip" | "household" | "work";
  version: number;
  title: string;
  body: string;
  topic: string;
  validUntil: string;
  domain?: string;
  searchPhrase?: string;
  sourceID?: string;
  sourceSHA256?: string;
};
export type LifePulseProtectedContextSnapshot = {
  storeID: string;
  revision: number;
  items: LifePulseProtectedContextItem[];
};
export type LifePulseGmailSourceSummary = {
  sourceRef: string;
  sha256: string;
  retrievedAt: string;
  byteLength: number;
  messageCount: number;
};
export type LifePulseGmailSourceIndex = {
  sources: LifePulseGmailSourceSummary[];
  limit: number;
};
export type LifePulseGmailMessageProjection = {
  messageRef: string;
  subject: string;
  date: string;
  bodyText: string;
};
type LifePulseDatedPriority = {
  kind: "saved-gmail" | "local-calendar" | "google-calendar";
  title: string;
  dateTime: string;
  sourceRef: string;
  sourceSHA256: string;
};
type LifePulseDatedBrief = {
  date: string;
  items: LifePulseDatedPriority[];
  calendarCoverage: GoogleCalendarCoverage;
  gmailSourcesRevalidated: number;
  gmailWarning: string | null;
};
export type LifePulseGmailThreadSnapshot = {
  source: LifePulseGmailSourceSummary;
  messages: LifePulseGmailMessageProjection[];
};
export type LifePulseContinuityIndexItem = {
  id: string;
  kind: string;
  version: number;
  title: string;
  topic: string;
  validFrom: string;
  validUntil: string;
  savedAt: string;
  bodySHA256: string;
};
export type LifePulseContinuitySourceIndex = {
  storeID: string;
  revision: number;
  etag: string;
  items: LifePulseContinuityIndexItem[];
  retention: string;
  recovery: string;
  vault: string;
};
export type LifePulseContinuityContextItem = LifePulseContinuityIndexItem & {
  storeID: string;
  revision: number;
  bodyText: string;
  truncated: boolean;
};
export type LifePulseArticle = {
  title: string;
  url: string;
  domain: string;
  seenAt?: string;
  language?: string;
  country?: string;
};
export type LifePulseResult = {
  provider: "GDELT DOC 2.0";
  attribution: "The GDELT Project";
  attributionUrl: "https://www.gdeltproject.org/";
  query: string;
  topics: LifePulseTopic[];
  retrievedAt: string;
  articles: LifePulseArticle[];
  readOnly: true;
  rawDataRetained: false;
};

export type LifePulseLegislationItem = {
  congress: number;
  billType: "HR" | "S" | "HJRES" | "SJRES" | "HCONRES" | "SCONRES" | "HRES" | "SRES";
  billNumber: string;
  title: string;
  latestAction?: string;
  latestActionDate?: string;
  url: string;
  matchedTerms: string[];
};

export type LifePulseLegislationResult = {
  provider: "Congress.gov API v3";
  attribution: "Congress.gov · Library of Congress";
  attributionUrl: "https://www.congress.gov/";
  retrievedAt: string;
  topics: LifePulseTopic[];
  items: LifePulseLegislationItem[];
  scannedCount: number;
  providerCount: number;
  truncated: boolean;
  readOnly: true;
  rawDataRetained: false;
};

export type LifePulseSportsQuery = {
  sport: string;
  competition: string;
  date: string;
  topics: LifePulseTopic[];
};

export type LifePulseSportsParticipant = { name: string; type?: string };
export type LifePulseSportsEvent = {
  eventId: number;
  name: string;
  startDate: string;
  status?: string;
  statusLabel?: string;
  venue?: string;
  participants: LifePulseSportsParticipant[];
  matchedTerms: string[];
};
export type LifePulseSportsResult = {
  provider: "SportsDataIO Global Sports API";
  attribution: "SportsDataIO";
  attributionUrl: "https://sportsdata.io/global-api";
  retrievedAt: string;
  sport: string;
  competition: string;
  date: string;
  topics: LifePulseTopic[];
  events: LifePulseSportsEvent[];
  scannedCount: number;
  truncated: boolean;
  readOnly: true;
  rawDataRetained: false;
};

export type LifePulseSportsResultsQuery = LifePulseSportsQuery & { mode: "final" | "live" };
export type LifePulseSportsPeriodScore = { name?: string; type?: string; order: number; score?: number; tiebreakScore?: number };
export type LifePulseSportsParticipantScore = {
  name: string;
  type?: string;
  score?: number;
  scoreLabel?: string;
  gameScore?: string;
  periods: LifePulseSportsPeriodScore[];
};
export type LifePulseSportsResultsEvent = {
  eventId: number;
  name: string;
  startDate: string;
  status?: string;
  statusLabel?: string;
  participants: LifePulseSportsParticipantScore[];
  matchedTerms: string[];
};
export type LifePulseSportsResultsResult = {
  provider: "SportsDataIO Global Sports API";
  attribution: "SportsDataIO";
  attributionUrl: "https://sportsdata.io/global-api";
  retrievedAt: string;
  sport: string;
  competition: string;
  date: string;
  mode: "final" | "live";
  topics: LifePulseTopic[];
  events: LifePulseSportsResultsEvent[];
  scannedCount: number;
  truncated: boolean;
  readOnly: true;
  rawDataRetained: false;
};

export type LifePulseEventsQuery = {
  city: string;
  countryCode: string;
  startDate: string;
  endDate: string;
  topics: LifePulseTopic[];
};

export type LifePulseEvent = {
  id: string;
  name: string;
  url: string;
  localDate: string;
  localTime?: string;
  timezone?: string;
  venue?: string;
  city?: string;
  attractions: string[];
  matchedTerms: string[];
};

export type LifePulseEventsResult = {
  provider: "Ticketmaster Discovery API v2";
  attribution: "Ticketmaster Discovery API";
  attributionUrl: "https://developer.ticketmaster.com/products-and-docs/apis/discovery-api/v2/";
  retrievedAt: string;
  city: string;
  countryCode: string;
  startDate: string;
  endDate: string;
  topics: LifePulseTopic[];
  events: LifePulseEvent[];
  scannedCount: number;
  providerCount: number;
  truncated: boolean;
  readOnly: true;
  rawDataRetained: false;
};

export type LifePulseReleasesQuery = {
  mediaType: "movie" | "tv";
  region: string;
  startDate: string;
  endDate: string;
  topics: LifePulseTopic[];
};

export type LifePulseRelease = {
  id: number;
  mediaType: "movie" | "tv";
  title: string;
  releaseDate: string;
  url: string;
  matchedTerms: string[];
};

export type LifePulseReleasesResult = {
  provider: "TMDB API v3";
  attribution: "TMDB";
  attributionUrl: "https://developer.themoviedb.org/docs/faq";
  retrievedAt: string;
  mediaType: "movie" | "tv";
  region: string;
  startDate: string;
  endDate: string;
  topics: LifePulseTopic[];
  releases: LifePulseRelease[];
  scannedCount: number;
  providerCount: number;
  truncated: boolean;
  readOnly: true;
  rawDataRetained: false;
};

export const LIFE_PULSE_NWS_ALERT_AREAS = [
  { code: "AL", label: "Alabama" }, { code: "AK", label: "Alaska" }, { code: "AZ", label: "Arizona" }, { code: "AR", label: "Arkansas" },
  { code: "CA", label: "California" }, { code: "CO", label: "Colorado" }, { code: "CT", label: "Connecticut" }, { code: "DE", label: "Delaware" },
  { code: "DC", label: "District of Columbia" }, { code: "FL", label: "Florida" }, { code: "GA", label: "Georgia" }, { code: "HI", label: "Hawaii" },
  { code: "ID", label: "Idaho" }, { code: "IL", label: "Illinois" }, { code: "IN", label: "Indiana" }, { code: "IA", label: "Iowa" },
  { code: "KS", label: "Kansas" }, { code: "KY", label: "Kentucky" }, { code: "LA", label: "Louisiana" }, { code: "ME", label: "Maine" },
  { code: "MD", label: "Maryland" }, { code: "MA", label: "Massachusetts" }, { code: "MI", label: "Michigan" }, { code: "MN", label: "Minnesota" },
  { code: "MS", label: "Mississippi" }, { code: "MO", label: "Missouri" }, { code: "MT", label: "Montana" }, { code: "NE", label: "Nebraska" },
  { code: "NV", label: "Nevada" }, { code: "NH", label: "New Hampshire" }, { code: "NJ", label: "New Jersey" }, { code: "NM", label: "New Mexico" },
  { code: "NY", label: "New York" }, { code: "NC", label: "North Carolina" }, { code: "ND", label: "North Dakota" }, { code: "OH", label: "Ohio" },
  { code: "OK", label: "Oklahoma" }, { code: "OR", label: "Oregon" }, { code: "PA", label: "Pennsylvania" }, { code: "RI", label: "Rhode Island" },
  { code: "SC", label: "South Carolina" }, { code: "SD", label: "South Dakota" }, { code: "TN", label: "Tennessee" }, { code: "TX", label: "Texas" },
  { code: "UT", label: "Utah" }, { code: "VT", label: "Vermont" }, { code: "VA", label: "Virginia" }, { code: "WA", label: "Washington" },
  { code: "WV", label: "West Virginia" }, { code: "WI", label: "Wisconsin" }, { code: "WY", label: "Wyoming" }, { code: "AS", label: "American Samoa" },
  { code: "GU", label: "Guam" }, { code: "MP", label: "Northern Mariana Islands" }, { code: "PR", label: "Puerto Rico" }, { code: "VI", label: "U.S. Virgin Islands" },
] as const;

export type LifePulseNWSAlert = {
  event: string;
  headline?: string;
  area: string;
  severity: "Extreme" | "Severe" | "Moderate" | "Minor" | "Unknown";
  certainty: "Observed" | "Likely" | "Possible" | "Unlikely" | "Unknown";
  urgency: "Immediate" | "Expected" | "Future" | "Past" | "Unknown";
  sentAt: string;
  effectiveAt?: string;
  expiresAt?: string;
  sourceUrl: string;
};

export type LifePulseNWSAlertsResult = {
  provider: "National Weather Service";
  area: string;
  sourceUrl: string;
  retrievedAt: string;
  alerts: LifePulseNWSAlert[];
  truncated: boolean;
  readOnly: true;
  rawDataRetained: false;
};

export type RankedLifePulseArticle = LifePulseArticle & {
  topicMatches: LifePulseTopic[];
  contextMatches: Array<{ domain: string; lifeAreaLabel?: string; label?: string; source?: LifePulseContextNote["source"] }>;
};

const lifePulseTermPattern = /^[\p{L}\p{N}][\p{L}\p{N} .'&/-]{0,79}$/u;

export function buildLifePulseSearchQuery(topics: LifePulseTopic[]): string {
  if (topics.length < 1 || topics.length > LIFE_PULSE_TOPIC_LIMIT) throw new Error(`Choose between one and ${LIFE_PULSE_TOPIC_LIMIT} interests.`);
  const unique = new Map<string, LifePulseTopic>();
  for (const topic of topics) {
    const category = topic.category.trim().toLowerCase();
    const term = topic.term.trim().replaceAll(/\s+/g, " ");
    if (!LIFE_PULSE_CATEGORIES.some((candidate) => candidate.id === category) || !lifePulseTermPattern.test(term)) {
      throw new Error("Each interest needs a supported topic and a short search phrase.");
    }
    const key = `${category}\u0000${term.toLocaleLowerCase()}`;
    if (!unique.has(key)) unique.set(key, { category, term });
  }
  const terms = [...unique.values()].map(({ term }) => `"${term}"`);
  if (terms.length === 0) throw new Error("Add at least one interest before searching.");
  const query = `(${terms.join(" OR ")})`;
  if (new URLSearchParams({ query }).toString().length > LIFE_PULSE_QUERY_URL_LIMIT) {
    throw new Error("Shorten your interests so the outbound news search fits BHG's size limit.");
  }
  return query;
}

export function rankLifePulseArticles(
  articles: LifePulseArticle[],
  topics: LifePulseTopic[],
  contextNotes: LifePulseContextNote[],
): RankedLifePulseArticle[] {
  return articles.map((article) => {
    const searchableTitle = article.title.toLocaleLowerCase();
    const topicMatches = topics.filter((topic) => topic.term.trim() && searchableTitle.includes(topic.term.trim().toLocaleLowerCase()));
    const contextMatches = contextNotes
      .filter((note) => note.text.trim())
      .filter((note) => note.text.toLocaleLowerCase().split(/[^\p{L}\p{N}]+/u).filter((part) => part.length > 3)
        .some((part) => searchableTitle.includes(part)))
      .map(({ domain, lifeAreaLabel, label, source }) => ({
        domain,
        ...(domain === "custom" && lifeAreaLabel?.trim() ? { lifeAreaLabel: lifeAreaLabel.trim() } : {}),
        label,
        source,
      }));
    const uniqueContextMatches = [...new Map(contextMatches.map((match) => [
      `${match.domain}\u0000${match.lifeAreaLabel ?? ""}\u0000${match.label ?? ""}\u0000${match.source?.itemID ?? ""}`,
      match,
    ])).values()];
    return { ...article, topicMatches, contextMatches: uniqueContextMatches };
  }).sort((left, right) => right.topicMatches.length - left.topicMatches.length
    || right.contextMatches.length - left.contextMatches.length
    || (Date.parse(right.seenAt ?? "") || 0) - (Date.parse(left.seenAt ?? "") || 0));
}

const lifePulseContextCategories: Record<string, string> = {
  "work-learning": "business",
  "education-learning": "education",
  "family-relationships": "local",
  "goals-projects": "other",
  "home-household": "local",
  "travel-places": "local",
  "people-community": "local",
  "money-shopping": "business",
  "health-wellbeing": "health",
  "hobbies-recreation": "hobbies",
  "sports-fandom": "sports",
  "politics-civic-life": "politics",
  "news-current-events": "world",
  "culture-entertainment": "entertainment",
  "local-neighborhood": "local",
  "pets-caregiving": "other",
  "daily-routines": "other",
  "personal-preferences": "other",
  custom: "other",
  other: "other",
};

export function suggestLifePulseTopics(
  contextNotes: LifePulseContextNote[],
  existingTopics: LifePulseTopic[] = [],
): LifePulseTopic[] {
  const existing = new Set(existingTopics.map((topic) => `${topic.category}\u0000${topic.term.trim().toLocaleLowerCase()}`));
  const suggestions = new Map<string, LifePulseTopic>();
  for (const note of contextNotes) {
    const category = lifePulseContextCategories[note.domain] ?? "other";
    const suggestedPhrase = note.searchPhrase ?? (note.domain === "custom" ? note.text : note.label ?? note.text);
    const term = suggestedPhrase.trim().replaceAll(/\s+/g, " ");
    if (!lifePulseTermPattern.test(term)) continue;
    const key = `${category}\u0000${term.toLocaleLowerCase()}`;
    if (!existing.has(key) && !suggestions.has(key)) suggestions.set(key, { category, term });
  }
  return [...suggestions.values()].slice(0, LIFE_PULSE_TOPIC_LIMIT);
}

function gmailMessageSelectionKey(sourceRef: string, messageRef: string): string {
  return `${sourceRef}\u0000${messageRef}`;
}

function localDateForTimestamp(value: string): string {
  const date = new Date(value);
  if (!Number.isFinite(date.valueOf())) return "";
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
}

function datedPrioritySortTime(item: LifePulseDatedPriority): number {
  if (item.kind === "saved-gmail") {
    const timestamp = Date.parse(item.dateTime);
    return Number.isFinite(timestamp) ? timestamp : Number.MAX_SAFE_INTEGER;
  }
  const allDay = /^(\d{4})-(\d{2})-(\d{2})$/u.exec(item.dateTime);
  if (allDay) {
    return new Date(Number(allDay[1]), Number(allDay[2]) - 1, Number(allDay[3])).valueOf();
  }
  const localDateTime = item.dateTime.replace(/^(\d{4}-\d{2}-\d{2}) (\d{2}:\d{2}(?::\d{2})?)$/u, "$1T$2");
  const timestamp = new Date(localDateTime).valueOf();
  return Number.isFinite(timestamp) ? timestamp : Number.MAX_SAFE_INTEGER;
}

function datedPriorityTimeLabel(item: LifePulseDatedPriority): string {
  return item.kind !== "saved-gmail" && /^\d{4}-\d{2}-\d{2}$/u.test(item.dateTime)
    ? "All day · " + item.dateTime
    : item.dateTime;
}

function currentLocalDateInput(): string {
  return localDateForTimestamp(new Date().toISOString());
}

function googleCalendarCoverageText(coverage: GoogleCalendarCoverage): string {
  switch (coverage.state) {
    case "checking": return "checking setup; no Calendar coverage is claimed yet.";
    case "unavailable": return "setup status could not be confirmed; no Calendar coverage is claimed.";
    case "blocked": return `unavailable because setup is blocked at ${coverage.blocker === "protected_storage_qualification" ? "protected owner storage" : "the approved Desktop OAuth client"}.`;
    case "setup_ready": return "setup is ready; connection status is being checked. No events are included until you explicitly load and select them.";
    case "not_connected": return "not connected in BHG; saved Gmail remains a separate source.";
    case "connected": return "connected with read-only access; only events you explicitly loaded and selected can appear here.";
    case "reconsent_required": return "a saved connection needs fresh owner consent; Calendar reads are paused.";
  }
}

function googleCalendarBriefCoverageText(coverage: GoogleCalendarCoverage): string {
  switch (coverage.state) {
    case "checking": return "Google Calendar status is still being checked, so no previously loaded Google Calendar event is included in this brief.";
    case "unavailable": return "Google Calendar setup or account status could not be confirmed, so no previously loaded Google Calendar event is included in this brief.";
    case "blocked": return `Google Calendar is unavailable at its BHG setup gate (${coverage.blocker === "protected_storage_qualification" ? "protected owner storage" : "the approved Desktop OAuth client"}), so no previously loaded Google Calendar event is included in this brief.`;
    case "setup_ready": return "BHG setup is ready, but a connected account has not been confirmed, so no previously loaded Google Calendar event is included in this brief.";
    case "not_connected": return "Google Calendar is not connected in BHG, so no previously loaded Google Calendar event is included in this brief.";
    case "connected": return "";
    case "reconsent_required": return "Google Calendar needs fresh owner consent, so no previously loaded Google Calendar event is included in this brief.";
  }
}

function validLocalDateInput(value: string): boolean {
  return /^\d{4}-\d{2}-\d{2}$/u.test(value)
    && Number.isFinite(Date.parse(`${value}T00:00:00Z`))
    && new Date(`${value}T00:00:00Z`).toISOString().slice(0, 10) === value;
}

function lifePulseContextMatchLabel(match: {
  domain: string;
  lifeAreaLabel?: string;
  label?: string;
  source?: LifePulseContextNote["source"];
}): string {
  const domain = match.lifeAreaLabel?.trim()
    || LIFE_PULSE_CONTEXT_DOMAINS.find((candidate) => candidate.id === match.domain)?.label
    || "Other";
  if (match.source?.recordType === "accepted-plan") {
    return `Accepted plan · ${match.label} · v${match.source.version} · store ${match.source.storeID}@${match.source.revision} · ${domain} · plan ${match.source.sourceID ?? "not recorded"} · digest ${match.source.sourceSHA256?.slice(0, 12) ?? "not recorded"}`;
  }
  if (match.source?.recordType === "household-plan") {
    return `Household plan · ${match.label} · v${match.source.version} · store ${match.source.storeID}@${match.source.revision} · ${domain} · digest ${match.source.sourceSHA256?.slice(0, 12) ?? "not recorded"}`;
  }
  if (match.source?.recordType === "gmail") {
    return `Gmail message · ${match.label} · source ${match.source.sourceID ?? "not recorded"} · digest ${match.source.sourceSHA256?.slice(0, 12) ?? "not recorded"} · ${domain}`;
  }
  if (match.source?.recordType === "plaid-sandbox") {
    return `Plaid Sandbox · ${match.label} · sync revision ${match.source.version} · ${domain}`;
  }
  if (match.source) {
    return `Saved context · ${match.label} · item ${match.source.itemID} · v${match.source.version} · store ${match.source.storeID}@${match.source.revision} · ${domain}${match.source.sourceID ? ` · source ${match.source.sourceID} · SHA-256 ${match.source.sourceSHA256?.slice(0, 12) ?? "not recorded"}` : " · owner-authored"}`;
  }
  if (match.label) return `Life context · ${domain} · ${match.label}`;
  return `Life context · ${domain}`;
}

function lifePulseContextMatchDigest(source: LifePulseContextNote["source"]): string | undefined {
  if (!source) return undefined;
  return source.recordType === "plaid-sandbox" ? source.projectionSHA256 : source.sourceSHA256;
}

const passportReferencePattern = /^[^\u0000-\u001f\u007f-\u009f]{1,128}$/u;
const passportTimestampPattern = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/u;

function isPassportText(value: unknown, maxLength: number): value is string {
  return typeof value === "string" && value.trim() === value && value.length > 0 && Array.from(value).length <= maxLength
    && !/[\u0000-\u001f\u007f-\u009f]/u.test(value);
}

type LifePulsePassportSnapshot = {
  store_id: string;
  revision: number;
  items: Array<{
    id: string;
    kind: "note" | "plan";
    versions: Array<Record<string, unknown>>;
  }>;
};

function hasOnlyLifePulseKeys(value: Record<string, unknown>, allowed: string[]): boolean {
  return Object.keys(value).every((key) => allowed.includes(key));
}

function isLifePulseGmailReference(value: unknown): value is string {
  return typeof value === "string" && value.trim() === value && value.length > 0 && value.length <= 128
    && !/[\u0000-\u001f\u007f-\u009f]/u.test(value);
}

function parseLifePulseGmailSourceSummary(value: unknown): LifePulseGmailSourceSummary {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("BHG returned an invalid saved Gmail source index.");
  const raw = value as Record<string, unknown>;
  if (!hasOnlyLifePulseKeys(raw, ["source_ref", "sha256", "retrieved_at", "byte_length", "message_count"])
    || !isLifePulseGmailReference(raw.source_ref) || typeof raw.sha256 !== "string" || !/^[0-9a-f]{64}$/u.test(raw.sha256)
    || typeof raw.retrieved_at !== "string" || !passportTimestampPattern.test(raw.retrieved_at) || !Number.isFinite(Date.parse(raw.retrieved_at))
    || !Number.isSafeInteger(raw.byte_length) || Number(raw.byte_length) < 1 || Number(raw.byte_length) > (2 << 20)
    || !Number.isSafeInteger(raw.message_count) || Number(raw.message_count) < 1 || Number(raw.message_count) > 100) {
    throw new Error("BHG returned an invalid saved Gmail source index.");
  }
  return {
    sourceRef: raw.source_ref,
    sha256: raw.sha256,
    retrievedAt: raw.retrieved_at,
    byteLength: Number(raw.byte_length),
    messageCount: Number(raw.message_count),
  };
}

function parseLifePulseGmailSourceIndex(value: unknown): LifePulseGmailSourceIndex {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("BHG returned an invalid saved Gmail source index.");
  const raw = value as Record<string, unknown>;
  if (!hasOnlyLifePulseKeys(raw, ["sources", "limit"]) || !Array.isArray(raw.sources)
    || !Number.isSafeInteger(raw.limit) || Number(raw.limit) < 1 || Number(raw.limit) > 100 || raw.sources.length > Number(raw.limit)) {
    throw new Error("BHG returned an invalid saved Gmail source index.");
  }
  const sources = raw.sources.map(parseLifePulseGmailSourceSummary);
  const seen = new Set<string>();
  for (const source of sources) {
    if (seen.has(source.sourceRef)) throw new Error("BHG returned duplicate saved Gmail source references.");
    seen.add(source.sourceRef);
  }
  return { sources, limit: Number(raw.limit) };
}

function sameLifePulseGmailSource(left: LifePulseGmailSourceSummary, right: LifePulseGmailSourceSummary): boolean {
  return left.sourceRef === right.sourceRef && left.sha256 === right.sha256 && left.retrievedAt === right.retrievedAt
    && left.byteLength === right.byteLength && left.messageCount === right.messageCount;
}

export async function loadLifePulseGmailSourceIndex(fetcher: typeof fetch = fetch): Promise<LifePulseGmailSourceIndex> {
  if (!await verifyProtectedOwnerSession(fetcher)) throw new Error("Verify the current BHG owner session before loading saved Gmail sources.");
  const response = await fetcher("/api/v1/gmail/sources?limit=100", {
    method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store",
  });
  if (!response.ok) throw new Error("Saved Gmail sources are unavailable. BHG did not sync or open a message.");
  const raw = await response.json() as unknown;
  return parseLifePulseGmailSourceIndex(raw);
}

export async function loadLifePulseGmailSourceThread(
  sourceRef: string,
  fetcher: typeof fetch = fetch,
): Promise<LifePulseGmailThreadSnapshot> {
  if (!isLifePulseGmailReference(sourceRef)) throw new Error("Choose an exact saved Gmail source before opening a thread.");
  if (!await verifyProtectedOwnerSession(fetcher)) throw new Error("Verify the current BHG owner session before opening a saved Gmail thread.");
  const response = await fetcher(`/api/v1/gmail/sources/${encodeURIComponent(sourceRef)}`, {
    method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store",
  });
  if (!response.ok) throw new Error("The selected saved Gmail thread is unavailable. BHG did not use a fallback.");
  const value = await response.json() as unknown;
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("BHG returned an invalid saved Gmail thread.");
  const raw = value as Record<string, unknown>;
  if (!hasOnlyLifePulseKeys(raw, ["source", "thread"]) || !raw.thread || typeof raw.thread !== "object" || Array.isArray(raw.thread)) {
    throw new Error("BHG returned an invalid saved Gmail thread.");
  }
  const source = parseLifePulseGmailSourceSummary(raw.source);
  const thread = raw.thread as Record<string, unknown>;
  if (!hasOnlyLifePulseKeys(thread, ["source_ref", "sha256", "retrieved_at", "messages", "duplicate"])
    || thread.source_ref !== source.sourceRef || thread.sha256 !== source.sha256 || thread.retrieved_at !== source.retrievedAt
    || thread.duplicate !== false || !Array.isArray(thread.messages) || thread.messages.length !== source.messageCount || thread.messages.length > 100) {
    throw new Error("The saved Gmail thread did not match its protected source index.");
  }
  const seenMessageRefs = new Set<string>();
  const messages = thread.messages.map((candidate): LifePulseGmailMessageProjection => {
    if (!candidate || typeof candidate !== "object" || Array.isArray(candidate)) throw new Error("BHG returned an invalid saved Gmail message.");
    const message = candidate as Record<string, unknown>;
    if (!hasOnlyLifePulseKeys(message, ["from", "subject", "date", "body_text", "message_ref"])
      || typeof message.subject !== "string" || message.subject.length > 500
      || typeof message.body_text !== "string" || message.body_text.length > (2 << 20)
      || typeof message.date !== "string" || !passportTimestampPattern.test(message.date) || !Number.isFinite(Date.parse(message.date))
      || !isLifePulseGmailReference(message.message_ref) || seenMessageRefs.has(message.message_ref)) {
      throw new Error("BHG returned an invalid saved Gmail message.");
    }
    seenMessageRefs.add(message.message_ref);
    return {
      messageRef: message.message_ref,
      subject: Array.from(message.subject).slice(0, 200).join(""),
      date: message.date,
      bodyText: Array.from(message.body_text).slice(0, 4000).join(""),
    };
  });
  return { source, messages };
}

function parseLifePulseContinuityIndexItem(value: unknown): LifePulseContinuityIndexItem {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("BHG returned an invalid Continuity context index.");
  const raw = value as Record<string, unknown>;
  if (!hasOnlyLifePulseKeys(raw, ["id", "kind", "version", "title", "topic", "valid_from", "valid_until", "saved_at", "body_sha256"])
    || !isPassportReference(raw.id) || !isPassportReference(raw.kind)
    || !Number.isSafeInteger(raw.version) || Number(raw.version) < 1 || Number(raw.version) > 50
    || !isPassportText(raw.title, 120)
    || (raw.topic !== undefined && raw.topic !== "" && !isPassportText(raw.topic, 80))
    || !isOptionalPassportDate(raw.valid_from) || !isOptionalPassportDate(raw.valid_until)
    || typeof raw.saved_at !== "string" || !passportTimestampPattern.test(raw.saved_at) || !Number.isFinite(Date.parse(raw.saved_at))
    || typeof raw.body_sha256 !== "string" || !/^[0-9a-f]{64}$/u.test(raw.body_sha256)) {
    throw new Error("BHG returned an invalid Continuity context index.");
  }
  return {
    id: raw.id,
    kind: raw.kind,
    version: Number(raw.version),
    title: raw.title,
    topic: typeof raw.topic === "string" ? raw.topic : "",
    validFrom: typeof raw.valid_from === "string" ? raw.valid_from : "",
    validUntil: typeof raw.valid_until === "string" ? raw.valid_until : "",
    savedAt: raw.saved_at,
    bodySHA256: raw.body_sha256,
  };
}

export function parseLifePulseContinuitySourceIndex(value: unknown, etag: string): LifePulseContinuitySourceIndex {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("BHG returned an invalid Continuity context index.");
  const raw = value as Record<string, unknown>;
  if (!hasOnlyLifePulseKeys(raw, ["store_id", "revision", "items", "retention", "recovery", "vault_qualification"])
    || !isPassportReference(raw.store_id) || !Number.isSafeInteger(raw.revision) || Number(raw.revision) < 0
    || !Array.isArray(raw.items) || raw.items.length > 200
    || typeof raw.retention !== "string" || !["process_session_only", "persistent_database_candidate_unqualified"].includes(raw.retention)
    || typeof raw.recovery !== "string" || !["not_recovered_after_restart", "restart_readback_unqualified"].includes(raw.recovery)
    || raw.vault_qualification !== "not_qualified") {
    throw new Error("BHG returned an invalid Continuity context index.");
  }
  const items = raw.items.map(parseLifePulseContinuityIndexItem);
  const seenIDs = new Set<string>();
  for (const item of items) {
    if (seenIDs.has(item.id)) throw new Error("BHG returned duplicate Continuity context items.");
    seenIDs.add(item.id);
  }
  const storeID = raw.store_id;
  const revision = Number(raw.revision);
  if (etag !== `"continuity-${storeID}-${revision}"`) throw new Error("BHG returned a Continuity index with a mismatched store revision.");
  return {
    storeID, revision, etag, items,
    retention: raw.retention, recovery: raw.recovery, vault: "not_qualified",
  };
}

export async function loadLifePulseContinuitySourceIndex(fetcher: typeof fetch = fetch): Promise<LifePulseContinuitySourceIndex> {
  if (!await verifyProtectedOwnerSession(fetcher)) throw new Error("Verify the current BHG owner session before loading Continuity notes.");
  const response = await fetcher("/api/v1/life-pulse/continuity-index", {
    method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store",
  });
  if (!response.ok) throw new Error("The Continuity source index is unavailable; no notes were loaded.");
  return parseLifePulseContinuitySourceIndex(await response.json(), response.headers.get("ETag") ?? "");
}

export async function openLifePulseContinuityContextItem(
  index: LifePulseContinuitySourceIndex,
  itemID: string,
  fetcher: typeof fetch = fetch,
): Promise<LifePulseContinuityContextItem> {
  if (!await verifyProtectedOwnerSession(fetcher)) throw new Error("The BHG owner session is no longer verified; Continuity context was not opened.");
  const indexed = index.items.find((item) => item.id === itemID);
  if (!indexed) throw new Error("That Continuity item is not in the current text-free index. Reload and review the index.");
  const response = await fetcher(`/api/v1/life-pulse/continuity-items/${encodeURIComponent(itemID)}`, {
    method: "GET",
    credentials: "same-origin",
    headers: {
      "If-Match": index.etag,
      "X-BHG-Continuity-Version": String(indexed.version),
      "X-BHG-Continuity-Body-SHA256": indexed.bodySHA256,
    },
    cache: "no-store",
  });
  if (response.status === 412) throw new Error("That Continuity item changed. Reload its index and review it again.");
  if (!response.ok) throw new Error("The exact Continuity item could not be opened.");
  const value = await response.json();
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("BHG returned an invalid Continuity item.");
  const raw = value as Record<string, unknown>;
  if (!hasOnlyLifePulseKeys(raw, ["store_id", "revision", "item_id", "kind", "version", "title", "topic", "valid_from", "valid_until", "saved_at", "body_text", "body_sha256", "truncated"])
    || raw.store_id !== index.storeID || raw.revision !== index.revision || raw.item_id !== indexed.id
    || raw.kind !== indexed.kind || raw.version !== indexed.version || raw.title !== indexed.title
    || (raw.topic ?? "") !== indexed.topic || (raw.valid_from ?? "") !== indexed.validFrom || (raw.valid_until ?? "") !== indexed.validUntil
    || raw.saved_at !== indexed.savedAt || raw.body_sha256 !== indexed.bodySHA256
    || typeof raw.body_text !== "string" || Array.from(raw.body_text).length > 4000 || typeof raw.truncated !== "boolean"
    || response.headers.get("ETag") !== index.etag) {
    throw new Error("BHG returned a Continuity item that no longer matches its exact index version.");
  }
  return { ...indexed, storeID: index.storeID, revision: index.revision, bodyText: raw.body_text, truncated: raw.truncated };
}

function sameLifePulseContinuityIndexItem(left: LifePulseContinuityIndexItem, right: LifePulseContinuityIndexItem): boolean {
  return left.id === right.id && left.kind === right.kind && left.version === right.version && left.title === right.title
    && left.topic === right.topic && left.validFrom === right.validFrom && left.validUntil === right.validUntil
    && left.savedAt === right.savedAt && left.bodySHA256 === right.bodySHA256;
}

function isPassportReference(value: unknown): value is string {
  return typeof value === "string" && value.trim() === value && value.length > 0 && passportReferencePattern.test(value);
}

function isOptionalPassportDate(value: unknown): boolean {
  if (value === undefined || value === "") return true;
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}$/u.test(value)) return false;
  const parsed = new Date(`${value}T00:00:00Z`);
  return Number.isFinite(parsed.valueOf()) && parsed.toISOString().slice(0, 10) === value;
}

function isLifePulsePassportSnapshot(value: unknown): value is LifePulsePassportSnapshot {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const snapshot = value as Record<string, unknown>;
  if (!isPassportReference(snapshot.store_id)
    || !Number.isSafeInteger(snapshot.revision) || Number(snapshot.revision) < 0
    || !Array.isArray(snapshot.items) || snapshot.items.length > 200) return false;
  const seenIDs = new Set<string>();
  const itemsValid = snapshot.items.every((rawItem) => {
    if (!rawItem || typeof rawItem !== "object" || Array.isArray(rawItem)) return false;
    const item = rawItem as Record<string, unknown>;
    if (!isPassportReference(item.id) || seenIDs.has(item.id)
      || (item.kind !== "note" && item.kind !== "plan") || !Array.isArray(item.versions)
      || item.versions.length < 1 || item.versions.length > 50) return false;
    seenIDs.add(item.id);
    const versions = item.versions as unknown[];
    return versions.every((rawVersion, index) => {
      if (!rawVersion || typeof rawVersion !== "object" || Array.isArray(rawVersion)) return false;
      const version = rawVersion as Record<string, unknown>;
      if (version.number !== index + 1 || !isPassportText(version.title, 120) || !isPassportText(version.body, 8000)
        || (version.topic !== undefined && version.topic !== "" && !isPassportText(version.topic, 80))
        || !isOptionalPassportDate(version.valid_from) || !isOptionalPassportDate(version.valid_until)
        || typeof version.saved_at !== "string" || !passportTimestampPattern.test(version.saved_at)
        || !Number.isFinite(Date.parse(version.saved_at))) return false;
      const provenance = version.provenance;
      if (provenance === undefined) return true;
      if (!provenance || typeof provenance !== "object" || Array.isArray(provenance)) return false;
      const source = provenance as Record<string, unknown>;
      return isPassportReference(source.source_id)
        && typeof source.source_sha256 === "string" && /^[0-9a-f]{64}$/u.test(source.source_sha256)
        && typeof source.quote_sha256 === "string" && /^[0-9a-f]{64}$/u.test(source.quote_sha256)
        && Number.isSafeInteger(source.start_byte) && Number(source.start_byte) >= 0
        && Number.isSafeInteger(source.end_byte) && Number(source.end_byte) > Number(source.start_byte);
    });
  });
  return itemsValid;
}

export async function loadLifePulseProtectedContext(
  fetcher: typeof fetch = fetch,
  now = Date.now(),
): Promise<LifePulseProtectedContextSnapshot> {
  const ownerResponse = await fetcher("/api/v1/owner-session/status", {
    method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store",
  });
  if (!ownerResponse.ok) throw new Error("Verify the current BHG owner session before loading saved context.");
  const owner = await ownerResponse.json() as { verified?: unknown; expires_at?: unknown };
  if (owner.verified !== true || (owner.expires_at !== undefined
    && (typeof owner.expires_at !== "string" || !Number.isFinite(Date.parse(owner.expires_at)) || Date.parse(owner.expires_at) <= now))) {
    throw new Error("The BHG owner session is unavailable. Saved context was not loaded.");
  }

  const response = await fetcher("/api/v1/passport/context/items", {
    method: "GET", credentials: "same-origin", headers: { Accept: "application/json" }, cache: "no-store",
  });
  if (!response.ok) {
    let detail = "The protected BHG context store is unavailable. No browser or memory fallback was used.";
    try {
      const body = await response.json() as { error?: unknown };
      if (typeof body.error === "string" && body.error.trim()) detail = body.error;
    } catch { /* Keep the bounded local message. */ }
    throw new Error(detail);
  }
  const raw = await response.json() as unknown;
  if (!isLifePulsePassportSnapshot(raw)) throw new Error("BHG returned an invalid saved-context snapshot.");
  const snapshot = raw;
  const etag = response.headers.get("ETag");
  if (etag !== `"passport-${snapshot.store_id}-${snapshot.revision}"`) {
    throw new Error("The saved-context revision did not match the protected-store snapshot.");
  }
  const items = snapshot.items.map((item) => {
    const latest = item.versions[item.versions.length - 1];
    const provenance = latest.provenance as Record<string, unknown> | undefined;
    return {
      id: item.id,
      kind: item.kind,
      version: Number(latest.number),
      title: String(latest.title),
      body: String(latest.body),
      topic: typeof latest.topic === "string" ? latest.topic : "",
      validUntil: typeof latest.valid_until === "string" ? latest.valid_until : "",
      ...(typeof provenance?.source_id === "string" ? { sourceID: provenance.source_id } : {}),
      ...(typeof provenance?.source_sha256 === "string" ? { sourceSHA256: provenance.source_sha256 } : {}),
    };
  });
  return { storeID: snapshot.store_id, revision: snapshot.revision, items };
}

export type LifePulseAcceptedPlanContextSnapshot = LifePulseProtectedContextSnapshot & {
  planRevision: number;
  digest: string;
};

export async function loadLifePulseAcceptedPlanContext(
  fetcher: typeof fetch = fetch,
): Promise<LifePulseAcceptedPlanContextSnapshot> {
  if (!await verifyProtectedOwnerSession(fetcher)) {
    throw new Error("Verify the current BHG owner session before loading accepted-plan context.");
  }
  let snapshot: AcceptedPlanSnapshot;
  try {
    snapshot = await readProtectedAcceptedPlan(fetcher);
  } catch (cause) {
    throw new Error(cause instanceof Error ? cause.message : "The accepted plan could not be loaded.");
  }

  const items: LifePulseProtectedContextItem[] = [];
  const plan = snapshot.current;
  if (plan && snapshot.digest) {
    if (plan.goal.name.trim()) {
      const itemID = `goal:${plan.plan_id}`;
      items.push({
        id: `accepted-plan:${itemID}`,
        kind: "goal",
        version: snapshot.plan_revision,
        title: `Goal · ${plan.goal.name}`,
        body: plan.goal.name,
        topic: "goal",
        validUntil: "",
        domain: "goals-projects",
        searchPhrase: plan.goal.name,
        sourceID: plan.plan_id,
        sourceSHA256: snapshot.digest,
      });
    }
    for (const trip of plan.trips) {
      const itemID = `trip:${trip.id}`;
      const body = [trip.title, trip.origin, trip.destination, trip.hotel.name, trip.meeting.title, trip.follow_up.task_title]
        .filter((value) => value.trim()).join(" · ");
      if (!body) continue;
      items.push({
        id: `accepted-plan:${itemID}`,
        kind: "trip",
        version: snapshot.plan_revision,
        title: `Trip · ${trip.title || trip.destination || trip.id}`,
        body,
        topic: "travel",
        validUntil: "",
        domain: "travel-places",
        searchPhrase: trip.title || trip.destination || trip.origin,
        sourceID: plan.plan_id,
        sourceSHA256: snapshot.digest,
      });
    }
    for (const goal of plan.long_term_goals) {
      const itemID = `long-term-goal:${goal.id}`;
      const body = [goal.title, goal.source_note, ...goal.milestones.map((milestone) => milestone.title)]
        .filter((value) => value.trim()).join(" · ");
      if (!body) continue;
      items.push({
        id: `accepted-plan:${itemID}`,
        kind: "goal",
        version: snapshot.plan_revision,
        title: `Goal · ${goal.title}`,
        body,
        topic: goal.kind,
        validUntil: "",
        domain: goal.kind === "job" ? "work-learning" : goal.kind === "training" ? "education-learning" : "goals-projects",
        searchPhrase: goal.title,
        sourceID: plan.plan_id,
        sourceSHA256: snapshot.digest,
      });
    }
  }
  return {
    storeID: snapshot.store_id,
    revision: snapshot.store_revision,
    planRevision: snapshot.plan_revision,
    digest: snapshot.digest ?? "",
    items,
  };
}

export type LifePulseHouseholdPlanContextSnapshot = LifePulseProtectedContextSnapshot & {
  planRevision: number;
  digest: string;
};

export async function loadLifePulseHouseholdPlanContext(
  fetcher: typeof fetch = fetch,
): Promise<LifePulseHouseholdPlanContextSnapshot> {
  if (!await verifyProtectedOwnerSession(fetcher)) {
    throw new Error("Verify the current BHG owner session before loading household context.");
  }
  let snapshot: HouseholdPlanSnapshot;
  try {
    snapshot = await readProtectedHouseholdPlan(fetcher);
  } catch (cause) {
    throw new Error(cause instanceof Error ? cause.message : "The household plan could not be loaded.");
  }

  const items: LifePulseProtectedContextItem[] = [];
  const plan = snapshot.plan;
  const addItem = (kind: "household" | "work", id: string, title: string, body: string, topic: string, domain: string, searchPhrase: string) => {
    if (!body.trim() || !snapshot.digest) return;
    items.push({
      id: `household-plan:${id}`,
      kind,
      version: snapshot.plan_revision,
      title,
      body,
      topic,
      validUntil: "",
      domain,
      searchPhrase,
      sourceID: "household-plan",
      sourceSHA256: snapshot.digest,
    });
  };
  if (plan) {
    if (plan.household_task.title.trim()) {
      addItem("household", "task", `Home task · ${plan.household_task.title}`, plan.household_task.title,
        "household task", "home-household", plan.household_task.title);
    }
    if (plan.weekly_shift.title.trim()) {
      addItem("work", "shift", `Workday · ${plan.weekly_shift.title}`, plan.weekly_shift.title,
        "work shift", "work-learning", plan.weekly_shift.title);
    }
    const handoffBody = [plan.household_handoff.title, plan.household_handoff.place].filter((value) => value.trim()).join(" · ");
    if (handoffBody) {
      addItem("household", "handoff", `Household handoff · ${plan.household_handoff.title || plan.household_handoff.place}`, handoffBody,
        "household handoff", "family-relationships", plan.household_handoff.title || plan.household_handoff.place);
    }
  }
  return {
    storeID: snapshot.store_id,
    revision: snapshot.store_revision,
    planRevision: snapshot.plan_revision,
    digest: snapshot.digest ?? "",
    items,
  };
}

function parseLifePulseResult(value: unknown, expectedQuery: string): LifePulseResult {
  if (!value || typeof value !== "object") throw new Error("The news response was not a valid object.");
  const result = value as Partial<LifePulseResult>;
  if (result.provider !== "GDELT DOC 2.0" || result.attribution !== "The GDELT Project"
    || result.attributionUrl !== "https://www.gdeltproject.org/" || result.query !== expectedQuery
    || result.readOnly !== true || result.rawDataRetained !== false || !Array.isArray(result.articles)
    || result.articles.length > 50 || typeof result.retrievedAt !== "string" || !Number.isFinite(Date.parse(result.retrievedAt))) {
    throw new Error("BHG rejected a news response that did not match the bounded, read-only source contract.");
  }
  const articles = result.articles.map((candidate) => {
    if (!candidate || typeof candidate !== "object") throw new Error("The news response contained an invalid citation.");
    const article = candidate as LifePulseArticle;
    let parsedURL: URL;
    try { parsedURL = new URL(article.url); }
    catch { throw new Error("The news response contained an invalid citation link."); }
    if (parsedURL.protocol !== "https:" || parsedURL.username || parsedURL.password || parsedURL.hash
      || parsedURL.hostname.toLowerCase() !== article.domain?.toLowerCase()
      || typeof article.title !== "string" || !article.title.trim() || article.title.length > 240
      || (article.seenAt !== undefined && !Number.isFinite(Date.parse(article.seenAt)))) {
      throw new Error("BHG rejected a citation with an unsafe link or invalid fields.");
    }
    return { ...article, domain: parsedURL.hostname.toLowerCase() };
  });
  return { ...result, articles } as LifePulseResult;
}

async function requestLifePulseSearch(topics: LifePulseTopic[], query: string): Promise<LifePulseResult> {
  const response = await fetch("/api/v1/life-pulse/search", {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-BHG-Owner-Started": "true" },
    cache: "no-store",
    body: JSON.stringify({ topics: topics.map(({ category, term }) => ({ category, term })) }),
  });
  if (!response.ok) {
    if (response.status === 429) throw new Error("The news index is rate limiting requests. Wait a little before searching again.");
    let detail = "The public news search is unavailable.";
    try {
      const body = await response.json() as { error?: string };
      if (body.error) detail = body.error;
    } catch { /* Keep the bounded status message. */ }
    throw new Error(detail);
  }
  return parseLifePulseResult(await response.json(), query);
}

function parseLifePulseNWSAlerts(value: unknown, expectedArea: string): LifePulseNWSAlertsResult {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("The NWS alert response was not a valid object.");
  const raw = value as Record<string, unknown>;
  let source: URL;
  try { source = new URL(String(raw.sourceUrl ?? "")); }
  catch { throw new Error("BHG rejected an invalid NWS alert source link."); }
  if (!hasOnlyLifePulseKeys(raw, ["provider", "area", "sourceUrl", "retrievedAt", "alerts", "truncated", "readOnly", "rawDataRetained"])
    || raw.provider !== "National Weather Service" || raw.area !== expectedArea || source.protocol !== "https:"
    || source.hostname !== "api.weather.gov" || source.port && source.port !== "443" || source.pathname !== "/alerts/active" || source.searchParams.get("area") !== expectedArea
    || [...source.searchParams.keys()].some((key) => key !== "area") || source.username || source.password || source.hash
    || typeof raw.retrievedAt !== "string" || !Number.isFinite(Date.parse(raw.retrievedAt)) || !Array.isArray(raw.alerts) || raw.alerts.length > 50
    || typeof raw.truncated !== "boolean" || raw.readOnly !== true || raw.rawDataRetained !== false) {
    throw new Error("BHG rejected a response that did not match the bounded, read-only NWS alert contract.");
  }
  const alerts = raw.alerts.map((candidate) => {
    if (!candidate || typeof candidate !== "object" || Array.isArray(candidate)) throw new Error("The NWS alert response contained an invalid alert.");
    const alert = candidate as Record<string, unknown>;
    let alertURL: URL;
    try { alertURL = new URL(String(alert.sourceUrl ?? "")); }
    catch { throw new Error("The NWS alert response contained an invalid source link."); }
    const validTimestamp = (candidateValue: unknown, required: boolean) => candidateValue === undefined && !required
      || typeof candidateValue === "string" && Number.isFinite(Date.parse(candidateValue));
    if (!hasOnlyLifePulseKeys(alert, ["event", "headline", "area", "severity", "certainty", "urgency", "sentAt", "effectiveAt", "expiresAt", "sourceUrl"])
      || typeof alert.event !== "string" || !alert.event.trim() || alert.event.length > 120
      || alert.headline !== undefined && (typeof alert.headline !== "string" || alert.headline.length > 240)
      || typeof alert.area !== "string" || !alert.area.trim() || alert.area.length > 320
      || !["Extreme", "Severe", "Moderate", "Minor", "Unknown"].includes(String(alert.severity))
      || !["Observed", "Likely", "Possible", "Unlikely", "Unknown"].includes(String(alert.certainty))
      || !["Immediate", "Expected", "Future", "Past", "Unknown"].includes(String(alert.urgency))
      || !validTimestamp(alert.sentAt, true) || !validTimestamp(alert.effectiveAt, false) || !validTimestamp(alert.expiresAt, false)
      || alertURL.protocol !== "https:" || alertURL.hostname !== "api.weather.gov" || alertURL.port && alertURL.port !== "443" || !alertURL.pathname.startsWith("/alerts/")
      || alertURL.search || alertURL.hash || alertURL.username || alertURL.password) {
      throw new Error("BHG rejected an NWS alert with unsafe links or invalid fields.");
    }
    return { ...alert, sourceUrl: alertURL.toString() } as LifePulseNWSAlert;
  });
  return { ...raw, sourceUrl: source.toString(), alerts } as LifePulseNWSAlertsResult;
}

export async function requestLifePulseNWSAlerts(area: string, fetcher: typeof fetch = fetch): Promise<LifePulseNWSAlertsResult> {
  if (!LIFE_PULSE_NWS_ALERT_AREAS.some((candidate) => candidate.code === area)) throw new Error("Choose a state or territory before checking active NWS alerts.");
  const response = await fetcher("/api/v1/life-pulse/weather-alerts", {
    method: "POST", headers: { "Content-Type": "application/json", "X-BHG-Owner-Started": "true" },
    cache: "no-store", credentials: "same-origin", body: JSON.stringify({ area }),
  });
  if (!response.ok) {
    let detail = "The National Weather Service active-alert feed is unavailable.";
    try { const body = await response.json() as { error?: string }; if (body.error) detail = body.error; }
    catch { /* Keep the bounded service message. */ }
    throw new Error(detail);
  }
  return parseLifePulseNWSAlerts(await response.json(), area);
}

export function parseLifePulseLegislationResult(value: unknown, expectedTopics: LifePulseTopic[]): LifePulseLegislationResult {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("The Congress.gov response was not a valid object.");
  const result = value as Record<string, unknown>;
  if (!hasOnlyLifePulseKeys(result, ["provider", "attribution", "attributionUrl", "retrievedAt", "topics", "items", "scannedCount", "providerCount", "truncated", "readOnly", "rawDataRetained"])
    || result.provider !== "Congress.gov API v3" || result.attribution !== "Congress.gov · Library of Congress"
    || result.attributionUrl !== "https://www.congress.gov/" || typeof result.retrievedAt !== "string" || !Number.isFinite(Date.parse(result.retrievedAt))
    || result.readOnly !== true || result.rawDataRetained !== false || !Array.isArray(result.topics) || !Array.isArray(result.items)
    || result.items.length > 25 || !Number.isSafeInteger(result.scannedCount) || Number(result.scannedCount) < 0 || Number(result.scannedCount) > 250
    || !Number.isSafeInteger(result.providerCount) || Number(result.providerCount) < Number(result.scannedCount)
    || typeof result.truncated !== "boolean") {
    throw new Error("BHG rejected a legislative response that did not match the bounded, read-only source contract.");
  }
  const expectedMap = new Map<string, LifePulseTopic>();
  for (const topic of expectedTopics.filter((candidate) => candidate.category === "politics")) {
    const term = topic.term.trim().replaceAll(/\s+/g, " ");
    const key = `${topic.category}\u0000${term.toLocaleLowerCase()}`;
    if (term) expectedMap.set(key, { category: "politics", term });
  }
  const expected = [...expectedMap.values()];
  if (JSON.stringify(result.topics) !== JSON.stringify(expected) || expected.length === 0) {
    throw new Error("BHG rejected a federal legislative response for different interests.");
  }
  const knownTerms = new Set(expected.map((topic) => topic.term.toLocaleLowerCase()));
  const typeSlugs: Record<LifePulseLegislationItem["billType"], string> = {
    HR: "house-bill", S: "senate-bill", HJRES: "house-joint-resolution", SJRES: "senate-joint-resolution",
    HCONRES: "house-concurrent-resolution", SCONRES: "senate-concurrent-resolution", HRES: "house-resolution", SRES: "senate-resolution",
  };
  const items = result.items.map((candidate) => {
    if (!candidate || typeof candidate !== "object" || Array.isArray(candidate)) throw new Error("The Congress.gov response contained an invalid bill.");
    const item = candidate as Record<string, unknown>;
    if (!hasOnlyLifePulseKeys(item, ["congress", "billType", "billNumber", "title", "latestAction", "latestActionDate", "url", "matchedTerms"])
      || !Number.isSafeInteger(item.congress) || Number(item.congress) < 1 || Number(item.congress) > 999
      || typeof item.billType !== "string" || !Object.hasOwn(typeSlugs, item.billType)
      || typeof item.billNumber !== "string" || !/^\d{1,6}$/u.test(item.billNumber)
      || typeof item.title !== "string" || !item.title.trim() || Array.from(item.title).length > 240
      || item.latestAction !== undefined && (typeof item.latestAction !== "string" || Array.from(item.latestAction).length > 320)
      || item.latestActionDate !== undefined && (typeof item.latestActionDate !== "string" || !/^\d{4}-\d{2}-\d{2}$/u.test(item.latestActionDate) || !Number.isFinite(Date.parse(item.latestActionDate)) || new Date(item.latestActionDate).toISOString().slice(0, 10) !== item.latestActionDate)
      || !Array.isArray(item.matchedTerms) || item.matchedTerms.length === 0 || item.matchedTerms.length > expected.length
      || item.matchedTerms.some((term) => typeof term !== "string" || !knownTerms.has(term.toLocaleLowerCase()))) {
      throw new Error("BHG rejected a bill with invalid metadata or an unrelated interest match.");
    }
    let url: URL;
    try { url = new URL(String(item.url)); }
    catch { throw new Error("BHG rejected an invalid Congress.gov bill link."); }
    const expectedPath = `/bill/${item.congress}th-congress/${typeSlugs[item.billType as LifePulseLegislationItem["billType"]]}/${item.billNumber}`;
    if (url.protocol !== "https:" || url.hostname !== "www.congress.gov" || (url.port && url.port !== "443")
      || url.username || url.password || url.search || url.hash || url.pathname !== expectedPath) {
      throw new Error("BHG rejected an unsafe or mismatched Congress.gov bill link.");
    }
    return { ...item, url: url.toString() } as LifePulseLegislationItem;
  });
  return { ...result, topics: expected, items } as unknown as LifePulseLegislationResult;
}

export async function requestLifePulseLegislation(topics: LifePulseTopic[], fetcher: typeof fetch = fetch): Promise<LifePulseLegislationResult> {
  const unique = new Map<string, LifePulseTopic>();
  for (const topic of topics.filter((candidate) => candidate.category === "politics")) {
    const term = topic.term.trim().replaceAll(/\s+/g, " ");
    if (term) unique.set(`${topic.category}\u0000${term.toLocaleLowerCase()}`, { category: "politics", term });
  }
  const selected = [...unique.values()];
  if (selected.length === 0) throw new Error("Add a politics interest before checking federal bill actions.");
  const response = await fetcher("/api/v1/life-pulse/legislation", {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-BHG-Owner-Started": "true" },
    cache: "no-store",
    credentials: "same-origin",
    body: JSON.stringify({ topics: selected }),
  });
  if (!response.ok) {
    let detail = response.status === 503 ? "The federal legislation feed is not configured on this BHG service." : "Congress.gov is unavailable for this read.";
    try { const body = await response.json() as { error?: string }; if (body.error) detail = body.error; }
    catch { /* Keep the bounded source message. */ }
    throw new Error(detail);
  }
  return parseLifePulseLegislationResult(await response.json(), selected);
}

export function parseLifePulseSportsResult(value: unknown, expectedQuery: LifePulseSportsQuery): LifePulseSportsResult {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("The sports response was not a valid object.");
  const result = value as Record<string, unknown>;
  const expectedSport = expectedQuery.sport.trim().toLowerCase();
  const expectedCompetition = expectedQuery.competition.trim().toLowerCase();
  const expectedDate = expectedQuery.date;
  const expectedMap = new Map<string, LifePulseTopic>();
  for (const topic of expectedQuery.topics.filter((candidate) => candidate.category === "sports")) {
    const term = topic.term.trim().replaceAll(/\s+/gu, " ");
    const key = `${topic.category}\u0000${term.toLocaleLowerCase()}`;
    if (term) expectedMap.set(key, { category: "sports", term });
  }
  const expected = [...expectedMap.values()];
  if (!lifePulseSportsSlugPattern.test(expectedSport) || !lifePulseSportsSlugPattern.test(expectedCompetition)
    || !lifePulseISODatePattern.test(expectedDate) || !Number.isFinite(Date.parse(`${expectedDate}T00:00:00Z`)) || new Date(`${expectedDate}T00:00:00Z`).toISOString().slice(0, 10) !== expectedDate || expected.length === 0
    || !hasOnlyLifePulseKeys(result, ["provider", "attribution", "attributionUrl", "retrievedAt", "sport", "competition", "date", "topics", "events", "scannedCount", "truncated", "readOnly", "rawDataRetained"])
    || result.provider !== "SportsDataIO Global Sports API" || result.attribution !== "SportsDataIO"
    || result.attributionUrl !== "https://sportsdata.io/global-api" || typeof result.retrievedAt !== "string" || !Number.isFinite(Date.parse(result.retrievedAt))
    || result.sport !== expectedSport || result.competition !== expectedCompetition || result.date !== expectedDate
    || result.readOnly !== true || result.rawDataRetained !== false || !Array.isArray(result.topics) || !Array.isArray(result.events)
    || result.events.length > 100 || !Number.isSafeInteger(result.scannedCount) || Number(result.scannedCount) < result.events.length || Number(result.scannedCount) > 5000
    || typeof result.truncated !== "boolean" || result.truncated && result.events.length !== 100) {
    throw new Error("BHG rejected a sports response that did not match the bounded, read-only schedule contract.");
  }
  if (JSON.stringify(result.topics) !== JSON.stringify(expected)) {
    throw new Error("BHG rejected a sports schedule for different interests.");
  }
  const knownTerms = new Set(expected.map((topic) => topic.term.toLocaleLowerCase()));
  const seenEventIDs = new Set<number>();
  const events = result.events.map((candidate) => {
    if (!candidate || typeof candidate !== "object" || Array.isArray(candidate)) throw new Error("The sports response contained an invalid event.");
    const event = candidate as Record<string, unknown>;
    if (!hasOnlyLifePulseKeys(event, ["eventId", "name", "startDate", "status", "statusLabel", "venue", "participants", "matchedTerms"])
      || !Number.isSafeInteger(event.eventId) || Number(event.eventId) < 1 || seenEventIDs.has(Number(event.eventId))
      || typeof event.name !== "string" || !event.name.trim() || Array.from(event.name).length > 180
      || typeof event.startDate !== "string" || !Number.isFinite(Date.parse(event.startDate)) || event.startDate.slice(0, 10) !== expectedDate
      || event.status !== undefined && (typeof event.status !== "string" || Array.from(event.status).length > 40)
      || event.statusLabel !== undefined && (typeof event.statusLabel !== "string" || Array.from(event.statusLabel).length > 100)
      || event.venue !== undefined && (typeof event.venue !== "string" || Array.from(event.venue).length > 120)
      || !Array.isArray(event.participants) || event.participants.length > 16 || !Array.isArray(event.matchedTerms)
      || event.matchedTerms.length === 0 || event.matchedTerms.length > expected.length
      || event.matchedTerms.some((term) => typeof term !== "string" || !knownTerms.has(term.toLocaleLowerCase()))) {
      throw new Error("BHG rejected an event with invalid metadata or an unrelated interest match.");
    }
    seenEventIDs.add(Number(event.eventId));
    const participants = event.participants.map((candidateParticipant) => {
      if (!candidateParticipant || typeof candidateParticipant !== "object" || Array.isArray(candidateParticipant)) throw new Error("The sports response contained an invalid participant.");
      const participant = candidateParticipant as Record<string, unknown>;
      if (!hasOnlyLifePulseKeys(participant, ["name", "type"]) || typeof participant.name !== "string" || !participant.name.trim() || Array.from(participant.name).length > 120
        || participant.type !== undefined && (typeof participant.type !== "string" || Array.from(participant.type).length > 40)) {
        throw new Error("BHG rejected an event participant with invalid metadata.");
      }
      return participant as LifePulseSportsParticipant;
    });
    return { ...event, participants } as LifePulseSportsEvent;
  });
  return { ...result, topics: expected, events } as unknown as LifePulseSportsResult;
}

const lifePulseSportsSlugPattern = /^[a-z0-9]+(?:-[a-z0-9]+){0,7}$/u;
const lifePulseISODatePattern = /^\d{4}-\d{2}-\d{2}$/u;

export async function requestLifePulseSportsSchedule(query: LifePulseSportsQuery, fetcher: typeof fetch = fetch): Promise<LifePulseSportsResult> {
  const sport = query.sport.trim().toLowerCase();
  const competition = query.competition.trim().toLowerCase();
  const selected = new Map<string, LifePulseTopic>();
  for (const topic of query.topics.filter((candidate) => candidate.category === "sports")) {
    const term = topic.term.trim().replaceAll(/\s+/gu, " ");
    if (term) selected.set(`${topic.category}\u0000${term.toLocaleLowerCase()}`, { category: "sports", term });
  }
  const expectedQuery = { sport, competition, date: query.date, topics: [...selected.values()] };
  if (!lifePulseSportsSlugPattern.test(sport) || !lifePulseSportsSlugPattern.test(competition)
    || !lifePulseISODatePattern.test(query.date) || !Number.isFinite(Date.parse(`${query.date}T00:00:00Z`))
    || new Date(`${query.date}T00:00:00Z`).toISOString().slice(0, 10) !== query.date || expectedQuery.topics.length === 0) {
    throw new Error("Choose a sports interest, valid provider sport and competition slugs, and one UTC date.");
  }
  const response = await fetcher("/api/v1/life-pulse/sports/schedule", {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-BHG-Owner-Started": "true" },
    cache: "no-store",
    credentials: "same-origin",
    body: JSON.stringify(expectedQuery),
  });
  if (!response.ok) {
    let detail = response.status === 503 ? "The licensed sports schedule source is not configured on this BHG service." : "The sports schedule source is unavailable for this read.";
    try { const body = await response.json() as { error?: string }; if (body.error) detail = body.error; }
    catch { /* Keep the bounded source message. */ }
    throw new Error(detail);
  }
  return parseLifePulseSportsResult(await response.json(), expectedQuery);
}

export function parseLifePulseSportsResultsResult(value: unknown, expectedQuery: LifePulseSportsResultsQuery): LifePulseSportsResultsResult {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("The sports results response was not a valid object.");
  const result = value as Record<string, unknown>;
  const expectedSport = expectedQuery.sport.trim().toLowerCase();
  const expectedCompetition = expectedQuery.competition.trim().toLowerCase();
  const expectedMap = new Map<string, LifePulseTopic>();
  for (const topic of expectedQuery.topics.filter((candidate) => candidate.category === "sports")) {
    const term = topic.term.trim().replaceAll(/\s+/gu, " ");
    if (term) expectedMap.set(`sports\u0000${term.toLocaleLowerCase()}`, { category: "sports", term });
  }
  const expected = [...expectedMap.values()];
  if (!lifePulseSportsSlugPattern.test(expectedSport) || !lifePulseSportsSlugPattern.test(expectedCompetition)
    || !lifePulseISODatePattern.test(expectedQuery.date) || !Number.isFinite(Date.parse(`${expectedQuery.date}T00:00:00Z`))
    || new Date(`${expectedQuery.date}T00:00:00Z`).toISOString().slice(0, 10) !== expectedQuery.date || expected.length === 0
    || expectedQuery.mode !== "final" && expectedQuery.mode !== "live"
    || !hasOnlyLifePulseKeys(result, ["provider", "attribution", "attributionUrl", "retrievedAt", "sport", "competition", "date", "mode", "topics", "events", "scannedCount", "truncated", "readOnly", "rawDataRetained"])
    || result.provider !== "SportsDataIO Global Sports API" || result.attribution !== "SportsDataIO"
    || result.attributionUrl !== "https://sportsdata.io/global-api" || typeof result.retrievedAt !== "string" || !Number.isFinite(Date.parse(result.retrievedAt))
    || result.sport !== expectedSport || result.competition !== expectedCompetition || result.date !== expectedQuery.date || result.mode !== expectedQuery.mode
    || result.readOnly !== true || result.rawDataRetained !== false || !Array.isArray(result.topics) || !Array.isArray(result.events)
    || result.events.length > 100 || !Number.isSafeInteger(result.scannedCount) || Number(result.scannedCount) < result.events.length || Number(result.scannedCount) > 5000
    || typeof result.truncated !== "boolean" || result.truncated && result.events.length !== 100) {
    throw new Error("BHG rejected sports results that did not match the bounded, read-only contract.");
  }
  if (JSON.stringify(result.topics) !== JSON.stringify(expected)) throw new Error("BHG rejected sports results for different interests.");
  const knownTerms = new Set(expected.map((topic) => topic.term.toLocaleLowerCase()));
  const seenEventIDs = new Set<number>();
  const events = result.events.map((candidate) => {
    if (!candidate || typeof candidate !== "object" || Array.isArray(candidate)) throw new Error("The sports results contained an invalid event.");
    const event = candidate as Record<string, unknown>;
    if (!hasOnlyLifePulseKeys(event, ["eventId", "name", "startDate", "status", "statusLabel", "participants", "matchedTerms"])
      || !Number.isSafeInteger(event.eventId) || Number(event.eventId) < 1 || seenEventIDs.has(Number(event.eventId))
      || typeof event.name !== "string" || !event.name.trim() || Array.from(event.name).length > 180
      || typeof event.startDate !== "string" || !Number.isFinite(Date.parse(event.startDate)) || event.startDate.slice(0, 10) !== expectedQuery.date
      || event.status !== undefined && (typeof event.status !== "string" || Array.from(event.status).length > 40)
      || event.statusLabel !== undefined && (typeof event.statusLabel !== "string" || Array.from(event.statusLabel).length > 100)
      || !Array.isArray(event.participants) || event.participants.length < 1 || event.participants.length > 16 || !Array.isArray(event.matchedTerms)
      || event.matchedTerms.length < 1 || event.matchedTerms.length > expected.length
      || event.matchedTerms.some((term) => typeof term !== "string" || !knownTerms.has(term.toLocaleLowerCase()))) {
      throw new Error("BHG rejected a sports results event with invalid metadata or an unrelated interest match.");
    }
    seenEventIDs.add(Number(event.eventId));
    const participants = event.participants.map((candidateParticipant) => {
      if (!candidateParticipant || typeof candidateParticipant !== "object" || Array.isArray(candidateParticipant)) throw new Error("The sports results contained an invalid participant.");
      const participant = candidateParticipant as Record<string, unknown>;
      if (!hasOnlyLifePulseKeys(participant, ["name", "type", "score", "scoreLabel", "gameScore", "periods"])
        || typeof participant.name !== "string" || !participant.name.trim() || Array.from(participant.name).length > 120
        || participant.type !== undefined && (typeof participant.type !== "string" || Array.from(participant.type).length > 40)
        || participant.score !== undefined && (!Number.isSafeInteger(participant.score) || Number(participant.score) < 0 || Number(participant.score) > 1000000)
        || participant.scoreLabel !== undefined && !["Final", "Score", "Regulation", "Sets"].includes(String(participant.scoreLabel))
        || participant.gameScore !== undefined && (typeof participant.gameScore !== "string" || !participant.gameScore.trim() || Array.from(participant.gameScore).length > 40)
        || !Array.isArray(participant.periods) || participant.periods.length > 20
        || participant.score === undefined && participant.gameScore === undefined && participant.periods.length === 0) {
        throw new Error("BHG rejected a sports participant score with invalid metadata.");
      }
      const periods = participant.periods.map((candidatePeriod) => {
        if (!candidatePeriod || typeof candidatePeriod !== "object" || Array.isArray(candidatePeriod)) throw new Error("The sports results contained an invalid period score.");
        const period = candidatePeriod as Record<string, unknown>;
        if (!hasOnlyLifePulseKeys(period, ["name", "type", "order", "score", "tiebreakScore"])
          || !Number.isSafeInteger(period.order) || Number(period.order) < 1 || Number(period.order) > 20
          || period.name !== undefined && (typeof period.name !== "string" || Array.from(period.name).length > 50)
          || period.type !== undefined && (typeof period.type !== "string" || Array.from(period.type).length > 40)
          || period.score !== undefined && (!Number.isSafeInteger(period.score) || Number(period.score) < 0 || Number(period.score) > 1000000)
          || period.tiebreakScore !== undefined && (!Number.isSafeInteger(period.tiebreakScore) || Number(period.tiebreakScore) < 0 || Number(period.tiebreakScore) > 1000000)) {
          throw new Error("BHG rejected a period score with invalid metadata.");
        }
        return period as unknown as LifePulseSportsPeriodScore;
      });
      return { ...participant, periods } as unknown as LifePulseSportsParticipantScore;
    });
    return { ...event, participants } as unknown as LifePulseSportsResultsEvent;
  });
  return { ...result, topics: expected, events } as unknown as LifePulseSportsResultsResult;
}

export async function requestLifePulseSportsResults(query: LifePulseSportsResultsQuery, fetcher: typeof fetch = fetch): Promise<LifePulseSportsResultsResult> {
  const sport = query.sport.trim().toLowerCase();
  const competition = query.competition.trim().toLowerCase();
  const selected = new Map<string, LifePulseTopic>();
  for (const topic of query.topics.filter((candidate) => candidate.category === "sports")) {
    const term = topic.term.trim().replaceAll(/\s+/gu, " ");
    if (term) selected.set(`${topic.category}\u0000${term.toLocaleLowerCase()}`, { category: "sports", term });
  }
  const expectedQuery = { sport, competition, date: query.date, mode: query.mode, topics: [...selected.values()] };
  if (!lifePulseSportsSlugPattern.test(sport) || !lifePulseSportsSlugPattern.test(competition)
    || !lifePulseISODatePattern.test(query.date) || !Number.isFinite(Date.parse(`${query.date}T00:00:00Z`))
    || new Date(`${query.date}T00:00:00Z`).toISOString().slice(0, 10) !== query.date || expectedQuery.topics.length === 0
    || expectedQuery.mode !== "final" && expectedQuery.mode !== "live") {
    throw new Error("Choose a sports interest, valid provider sport and competition slugs, one UTC date, and final or live scores.");
  }
  const response = await fetcher("/api/v1/life-pulse/sports/results", {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-BHG-Owner-Started": "true" },
    cache: "no-store",
    credentials: "same-origin",
    body: JSON.stringify(expectedQuery),
  });
  if (!response.ok) {
    let detail = response.status === 503 ? "The licensed sports results source is not configured on this BHG service." : "Sports results are unavailable for this read.";
    try { const body = await response.json() as { error?: string }; if (body.error) detail = body.error; }
    catch { /* Keep the bounded source message. */ }
    throw new Error(detail);
  }
  return parseLifePulseSportsResultsResult(await response.json(), expectedQuery);
}

const lifePulseEventCityPattern = /^[\p{L}\p{N}][\p{L}\p{N} .,'-]{0,79}$/u;
const lifePulseCountryCodePattern = /^[A-Z]{2}$/u;

function normalizeLifePulseEventDate(value: string): string {
  if (!/^\d{4}-\d{2}-\d{2}$/u.test(value) || !Number.isFinite(Date.parse(`${value}T00:00:00Z`)) || new Date(`${value}T00:00:00Z`).toISOString().slice(0, 10) !== value) {
    throw new Error("Choose valid start and end dates for the event window.");
  }
  return value;
}

export function parseLifePulseEventsResult(value: unknown, expectedQuery: LifePulseEventsQuery): LifePulseEventsResult {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("The event response was not a valid object.");
  const result = value as Record<string, unknown>;
  const city = expectedQuery.city.trim().replaceAll(/\s+/gu, " ");
  const countryCode = expectedQuery.countryCode.trim().toUpperCase();
  const startDate = normalizeLifePulseEventDate(expectedQuery.startDate);
  const endDate = normalizeLifePulseEventDate(expectedQuery.endDate);
  const start = Date.parse(`${startDate}T00:00:00Z`);
  const end = Date.parse(`${endDate}T00:00:00Z`);
  const expectedTopics = expectedQuery.topics.map(({ category, term }) => ({ category, term: term.trim().replaceAll(/\s+/gu, " ") }));
  if (!lifePulseEventCityPattern.test(city) || !lifePulseCountryCodePattern.test(countryCode) || end < start || end - start > 30 * 24 * 60 * 60 * 1000 || expectedTopics.length === 0
    || !hasOnlyLifePulseKeys(result, ["provider", "attribution", "attributionUrl", "retrievedAt", "city", "countryCode", "startDate", "endDate", "topics", "events", "scannedCount", "providerCount", "truncated", "readOnly", "rawDataRetained"])
    || result.provider !== "Ticketmaster Discovery API v2" || result.attribution !== "Ticketmaster Discovery API"
    || result.attributionUrl !== "https://developer.ticketmaster.com/products-and-docs/apis/discovery-api/v2/" || typeof result.retrievedAt !== "string" || !Number.isFinite(Date.parse(result.retrievedAt))
    || result.city !== city || result.countryCode !== countryCode || result.startDate !== startDate || result.endDate !== endDate
    || result.readOnly !== true || result.rawDataRetained !== false || !Array.isArray(result.topics) || !Array.isArray(result.events)
    || result.events.length > 100 || !Number.isSafeInteger(result.scannedCount) || Number(result.scannedCount) < result.events.length || Number(result.scannedCount) > 200
    || !Number.isSafeInteger(result.providerCount) || Number(result.providerCount) < Number(result.scannedCount) || typeof result.truncated !== "boolean") {
    throw new Error("BHG rejected an event response outside the bounded, read-only contract.");
  }
  if (JSON.stringify(result.topics) !== JSON.stringify(expectedTopics)) throw new Error("BHG rejected events returned for different interests.");
  const knownTerms = new Set(expectedTopics.map((topic) => topic.term.toLocaleLowerCase()));
  const seenIDs = new Set<string>();
  const events = result.events.map((candidate) => {
    if (!candidate || typeof candidate !== "object" || Array.isArray(candidate)) throw new Error("The event response contained an invalid event.");
    const event = candidate as Record<string, unknown>;
    if (!hasOnlyLifePulseKeys(event, ["id", "name", "url", "localDate", "localTime", "timezone", "venue", "city", "attractions", "matchedTerms"])
      || typeof event.id !== "string" || !event.id.trim() || event.id.length > 80 || seenIDs.has(event.id)
      || typeof event.name !== "string" || !event.name.trim() || Array.from(event.name).length > 180
      || typeof event.url !== "string" || !isSafeLifePulseEventURL(event.url)
      || typeof event.localDate !== "string" || !/^\d{4}-\d{2}-\d{2}$/u.test(event.localDate) || event.localDate < startDate || event.localDate > endDate
      || event.localTime !== undefined && (typeof event.localTime !== "string" || !/^\d{2}:\d{2}$/u.test(event.localTime))
      || event.timezone !== undefined && (typeof event.timezone !== "string" || event.timezone.length > 80)
      || event.venue !== undefined && (typeof event.venue !== "string" || Array.from(event.venue).length > 120)
      || event.city !== undefined && (typeof event.city !== "string" || Array.from(event.city).length > 80)
      || !Array.isArray(event.attractions) || event.attractions.length > 8 || event.attractions.some((name) => typeof name !== "string" || !name.trim() || Array.from(name).length > 120)
      || !Array.isArray(event.matchedTerms) || event.matchedTerms.length === 0 || event.matchedTerms.length > expectedTopics.length
      || event.matchedTerms.some((term) => typeof term !== "string" || !knownTerms.has(term.toLocaleLowerCase()))) {
      throw new Error("BHG rejected an event with unsafe links or invalid metadata.");
    }
    seenIDs.add(event.id);
    return event as unknown as LifePulseEvent;
  });
  return { ...result, topics: expectedTopics, events } as unknown as LifePulseEventsResult;
}

function isSafeLifePulseEventURL(raw: string): boolean {
  try {
    const url = new URL(raw);
    return url.protocol === "https:" && (url.hostname === "ticketmaster.com" || url.hostname.endsWith(".ticketmaster.com"))
      && !url.username && !url.password && !url.port && !url.search && !url.hash && url.pathname.length > 1;
  } catch { return false; }
}

export async function requestLifePulseEvents(query: LifePulseEventsQuery, fetcher: typeof fetch = fetch): Promise<LifePulseEventsResult> {
  const city = query.city.trim().replaceAll(/\s+/gu, " ");
  const countryCode = query.countryCode.trim().toUpperCase();
  const startDate = normalizeLifePulseEventDate(query.startDate);
  const endDate = normalizeLifePulseEventDate(query.endDate);
  const start = Date.parse(`${startDate}T00:00:00Z`);
  const end = Date.parse(`${endDate}T00:00:00Z`);
  const selected = new Map<string, LifePulseTopic>();
  for (const topic of query.topics) {
    const term = topic.term.trim().replaceAll(/\s+/gu, " ");
    if (term) selected.set(`${topic.category}\u0000${term.toLocaleLowerCase()}`, { category: topic.category, term });
  }
  const expectedQuery = { city, countryCode, startDate, endDate, topics: [...selected.values()] };
  if (!lifePulseEventCityPattern.test(city) || !lifePulseCountryCodePattern.test(countryCode) || end < start || end - start > 30 * 24 * 60 * 60 * 1000 || expectedQuery.topics.length === 0) {
    throw new Error("Choose a city, two-letter country code, date window of at most 31 days, and at least one interest.");
  }
  const response = await fetcher("/api/v1/life-pulse/events", {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-BHG-Owner-Started": "true" },
    cache: "no-store",
    credentials: "same-origin",
    body: JSON.stringify(expectedQuery),
  });
  if (!response.ok) {
    let detail = response.status === 503 ? "The event listing source is not configured on this BHG service." : "The event listing source is unavailable for this read.";
    try { const body = await response.json() as { error?: string }; if (body.error) detail = body.error; }
    catch { /* Keep the bounded source message. */ }
    throw new Error(detail);
  }
  return parseLifePulseEventsResult(await response.json(), expectedQuery);
}

export function parseLifePulseReleasesResult(value: unknown, expectedQuery: LifePulseReleasesQuery): LifePulseReleasesResult {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("The release response was not a valid object.");
  const result = value as Record<string, unknown>;
  const mediaType = expectedQuery.mediaType;
  const region = expectedQuery.region.trim().toUpperCase();
  const startDate = normalizeLifePulseEventDate(expectedQuery.startDate);
  const endDate = normalizeLifePulseEventDate(expectedQuery.endDate);
  const start = Date.parse(`${startDate}T00:00:00Z`);
  const end = Date.parse(`${endDate}T00:00:00Z`);
  const expectedTopics = expectedQuery.topics.map(({ category, term }) => ({ category, term: term.trim().replaceAll(/\s+/gu, " ") }));
  if ((mediaType !== "movie" && mediaType !== "tv") || !lifePulseCountryCodePattern.test(region) || end < start || end - start > 30 * 24 * 60 * 60 * 1000 || expectedTopics.length === 0
    || !hasOnlyLifePulseKeys(result, ["provider", "attribution", "attributionUrl", "retrievedAt", "mediaType", "region", "startDate", "endDate", "topics", "releases", "scannedCount", "providerCount", "truncated", "readOnly", "rawDataRetained"])
    || result.provider !== "TMDB API v3" || result.attribution !== "TMDB" || result.attributionUrl !== "https://developer.themoviedb.org/docs/faq"
    || typeof result.retrievedAt !== "string" || !Number.isFinite(Date.parse(result.retrievedAt)) || result.mediaType !== mediaType || result.region !== region
    || result.startDate !== startDate || result.endDate !== endDate || result.readOnly !== true || result.rawDataRetained !== false
    || !Array.isArray(result.topics) || !Array.isArray(result.releases) || result.releases.length > 100
    || !Number.isSafeInteger(result.scannedCount) || Number(result.scannedCount) < result.releases.length || Number(result.scannedCount) > 100
    || !Number.isSafeInteger(result.providerCount) || Number(result.providerCount) < Number(result.scannedCount) || Number(result.providerCount) > 10000000
    || typeof result.truncated !== "boolean") {
    throw new Error("BHG rejected a release response outside the bounded, read-only contract.");
  }
  if (JSON.stringify(result.topics) !== JSON.stringify(expectedTopics)) throw new Error("BHG rejected releases returned for different interests.");
  const knownTerms = new Set(expectedTopics.map((topic) => topic.term.toLocaleLowerCase()));
  const seenIDs = new Set<number>();
  const releases = result.releases.map((candidate) => {
    if (!candidate || typeof candidate !== "object" || Array.isArray(candidate)) throw new Error("The release response contained an invalid entry.");
    const release = candidate as Record<string, unknown>;
    if (!hasOnlyLifePulseKeys(release, ["id", "mediaType", "title", "releaseDate", "url", "matchedTerms"])
      || !Number.isSafeInteger(release.id) || Number(release.id) < 1 || seenIDs.has(Number(release.id)) || release.mediaType !== mediaType
      || typeof release.title !== "string" || !release.title.trim() || Array.from(release.title).length > 180
      || typeof release.releaseDate !== "string" || !/^\d{4}-\d{2}-\d{2}$/u.test(release.releaseDate) || release.releaseDate < startDate || release.releaseDate > endDate
      || typeof release.url !== "string" || !isSafeLifePulseReleaseURL(release.url, mediaType, Number(release.id))
      || !Array.isArray(release.matchedTerms) || release.matchedTerms.length === 0 || release.matchedTerms.length > expectedTopics.length
      || release.matchedTerms.some((term) => typeof term !== "string" || !knownTerms.has(term.toLocaleLowerCase()))) {
      throw new Error("BHG rejected a release with invalid metadata or an unsafe link.");
    }
    seenIDs.add(Number(release.id));
    return release as unknown as LifePulseRelease;
  });
  return { ...result, topics: expectedTopics, releases } as unknown as LifePulseReleasesResult;
}

function isSafeLifePulseReleaseURL(raw: string, mediaType: "movie" | "tv", id: number): boolean {
  try {
    const url = new URL(raw);
    return url.protocol === "https:" && url.hostname === "www.themoviedb.org" && !url.username && !url.password && !url.port
      && !url.search && !url.hash && url.pathname === `/${mediaType}/${id}`;
  } catch { return false; }
}

export async function requestLifePulseReleases(query: LifePulseReleasesQuery, fetcher: typeof fetch = fetch): Promise<LifePulseReleasesResult> {
  const mediaType = query.mediaType;
  const region = query.region.trim().toUpperCase();
  const startDate = normalizeLifePulseEventDate(query.startDate);
  const endDate = normalizeLifePulseEventDate(query.endDate);
  const start = Date.parse(`${startDate}T00:00:00Z`);
  const end = Date.parse(`${endDate}T00:00:00Z`);
  const selected = new Map<string, LifePulseTopic>();
  for (const topic of query.topics) {
    const term = topic.term.trim().replaceAll(/\s+/gu, " ");
    if (term) selected.set(`${topic.category}\u0000${term.toLocaleLowerCase()}`, { category: topic.category, term });
  }
  const expectedQuery = { mediaType, region, startDate, endDate, topics: [...selected.values()] };
  if ((mediaType !== "movie" && mediaType !== "tv") || !lifePulseCountryCodePattern.test(region) || end < start || end - start > 30 * 24 * 60 * 60 * 1000 || expectedQuery.topics.length === 0) {
    throw new Error("Choose movies or TV, a two-letter region, a date window of at most 31 days, and at least one interest.");
  }
  const response = await fetcher("/api/v1/life-pulse/releases", {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-BHG-Owner-Started": "true" },
    cache: "no-store",
    credentials: "same-origin",
    body: JSON.stringify(expectedQuery),
  });
  if (!response.ok) {
    let detail = response.status === 503 ? "The TMDB release source is not configured on this BHG service." : "The TMDB release source is unavailable for this read.";
    try { const body = await response.json() as { error?: string }; if (body.error) detail = body.error; }
    catch { /* Keep the bounded source message. */ }
    throw new Error(detail);
  }
  return parseLifePulseReleasesResult(await response.json(), expectedQuery);
}

export function LifePulsePanel({ onCalendarEventsChange, onGoogleCalendarDisconnected, focusCalendarOnMount = false, compactCalendarView = false, onReturnToConnections }: LifePulsePanelProps = {}) {
  const nextID = useRef(0);
  const [topics, setTopics] = useState<Array<LifePulseTopic & { id: number }>>([]);
  const [contextNotes, setContextNotes] = useState<Array<LifePulseContextNote & { id: number }>>([]);
  const [protectedContext, setProtectedContext] = useState<LifePulseProtectedContextSnapshot | null>(null);
  const [selectedProtectedContext, setSelectedProtectedContext] = useState<Record<string, string>>({});
  const [acceptedPlanContext, setAcceptedPlanContext] = useState<LifePulseAcceptedPlanContextSnapshot | null>(null);
  const [selectedAcceptedPlanContext, setSelectedAcceptedPlanContext] = useState<Record<string, string>>({});
  const [householdPlanContext, setHouseholdPlanContext] = useState<LifePulseHouseholdPlanContextSnapshot | null>(null);
  const [selectedHouseholdPlanContext, setSelectedHouseholdPlanContext] = useState<Record<string, string>>({});
  const [gmailSourceIndex, setGmailSourceIndex] = useState<LifePulseGmailSourceIndex | null>(null);
  const [gmailThreadContexts, setGmailThreadContexts] = useState<Record<string, LifePulseGmailThreadSnapshot>>({});
  const [selectedGmailContext, setSelectedGmailContext] = useState<Record<string, string>>({});
  const [continuitySourceIndex, setContinuitySourceIndex] = useState<LifePulseContinuitySourceIndex | null>(null);
  const [continuityContextItems, setContinuityContextItems] = useState<Record<string, LifePulseContinuityContextItem>>({});
  const [selectedContinuityContext, setSelectedContinuityContext] = useState<Record<string, string>>({});
  const [calendarFiles, setCalendarFiles] = useState<ParsedLifePulseCalendarFile[]>([]);
  const [googleCalendarEvents, setGoogleCalendarEvents] = useState<LifePulseCalendarEvent[]>([]);
  const [selectedCalendarContext, setSelectedCalendarContext] = useState<Record<string, string>>({});
  const [calendarCoverage, setCalendarCoverage] = useState<GoogleCalendarCoverage>({ state: "checking" });
  const [briefDate, setBriefDate] = useState(currentLocalDateInput);
  const [datedBrief, setDatedBrief] = useState<LifePulseDatedBrief | null>(null);
  const [datedBriefBusy, setDatedBriefBusy] = useState(false);
  const [datedBriefError, setDatedBriefError] = useState("");
  const datedBriefGenerationRef = useRef(0);
  const [savedPreferences, setSavedPreferences] = useState<LifePulsePreferenceSnapshot | null>(null);
  const [preferencesLoading, setPreferencesLoading] = useState(false);
  const [preferencesError, setPreferencesError] = useState("");
  const [preferencesNotice, setPreferencesNotice] = useState("");
  const [financeExampleLoaded, setFinanceExampleLoaded] = useState(false);
  const [selectedFinanceContext, setSelectedFinanceContext] = useState<Record<string, string>>({});
  const [plaidItems, setPlaidItems] = useState<LifePulsePlaidItem[] | null>(null);
  const [plaidTransactionContexts, setPlaidTransactionContexts] = useState<Record<string, LifePulsePlaidTransactionContext>>({});
  const [selectedPlaidTransactions, setSelectedPlaidTransactions] = useState<Record<string, boolean>>({});
  const [plaidContextLoading, setPlaidContextLoading] = useState(false);
  const [plaidTransactionLoading, setPlaidTransactionLoading] = useState("");
  const [plaidContextError, setPlaidContextError] = useState("");
  const [contextFilter, setContextFilter] = useState("");
  const [result, setResult] = useState<LifePulseResult | null>(null);
  const [nwsAlertArea, setNwsAlertArea] = useState("");
  const [nwsAlerts, setNwsAlerts] = useState<LifePulseNWSAlertsResult | null>(null);
  const [nwsAlertsBusy, setNwsAlertsBusy] = useState(false);
  const [nwsAlertsError, setNwsAlertsError] = useState("");
  const [legislationResult, setLegislationResult] = useState<LifePulseLegislationResult | null>(null);
  const [legislationTopics, setLegislationTopics] = useState<LifePulseTopic[]>([]);
  const [legislationBusy, setLegislationBusy] = useState(false);
  const [legislationError, setLegislationError] = useState("");
  const [sportsSportSlug, setSportsSportSlug] = useState("");
  const [sportsCompetitionSlug, setSportsCompetitionSlug] = useState("");
  const [sportsDate, setSportsDate] = useState(() => new Date().toISOString().slice(0, 10));
  const [sportsResult, setSportsResult] = useState<LifePulseSportsResult | null>(null);
  const [sportsResultsMode, setSportsResultsMode] = useState<"final" | "live">("final");
  const [sportsResultsResult, setSportsResultsResult] = useState<LifePulseSportsResultsResult | null>(null);
  const [sportsResultsError, setSportsResultsError] = useState("");
  const [sportsTopics, setSportsTopics] = useState<LifePulseTopic[]>([]);
  const [sportsBusy, setSportsBusy] = useState(false);
  const [sportsResultsBusy, setSportsResultsBusy] = useState(false);
  const [sportsError, setSportsError] = useState("");
  const [eventsCity, setEventsCity] = useState("");
  const [eventsCountryCode, setEventsCountryCode] = useState("US");
  const [eventsStartDate, setEventsStartDate] = useState(() => new Date().toISOString().slice(0, 10));
  const [eventsEndDate, setEventsEndDate] = useState(() => {
    const date = new Date();
    date.setUTCDate(date.getUTCDate() + 13);
    return date.toISOString().slice(0, 10);
  });
  const [eventsResult, setEventsResult] = useState<LifePulseEventsResult | null>(null);
  const [eventsTopics, setEventsTopics] = useState<LifePulseTopic[]>([]);
  const [eventsBusy, setEventsBusy] = useState(false);
  const [eventsError, setEventsError] = useState("");
  const [releaseMediaType, setReleaseMediaType] = useState<"movie" | "tv">("movie");
  const [releaseRegion, setReleaseRegion] = useState("US");
  const [releaseStartDate, setReleaseStartDate] = useState(() => new Date().toISOString().slice(0, 10));
  const [releaseEndDate, setReleaseEndDate] = useState(() => {
    const date = new Date();
    date.setUTCDate(date.getUTCDate() + 13);
    return date.toISOString().slice(0, 10);
  });
  const [releasesResult, setReleasesResult] = useState<LifePulseReleasesResult | null>(null);
  const [releasesTopics, setReleasesTopics] = useState<LifePulseTopic[]>([]);
  const [releasesBusy, setReleasesBusy] = useState(false);
  const [releasesError, setReleasesError] = useState("");
  const [resultTopics, setResultTopics] = useState<LifePulseTopic[]>([]);
  const [busy, setBusy] = useState(false);
  const [contextLoading, setContextLoading] = useState(false);
  const [acceptedPlanContextLoading, setAcceptedPlanContextLoading] = useState(false);
  const [householdPlanContextLoading, setHouseholdPlanContextLoading] = useState(false);
  const [gmailContextLoading, setGmailContextLoading] = useState(false);
  const [continuityContextLoading, setContinuityContextLoading] = useState(false);
  const [calendarContextLoading, setCalendarContextLoading] = useState(false);
  const [error, setError] = useState("");
  const [contextError, setContextError] = useState("");
  const [acceptedPlanContextError, setAcceptedPlanContextError] = useState("");
  const [householdPlanContextError, setHouseholdPlanContextError] = useState("");
  const [gmailContextError, setGmailContextError] = useState("");
  const [continuityContextError, setContinuityContextError] = useState("");
  const [calendarContextError, setCalendarContextError] = useState("");
  const [notice, setNotice] = useState("");

  const invalidateDatedBrief = useCallback(() => {
    datedBriefGenerationRef.current += 1;
    setDatedBrief(null);
    setDatedBriefError("");
    setDatedBriefBusy(false);
  }, []);

  const updateGoogleCalendarCoverage = useCallback((coverage: GoogleCalendarCoverage) => {
    setCalendarCoverage(coverage);
    invalidateDatedBrief();
  }, [invalidateDatedBrief]);

  const liveTopics = topics.filter((topic) => topic.term.trim());
  const livePoliticsTopics = liveTopics.filter((topic) => topic.category === "politics");
  const liveSportsTopics = liveTopics.filter((topic) => topic.category === "sports");
  const liveEventTopics = liveTopics;
  const liveReleaseTopics = liveTopics;
  const hasDatedSourceSelections = Object.keys(selectedGmailContext).length + Object.keys(selectedCalendarContext).length > 0;
  const queryPreview = useMemo(() => {
    try { return buildLifePulseSearchQuery(liveTopics); }
    catch (cause) { return cause instanceof Error ? cause.message : "Add an interest to preview the exact search sent to GDELT."; }
  }, [liveTopics]);
  const selectedSavedContextNotes = useMemo(() => {
    if (!protectedContext) return [];
    return protectedContext.items.filter((item) => selectedProtectedContext[item.id]).map((item) => ({
      domain: selectedProtectedContext[item.id],
      text: `${item.title} ${item.topic} ${item.body}`,
      label: item.title,
      searchPhrase: item.searchPhrase ?? [item.title, item.topic].filter(Boolean).join(" "),
      source: {
          recordType: "passport" as const,
        itemID: item.id,
        version: item.version,
        storeID: protectedContext.storeID,
        revision: protectedContext.revision,
        ...(item.sourceID ? { sourceID: item.sourceID } : {}),
        ...(item.sourceSHA256 ? { sourceSHA256: item.sourceSHA256 } : {}),
      },
    }));
  }, [protectedContext, selectedProtectedContext]);
  const selectedAcceptedPlanContextNotes = useMemo(() => {
    if (!acceptedPlanContext) return [];
    return acceptedPlanContext.items.filter((item) => selectedAcceptedPlanContext[item.id]).map((item) => ({
      domain: selectedAcceptedPlanContext[item.id],
      text: `${item.title} ${item.topic} ${item.body}`,
      label: item.title,
      searchPhrase: [item.title, item.topic].filter(Boolean).join(" "),
      source: {
        recordType: "accepted-plan" as const,
        itemID: item.id,
        version: item.version,
        storeID: acceptedPlanContext.storeID,
        revision: acceptedPlanContext.revision,
        ...(item.sourceID ? { sourceID: item.sourceID } : {}),
        ...(item.sourceSHA256 ? { sourceSHA256: item.sourceSHA256 } : {}),
      },
    }));
  }, [acceptedPlanContext, selectedAcceptedPlanContext]);
  const selectedHouseholdPlanContextNotes = useMemo(() => {
    if (!householdPlanContext) return [];
    return householdPlanContext.items.filter((item) => selectedHouseholdPlanContext[item.id]).map((item) => ({
      domain: selectedHouseholdPlanContext[item.id],
      text: `${item.title} ${item.topic} ${item.body}`,
      label: item.title,
      searchPhrase: item.searchPhrase ?? [item.title, item.topic].filter(Boolean).join(" "),
      source: {
        recordType: "household-plan" as const,
        itemID: item.id,
        version: item.version,
        storeID: householdPlanContext.storeID,
        revision: householdPlanContext.revision,
        ...(item.sourceID ? { sourceID: item.sourceID } : {}),
        ...(item.sourceSHA256 ? { sourceSHA256: item.sourceSHA256 } : {}),
      },
    }));
  }, [householdPlanContext, selectedHouseholdPlanContext]);
  const selectedGmailContextNotes = useMemo(() => Object.entries(gmailThreadContexts).flatMap(([sourceRef, thread]) => thread.messages
    .filter((message) => selectedGmailContext[gmailMessageSelectionKey(sourceRef, message.messageRef)])
    .map((message) => ({
      domain: selectedGmailContext[gmailMessageSelectionKey(sourceRef, message.messageRef)],
      text: message.bodyText,
      label: message.subject || "Saved Gmail message",
      searchPhrase: message.subject,
      source: {
        recordType: "gmail" as const,
        itemID: message.messageRef,
        version: 1,
        storeID: "protected-gmail-source",
        revision: 1,
        sourceID: sourceRef,
        sourceSHA256: thread.source.sha256,
      },
    }))), [gmailThreadContexts, selectedGmailContext]);
  const selectedContinuityContextNotes = useMemo(() => Object.entries(continuityContextItems).flatMap(([itemID, item]) => {
    const domain = selectedContinuityContext[itemID];
    if (!domain) return [];
    return [{
      domain,
      text: [item.title, item.topic, item.bodyText].filter(Boolean).join(" "),
      label: item.title,
      searchPhrase: [item.title, item.topic].filter(Boolean).join(" "),
      source: {
        recordType: "continuity" as const,
        itemID,
        version: item.version,
        storeID: item.storeID,
        revision: item.revision,
        sourceSHA256: item.bodySHA256,
      },
    }];
  }), [continuityContextItems, selectedContinuityContext]);
  const selectedCalendarContextNotes = useMemo(() => [...calendarFiles.flatMap((file) => file.events), ...googleCalendarEvents]
    .filter((event) => event.status !== "cancelled" && selectedCalendarContext[event.id])
    .map((event) => ({
      domain: selectedCalendarContext[event.id],
      text: [event.title, event.location].filter(Boolean).join(" "),
      label: `${event.sourceProvider === "google_calendar" ? "Google Calendar" : "Calendar"} event · ${event.title}`,
      searchPhrase: event.title,
    })), [calendarFiles, googleCalendarEvents, selectedCalendarContext]);
  const syntheticFinanceItems = useMemo(() => [
    ...SYNTHETIC_FINANCIAL_ACTIVITY_SNAPSHOT.pendingOutflows.map((transaction) => ({ id: transaction.transactionID, description: transaction.description })),
    ...SYNTHETIC_FINANCIAL_ACTIVITY_SNAPSHOT.postedOutflows.map((transaction) => ({ id: transaction.transactionID, description: transaction.description })),
  ], []);
  const selectedFinanceContextNotes = useMemo(() => financeExampleLoaded
    ? syntheticFinanceItems.filter((item) => selectedFinanceContext[item.id]).map((item) => ({
      domain: selectedFinanceContext[item.id],
      text: item.description,
      label: "Synthetic finance example",
      searchPhrase: item.description,
    }))
    : [], [financeExampleLoaded, selectedFinanceContext, syntheticFinanceItems]);
  const selectedPlaidContextNotes = useMemo(() => Object.values(plaidTransactionContexts).flatMap((context) =>
    context.items.filter((item) => selectedPlaidTransactions[item.id]).map((item) => ({
      domain: "money-shopping",
      text: item.description,
      label: item.description,
      searchPhrase: item.description,
      source: {
        recordType: "plaid-sandbox" as const,
        itemID: context.itemID,
        version: context.syncRevision,
        transactionIndex: Number(item.id.slice(context.itemID.length + 1)),
        tokenGeneration: context.tokenGeneration,
        projectionSHA256: context.projectionSHA256,
      },
    }))), [plaidTransactionContexts, selectedPlaidTransactions]);
  const allLocalContextNotes = useMemo(() => [
    ...contextNotes, ...selectedSavedContextNotes, ...selectedAcceptedPlanContextNotes, ...selectedHouseholdPlanContextNotes,
    ...selectedCalendarContextNotes, ...selectedGmailContextNotes, ...selectedContinuityContextNotes, ...selectedFinanceContextNotes, ...selectedPlaidContextNotes,
  ], [contextNotes, selectedSavedContextNotes, selectedAcceptedPlanContextNotes, selectedHouseholdPlanContextNotes, selectedCalendarContextNotes, selectedGmailContextNotes, selectedContinuityContextNotes, selectedFinanceContextNotes, selectedPlaidContextNotes]);
  const contextSuggestions = useMemo(() => suggestLifePulseTopics(allLocalContextNotes, liveTopics), [allLocalContextNotes, liveTopics]);
  const rankedArticles = useMemo(() => result
    ? rankLifePulseArticles(result.articles, resultTopics, allLocalContextNotes)
    : [], [result, resultTopics, allLocalContextNotes]);
  const importedCalendarEvents = useMemo<Array<{ fileNumber: number; eventNumber: number; event: LifePulseCalendarEvent }>>(() => calendarFiles.flatMap((file, fileIndex) => file.events.map((event, eventIndex) => ({
    fileNumber: fileIndex + 1,
    eventNumber: eventIndex + 1,
    event,
  }))), [calendarFiles]);
  const calendarEventsForPlanning = useMemo(() => {
    const counts = new Map<string, number>();
    const allEvents = [...importedCalendarEvents.map(({ event }) => event), ...googleCalendarEvents];
    for (const event of allEvents) {
      if (event.uidFingerprint) counts.set(event.uidFingerprint, (counts.get(event.uidFingerprint) ?? 0) + 1);
    }
    return allEvents.map((event) => !event.uidFingerprint || counts.get(event.uidFingerprint) === 1
      ? event
      : { ...event, eligibleForPlan: false, planEligibilityReason: "More than one loaded event has this UID fingerprint. Replace the loaded calendars with one current revision before proposing it." });
  }, [importedCalendarEvents, googleCalendarEvents]);

  useEffect(() => {
    if (calendarFiles.length > 0 || googleCalendarEvents.length > 0) onCalendarEventsChange?.(calendarEventsForPlanning);
  }, [calendarEventsForPlanning, calendarFiles.length, googleCalendarEvents.length, onCalendarEventsChange]);

  useEffect(() => {
    if (!protectedContext && !acceptedPlanContext && !householdPlanContext && !gmailSourceIndex && !savedPreferences && !plaidItems && Object.keys(plaidTransactionContexts).length === 0) return;
    let checking = false;
    const checkOwnerSession = async () => {
      if (checking) return;
      checking = true;
      try {
        if (!await verifyProtectedOwnerSession()) {
          invalidateDatedBrief();
          setProtectedContext(null);
          setSelectedProtectedContext({});
          setAcceptedPlanContext(null);
          setSelectedAcceptedPlanContext({});
          setHouseholdPlanContext(null);
          setSelectedHouseholdPlanContext({});
          setGmailSourceIndex(null);
          setGmailThreadContexts({});
          setSelectedGmailContext({});
          setPlaidItems(null);
          setPlaidTransactionContexts({});
          setSelectedPlaidTransactions({});
          setPlaidContextError("The BHG owner session ended. Plaid Sandbox descriptions and selections were cleared from this tab.");
          if (savedPreferences) {
            setSavedPreferences(null);
            setTopics([]);
            setResult(null);
            setResultTopics([]);
            setPreferencesError("The BHG owner session ended. Saved interests were cleared from this tab.");
          }
          setContextError("The BHG owner session ended. Saved context was cleared from this tab.");
          setAcceptedPlanContextError("The BHG owner session ended. Accepted-plan context was cleared from this tab.");
          setHouseholdPlanContextError("The BHG owner session ended. Household-plan context was cleared from this tab.");
          setGmailContextError("The BHG owner session ended. Saved Gmail context was cleared from this tab.");
        }
      } catch {
        invalidateDatedBrief();
        setProtectedContext(null);
        setSelectedProtectedContext({});
        setAcceptedPlanContext(null);
        setSelectedAcceptedPlanContext({});
        setHouseholdPlanContext(null);
        setSelectedHouseholdPlanContext({});
        setGmailSourceIndex(null);
        setGmailThreadContexts({});
        setSelectedGmailContext({});
        setPlaidItems(null);
        setPlaidTransactionContexts({});
        setSelectedPlaidTransactions({});
        setPlaidContextError("The BHG owner session could not be verified. Plaid Sandbox descriptions and selections were cleared from this tab.");
        if (savedPreferences) {
          setSavedPreferences(null);
          setTopics([]);
          setResult(null);
          setResultTopics([]);
          setPreferencesError("The BHG owner session could not be verified. Saved interests were cleared from this tab.");
        }
        setContextError("The BHG owner session could not be verified. Saved context was cleared from this tab.");
        setAcceptedPlanContextError("The BHG owner session could not be verified. Accepted-plan context was cleared from this tab.");
        setHouseholdPlanContextError("The BHG owner session could not be verified. Household-plan context was cleared from this tab.");
        setGmailContextError("The BHG owner session could not be verified. Saved Gmail context was cleared from this tab.");
      } finally {
        checking = false;
      }
    };
    const timer = window.setInterval(() => void checkOwnerSession(), 5_000);
    const checkWhenVisible = () => { if (document.visibilityState !== "hidden") void checkOwnerSession(); };
    document.addEventListener("visibilitychange", checkWhenVisible);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", checkWhenVisible);
    };
  }, [protectedContext, acceptedPlanContext, householdPlanContext, gmailSourceIndex, savedPreferences, plaidItems, plaidTransactionContexts, invalidateDatedBrief]);

  async function loadSavedInterests() {
    setPreferencesLoading(true);
    setPreferencesError("");
    setPreferencesNotice("");
    try {
      const snapshot = await loadProtectedLifePulsePreferences();
      setSavedPreferences(snapshot);
      const loadedTopics = snapshot.preferences?.topics ?? [];
      setTopics(loadedTopics.map((topic) => ({ ...topic, id: ++nextID.current })));
      setResult(null);
      setResultTopics([]);
      setPreferencesNotice(snapshot.preferences
        ? `Loaded ${loadedTopics.length} saved interests from the protected BHG store. Review or edit them before saving changes.`
        : "No saved interests are present in the protected BHG store.");
    } catch (cause) {
      setSavedPreferences(null);
      setPreferencesError(cause instanceof Error ? cause.message : "Saved interests could not be loaded.");
    } finally {
      setPreferencesLoading(false);
    }
  }

  async function saveInterests() {
    if (!savedPreferences) {
      setPreferencesError("Load the current saved-interest record before saving edits.");
      return;
    }
    setPreferencesLoading(true);
    setPreferencesError("");
    setPreferencesNotice("");
    try {
      const preferences = {
        schema_version: 1 as const,
        topics: liveTopics.map(({ category, term }) => ({ category: category.trim().toLowerCase(), term: term.trim().replaceAll(/\s+/gu, " ") })),
      };
      const snapshot = await saveProtectedLifePulsePreferences(savedPreferences, preferences);
      setSavedPreferences(snapshot);
      setPreferencesNotice(`Saved ${preferences.topics.length} interest phrases to protected BHG storage and verified the exact readback.`);
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "Saved interests could not be verified after writing.";
      setPreferencesError(message);
      if (/changed|stale|readback|owner session|unavailable/iu.test(message)) {
        setSavedPreferences(null);
        setTopics([]);
        setResult(null);
        setResultTopics([]);
      }
    } finally {
      setPreferencesLoading(false);
    }
  }

  async function forgetSavedInterests() {
    if (!savedPreferences?.preferences) return;
    setPreferencesLoading(true);
    setPreferencesError("");
    setPreferencesNotice("");
    try {
      const snapshot = await forgetProtectedLifePulsePreferences(savedPreferences);
      setSavedPreferences(snapshot);
      setTopics([]);
      setResult(null);
      setResultTopics([]);
      setPreferencesNotice("Saved interests were removed from the current protected store and are absent on readback. Backup erasure is not verified.");
    } catch (cause) {
      setPreferencesError(cause instanceof Error ? cause.message : "Saved interests could not be removed.");
    } finally {
      setPreferencesLoading(false);
    }
  }

  function clearLoadedInterests() {
    setSavedPreferences(null);
    setTopics([]);
    setResult(null);
    setResultTopics([]);
    setPreferencesError("");
    setPreferencesNotice("Loaded interests were cleared from this tab. This did not change the protected record.");
  }

  function addTopic() {
    nextID.current += 1;
    setTopics((current) => [...current, { id: nextID.current, category: "other", term: "" }]);
  }

  function updateTopic(id: number, update: Partial<LifePulseTopic>) {
    setTopics((current) => current.map((topic) => topic.id === id ? { ...topic, ...update } : topic));
  }

  function removeTopic(id: number) {
    setTopics((current) => current.filter((topic) => topic.id !== id));
  }

  function addSuggestedTopic(suggestion: LifePulseTopic) {
    if (topics.length >= LIFE_PULSE_TOPIC_LIMIT) return;
    const alreadyAdded = topics.some((topic) => topic.category === suggestion.category
      && topic.term.trim().toLocaleLowerCase() === suggestion.term.toLocaleLowerCase());
    if (alreadyAdded) return;
    nextID.current += 1;
    setTopics((current) => [...current, { id: nextID.current, ...suggestion }]);
  }

  function addContextNote() {
    if (contextNotes.length >= LIFE_PULSE_CONTEXT_NOTE_LIMIT) return;
    nextID.current += 1;
    setContextNotes((current) => current.length >= LIFE_PULSE_CONTEXT_NOTE_LIMIT
      ? current
      : [...current, { id: nextID.current, domain: "custom", text: "" }]);
  }

  function updateContextNote(id: number, update: Partial<LifePulseContextNote>) {
    setContextNotes((current) => current.map((note) => note.id === id ? { ...note, ...update } : note));
  }

  function removeContextNote(id: number) {
    setContextNotes((current) => current.filter((note) => note.id !== id));
  }

  async function loadSavedContext() {
    setContextError("");
    setContextLoading(true);
    try {
      const snapshot = await loadLifePulseProtectedContext();
      setProtectedContext(snapshot);
      setSelectedProtectedContext({});
      setContextFilter("");
      setContextError("");
    } catch (cause) {
      setProtectedContext(null);
      setSelectedProtectedContext({});
      setContextError(cause instanceof Error ? cause.message : "Saved context could not be loaded.");
    } finally {
      setContextLoading(false);
    }
  }

  function clearSavedContext() {
    setProtectedContext(null);
    setSelectedProtectedContext({});
    setContextFilter("");
    setContextError("");
  }

  async function loadAcceptedPlanContext() {
    setAcceptedPlanContextError("");
    setAcceptedPlanContextLoading(true);
    try {
      const snapshot = await loadLifePulseAcceptedPlanContext();
      setAcceptedPlanContext(snapshot);
      setSelectedAcceptedPlanContext({});
      setAcceptedPlanContextError("");
    } catch (cause) {
      setAcceptedPlanContext(null);
      setSelectedAcceptedPlanContext({});
      setAcceptedPlanContextError(cause instanceof Error ? cause.message : "Accepted-plan context could not be loaded.");
    } finally {
      setAcceptedPlanContextLoading(false);
    }
  }

  function clearAcceptedPlanContext() {
    setAcceptedPlanContext(null);
    setSelectedAcceptedPlanContext({});
    setAcceptedPlanContextError("");
  }

  async function loadHouseholdPlanContext() {
    setHouseholdPlanContextError("");
    setHouseholdPlanContextLoading(true);
    try {
      const snapshot = await loadLifePulseHouseholdPlanContext();
      setHouseholdPlanContext(snapshot);
      setSelectedHouseholdPlanContext({});
      setHouseholdPlanContextError("");
    } catch (cause) {
      setHouseholdPlanContext(null);
      setSelectedHouseholdPlanContext({});
      setHouseholdPlanContextError(cause instanceof Error ? cause.message : "Household-plan context could not be loaded.");
    } finally {
      setHouseholdPlanContextLoading(false);
    }
  }

  function clearHouseholdPlanContext() {
    setHouseholdPlanContext(null);
    setSelectedHouseholdPlanContext({});
    setHouseholdPlanContextError("");
  }

  async function loadCalendarContext(files: File[], replace = false) {
    if (files.length === 0) return;
    invalidateDatedBrief();
    setCalendarContextError("");
    setCalendarContextLoading(true);
    try {
      const parsed = await parseLifePulseCalendarFiles(files, replace ? [] : calendarFiles);
      setCalendarFiles((current) => replace ? parsed : [...current, ...parsed]);
      if (replace) setSelectedCalendarContext({});
      setCalendarContextError("");
    } catch (cause) {
      setCalendarContextError(cause instanceof Error ? cause.message : "The selected calendar files could not be read.");
    } finally {
      setCalendarContextLoading(false);
    }
  }

  function updateCalendarContextSelection(eventID: string, domain: string | null) {
    invalidateDatedBrief();
    setSelectedCalendarContext((current) => {
      const next = { ...current };
      if (domain === null) delete next[eventID];
      else next[eventID] = domain;
      return next;
    });
  }

  function clearCalendarContext() {
    invalidateDatedBrief();
    setCalendarFiles([]);
    const providerIDs = new Set(googleCalendarEvents.map((event) => event.id));
    setSelectedCalendarContext((current) => Object.fromEntries(Object.entries(current).filter(([eventID]) => providerIDs.has(eventID))));
    setCalendarContextError("");
    if (googleCalendarEvents.length > 0) onCalendarEventsChange?.(googleCalendarEvents);
    else onCalendarEventsChange?.([]);
  }

  function updateGoogleCalendarEvents(events: LifePulseCalendarEvent[]) {
    invalidateDatedBrief();
    const merged = events.length === 0 ? [] : mergeGoogleCalendarEvents(googleCalendarEvents, events);
    setGoogleCalendarEvents(merged);
    const retainedIDs = new Set([...calendarFiles.flatMap((file) => file.events.map((event) => event.id)), ...merged.map((event) => event.id)]);
    setSelectedCalendarContext((current) => Object.fromEntries(Object.entries(current).filter(([eventID]) => retainedIDs.has(eventID))));
    if (events.length === 0) onCalendarEventsChange?.(calendarFiles.flatMap((file) => file.events));
  }

  function loadSyntheticFinanceExample() {
    setFinanceExampleLoaded(true);
    setSelectedFinanceContext({});
  }

  function clearSyntheticFinanceExample() {
    setFinanceExampleLoaded(false);
    setSelectedFinanceContext({});
  }

  function updateFinanceContextSelection(transactionID: string, domain: string | null) {
    setSelectedFinanceContext((current) => {
      const next = { ...current };
      if (domain === null) delete next[transactionID];
      else next[transactionID] = domain;
      return next;
    });
  }

  async function loadPlaidSandboxItemIndex() {
    setPlaidContextError("");
    setPlaidContextLoading(true);
    try {
      const items = await loadLifePulsePlaidItemIndex();
      setPlaidItems(items);
      setPlaidTransactionContexts({});
      setSelectedPlaidTransactions({});
    } catch (cause) {
      setPlaidItems(null);
      setPlaidTransactionContexts({});
      setSelectedPlaidTransactions({});
      setPlaidContextError(cause instanceof Error ? cause.message : "Plaid Sandbox sources could not be loaded.");
    } finally {
      setPlaidContextLoading(false);
    }
  }

  async function openPlaidSandboxTransactions(itemID: string) {
    if (!plaidItems) return;
    const item = plaidItems.find((candidate) => candidate.itemID === itemID);
    if (!item) {
      setPlaidContextError("Reload the Plaid Sandbox source index before opening transactions.");
      return;
    }
    setPlaidContextError("");
    setPlaidTransactionLoading(itemID);
    try {
      const context = await loadLifePulsePlaidTransactionContext(item);
      setPlaidTransactionContexts((current) => ({ ...current, [item.itemID]: context }));
      setSelectedPlaidTransactions((current) => Object.fromEntries(Object.entries(current)
        .filter(([id]) => !id.startsWith(`${item.itemID}:`))));
    } catch (cause) {
      setPlaidTransactionContexts((current) => {
        const next = { ...current };
        delete next[itemID];
        return next;
      });
      setSelectedPlaidTransactions((current) => Object.fromEntries(Object.entries(current)
        .filter(([id]) => !id.startsWith(`${itemID}:`))));
      setPlaidContextError(cause instanceof Error ? cause.message : "Plaid Sandbox transaction descriptions could not be opened.");
    } finally {
      setPlaidTransactionLoading("");
    }
  }

  function clearPlaidSandboxContext() {
    setPlaidItems(null);
    setPlaidTransactionContexts({});
    setSelectedPlaidTransactions({});
    setPlaidContextError("");
  }

  function updatePlaidTransactionSelection(transactionID: string, selected: boolean) {
    setSelectedPlaidTransactions((current) => {
      const next = { ...current };
      if (selected) next[transactionID] = true;
      else delete next[transactionID];
      return next;
    });
  }

  async function loadContinuitySourceIndex() {
    setContinuityContextError("");
    setContinuityContextLoading(true);
    try {
      const index = await loadLifePulseContinuitySourceIndex();
      setContinuitySourceIndex(index);
      setContinuityContextItems({});
      setSelectedContinuityContext({});
      setContinuityContextError("");
    } catch (cause) {
      setContinuitySourceIndex(null);
      setContinuityContextItems({});
      setSelectedContinuityContext({});
      setContinuityContextError(cause instanceof Error ? cause.message : "The Continuity index could not be loaded.");
    } finally {
      setContinuityContextLoading(false);
    }
  }

  async function openContinuityItem(itemID: string) {
    if (!continuitySourceIndex || continuityContextItems[itemID]) return;
    if (Object.keys(continuityContextItems).length >= 8) {
      setContinuityContextError("Open no more than eight Continuity items at a time. Clear this tab's loaded context before opening another.");
      return;
    }
    setContinuityContextError("");
    setContinuityContextLoading(true);
    try {
      const item = await openLifePulseContinuityContextItem(continuitySourceIndex, itemID);
      setContinuityContextItems((current) => ({ ...current, [itemID]: item }));
      setContinuityContextError("");
    } catch (cause) {
      setContinuityContextError(cause instanceof Error ? cause.message : "The exact Continuity item could not be opened.");
    } finally {
      setContinuityContextLoading(false);
    }
  }

  function clearContinuityContext() {
    setContinuitySourceIndex(null);
    setContinuityContextItems({});
    setSelectedContinuityContext({});
    setContinuityContextError("");
  }

  function updateContinuityContextSelection(itemID: string, domain: string | null) {
    setSelectedContinuityContext((current) => {
      const next = { ...current };
      if (domain === null) delete next[itemID];
      else next[itemID] = domain;
      return next;
    });
  }

  async function loadGmailSources() {
    invalidateDatedBrief();
    setGmailContextError("");
    setGmailContextLoading(true);
    try {
      const index = await loadLifePulseGmailSourceIndex();
      setGmailSourceIndex(index);
      setGmailThreadContexts({});
      setSelectedGmailContext({});
      setGmailContextError("");
    } catch (cause) {
      setGmailSourceIndex(null);
      setGmailThreadContexts({});
      setSelectedGmailContext({});
      setGmailContextError(cause instanceof Error ? cause.message : "Saved Gmail sources could not be loaded.");
    } finally {
      setGmailContextLoading(false);
    }
  }

  async function openGmailSource(sourceRef: string) {
    if (!gmailSourceIndex) return;
    if (gmailThreadContexts[sourceRef]) return;
    if (Object.keys(gmailThreadContexts).length >= 8) {
      setGmailContextError("Open no more than eight saved Gmail threads at a time. Clear this tab's loaded context before opening another.");
      return;
    }
    const indexed = gmailSourceIndex.sources.find((source) => source.sourceRef === sourceRef);
    if (!indexed) {
      setGmailContextError("That Gmail source is not in the current saved-source index. Reload the index and review it again.");
      return;
    }
    invalidateDatedBrief();
    setGmailContextError("");
    setGmailContextLoading(true);
    try {
      const thread = await loadLifePulseGmailSourceThread(sourceRef);
      if (!sameLifePulseGmailSource(indexed, thread.source)) throw new Error("The saved Gmail thread changed after its index was loaded. Reload the source index and review it again.");
      setGmailThreadContexts((current) => ({ ...current, [sourceRef]: thread }));
      setGmailContextError("");
    } catch (cause) {
      setGmailContextError(cause instanceof Error ? cause.message : "The saved Gmail thread could not be opened.");
    } finally {
      setGmailContextLoading(false);
    }
  }

  function clearGmailContext(invalidateBrief = true) {
    setGmailSourceIndex(null);
    setGmailThreadContexts({});
    setSelectedGmailContext({});
    setGmailContextError("");
    if (invalidateBrief) invalidateDatedBrief();
  }

  function updateGmailMessageSelection(sourceRef: string, messageRef: string, domain: string | null) {
    const key = gmailMessageSelectionKey(sourceRef, messageRef);
    invalidateDatedBrief();
    setSelectedGmailContext((current) => {
      const next = { ...current };
      if (domain === null) delete next[key];
      else next[key] = domain;
      return next;
    });
  }

  async function buildDatedPrioritiesBrief() {
    const generation = datedBriefGenerationRef.current + 1;
    datedBriefGenerationRef.current = generation;
    setDatedBrief(null);
    setDatedBriefError("");
    if (!validLocalDateInput(briefDate)) {
      setDatedBriefError("Choose a valid local calendar date before building this brief.");
      return;
    }
    if (gmailContextLoading || calendarContextLoading) {
      setDatedBriefError("Wait for the selected source load to finish before building this brief.");
      return;
    }
    setDatedBriefBusy(true);
    try {
      const items: LifePulseDatedPriority[] = [];
      const selectedGmailKeys = Object.keys(selectedGmailContext);
      const selectedSourceRefs = [...new Set(selectedGmailKeys.map((key) => key.slice(0, key.indexOf("\u0000"))))];
      let gmailSourcesRevalidated = 0;
      let gmailWarning: string | null = null;
      if (selectedGmailKeys.length > 0) {
        const revalidatedGmailItems: LifePulseDatedPriority[] = [];
        try {
          if (!gmailSourceIndex) throw new Error("Load and review the saved Gmail source index before building a dated brief.");
          const freshIndex = await loadLifePulseGmailSourceIndex();
          for (const sourceRef of selectedSourceRefs) {
            const beforeThread = gmailThreadContexts[sourceRef];
            const beforeSummary = gmailSourceIndex.sources.find((source) => source.sourceRef === sourceRef);
            const currentSummary = freshIndex.sources.find((source) => source.sourceRef === sourceRef);
            if (!beforeThread || !beforeSummary || !currentSummary || !sameLifePulseGmailSource(beforeSummary, currentSummary)
              || !sameLifePulseGmailSource(beforeThread.source, currentSummary)) {
              throw new Error("A selected Gmail source changed or disappeared. Reload the source index and review it again.");
            }
            const freshThread = await loadLifePulseGmailSourceThread(sourceRef);
            if (!sameLifePulseGmailSource(beforeThread.source, freshThread.source)) {
              throw new Error("A selected Gmail thread changed after it was opened. Reload it and review it again.");
            }
            const freshMessages = new Map(freshThread.messages.map((message) => [message.messageRef, message]));
            const selectedRefs = selectedGmailKeys.filter((key) => key.startsWith(`${sourceRef}\u0000`))
              .map((key) => key.slice(sourceRef.length + 1));
            for (const messageRef of selectedRefs) {
              const before = beforeThread.messages.find((message) => message.messageRef === messageRef);
              const message = freshMessages.get(messageRef);
              if (!before || !message || before.subject !== message.subject || before.date !== message.date || before.bodyText !== message.bodyText) {
                throw new Error("A selected Gmail message changed or disappeared. Reload it and review it again.");
              }
              if (localDateForTimestamp(message.date) === briefDate) {
                revalidatedGmailItems.push({
                  kind: "saved-gmail",
                  title: message.subject || "Selected saved Gmail message",
                  dateTime: message.date,
                  sourceRef: `${sourceRef} · message ${messageRef}`,
                  sourceSHA256: freshThread.source.sha256,
                });
              }
            }
          }
          items.push(...revalidatedGmailItems);
          gmailSourcesRevalidated = selectedSourceRefs.length;
        } catch {
          clearGmailContext(false);
          gmailWarning = "A selected saved Gmail source could not be revalidated. Gmail selections were cleared and no Gmail items were included. Reload and review them before trying again.";
        }
      }

      const calendarEvents = [...calendarFiles.flatMap((file) => file.events), ...googleCalendarEvents];
      for (const event of calendarEvents) {
        if (event.sourceProvider === "google_calendar" && calendarCoverage.state !== "connected") continue;
        if (!selectedCalendarContext[event.id] || event.status !== "confirmed" || event.startDate !== briefDate) continue;
        items.push({
          kind: event.sourceProvider === "google_calendar" ? "google-calendar" : "local-calendar",
          title: event.title || "Selected calendar event",
          dateTime: event.startTime ? `${event.startDate} ${event.startTime}` : event.startDate,
          sourceRef: event.uidFingerprint,
          sourceSHA256: event.sourceDigest,
        });
      }
      items.sort((left, right) => datedPrioritySortTime(left) - datedPrioritySortTime(right) || left.title.localeCompare(right.title));
      if (generation === datedBriefGenerationRef.current) {
        setDatedBrief({ date: briefDate, items, calendarCoverage, gmailSourcesRevalidated, gmailWarning });
      }
    } catch (cause) {
      if (generation === datedBriefGenerationRef.current) {
        setDatedBriefError(cause instanceof Error ? cause.message : "The selected sources could not be revalidated for this brief.");
      }
    } finally {
      if (generation === datedBriefGenerationRef.current) setDatedBriefBusy(false);
    }
  }

  function updateHouseholdPlanContextSelection(itemID: string, domain: string | null) {
    setSelectedHouseholdPlanContext((current) => {
      const next = { ...current };
      if (domain === null) delete next[itemID];
      else next[itemID] = domain;
      return next;
    });
  }

  function updateAcceptedPlanContextSelection(itemID: string, domain: string | null) {
    setSelectedAcceptedPlanContext((current) => {
      const next = { ...current };
      if (domain === null) delete next[itemID];
      else next[itemID] = domain;
      return next;
    });
  }

  function updateSavedContextSelection(itemID: string, domain: string | null) {
    setSelectedProtectedContext((current) => {
      const next = { ...current };
      if (domain === null) delete next[itemID];
      else next[itemID] = domain;
      return next;
    });
  }

  async function search() {
    setError("");
    setNotice("");
    let query: string;
    try { query = buildLifePulseSearchQuery(liveTopics); }
    catch (cause) {
      setError(cause instanceof Error ? cause.message : "Review the interests before searching.");
      return;
    }
    setBusy(true);
    try {
      if (savedPreferences) {
        let fresh: LifePulsePreferenceSnapshot;
        try { fresh = await loadProtectedLifePulsePreferences(); }
        catch {
          clearLoadedInterests();
          throw new Error("Saved interests could not be revalidated. They were cleared from this tab; load them again before searching.");
        }
        if (fresh.store_id !== savedPreferences.store_id || fresh.store_revision !== savedPreferences.store_revision ||
          fresh.preference_revision !== savedPreferences.preference_revision || fresh.digest !== savedPreferences.digest) {
          clearLoadedInterests();
          throw new Error("Saved interests changed since they were loaded. Load the current record and review it before searching.");
        }
      }
      if (protectedContext) {
        let fresh: LifePulseProtectedContextSnapshot;
        try { fresh = await loadLifePulseProtectedContext(); }
        catch {
          clearSavedContext();
          throw new Error("Saved Passport context could not be revalidated. It was cleared from this tab; load it again before searching.");
        }
        if (fresh.storeID !== protectedContext.storeID || fresh.revision !== protectedContext.revision) {
          clearSavedContext();
          throw new Error("Saved BHG context changed since it was loaded. Load it again and review your selections before searching.");
        }
        const freshItems = new Map(fresh.items.map((item) => [item.id, item]));
        const staleSelection = Object.keys(selectedProtectedContext).some((itemID) => {
          const before = protectedContext.items.find((item) => item.id === itemID);
          const current = freshItems.get(itemID);
          return !before || !current || current.version !== before.version || current.sourceID !== before.sourceID;
        });
        if (staleSelection) {
          clearSavedContext();
          throw new Error("A selected saved context item changed. Load the current snapshot and review it before searching.");
        }
      }
      if (acceptedPlanContext) {
        let fresh: LifePulseAcceptedPlanContextSnapshot;
        try { fresh = await loadLifePulseAcceptedPlanContext(); }
        catch {
          clearAcceptedPlanContext();
          throw new Error("The accepted plan could not be revalidated. It was cleared from this tab; load it again before searching.");
        }
        if (fresh.storeID !== acceptedPlanContext.storeID || fresh.revision !== acceptedPlanContext.revision ||
          fresh.planRevision !== acceptedPlanContext.planRevision || fresh.digest !== acceptedPlanContext.digest) {
          clearAcceptedPlanContext();
          throw new Error("The accepted plan changed since it was loaded. Load it again and review your selections before searching.");
        }
        const freshItems = new Map(fresh.items.map((item) => [item.id, item]));
        if (Object.keys(selectedAcceptedPlanContext).some((itemID) => {
          const before = acceptedPlanContext.items.find((item) => item.id === itemID);
          const current = freshItems.get(itemID);
          return !before || !current || current.version !== before.version || current.sourceSHA256 !== before.sourceSHA256;
        })) {
          clearAcceptedPlanContext();
          throw new Error("A selected accepted-plan item changed. Load the current plan and review your selections before searching.");
        }
      }
      if (householdPlanContext) {
        let fresh: LifePulseHouseholdPlanContextSnapshot;
        try { fresh = await loadLifePulseHouseholdPlanContext(); }
        catch {
          clearHouseholdPlanContext();
          throw new Error("The household plan could not be revalidated. It was cleared from this tab; load it again before searching.");
        }
        if (fresh.storeID !== householdPlanContext.storeID || fresh.revision !== householdPlanContext.revision ||
          fresh.planRevision !== householdPlanContext.planRevision || fresh.digest !== householdPlanContext.digest) {
          clearHouseholdPlanContext();
          throw new Error("The household plan changed since it was loaded. Load it again and review your selections before searching.");
        }
        const freshItems = new Map(fresh.items.map((item) => [item.id, item]));
        if (Object.keys(selectedHouseholdPlanContext).some((itemID) => {
          const before = householdPlanContext.items.find((item) => item.id === itemID);
          const current = freshItems.get(itemID);
          return !before || !current || current.version !== before.version || current.sourceSHA256 !== before.sourceSHA256;
        })) {
          clearHouseholdPlanContext();
          throw new Error("A selected household-plan item changed. Load the current plan and review your selections before searching.");
        }
      }
      const selectedContinuityIDs = Object.keys(selectedContinuityContext);
      if (selectedContinuityIDs.length > 0) {
        if (!continuitySourceIndex) {
          clearContinuityContext();
          throw new Error("Saved Continuity context is no longer available. Reload its text-free index and review the items before searching.");
        }
        let freshIndex: LifePulseContinuitySourceIndex;
        try { freshIndex = await loadLifePulseContinuitySourceIndex(); }
        catch {
          clearContinuityContext();
          throw new Error("The Continuity source index could not be revalidated. Its selected context was cleared from this tab.");
        }
        const freshItems = new Map(freshIndex.items.map((item) => [item.id, item]));
        if (freshIndex.storeID !== continuitySourceIndex.storeID || freshIndex.revision !== continuitySourceIndex.revision ||
          selectedContinuityIDs.some((itemID) => {
            const before = continuitySourceIndex.items.find((item) => item.id === itemID);
            const current = freshItems.get(itemID);
            const opened = continuityContextItems[itemID];
            return !before || !current || !opened || !sameLifePulseContinuityIndexItem(before, current) ||
              !sameLifePulseContinuityIndexItem(before, opened) || opened.storeID !== continuitySourceIndex.storeID ||
              opened.revision !== continuitySourceIndex.revision;
          })) {
          clearContinuityContext();
          throw new Error("A selected Continuity item changed or disappeared. Reload the text-free index and review it again before searching.");
        }
      }
      const selectedGmailKeys = Object.keys(selectedGmailContext);
      if (selectedGmailKeys.length > 0) {
        if (!gmailSourceIndex) {
          clearGmailContext();
          throw new Error("Saved Gmail context is no longer available. Load and review the saved-source index before searching.");
        }
        let freshIndex: LifePulseGmailSourceIndex;
        try { freshIndex = await loadLifePulseGmailSourceIndex(); }
        catch {
          clearGmailContext();
          throw new Error("The saved Gmail source index could not be revalidated. Gmail context was cleared from this tab.");
        }
        const selectedSources = [...new Set(selectedGmailKeys.map((key) => key.slice(0, key.indexOf("\u0000"))))];
        for (const sourceRef of selectedSources) {
          const beforeThread = gmailThreadContexts[sourceRef];
          const beforeSummary = gmailSourceIndex.sources.find((source) => source.sourceRef === sourceRef);
          const currentSummary = freshIndex.sources.find((source) => source.sourceRef === sourceRef);
          if (!beforeThread || !beforeSummary || !currentSummary || !sameLifePulseGmailSource(beforeSummary, currentSummary)
            || !sameLifePulseGmailSource(beforeThread.source, currentSummary)) {
            clearGmailContext();
            throw new Error("A selected Gmail source changed or disappeared. Reload the source index and review it again before searching.");
          }
          let freshThread: LifePulseGmailThreadSnapshot;
          try { freshThread = await loadLifePulseGmailSourceThread(sourceRef); }
          catch {
            clearGmailContext();
            throw new Error("A selected Gmail thread could not be revalidated. Gmail context was cleared from this tab.");
          }
          if (!sameLifePulseGmailSource(beforeThread.source, freshThread.source)) {
            clearGmailContext();
            throw new Error("A selected Gmail thread changed after it was opened. Reload and review it before searching.");
          }
          const freshMessages = new Map(freshThread.messages.map((message) => [message.messageRef, message]));
          const selectedRefs = selectedGmailKeys.filter((key) => key.startsWith(`${sourceRef}\u0000`))
            .map((key) => key.slice(sourceRef.length + 1));
          if (selectedRefs.some((messageRef) => {
            const before = beforeThread.messages.find((message) => message.messageRef === messageRef);
            const current = freshMessages.get(messageRef);
            return !before || !current || before.subject !== current.subject || before.date !== current.date || before.bodyText !== current.bodyText;
          })) {
            clearGmailContext();
            throw new Error("A selected Gmail message changed or disappeared. Reload and review it before searching.");
          }
        }
      }
      if (Object.keys(selectedPlaidTransactions).length > 0) {
        try { await revalidateLifePulsePlaidTransactionContexts(plaidTransactionContexts, selectedPlaidTransactions); }
        catch (cause) {
          clearPlaidSandboxContext();
          throw new Error(cause instanceof Error
            ? cause.message
            : "Selected Plaid Sandbox context changed. Its descriptions were cleared; reload and review before searching.");
        }
      }
      const requestedTopics = liveTopics.map(({ category, term }) => ({ category, term: term.trim().replaceAll(/\s+/g, " ") }));
      const nextResult = await requestLifePulseSearch(requestedTopics, query);
      setResult(nextResult);
      setResultTopics(requestedTopics);
      setNotice(`Loaded ${nextResult.articles.length} source link${nextResult.articles.length === 1 ? "" : "s"} from the past 24 hours. BHG kept titles and citations only; the publisher pages remain the source of truth.`);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "The news search could not be completed.");
    } finally {
      setBusy(false);
    }
  }

  async function searchNWSAlerts() {
    setNwsAlertsError("");
    setNwsAlerts(null);
    if (!nwsAlertArea) {
      setNwsAlertsError("Choose a state or territory before checking active alerts.");
      return;
    }
    setNwsAlertsBusy(true);
    try {
      const current = await requestLifePulseNWSAlerts(nwsAlertArea);
      setNwsAlerts(current);
    } catch (cause) {
      setNwsAlertsError(cause instanceof Error ? cause.message : "The NWS active-alert lookup could not be completed.");
    } finally {
      setNwsAlertsBusy(false);
    }
  }

  async function searchFederalLegislation() {
    setLegislationError("");
    setLegislationResult(null);
    if (livePoliticsTopics.length === 0) {
      setLegislationError("Add an interest in Politics and public issues before checking federal bill actions.");
      return;
    }
    setLegislationBusy(true);
    try {
      const reviewedTopics = livePoliticsTopics.map(({ category, term }) => ({ category, term: term.trim().replaceAll(/\s+/g, " ") }));
      const current = await requestLifePulseLegislation(reviewedTopics);
      setLegislationResult(current);
      setLegislationTopics(current.topics);
    } catch (cause) {
      setLegislationError(cause instanceof Error ? cause.message : "Federal bill actions could not be checked.");
    } finally {
      setLegislationBusy(false);
    }
  }

  async function searchSportsSchedule() {
    setSportsError("");
    setSportsResult(null);
    if (liveSportsTopics.length === 0) {
      setSportsError("Add a Sports interest before checking a schedule.");
      return;
    }
    setSportsBusy(true);
    try {
      const query = {
        sport: sportsSportSlug,
        competition: sportsCompetitionSlug,
        date: sportsDate,
        topics: liveSportsTopics.map(({ category, term }) => ({ category, term: term.trim().replaceAll(/\s+/gu, " ") })),
      };
      const current = await requestLifePulseSportsSchedule(query);
      setSportsResult(current);
      setSportsTopics(current.topics);
    } catch (cause) {
      setSportsError(cause instanceof Error ? cause.message : "The sports schedule could not be checked.");
    } finally {
      setSportsBusy(false);
    }
  }

  async function searchSportsResults() {
    setSportsResultsError("");
    setSportsResultsResult(null);
    if (liveSportsTopics.length === 0) {
      setSportsResultsError("Add a Sports interest before checking scores or results.");
      return;
    }
    setSportsResultsBusy(true);
    try {
      const query: LifePulseSportsResultsQuery = {
        sport: sportsSportSlug,
        competition: sportsCompetitionSlug,
        date: sportsDate,
        mode: sportsResultsMode,
        topics: liveSportsTopics.map(({ category, term }) => ({ category, term: term.trim().replaceAll(/\s+/gu, " ") })),
      };
      const current = await requestLifePulseSportsResults(query);
      setSportsResultsResult(current);
      setSportsTopics(current.topics);
    } catch (cause) {
      setSportsResultsError(cause instanceof Error ? cause.message : "Sports scores or results could not be checked.");
    } finally {
      setSportsResultsBusy(false);
    }
  }

  async function searchLocalEvents() {
    setEventsError("");
    setEventsResult(null);
    if (liveEventTopics.length === 0) {
      setEventsError("Add at least one interest before checking local event listings.");
      return;
    }
    setEventsBusy(true);
    try {
      const query = {
        city: eventsCity,
        countryCode: eventsCountryCode,
        startDate: eventsStartDate,
        endDate: eventsEndDate,
        topics: liveEventTopics.map(({ category, term }) => ({ category, term: term.trim().replaceAll(/\s+/gu, " ") })),
      };
      const current = await requestLifePulseEvents(query);
      setEventsResult(current);
      setEventsTopics(current.topics);
    } catch (cause) {
      setEventsError(cause instanceof Error ? cause.message : "Local event listings could not be checked.");
    } finally {
      setEventsBusy(false);
    }
  }

  async function searchEntertainmentReleases() {
    setReleasesError("");
    setReleasesResult(null);
    if (liveReleaseTopics.length === 0) {
      setReleasesError("Add at least one interest before checking movie and TV releases.");
      return;
    }
    setReleasesBusy(true);
    try {
      const query = {
        mediaType: releaseMediaType,
        region: releaseRegion,
        startDate: releaseStartDate,
        endDate: releaseEndDate,
        topics: liveReleaseTopics.map(({ category, term }) => ({ category, term: term.trim().replaceAll(/\s+/gu, " ") })),
      };
      const current = await requestLifePulseReleases(query);
      setReleasesResult(current);
      setReleasesTopics(current.topics);
    } catch (cause) {
      setReleasesError(cause instanceof Error ? cause.message : "Movie and TV releases could not be checked.");
    } finally {
      setReleasesBusy(false);
    }
  }

  if (compactCalendarView) {
    return <section className="life-pulse life-pulse-calendar-focus" aria-label="Google Calendar setup">
      <header className="life-pulse-header life-pulse-calendar-focus-header">
        <div>
          <p className="life-pulse-eyebrow">OWNER-STARTED · READ ONLY</p>
          <h2>Google Calendar</h2>
          <p>Review BHG’s current Calendar setup and choose the next action. Opening this view does not connect an account or read events.</p>
        </div>
        {onReturnToConnections && <button type="button" className="life-pulse-button secondary" onClick={onReturnToConnections}>Return to Connections</button>}
      </header>
      <GoogleCalendarSourcePanel
        focusOnMount={focusCalendarOnMount}
        onEventsChange={updateGoogleCalendarEvents}
        onCoverageChange={updateGoogleCalendarCoverage}
        onProviderDisconnected={() => onGoogleCalendarDisconnected?.()}
        onSelectEvent={updateCalendarContextSelection}
        selectedEvents={selectedCalendarContext}
        contextDomains={LIFE_PULSE_CONTEXT_DOMAINS}
      />
    </section>;
  }

  return <section className="life-pulse" aria-label="Life Pulse current events and interests">
    <header className="life-pulse-header">
      <div><p className="life-pulse-eyebrow">BHG · LIFE PULSE</p><h2>What is happening around the things you care about?</h2>
        <p>Sports, politics, community, world events, business, science, entertainment, and your own interests in one source-linked view.</p></div>
      <span className="life-pulse-status">OWNER-STARTED · READ ONLY</span>
    </header>
    <section className="life-pulse-card" aria-labelledby="life-pulse-dated-brief-title">
      <div className="life-pulse-card-heading"><div><span className="life-pulse-label">SELECTED SOURCES · PAGE MEMORY</span><h3 id="life-pulse-dated-brief-title">Morning priorities</h3></div><span>NO AUTO-RANKING</span></div>
      <p>Choose a date and build a short list from the specific saved Gmail messages or Calendar events you selected below. BHG does not infer urgency, rank items, or claim full inbox or calendar coverage. This brief stays in this page and is cleared when its date or selected sources change.</p>
      <label><span>Date</span><input type="date" aria-label="Date for priorities brief" value={briefDate} onChange={(event) => {
        setBriefDate(event.currentTarget.value);
        invalidateDatedBrief();
      }} /></label>
      <p className="life-pulse-protected-context-status" role="status" aria-label="Google Calendar coverage">
        Google Calendar coverage: {googleCalendarCoverageText(calendarCoverage)}
        Saved Gmail messages and Calendar coverage are separate sources.
      </p>
      <button type="button" className="life-pulse-button primary" onClick={() => void buildDatedPrioritiesBrief()} disabled={busy || datedBriefBusy || gmailContextLoading || calendarContextLoading || !hasDatedSourceSelections || !validLocalDateInput(briefDate)}>
        {datedBriefBusy ? "Revalidating selected sources…" : "Build dated priorities brief"}
      </button>
      {!hasDatedSourceSelections && <p className="life-pulse-calendar-note">Select a saved Gmail message or Calendar event in the source sections below first.</p>}
      {datedBriefError && <p className="life-pulse-message error" role="alert">{datedBriefError}</p>}
      {datedBrief && <div className="life-pulse-saved-context" aria-label={`Selected source items for ${datedBrief.date}`}>
        <p role="status">Selected source items for {datedBrief.date}. This is not a recommendation or a complete view of your day.</p>
        {datedBrief.gmailWarning && <p className="life-pulse-calendar-note" role="status">{datedBrief.gmailWarning}</p>}
        {datedBrief.items.length > 0 ? <ol className="life-pulse-dated-priorities">
          {datedBrief.items.map((item) => <li key={`${item.kind}:${item.sourceRef}:${item.sourceSHA256}:${item.dateTime}`}>
            <div className="life-pulse-brief-item-header">
              <span className="life-pulse-brief-item-time">
                {item.kind === "saved-gmail" ? "Saved Gmail" : item.kind === "google-calendar" ? "Google Calendar" : "Local iCalendar"}
                {" · "}
                <time dateTime={item.dateTime}>{datedPriorityTimeLabel(item)}</time>
              </span>
              <strong className="life-pulse-brief-item-title">{item.title}</strong>
            </div>
            <details className="life-pulse-brief-item-citation">
              <summary>Source citation</summary>
              <span>Source {item.sourceRef} · SHA-256 {item.sourceSHA256.slice(0, 12)}</span>
            </details>
          </li>)}
        </ol> : <p className="life-pulse-calendar-note">No verified selected source item is available for this date. This is not a full calendar or inbox check.</p>}
        {datedBrief.calendarCoverage.state !== "connected" && <p className="life-pulse-calendar-note">
          {googleCalendarBriefCoverageText(datedBrief.calendarCoverage)}
          {datedBrief.gmailSourcesRevalidated > 0 && " Explicitly selected saved Gmail sources were revalidated separately and remain usable."}
          {datedBrief.items.some((item) => item.kind === "local-calendar") && " Explicitly selected local iCalendar events remain available in this tab."}
          {datedBrief.gmailSourcesRevalidated === 0 && !datedBrief.items.some((item) => item.kind === "local-calendar") && " No separate source item was available for this date."}
          {" Building this brief made no new provider request."}
        </p>}
        {datedBrief.gmailSourcesRevalidated > 0 && <p className="life-pulse-provenance">Revalidated {datedBrief.gmailSourcesRevalidated} explicitly selected saved Gmail source{datedBrief.gmailSourcesRevalidated === 1 ? "" : "s"} against BHG’s current source index and exact message text.</p>}
      </div>}
    </section>
    <ul className="life-pulse-category-list" aria-label="Available topic areas">
      {LIFE_PULSE_CATEGORIES.map((category) => <li key={category.id}>{category.label}</li>)}
    </ul>

    <div className="life-pulse-privacy" role="note">
      <strong>Your context stays here unless you choose what to share.</strong>
        <p>Temporary notes, selected local calendar events, selected Continuity notes, selected messages already saved in Gmail, and selected Passport, accepted-plan, and household-plan content stay in this page for local matching. BHG can suggest a phrase from a temporary note or selected saved title/topic; a suggestion may reveal something personal. Adding it moves that exact phrase into Your interests, where you can review the outbound query. Only Search sends reviewed phrases to the GDELT Project. Congress.gov receives no interest terms. The sports schedule lookup sends only the provider sport, competition, and UTC date; sports interest matching stays local. The event lookup sends only the city, country code, and date window you enter; all interest matching stays local and no event search phrase or life context is sent. A separate active-alert lookup sends only the state or territory you select to the National Weather Service, and BHG does not read device location. Unadded notes, saved record bodies, item IDs, calendar dates, and source details stay local. This page clears its notes and loaded context when you close it or refresh. Nothing is written back to these sources, and no article body is retained.</p>
    </div>

    <div className="life-pulse-grid">
      <div className="life-pulse-controls">
        <section className="life-pulse-card" aria-labelledby="life-pulse-interests-title">
          <div className="life-pulse-card-heading"><div><span className="life-pulse-label">01 · FOLLOW</span><h3 id="life-pulse-interests-title">Your interests</h3></div><span>{liveTopics.length}/{LIFE_PULSE_TOPIC_LIMIT}</span></div>
          <p>Follow the teams, public issues, headlines, artists, neighborhoods, hobbies, and people you care about. Each phrase is shown in the exact search preview before it leaves BHG.</p>
          <div className="life-pulse-topic-list">
            {topics.map((topic, index) => <div className="life-pulse-topic-row" key={topic.id}>
              <label><span>Category</span><select aria-label={`Interest ${index + 1} category`} value={topic.category} onChange={(event) => updateTopic(topic.id, { category: event.currentTarget.value })} disabled={busy || preferencesLoading}>
                {LIFE_PULSE_CATEGORIES.map((category) => <option key={category.id} value={category.id}>{category.label}</option>)}
              </select></label>
              <label><span>Topic or team</span><input aria-label={`Interest ${index + 1} topic`} value={topic.term} onChange={(event) => updateTopic(topic.id, { term: event.currentTarget.value })} placeholder="e.g. WNBA or Seattle Mariners" maxLength={80} disabled={busy || preferencesLoading} /></label>
              <button type="button" className="life-pulse-icon-button" onClick={() => removeTopic(topic.id)} disabled={busy || preferencesLoading} aria-label={`Remove interest ${index + 1}`}>×</button>
            </div>)}
            {topics.length === 0 && <div className="life-pulse-empty"><strong>Start with what you like.</strong><span>Follow a team, player, public issue, candidate, artist, show, game, neighborhood, or any topic you choose.</span></div>}
          </div>
          <button type="button" className="life-pulse-button secondary" onClick={addTopic} disabled={busy || preferencesLoading || topics.length >= LIFE_PULSE_TOPIC_LIMIT}>Add an interest</button>
          <div className="life-pulse-saved-context life-pulse-preferences">
            <div className="life-pulse-saved-context-heading"><strong>Protected interest preferences</strong><span>{savedPreferences?.preferences ? `${savedPreferences.preference_revision} · ${savedPreferences.preferences.topics.length} saved` : savedPreferences ? "No saved record" : "Not loaded"}</span></div>
            <p className="life-pulse-calendar-note">Only the categories and phrases you explicitly save are stored. Context notes, calendar details, messages, account data, and article history are never saved here. Load the current record before saving edits; changes get an exact owner-bound readback.</p>
            <div className="life-pulse-preference-actions">
              <button type="button" className="life-pulse-button secondary" onClick={() => void loadSavedInterests()} disabled={busy || preferencesLoading}>{preferencesLoading ? "Working…" : topics.length ? "Replace with saved interests" : "Load saved interests"}</button>
              <button type="button" className="life-pulse-button secondary" onClick={() => void saveInterests()} disabled={busy || preferencesLoading || !savedPreferences || liveTopics.length === 0}>{preferencesLoading ? "Working…" : "Save these interests"}</button>
              {savedPreferences?.preferences && <button type="button" className="life-pulse-button secondary" onClick={() => void forgetSavedInterests()} disabled={busy || preferencesLoading}>Forget saved interests</button>}
              {savedPreferences && <button type="button" className="life-pulse-button secondary" onClick={clearLoadedInterests} disabled={busy || preferencesLoading}>Clear from this tab</button>}
            </div>
            {preferencesError && <p className="life-pulse-protected-context-status" role="alert">{preferencesError}</p>}
            {preferencesNotice && <p className="life-pulse-protected-context-status" aria-live="polite">{preferencesNotice}</p>}
          </div>
          <details className="life-pulse-query-preview">
            <summary>Review the exact outbound search</summary>
            <code>{queryPreview}</code>
            <span>Only the exact phrases above leave BHG after Search. Unadded notes, saved record bodies, item IDs, and source details are excluded.</span>
          </details>
          <button type="button" className="life-pulse-button primary" onClick={() => void search()} disabled={busy || preferencesLoading || liveTopics.length === 0}>
            {busy ? "Searching…" : "Search these interests"}
          </button>
        </section>

        <section className="life-pulse-card" aria-labelledby="life-pulse-context-title">
          <div className="life-pulse-card-heading"><div><span className="life-pulse-label">02 · CONNECT LOCALLY</span><h3 id="life-pulse-context-title">Your life, in context</h3></div><span>ON THIS DEVICE</span></div>
          <p>Life Pulse connects current events to the parts of life you care about: sports, public issues, local and world news, pop culture, work, learning, family, home, health, money, trips, goals, community, routines, hobbies, and anything else you choose. Select details from supported sources or add a temporary note with your own life-area name for something BHG does not import yet. Selected context is matched locally and never included in the public search.</p>
          <details className="life-pulse-source-coverage">
            <summary>See Life Pulse source coverage</summary>
            <ul>
              <li><strong>Available from BHG when its owner session and source verify:</strong> selected Passport records, accepted goals and trips, household/workday plans, current Continuity notes opened one at a time, and messages already saved in BHG's Gmail source store. Continuity storage remains session-only or an unqualified synthetic candidate.</li>
              <li><strong>Google Calendar:</strong> a read-only connector candidate is implemented. This runtime is blocked at protected owner storage, before OAuth setup or owner consent; no provider connection or reads are available here.</li>
              <li><strong>Local import:</strong> choose `.ics` calendar files and individual events. This does not sync a calendar provider.</li>
              <li><strong>Sandbox and synthetic:</strong> a local finance fixture and a separate owner-controlled Plaid Sandbox flow support synthetic testing. Only already-synced Sandbox transaction descriptions can be opened here; real bank, Chime, and other account access remains unqualified.</li>
              <li><strong>Built public read:</strong> an owner-started National Weather Service active-alert lookup for a selected U.S. state or territory. It sends only that area code, returns bounded alert metadata, does not read device location, and does not send notifications. Check the official alert channel directly.</li>
              <li><strong>Candidate federal public read:</strong> an optional Congress.gov API v3 reader checks one bounded current bill list and locally matches Politics interests against bill titles and latest actions. It needs a service-side API key, is not configured by default, and does not cover elections, state legislation, all bill history, campaign information, or civic news as a whole.</li>
              <li><strong>Candidate sports schedule and score reads:</strong> with a service key, an owner can request one SportsDataIO Global schedule or final/live results by provider sport, competition, and UTC date. BHG matches selected Sports interests locally; terms and life context are not sent upstream. Score coverage depends on the selected sport and competition. Synthetic contracts do not confirm the commercial agreement or display rights required before live use.</li>
              <li><strong>Candidate local event read:</strong> when a service key is configured, an owner can request a bounded Ticketmaster event page for the city, country, and dates entered in the form. BHG matches any saved interest locally; phrases and personal life context are not sent upstream. Synthetic contract coverage does not qualify live availability or source terms.</li>
              <li><strong>Candidate film and TV release read:</strong> an owner can select movie or TV releases, a two-letter region, and a date window of at most 31 days. Only that scope goes to TMDB; any selected interest is matched against returned titles here. Synthetic contract coverage does not qualify live terms, commercial use, freshness, or required About/Credits attribution.</li>
              <li><strong>Still not built:</strong> election results, state legislation, complete entertainment event/release calendars, point-specific weather forecasts, additional calendar providers, other mail, production finance/account connections, health, device/location adapters, contacts, work/projects, and many other external sources.</li>
              <li><strong>Live source qualification remains open:</strong> SportsDataIO commercial access and display rights, and the terms, freshness, corrections, coverage, retention, and owner-acceptance details for each optional source.</li>
              <li><strong>Current-events source:</strong> GDELT general-news citations from the last 24 hours. It does not cover every publisher, supply authoritative sports, civic, or weather status data, or verify story claims.</li>
            </ul>
          </details>
          <div className="life-pulse-saved-context">
            <div className="life-pulse-saved-context-heading">
              <strong>Saved BHG context</strong>
              <button type="button" className="life-pulse-button secondary" onClick={() => void loadSavedContext()} disabled={busy || contextLoading}>
                {contextLoading ? "Checking owner session…" : "Load saved context"}
              </button>
            </div>
            {contextError && <p className="life-pulse-message error" role="alert">{contextError}</p>}
            {protectedContext && <>
              <p className="life-pulse-protected-context-status" role="status">Loaded {protectedContext.items.length} current records from store revision {protectedContext.revision}. Select only what you want matched. Text stays in this tab and is checked against the current revision before each search.</p>
              <label className="life-pulse-context-filter"><span>Find a saved record</span><input aria-label="Filter saved context" value={contextFilter} onChange={(event) => setContextFilter(event.currentTarget.value)} disabled={busy} placeholder="Search titles and topics" /></label>
              <div className="life-pulse-saved-context-list">
                {protectedContext.items.filter((item) => `${item.title} ${item.topic}`.toLocaleLowerCase().includes(contextFilter.trim().toLocaleLowerCase())).map((item) => {
                  const selectedDomain = selectedProtectedContext[item.id] ?? "";
                  const expired = !!item.validUntil && item.validUntil < new Date().toISOString().slice(0, 10);
                  return <article className="life-pulse-saved-context-row" key={`${item.id}:${item.version}`}>
                    <label className="life-pulse-saved-context-choice">
                      <input type="checkbox" aria-label={`Use saved context ${item.title}`} checked={!!selectedDomain} disabled={busy || expired} onChange={(event) => updateSavedContextSelection(item.id, event.currentTarget.checked ? "other" : null)} />
                      <span><strong>{item.title}</strong><small>{item.kind === "plan" ? "Saved plan" : "Saved note"} · version {item.version}{item.topic ? ` · ${item.topic}` : ""}{expired ? " · expired" : ""}</small></span>
                    </label>
                    {selectedDomain && <label className="life-pulse-saved-context-domain"><span>Life area for local matching</span><select aria-label={`Saved context ${item.title} life area`} value={selectedDomain} disabled={busy} onChange={(event) => updateSavedContextSelection(item.id, event.currentTarget.value)}>
                      {LIFE_PULSE_CONTEXT_DOMAINS.map((domain) => <option key={domain.id} value={domain.id}>{domain.label}</option>)}
                    </select></label>}
                    <small className="life-pulse-provenance" title={item.sourceSHA256 ? `Source SHA-256 ${item.sourceSHA256}` : undefined}>Item {item.id} · store {protectedContext.storeID} · revision {protectedContext.revision}{item.sourceID ? ` · source ${item.sourceID} · SHA-256 ${item.sourceSHA256?.slice(0, 12) ?? "not recorded"}` : " · owner-authored"}</small>
                    <details className="life-pulse-context-review"><summary>Review local matching text</summary><p>{item.body}</p></details>
                  </article>;
                })}
                {protectedContext.items.filter((item) => `${item.title} ${item.topic}`.toLocaleLowerCase().includes(contextFilter.trim().toLocaleLowerCase())).length === 0 && <div className="life-pulse-empty"><strong>No saved records match.</strong><span>Try another title or topic.</span></div>}
              </div>
              <button type="button" className="life-pulse-button secondary" onClick={clearSavedContext} disabled={busy}>Clear saved context from this tab</button>
            </>}
          </div>
          <div className="life-pulse-saved-context">
            <div className="life-pulse-saved-context-heading">
              <strong>Saved Continuity notes</strong>
              <button type="button" className="life-pulse-button secondary" onClick={() => void loadContinuitySourceIndex()} disabled={busy || continuityContextLoading}>
                {continuityContextLoading ? "Checking owner session…" : "Load text-free Continuity index"}
              </button>
            </div>
            <p className="life-pulse-calendar-note">Loading reveals only current note titles, topics, versions, and digests. Open one exact item to read up to 4,000 characters for local matching; history is never loaded. Selected text stays in this tab and is checked against the current store revision before each search.</p>
            {continuityContextError && <p className="life-pulse-message error" role="alert">{continuityContextError}</p>}
            {continuitySourceIndex && <>
              <p className="life-pulse-protected-context-status" role="status">Loaded {continuitySourceIndex.items.length} Continuity summaries from store revision {continuitySourceIndex.revision}. Storage: {continuitySourceIndex.retention === "process_session_only" ? "this process session only" : "unqualified persistent candidate"}; recovery: {continuitySourceIndex.recovery}; vault: not qualified.</p>
              <div className="life-pulse-saved-context-list">
                {continuitySourceIndex.items.map((item) => {
                  const opened = continuityContextItems[item.id];
                  const selectedDomain = selectedContinuityContext[item.id] ?? "";
                  return <article className="life-pulse-saved-context-row" key={`${item.id}:${item.version}`}>
                    <div className="life-pulse-saved-context-heading"><strong>{item.title}</strong><small>{item.kind} · version {item.version}{item.topic ? ` · ${item.topic}` : ""}</small></div>
                    {!opened && <button type="button" className="life-pulse-button secondary" onClick={() => void openContinuityItem(item.id)} disabled={busy || continuityContextLoading}>Open this exact current item</button>}
                    {opened && <>
                      <label className="life-pulse-saved-context-choice">
                        <input type="checkbox" aria-label={`Use Continuity context ${item.title}`} checked={!!selectedDomain} disabled={busy} onChange={(event) => updateContinuityContextSelection(item.id, event.currentTarget.checked ? "other" : null)} />
                        <span><strong>Use for local matching</strong><small>Only this current version is selected.</small></span>
                      </label>
                      {selectedDomain && <label className="life-pulse-saved-context-domain"><span>Life area for local matching</span><select aria-label={`Continuity context ${item.title} life area`} value={selectedDomain} disabled={busy} onChange={(event) => updateContinuityContextSelection(item.id, event.currentTarget.value)}>
                        {LIFE_PULSE_CONTEXT_DOMAINS.map((domain) => <option key={domain.id} value={domain.id}>{domain.label}</option>)}
                      </select></label>}
                      <small className="life-pulse-provenance">Continuity item {item.id} · store {opened.storeID}@{opened.revision} · SHA-256 {opened.bodySHA256.slice(0, 12)}</small>
                      <details className="life-pulse-context-review"><summary>Review local matching text</summary><p>{opened.bodyText}</p>{opened.truncated && <small>Only the first 4,000 characters are available for local matching.</small>}</details>
                    </>}
                  </article>;
                })}
                {continuitySourceIndex.items.length === 0 && <div className="life-pulse-empty"><strong>No current Continuity items are available.</strong><span>Life Pulse does not create or modify Continuity notes.</span></div>}
              </div>
              <button type="button" className="life-pulse-button secondary" onClick={clearContinuityContext} disabled={busy}>Clear Continuity index, opened notes, and selections from this tab</button>
            </>}
          </div>
          <div className="life-pulse-saved-context">
            <div className="life-pulse-saved-context-heading">
              <strong>Saved Gmail messages</strong>
              <button type="button" className="life-pulse-button secondary" onClick={() => void loadGmailSources()} disabled={busy || gmailContextLoading}>
                {gmailContextLoading ? "Checking owner session…" : "Load saved Gmail sources"}
              </button>
            </div>
            <p className="life-pulse-calendar-note">Loading reads only the text-free index of messages already saved in BHG. Open a specific thread to review its messages. No mailbox sync or Gmail provider request runs here. Only the first 4,000 characters of a selected message can be matched locally.</p>
            {gmailContextError && <p className="life-pulse-message error" role="alert">{gmailContextError}</p>}
            {gmailSourceIndex && <>
              <p className="life-pulse-protected-context-status" role="status">Loaded {gmailSourceIndex.sources.length} saved-source summaries. Opening a thread and selecting individual messages are separate actions; selected message text stays in this tab and is checked against the protected source before each search.</p>
              <div className="life-pulse-saved-context-list">
                {gmailSourceIndex.sources.map((source, sourceIndex) => {
                  const thread = gmailThreadContexts[source.sourceRef];
                  return <article className="life-pulse-saved-context-row" key={source.sourceRef}>
                    <div className="life-pulse-saved-context-heading"><strong>Saved thread {sourceIndex + 1}</strong><small>{source.messageCount} messages · saved-source retrieval {new Date(source.retrievedAt).toLocaleString()}</small></div>
                    {!thread && <button type="button" className="life-pulse-button secondary" onClick={() => void openGmailSource(source.sourceRef)} disabled={busy || gmailContextLoading}>
                      {gmailContextLoading ? "Opening saved thread…" : "Open this exact saved thread"}
                    </button>}
                    {thread && <div className="life-pulse-saved-context-list">
                      {thread.messages.map((message, messageIndex) => {
                        const selectionKey = gmailMessageSelectionKey(source.sourceRef, message.messageRef);
                        const selectedDomain = selectedGmailContext[selectionKey] ?? "";
                        return <article className="life-pulse-saved-context-row" key={message.messageRef}>
                          <label className="life-pulse-saved-context-choice">
                            <input type="checkbox" aria-label={`Use saved Gmail message ${messageIndex + 1} from thread ${sourceIndex + 1}`} checked={!!selectedDomain} disabled={busy}
                              onChange={(change) => updateGmailMessageSelection(source.sourceRef, message.messageRef, change.currentTarget.checked ? "other" : null)} />
                            <span><strong>{message.subject || `Message ${messageIndex + 1}`}</strong><small>Message {messageIndex + 1} · first 4,000 characters only</small></span>
                          </label>
                          {selectedDomain && <label className="life-pulse-saved-context-domain"><span>Life area for local matching</span><select aria-label={`Saved Gmail message ${messageIndex + 1} life area`} value={selectedDomain} disabled={busy}
                            onChange={(change) => updateGmailMessageSelection(source.sourceRef, message.messageRef, change.currentTarget.value)}>
                            {LIFE_PULSE_CONTEXT_DOMAINS.map((domain) => <option key={domain.id} value={domain.id}>{domain.label}</option>)}
                          </select></label>}
                          <details className="life-pulse-context-review"><summary>Review matching text</summary><p>{message.bodyText || "No message text is available for local matching."}</p></details>
                        </article>;
                      })}
                    </div>}
                  </article>;
                })}
                {gmailSourceIndex.sources.length === 0 && <div className="life-pulse-empty"><strong>No saved Gmail sources are available.</strong><span>Life Pulse does not connect or sync a mailbox from this page.</span></div>}
              </div>
              <button type="button" className="life-pulse-button secondary" onClick={() => clearGmailContext()} disabled={busy}>Clear Gmail index, messages, and selections from this tab</button>
            </>}
          </div>
          <div className="life-pulse-saved-context">
            <div className="life-pulse-saved-context-heading">
              <strong>Saved goals and trips</strong>
              <button type="button" className="life-pulse-button secondary" onClick={() => void loadAcceptedPlanContext()} disabled={busy || acceptedPlanContextLoading}>
                {acceptedPlanContextLoading ? "Checking owner session…" : "Load accepted plan"}
              </button>
            </div>
            {acceptedPlanContextError && <p className="life-pulse-message error" role="alert">{acceptedPlanContextError}</p>}
            {acceptedPlanContext && <>
              <p className="life-pulse-protected-context-status" role="status">Loaded {acceptedPlanContext.items.length} current goals and trips from plan revision {acceptedPlanContext.planRevision} and store revision {acceptedPlanContext.revision}. Money amounts, plan history, and source documents are not used for matching. Selected text stays in this tab and is checked against the current revision before each search.</p>
              <div className="life-pulse-saved-context-list">
                {acceptedPlanContext.items.map((item) => {
                  const selectedDomain = selectedAcceptedPlanContext[item.id] ?? "";
                  return <article className="life-pulse-saved-context-row" key={`${item.id}:${item.version}`}>
                    <label className="life-pulse-saved-context-choice">
                      <input type="checkbox" aria-label={`Use accepted plan context ${item.title}`} checked={!!selectedDomain} disabled={busy} onChange={(event) => updateAcceptedPlanContextSelection(item.id, event.currentTarget.checked ? item.domain ?? "other" : null)} />
                      <span><strong>{item.title}</strong><small>Accepted plan · revision {item.version} · {item.topic}</small></span>
                    </label>
                    {selectedDomain && <label className="life-pulse-saved-context-domain"><span>Life area for local matching</span><select aria-label={`Accepted plan context ${item.title} life area`} value={selectedDomain} disabled={busy} onChange={(event) => updateAcceptedPlanContextSelection(item.id, event.currentTarget.value)}>
                      {LIFE_PULSE_CONTEXT_DOMAINS.map((domain) => <option key={domain.id} value={domain.id}>{domain.label}</option>)}
                    </select></label>}
                    <small className="life-pulse-provenance" title={`Plan SHA-256 ${item.sourceSHA256 ?? "not recorded"}`}>Plan {item.sourceID} · store {acceptedPlanContext.storeID}@{acceptedPlanContext.revision} · SHA-256 {item.sourceSHA256?.slice(0, 12) ?? "not recorded"}</small>
                    <details className="life-pulse-context-review"><summary>Review local matching text</summary><p>{item.body}</p></details>
                  </article>;
                })}
                {acceptedPlanContext.items.length === 0 && <div className="life-pulse-empty"><strong>No saved goals or trips are available.</strong><span>Save a current BHG goal, trip, or long-term plan to use it here.</span></div>}
              </div>
              <button type="button" className="life-pulse-button secondary" onClick={clearAcceptedPlanContext} disabled={busy}>Clear plan context from this tab</button>
            </>}
          </div>
          <div className="life-pulse-saved-context">
            <div className="life-pulse-saved-context-heading">
              <strong>Saved household and workday context</strong>
              <button type="button" className="life-pulse-button secondary" onClick={() => void loadHouseholdPlanContext()} disabled={busy || householdPlanContextLoading}>
                {householdPlanContextLoading ? "Checking owner session…" : "Load household plan"}
              </button>
            </div>
            {householdPlanContextError && <p className="life-pulse-message error" role="alert">{householdPlanContextError}</p>}
            {householdPlanContext && <>
              <p className="life-pulse-protected-context-status" role="status">Loaded {householdPlanContext.items.length} current household and workday items from plan revision {householdPlanContext.planRevision} and store revision {householdPlanContext.revision}. Times, dates, travel details, responsibility, and decisions are not used for matching. Selected text stays in this tab and is checked against the current revision before each search.</p>
              <div className="life-pulse-saved-context-list">
                {householdPlanContext.items.map((item) => {
                  const selectedDomain = selectedHouseholdPlanContext[item.id] ?? "";
                  return <article className="life-pulse-saved-context-row" key={`${item.id}:${item.version}`}>
                    <label className="life-pulse-saved-context-choice">
                      <input type="checkbox" aria-label={`Use household plan context ${item.title}`} checked={!!selectedDomain} disabled={busy} onChange={(event) => updateHouseholdPlanContextSelection(item.id, event.currentTarget.checked ? item.domain ?? "other" : null)} />
                      <span><strong>{item.title}</strong><small>{item.kind === "work" ? "Workday" : "Household"} plan · revision {item.version} · {item.topic}</small></span>
                    </label>
                    {selectedDomain && <label className="life-pulse-saved-context-domain"><span>Life area for local matching</span><select aria-label={`Household plan context ${item.title} life area`} value={selectedDomain} disabled={busy} onChange={(event) => updateHouseholdPlanContextSelection(item.id, event.currentTarget.value)}>
                      {LIFE_PULSE_CONTEXT_DOMAINS.map((domain) => <option key={domain.id} value={domain.id}>{domain.label}</option>)}
                    </select></label>}
                    <small className="life-pulse-provenance" title={`Plan SHA-256 ${item.sourceSHA256 ?? "not recorded"}`}>Plan {item.sourceID} · store {householdPlanContext.storeID}@{householdPlanContext.revision} · SHA-256 {item.sourceSHA256?.slice(0, 12) ?? "not recorded"}</small>
                    <details className="life-pulse-context-review"><summary>Review local matching text</summary><p>{item.body}</p></details>
                  </article>;
                })}
                {householdPlanContext.items.length === 0 && <div className="life-pulse-empty"><strong>No saved household or workday context is available.</strong><span>Add a household task, work shift, or handoff to the current BHG plan to use it here.</span></div>}
              </div>
              <button type="button" className="life-pulse-button secondary" onClick={clearHouseholdPlanContext} disabled={busy}>Clear household context from this tab</button>
            </>}
          </div>
          <div className="life-pulse-saved-context">
            <div className="life-pulse-saved-context-heading">
              <strong>Local calendar events</strong>
              <span>{importedCalendarEvents.length} events loaded across {calendarFiles.length}/4 files</span>
            </div>
            <GoogleCalendarSourcePanel
              focusOnMount={focusCalendarOnMount}
              onEventsChange={updateGoogleCalendarEvents}
              onCoverageChange={updateGoogleCalendarCoverage}
              onProviderDisconnected={() => onGoogleCalendarDisconnected?.()}
              onSelectEvent={updateCalendarContextSelection}
              selectedEvents={selectedCalendarContext}
              contextDomains={LIFE_PULSE_CONTEXT_DOMAINS}
            />
            <label className="life-pulse-calendar-import"><span>Load local iCalendar files (.ics)</span>
              <input aria-label="Load local iCalendar files" type="file" accept=".ics,text/calendar" multiple disabled={busy || calendarContextLoading || calendarFiles.length >= 4}
                onChange={(event) => {
                  const files = Array.from(event.currentTarget.files ?? []);
                  event.currentTarget.value = "";
                  void loadCalendarContext(files);
                }} />
            </label>
            {calendarFiles.length > 0 && <label className="life-pulse-calendar-import"><span>Replace all loaded calendar files</span>
              <input aria-label="Replace all loaded calendar files" type="file" accept=".ics,text/calendar" multiple disabled={busy || calendarContextLoading}
                onChange={(event) => {
                  const files = Array.from(event.currentTarget.files ?? []);
                  event.currentTarget.value = "";
                  void loadCalendarContext(files, true);
                }} />
            </label>}
            <p className="life-pulse-calendar-note">Files are read in this tab only. BHG projects event title, location, start, and end for your review; only a selected event’s title and location can match locally. A confirmed, one-time event can also be proposed into Today with its source fingerprint after a separate owner action. Recurring, tentative, canceled, or ambiguous revisions cannot be proposed. Descriptions, attendees, organizers, links, and file names are ignored. Files and dates are never sent in a search.</p>
            {calendarContextLoading && <p className="life-pulse-protected-context-status" role="status">Reading the selected calendar files on this device…</p>}
            {calendarContextError && <p className="life-pulse-message error" role="alert">{calendarContextError}</p>}
            {importedCalendarEvents.length > 0 && <>
              <div className="life-pulse-saved-context-list">
                {importedCalendarEvents.map(({ fileNumber, eventNumber, event }) => {
                  const selectedDomain = selectedCalendarContext[event.id] ?? "";
                  return <article className="life-pulse-saved-context-row" key={event.id}>
                    <label className="life-pulse-saved-context-choice">
                      <input type="checkbox" aria-label={`Use calendar event ${event.title}`} checked={!!selectedDomain} disabled={busy || event.status === "cancelled"}
                        onChange={(change) => updateCalendarContextSelection(event.id, change.currentTarget.checked ? "other" : null)} />
                      <span><strong>{event.title}</strong><small>Local calendar · file {fileNumber} · event {eventNumber}</small></span>
                    </label>
                    {selectedDomain && <label className="life-pulse-saved-context-domain"><span>Life area for local matching</span><select aria-label={`Calendar event ${event.title} life area`} value={selectedDomain} disabled={busy}
                      onChange={(change) => updateCalendarContextSelection(event.id, change.currentTarget.value)}>
                      {LIFE_PULSE_CONTEXT_DOMAINS.map((domain) => <option key={domain.id} value={domain.id}>{domain.label}</option>)}
                    </select></label>}
                    <details className="life-pulse-context-review"><summary>Review projected event</summary>
                      <p>Title: {event.title}</p><p>Location: {event.location || "Not provided"}</p>
                      <p>Start: {event.startsAt || "Not provided"}</p><p>End: {event.endsAt || "Not provided"}</p>
                      <p>Source SHA-256: {event.sourceDigest}</p><p>Event UID fingerprint: {event.uidFingerprint || "Not available"}</p>
                      <p>Revision sequence: {event.sequence ?? "Not provided"} · status: {event.status} · recurring: {event.recurring ? "yes" : "no"}</p>
                      <p>{event.eligibleForPlan ? "Eligible for an owner-reviewed Today proposal." : event.planEligibilityReason}</p>
                    </details>
                  </article>;
                })}
              </div>
              <button type="button" className="life-pulse-button secondary" onClick={clearCalendarContext} disabled={busy}>Clear local calendar files and selections from this tab</button>
            </>}
            {importedCalendarEvents.length === 0 && <div className="life-pulse-empty"><strong>No calendar events loaded.</strong><span>You choose the files and events. Their contents stay in this page and clear when it closes or refreshes.</span></div>}
          </div>
          <div className="life-pulse-saved-context">
            <div className="life-pulse-saved-context-heading">
              <strong>Synthetic finance example</strong>
              <button type="button" className="life-pulse-button secondary" onClick={loadSyntheticFinanceExample} disabled={busy || financeExampleLoaded}>
                {financeExampleLoaded ? "Synthetic sample loaded" : "Load synthetic finance example"}
              </button>
            </div>
            <p className="life-pulse-calendar-note">This is a bundled test fixture, not an account connection. Only transaction descriptions are available for local matching; amounts, balances, dates, account labels, identifiers, providers, receipts, and expected deposits are omitted.</p>
            {financeExampleLoaded && <>
              <div className="life-pulse-saved-context-list">
                {syntheticFinanceItems.map((item, itemIndex) => {
                  const selectedDomain = selectedFinanceContext[item.id] ?? "";
                  return <article className="life-pulse-saved-context-row" key={item.id}>
                    <label className="life-pulse-saved-context-choice">
                      <input type="checkbox" aria-label={`Use synthetic finance description ${itemIndex + 1}`} checked={!!selectedDomain} disabled={busy}
                        onChange={(change) => updateFinanceContextSelection(item.id, change.currentTarget.checked ? "money-shopping" : null)} />
                      <span><strong>{item.description}</strong><small>Synthetic transaction description · no account data</small></span>
                    </label>
                    {selectedDomain && <label className="life-pulse-saved-context-domain"><span>Life area for local matching</span><select aria-label={`Synthetic finance description ${itemIndex + 1} life area`} value={selectedDomain} disabled={busy}
                      onChange={(change) => updateFinanceContextSelection(item.id, change.currentTarget.value)}>
                      {LIFE_PULSE_CONTEXT_DOMAINS.map((domain) => <option key={domain.id} value={domain.id}>{domain.label}</option>)}
                    </select></label>}
                  </article>;
                })}
              </div>
              <button type="button" className="life-pulse-button secondary" onClick={clearSyntheticFinanceExample} disabled={busy}>Clear synthetic finance context</button>
            </>}
            {!financeExampleLoaded && <div className="life-pulse-empty"><strong>No finance context loaded.</strong><span>Load the synthetic example to test local context matching without connecting an account.</span></div>}
          </div>
          <div className="life-pulse-saved-context">
            <div className="life-pulse-saved-context-heading">
              <strong>Already-synced Plaid Sandbox activity</strong>
              <button type="button" className="life-pulse-button secondary" onClick={() => void loadPlaidSandboxItemIndex()} disabled={busy || plaidContextLoading || !!plaidTransactionLoading}>
                {plaidContextLoading ? "Reviewing saved Sandbox sources…" : "Load saved Plaid Sandbox sources"}
              </button>
            </div>
            <p className="life-pulse-calendar-note">This reads only existing local Sandbox sync state after owner-session verification. It does not link an account or start a provider sync. Open one source and select exact descriptions for local matching. Amounts, dates, balances, account details, and provider identifiers stay out of Life Pulse context and the public search.</p>
            {plaidContextError && <p className="life-pulse-message error" role="alert">{plaidContextError}</p>}
            {plaidItems && <>
              <p className="life-pulse-protected-context-status" role="status">Reviewed {plaidItems.length} saved Plaid Sandbox source{plaidItems.length === 1 ? "" : "s"}. Transaction descriptions stay closed until you open a source; no provider request or sync was started.</p>
              {plaidItems.length === 0 && <div className="life-pulse-empty"><strong>No saved Plaid Sandbox transactions are available.</strong><span>Use the separate Plaid Sandbox review to load synthetic test data first. Life Pulse does not start that workflow.</span></div>}
              <div className="life-pulse-saved-context-list">
                {plaidItems.map((item, itemIndex) => {
                  const context = plaidTransactionContexts[item.itemID];
                  return <article className="life-pulse-saved-context-row" key={item.itemID}>
                    <div className="life-pulse-saved-context-heading"><strong>Plaid Sandbox source {itemIndex + 1}</strong><small>Sync revision {item.syncRevision} · {item.pageCount} saved page{item.pageCount === 1 ? "" : "s"}</small></div>
                    {!context && <button type="button" className="life-pulse-button secondary" onClick={() => void openPlaidSandboxTransactions(item.itemID)} disabled={busy || !!plaidTransactionLoading}>
                      {plaidTransactionLoading === item.itemID ? "Opening descriptions…" : "Open transaction descriptions"}
                    </button>}
                    {context && <>
                      <p>Opened {context.items.length} transaction descriptions at sync revision {context.syncRevision}. Each starts unselected.</p>
                      {context.items.map((transaction) => <label className="life-pulse-saved-context-choice" key={transaction.id}>
                        <input type="checkbox" aria-label={`Use Plaid Sandbox transaction ${transaction.description}`} checked={!!selectedPlaidTransactions[transaction.id]} disabled={busy} onChange={(event) => updatePlaidTransactionSelection(transaction.id, event.currentTarget.checked)} />
                        <span><strong>{transaction.description}</strong><small>{transaction.state === "pending" ? "Pending" : "Posted"} · Plaid Sandbox</small></span>
                      </label>)}
                    </>}
                  </article>;
                })}
              </div>
              <button type="button" className="life-pulse-button secondary" onClick={clearPlaidSandboxContext} disabled={busy || plaidContextLoading || !!plaidTransactionLoading}>Clear Plaid Sandbox context</button>
            </>}
          </div>
          <div className="life-pulse-context-list">
            <p className="life-pulse-context-count" aria-live="polite">{contextNotes.length}/{LIFE_PULSE_CONTEXT_NOTE_LIMIT} temporary life context notes · stay in this tab</p>
            {contextNotes.map((note, index) => <div className="life-pulse-context-row" key={note.id}>
              <label><span>Life area</span><select aria-label={`Context ${index + 1} life area`} value={note.domain} onChange={(event) => updateContextNote(note.id, event.currentTarget.value === "custom"
                ? { domain: "custom" }
                : { domain: event.currentTarget.value, lifeAreaLabel: undefined })} disabled={busy}>
                {LIFE_PULSE_CONTEXT_DOMAINS.map((domain) => <option key={domain.id} value={domain.id}>{domain.label}</option>)}
                <option value="custom">My own life area</option>
              </select>{note.domain === "custom" && <input aria-label={`Context ${index + 1} custom life area`} value={note.lifeAreaLabel ?? ""} onChange={(event) => updateContextNote(note.id, { lifeAreaLabel: event.currentTarget.value })} maxLength={60} placeholder="Name any area of your life" disabled={busy} />}</label>
              <label><span>Words BHG can match locally</span><input aria-label={`Context ${index + 1} matching words`} value={note.text} onChange={(event) => updateContextNote(note.id, { text: event.currentTarget.value })} maxLength={300} placeholder="e.g. Boston trip, new job, school board" disabled={busy} /></label>
              <button type="button" className="life-pulse-icon-button" onClick={() => removeContextNote(note.id)} disabled={busy} aria-label={`Remove context ${index + 1}`}>×</button>
            </div>)}
            {contextNotes.length === 0 && <div className="life-pulse-empty"><strong>No life context added.</strong><span>It is optional. You choose which details to use and can remove them at any time.</span></div>}
          </div>
          <button type="button" className="life-pulse-button secondary" onClick={addContextNote} disabled={busy || contextNotes.length >= LIFE_PULSE_CONTEXT_NOTE_LIMIT}>Add life context</button>
          <section className="life-pulse-context-suggestions" aria-label="Interest suggestions from selected life context">
            <strong>Search ideas from your context</strong>
            <p>Suggestions are made on this device from your temporary notes and selected saved titles/topics, including a selected calendar event title or saved Gmail message subject. They may reveal personal details. Review each exact phrase before adding it; nothing is sent until it appears in the outbound query and you click Search.</p>
            {contextSuggestions.length > 0 ? <ul>{contextSuggestions.map((suggestion) => (
              <li key={`${suggestion.category}:${suggestion.term}`}>
                <span>{LIFE_PULSE_CATEGORIES.find((category) => category.id === suggestion.category)?.label ?? "Other"} · {suggestion.term}</span>
                <button type="button" className="life-pulse-button secondary" onClick={() => addSuggestedTopic(suggestion)} disabled={busy || topics.length >= LIFE_PULSE_TOPIC_LIMIT} aria-label={`Add interest from context: ${suggestion.term}`}>Add interest</button>
              </li>
            ))}</ul> : <span className="life-pulse-context-suggestions-empty">Select saved context or add a temporary note to see local suggestions.</span>}
            {topics.length >= LIFE_PULSE_TOPIC_LIMIT && contextSuggestions.length > 0 && <span className="life-pulse-context-suggestions-empty">Your interest list is full. Remove an interest before adding another.</span>}
          </section>
          {!protectedContext && !acceptedPlanContext && !householdPlanContext && <div className="life-pulse-integration-note"><strong>Saved context requires an active owner session and qualified protected store.</strong><span>Use a saved-context loader to request a current Passport, accepted-plan, or household-plan snapshot. If BHG cannot verify the session, store, or exact revision, it displays no saved records and uses no fallback.</span></div>}
        </section>
      </div>

      <section className="life-pulse-results" aria-label="Current event search results">
        <div className="life-pulse-results-heading"><div><span className="life-pulse-label">SOURCE-LINKED RESULTS</span><h3>Your current-events view</h3></div>{result && <span>{result.articles.length} stories</span>}</div>
        <section className="life-pulse-alert-card" aria-labelledby="life-pulse-events-title">
          <div className="life-pulse-results-heading"><div><span className="life-pulse-label">LOCAL EVENTS & POP CULTURE</span><h3 id="life-pulse-events-title">Events around your interests</h3></div>{eventsResult && <span>{eventsResult.events.length} matches</span>}</div>
          <p className="life-pulse-source-note">This optional Ticketmaster read searches event listings for the city and date window you enter. Before you start it, review the exact location and dates below. Only those fields go upstream; BHG matches any selected interest against event and artist names here. No life notes are sent, and BHG does not check ticket prices, availability, or buy tickets.</p>
          <div className="life-pulse-alert-controls life-pulse-events-controls">
            <label><span>City</span><input aria-label="City for local event listings" value={eventsCity} onChange={(event) => { setEventsCity(event.currentTarget.value); setEventsResult(null); setEventsError(""); }} disabled={eventsBusy} maxLength={80} placeholder="Enter a city" /></label>
            <label><span>Country code</span><input aria-label="Country code for local event listings" value={eventsCountryCode} onChange={(event) => { setEventsCountryCode(event.currentTarget.value.toUpperCase()); setEventsResult(null); setEventsError(""); }} disabled={eventsBusy} maxLength={2} placeholder="US" /></label>
            <label><span>From (UTC)</span><input aria-label="Local events start date UTC" type="date" value={eventsStartDate} onChange={(event) => { setEventsStartDate(event.currentTarget.value); setEventsResult(null); setEventsError(""); }} disabled={eventsBusy} /></label>
            <label><span>Through (UTC)</span><input aria-label="Local events end date UTC" type="date" value={eventsEndDate} onChange={(event) => { setEventsEndDate(event.currentTarget.value); setEventsResult(null); setEventsError(""); }} disabled={eventsBusy} /></label>
            <button type="button" className="life-pulse-button secondary" onClick={() => void searchLocalEvents()} disabled={eventsBusy || liveEventTopics.length === 0 || !eventsCity.trim() || !eventsCountryCode.trim() || !eventsStartDate || !eventsEndDate}>{eventsBusy ? "Checking local events…" : "Check local events"}</button>
          </div>
          <p className="life-pulse-calendar-note">Outbound preview · city: {eventsCity.trim().replaceAll(/\s+/gu, " ") || "not selected"} · country: {eventsCountryCode.trim().toUpperCase() || "not selected"} · UTC dates: {eventsStartDate || "not selected"} through {eventsEndDate || "not selected"}. Selected interests ({liveEventTopics.map((topic) => topic.term).join(" · ") || "none"}) stay on this device.</p>
          <p className="life-pulse-alert-limit">A server-side Ticketmaster API key is required. This is a synthetic-only integration candidate; live source terms and display scope are not qualified.</p>
          {eventsError && <p className="life-pulse-message error" role="alert">{eventsError}</p>}
          {eventsResult && <>
            <p className="life-pulse-alert-meta" role="status">Ticketmaster Discovery API · {eventsResult.city}, {eventsResult.countryCode} · {eventsResult.startDate} through {eventsResult.endDate} UTC · matched {eventsResult.events.length} of {eventsResult.scannedCount} returned events · retrieved {new Date(eventsResult.retrievedAt).toLocaleString()}</p>
            {eventsResult.truncated && <p className="life-pulse-message">The provider has additional event records beyond this bounded page, so matching events may be missing.</p>}
            <p className="life-pulse-calendar-note">Interests matched locally: {eventsTopics.map((topic) => topic.term).join(" · ")}</p>
            {eventsResult.events.length === 0
              ? <p className="life-pulse-alert-empty">No returned events matched these interests. This does not mean there are no related events in the area.</p>
              : <div className="life-pulse-alert-list">{eventsResult.events.map((event) => <article className="life-pulse-alert" key={event.id}>
                <div className="life-pulse-alert-heading"><strong>{event.name}</strong><span>{event.localDate}{event.localTime ? ` · ${event.localTime}${event.timezone ? ` ${event.timezone}` : ""}` : ""}</span></div>
                {(event.venue || event.city) && <small>{[event.venue, event.city || eventsResult.city].filter(Boolean).join(" · ")}</small>}
                {event.attractions.length > 0 && <small>Artists / attractions · {event.attractions.join(" · ")}</small>}
                <div className="life-pulse-reasons">{event.matchedTerms.map((term) => <span className="life-pulse-chip" key={term}>Interest · {term}</span>)}</div>
                <a href={event.url} target="_blank" rel="noopener noreferrer">Open Ticketmaster event listing ↗</a>
              </article>)}</div>}
            <p className="life-pulse-alert-meta">Source: <a href={eventsResult.attributionUrl} target="_blank" rel="noopener noreferrer">Ticketmaster Discovery API ↗</a>. Event data is third-party source text and has not been independently checked.</p>
          </>}
        </section>
        <section className="life-pulse-alert-card" aria-labelledby="life-pulse-releases-title">
          <div className="life-pulse-results-heading"><div><span className="life-pulse-label">MOVIE & TV RELEASES</span><h3 id="life-pulse-releases-title">What’s coming to screen?</h3></div>{releasesResult && <span>{releasesResult.releases.length} matches</span>}</div>
          <p className="life-pulse-source-note">This optional TMDB read checks one movie or TV release page for the region and dates you enter. Only that scope goes upstream; all selected interest phrases are matched against returned titles on this device. No life context or interest phrase is sent.</p>
          <div className="life-pulse-alert-controls life-pulse-events-controls">
            <label><span>Release type</span><select aria-label="TMDB release media type" value={releaseMediaType} onChange={(event) => { setReleaseMediaType(event.currentTarget.value as "movie" | "tv"); setReleasesResult(null); setReleasesError(""); }} disabled={releasesBusy}>
              <option value="movie">Movies</option><option value="tv">TV series premieres</option>
            </select></label>
            <label><span>Country / region code</span><input aria-label="TMDB release region code" value={releaseRegion} onChange={(event) => { setReleaseRegion(event.currentTarget.value.toUpperCase()); setReleasesResult(null); setReleasesError(""); }} disabled={releasesBusy} maxLength={2} placeholder="US" /></label>
            <label><span>From</span><input aria-label="TMDB release start date" type="date" value={releaseStartDate} onChange={(event) => { setReleaseStartDate(event.currentTarget.value); setReleasesResult(null); setReleasesError(""); }} disabled={releasesBusy} /></label>
            <label><span>Through</span><input aria-label="TMDB release end date" type="date" value={releaseEndDate} onChange={(event) => { setReleaseEndDate(event.currentTarget.value); setReleasesResult(null); setReleasesError(""); }} disabled={releasesBusy} /></label>
            <button type="button" className="life-pulse-button secondary" onClick={() => void searchEntertainmentReleases()} disabled={releasesBusy || liveReleaseTopics.length === 0 || !releaseRegion.trim() || !releaseStartDate || !releaseEndDate}>{releasesBusy ? "Checking releases…" : "Check movie and TV releases"}</button>
          </div>
          <p className="life-pulse-calendar-note">Outbound preview · type: {releaseMediaType === "movie" ? "movies" : "TV"} · region: {releaseRegion.trim().toUpperCase() || "not selected"} · release-date window: {releaseStartDate || "not selected"} through {releaseEndDate || "not selected"}. Your interests ({liveReleaseTopics.map((topic) => topic.term).join(" · ") || "none"}) stay on this device.</p>
          <p className="life-pulse-alert-limit">A server-side TMDB API read-access token is required. This is a synthetic-only candidate; terms and commercial use are unqualified. TMDB requires logo and attribution in an About or Credits area before live use.</p>
          {releasesError && <p className="life-pulse-message error" role="alert">{releasesError}</p>}
          {releasesResult && <>
            <p className="life-pulse-alert-meta" role="status">TMDB · {releasesResult.mediaType === "movie" ? "movies" : "TV"} in {releasesResult.region} · {releasesResult.startDate} through {releasesResult.endDate} · matched {releasesResult.releases.length} of {releasesResult.scannedCount} returned titles · retrieved {new Date(releasesResult.retrievedAt).toLocaleString()}</p>
            {releasesResult.truncated && <p className="life-pulse-message">TMDB has additional results beyond the first page; matching titles may be missing.</p>}
            <p className="life-pulse-calendar-note">Interests matched locally: {releasesTopics.map((topic) => topic.term).join(" · ")}</p>
            {releasesResult.releases.length === 0
              ? <p className="life-pulse-alert-empty">No titles on the returned page matched these interests. This does not mean there are no related releases in this region.</p>
              : <div className="life-pulse-alert-list">{releasesResult.releases.map((release) => <article className="life-pulse-alert" key={`${release.mediaType}:${release.id}`}>
                <div className="life-pulse-alert-heading"><strong>{release.title}</strong><span>{release.releaseDate}</span></div>
                <div className="life-pulse-reasons">{release.matchedTerms.map((term) => <span className="life-pulse-chip" key={term}>Interest · {term}</span>)}</div>
                <a href={release.url} target="_blank" rel="noopener noreferrer">Open TMDB title ↗</a>
              </article>)}</div>}
            <p className="life-pulse-alert-meta">Source: <a href={releasesResult.attributionUrl} target="_blank" rel="noopener noreferrer">TMDB API ↗</a>. TMDB data is source data; BHG has not independently checked release dates or regional availability.</p>
          </>}
        </section>
        <section className="life-pulse-alert-card" aria-labelledby="life-pulse-sports-title">
          <div className="life-pulse-results-heading"><div><span className="life-pulse-label">SPORTS SCHEDULES</span><h3 id="life-pulse-sports-title">Games and events</h3></div>{sportsResult && <span>{sportsResult.events.length} matches</span>}</div>
          <p className="life-pulse-source-note">Request one competition schedule or score report by UTC date. Schedule entries contain no scores; use the separate results action for score data. Your selected Sports interests are matched inside BHG; only the provider sport slug, competition slug, and date go to SportsDataIO. Score coverage varies by sport and competition. Each request is owner-started; live score refresh is manual. A server key and approved commercial license/display scope are required for live use.</p>
          <div className="life-pulse-alert-controls life-pulse-sports-controls">
            <label><span>Sport slug</span><input aria-label="Sports provider sport slug" value={sportsSportSlug} onChange={(event) => { setSportsSportSlug(event.currentTarget.value); setSportsResult(null); setSportsResultsResult(null); setSportsError(""); setSportsResultsError(""); }} disabled={sportsBusy || sportsResultsBusy} maxLength={40} placeholder="e.g. basketball" /></label>
            <label><span>Competition slug</span><input aria-label="Sports provider competition slug" value={sportsCompetitionSlug} onChange={(event) => { setSportsCompetitionSlug(event.currentTarget.value); setSportsResult(null); setSportsResultsResult(null); setSportsError(""); setSportsResultsError(""); }} disabled={sportsBusy || sportsResultsBusy} maxLength={40} placeholder="e.g. usa-1" /></label>
            <label><span>Date (UTC)</span><input aria-label="Sports schedule UTC date" type="date" value={sportsDate} onChange={(event) => { setSportsDate(event.currentTarget.value); setSportsResult(null); setSportsResultsResult(null); setSportsError(""); setSportsResultsError(""); }} disabled={sportsBusy || sportsResultsBusy} /></label>
            <button type="button" className="life-pulse-button secondary" onClick={() => void searchSportsSchedule()} disabled={sportsBusy || sportsResultsBusy || liveSportsTopics.length === 0 || !sportsSportSlug.trim() || !sportsCompetitionSlug.trim() || !sportsDate}>{sportsBusy ? "Checking schedule…" : "Check sports schedule"}</button>
          </div>
          <div className="life-pulse-alert-controls life-pulse-sports-controls">
            <label><span>Score view</span><select aria-label="Sports score view" value={sportsResultsMode} onChange={(event) => { setSportsResultsMode(event.currentTarget.value as "final" | "live"); setSportsResultsResult(null); setSportsResultsError(""); }} disabled={sportsBusy || sportsResultsBusy}><option value="final">Final scores</option><option value="live">Live and final scores</option></select></label>
            <button type="button" className="life-pulse-button secondary" onClick={() => void searchSportsResults()} disabled={sportsBusy || sportsResultsBusy || liveSportsTopics.length === 0 || !sportsSportSlug.trim() || !sportsCompetitionSlug.trim() || !sportsDate}>{sportsResultsBusy ? "Checking scores…" : "Check scores and results"}</button>
          </div>
          {liveSportsTopics.length === 0 && <p className="life-pulse-calendar-note">Add a Sports interest such as a team or athlete; the schedule is filtered against those phrases on this device.</p>}
          <p className="life-pulse-alert-limit">Sport and competition examples: basketball / usa-1. See the <a href="https://sportsdata.io/developers/api-documentation/global" target="_blank" rel="noopener noreferrer">SportsDataIO Global API catalog ↗</a> for supported slugs and exact coverage. Score results are currently documented for soccer, basketball, baseball, American football, ice hockey, and tennis. The commercial agreement and this product's display rights are not qualified by synthetic tests.</p>
          {sportsError && <p className="life-pulse-message error" role="alert">{sportsError}</p>}
          {sportsResult && <>
            <p className="life-pulse-alert-meta" role="status">SportsDataIO Global schedule · {sportsResult.sport} / {sportsResult.competition} · {sportsResult.date} UTC · matched {sportsResult.events.length} of {sportsResult.scannedCount} returned events · retrieved {new Date(sportsResult.retrievedAt).toLocaleString()}</p>
            {sportsResult.truncated && <p className="life-pulse-message">The provider response exceeded this view's 100-event limit; this result is incomplete.</p>}
            <p className="life-pulse-calendar-note">Local Sports interests used: {sportsTopics.map((topic) => topic.term).join(" · ")}</p>
            {sportsResult.events.length === 0
              ? <p className="life-pulse-alert-empty">No schedule entries matched these interest phrases for that competition and UTC date. This does not mean no related event exists.</p>
              : <div className="life-pulse-alert-list">{sportsResult.events.map((event) => <article className="life-pulse-alert" key={event.eventId}>
                <div className="life-pulse-alert-heading"><strong>{event.name}</strong><span>{event.statusLabel || event.status || "Scheduled"}</span></div>
                <small>{new Date(event.startDate).toLocaleString()}{event.venue ? ` · ${event.venue}` : ""}</small>
                {event.participants.length > 0 && <small>Participants · {event.participants.map((participant) => participant.name).join(" · ")}</small>}
                <div className="life-pulse-reasons">{event.matchedTerms.map((term) => <span className="life-pulse-chip" key={term}>Sports interest · {term}</span>)}</div>
              </article>)}</div>}
            <p className="life-pulse-alert-meta">Source: <a href={sportsResult.attributionUrl} target="_blank" rel="noopener noreferrer">SportsDataIO Global API ↗</a>. Match and schedule metadata are source data; BHG has not validated live coverage.</p>
          </>}
          {sportsResultsError && <p className="life-pulse-message error" role="alert">{sportsResultsError}</p>}
          {sportsResultsResult && <>
            <p className="life-pulse-alert-meta" role="status">SportsDataIO {sportsResultsResult.mode === "live" ? "live and final" : "final-only"} results · {sportsResultsResult.sport} / {sportsResultsResult.competition} · {sportsResultsResult.date} UTC · matched {sportsResultsResult.events.length} of {sportsResultsResult.scannedCount} returned events · retrieved {new Date(sportsResultsResult.retrievedAt).toLocaleString()}</p>
            {sportsResultsResult.truncated && <p className="life-pulse-message">The provider response exceeded this view's 100-event limit; these results are incomplete.</p>}
            <p className="life-pulse-calendar-note">Local Sports interests used: {sportsTopics.map((topic) => topic.term).join(" · ")}. Live scores update only when you request another read.</p>
            {sportsResultsResult.events.length === 0
              ? <p className="life-pulse-alert-empty">No scored event matched these interest phrases for that competition and UTC date. Coverage varies, and this does not mean no related game exists.</p>
              : <div className="life-pulse-alert-list">{sportsResultsResult.events.map((event) => <article className="life-pulse-alert" key={event.eventId}>
                <div className="life-pulse-alert-heading"><strong>{event.name}</strong><span>{event.statusLabel || event.status || (sportsResultsResult.mode === "final" ? "Final results" : "Live or final")}</span></div>
                <small>{new Date(event.startDate).toLocaleString()}</small>
                <div className="life-pulse-alert-scoreboard">{event.participants.map((participant) => <div key={participant.name}><strong>{participant.name}</strong><span>{participant.score !== undefined ? `${participant.scoreLabel || "Score"} ${participant.score}` : participant.gameScore}</span>
                  {participant.periods.length > 0 && <small>{participant.periods.map((period) => `${period.name || period.type || `#${period.order}`}: ${period.score ?? "—"}${period.tiebreakScore !== undefined ? ` (${period.tiebreakScore})` : ""}`).join(" · ")}</small>}
                </div>)}</div>
                <div className="life-pulse-reasons">{event.matchedTerms.map((term) => <span className="life-pulse-chip" key={term}>Sports interest · {term}</span>)}</div>
              </article>)}</div>}
            <p className="life-pulse-alert-meta">Source: <a href={sportsResultsResult.attributionUrl} target="_blank" rel="noopener noreferrer">SportsDataIO Global API ↗</a>. Scores and statuses are provider data and may be incomplete or corrected later.</p>
          </>}
        </section>
        <section className="life-pulse-alert-card" aria-labelledby="life-pulse-legislation-title">
          <div className="life-pulse-results-heading"><div><span className="life-pulse-label">CIVIC CURRENT EVENTS</span><h3 id="life-pulse-legislation-title">Federal bill actions</h3></div>{legislationResult && <span>{legislationResult.items.length} matches</span>}</div>
          <p className="life-pulse-source-note">When you choose this button, BHG requests a fixed page of up to 250 recent federal bills and resolutions from Congress.gov, then matches your selected Politics interests against bill titles and latest-action text on this device. It sends no interest terms or life context to Congress.gov. This is not an election-results feed or complete legislation search.</p>
          <button type="button" className="life-pulse-button secondary" onClick={() => void searchFederalLegislation()} disabled={legislationBusy || livePoliticsTopics.length === 0}>
            {legislationBusy ? "Checking federal bills…" : "Check federal bill actions"}
          </button>
          {livePoliticsTopics.length === 0 && <p className="life-pulse-calendar-note">Add a Politics and public issues interest to enable this check.</p>}
          {legislationError && <p className="life-pulse-message error" role="alert">{legislationError}</p>}
          {legislationResult && <>
            <p className="life-pulse-alert-meta" role="status">Congress.gov API v3 · matched against {legislationResult.scannedCount} bills · retrieved {new Date(legislationResult.retrievedAt).toLocaleString()}</p>
            {legislationResult.truncated && <p className="life-pulse-message">Congress.gov reported more matching-page records than this bounded read scanned. Open Congress.gov for broader or older searches.</p>}
            <p className="life-pulse-calendar-note">Local interests used: {legislationTopics.map((topic) => topic.term).join(" · ")}</p>
            {legislationResult.items.length === 0
              ? <p className="life-pulse-alert-empty">No titles or latest actions matched these interests in the scanned page. This does not mean no related legislation exists.</p>
              : <div className="life-pulse-alert-list">{legislationResult.items.map((item) => <article className="life-pulse-alert" key={item.url}>
                <div className="life-pulse-alert-heading"><strong>{item.billType} {item.billNumber}</strong><span>{item.latestActionDate ?? `Congress ${item.congress}`}</span></div>
                <p>{item.title}</p>
                {item.latestAction && <small>Latest action · {item.latestAction}</small>}
                <div className="life-pulse-reasons">{item.matchedTerms.map((term) => <span className="life-pulse-chip" key={term}>Politics interest · {term}</span>)}</div>
                <a href={item.url} target="_blank" rel="noopener noreferrer">Open the official Congress.gov bill record ↗</a>
              </article>)}</div>}
            <p className="life-pulse-alert-meta">Source: <a href="https://api.congress.gov/" target="_blank" rel="noopener noreferrer">Congress.gov API ↗</a>. Latest-action text is source data and has not been independently analyzed or checked for completeness.</p>
          </>}
        </section>
        <section className="life-pulse-alert-card" aria-labelledby="life-pulse-alerts-title">
          <div className="life-pulse-results-heading"><div><span className="life-pulse-label">LOCAL PUBLIC SAFETY</span><h3 id="life-pulse-alerts-title">Active weather alerts</h3></div>{nwsAlerts && <span>{nwsAlerts.alerts.length} alerts</span>}</div>
          <p className="life-pulse-source-note">Check the official National Weather Service alert feed for a state you choose. BHG sends only that state or territory code when you press the button; it does not read device location or send your interests or life context.</p>
          <div className="life-pulse-alert-controls">
            <label><span>State or territory</span><select aria-label="State or territory for NWS alerts" value={nwsAlertArea} onChange={(event) => { setNwsAlertArea(event.currentTarget.value); setNwsAlerts(null); setNwsAlertsError(""); }} disabled={nwsAlertsBusy}>
              <option value="">Choose an area</option>
              {LIFE_PULSE_NWS_ALERT_AREAS.map((area) => <option key={area.code} value={area.code}>{area.label} ({area.code})</option>)}
            </select></label>
            <button type="button" className="life-pulse-button secondary" onClick={() => void searchNWSAlerts()} disabled={nwsAlertsBusy || !nwsAlertArea}>{nwsAlertsBusy ? "Checking NWS…" : "Check active alerts"}</button>
          </div>
          <p className="life-pulse-alert-limit">This is an owner-started information lookup. It does not send push notifications and is not a substitute for official emergency channels.</p>
          {nwsAlertsError && <p className="life-pulse-message error" role="alert">{nwsAlertsError}</p>}
          {nwsAlerts && <>
            <p className="life-pulse-alert-meta" role="status">National Weather Service · {nwsAlerts.area} · retrieved {new Date(nwsAlerts.retrievedAt).toLocaleString()}</p>
            {nwsAlerts.truncated && <p className="life-pulse-message">Showing the first 50 active alerts returned for this area. Open the official NWS feed for the complete result.</p>}
            {nwsAlerts.alerts.length === 0
              ? <p className="life-pulse-alert-empty">No active alerts were returned for this area at retrieval time. Check the National Weather Service directly for the latest status.</p>
              : <div className="life-pulse-alert-list">{nwsAlerts.alerts.map((alert) => <article className="life-pulse-alert" key={alert.sourceUrl}>
                <div className="life-pulse-alert-heading"><strong>{alert.event}</strong><span>{alert.severity} · {alert.urgency}</span></div>
                {alert.headline && <p>{alert.headline}</p>}
                <small>{alert.area} · sent {new Date(alert.sentAt).toLocaleString()}{alert.expiresAt ? ` · expires ${new Date(alert.expiresAt).toLocaleString()}` : ""}</small>
                <a href={alert.sourceUrl} target="_blank" rel="noopener noreferrer">Open official NWS alert ↗</a>
              </article>)}</div>}
            <p className="life-pulse-alert-meta">Source: <a href="https://www.weather.gov/documentation/services-web-alerts" target="_blank" rel="noopener noreferrer">NWS Alerts API ↗</a></p>
          </>}
        </section>
        {error && <p className="life-pulse-message error" role="alert">{error}</p>}
        {notice && <p className="life-pulse-message" role="status">{notice}</p>}
        {!result && !busy && !error && <div className="life-pulse-empty large"><strong>Your feed starts with your choices.</strong><span>Select interests, add optional local context, review the outbound query, then start a search.</span></div>}
        {busy && <div className="life-pulse-empty large" role="status"><strong>Searching the public index.</strong><span>Only your selected interests were sent. Your life context remains in this page.</span></div>}
        {result && <>
          <div className="life-pulse-source-meta"><span>{result.provider} · last 24 hours</span><span>Retrieved {new Date(result.retrievedAt).toLocaleString()}</span><a href={result.attributionUrl} target="_blank" rel="noopener noreferrer">About GDELT ↗</a></div>
          <p className="life-pulse-source-note">Search index coverage is not the whole news landscape. BHG does not verify article claims, rank editorial quality, or write to a provider. Open the publisher's page for full context.</p>
          <div className="life-pulse-article-list">
            {rankedArticles.map((article) => <article className="life-pulse-article" key={article.url}>
              <div className="life-pulse-article-meta"><span>{article.domain}</span>{article.seenAt && <time dateTime={article.seenAt}>Indexed {new Date(article.seenAt).toLocaleString()}</time>}</div>
              <h4><a href={article.url} target="_blank" rel="noopener noreferrer">{article.title} <span aria-hidden="true">↗</span></a></h4>
              <div className="life-pulse-reasons">
                {article.topicMatches.map((topic) => <span className="life-pulse-chip" key={`${topic.category}:${topic.term}`}>Follows · {topic.term}</span>)}
                {article.contextMatches.map((match) => {
                  const digest = lifePulseContextMatchDigest(match.source);
                  return <span className="life-pulse-chip context" key={`${match.domain}:${match.source?.itemID ?? "manual"}:${match.label ?? ""}`} title={digest ? `Source SHA-256 ${digest}` : undefined}>{lifePulseContextMatchLabel(match)}</span>;
                })}
                {article.topicMatches.length === 0 && article.contextMatches.length === 0 && <span className="life-pulse-no-match">No exact interest or life-context text match</span>}
              </div>
            </article>)}
            {rankedArticles.length === 0 && <div className="life-pulse-empty large"><strong>No stories matched this query.</strong><span>Try a broader interest phrase or refresh later.</span></div>}
          </div>
          <p className="life-pulse-method-note">“Why this matters” is a literal title-to-interest/context match on your device. It is not a claim about importance, credibility, or likely impact on your plans.</p>
        </>}
      </section>
    </div>
  </section>;
}
