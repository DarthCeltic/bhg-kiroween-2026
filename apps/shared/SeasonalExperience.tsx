import { useEffect, useState } from "react";
import { BrandIdentity } from "./BrandIdentity";
import { SEASONAL_ARTWORK, type SeasonalArtworkId } from "./seasonal-artwork";

export type BHGApp = "commitments" | "continuity";
type EditionId = SeasonalArtworkId;

export type Edition = {
  id: EditionId;
  name: string;
  shortName: string;
  dates: string;
  starts: number;
  ends: number;
  image: string;
  alt: string;
  headline: string;
  message: string;
  accent: string;
  note: string;
};

const editions: Edition[] = [
  {
    id: "halloween",
    name: "Halloween",
    shortName: "Halloween",
    dates: "October 31",
    starts: 1031,
    ends: 1031,
    image: SEASONAL_ARTWORK.halloween,
    alt: "The silver BHG emblem in moonlit fog above bare trees",
    headline: "Keep what matters from disappearing into the dark.",
    message:
      "Your history belongs to you. BHG is being built to help keep the evidence, context, and choices that matter close at hand.",
    accent: "The Halloween edition is active for one night: October 31.",
    note: "A night for the stories worth keeping.",
  },
  {
    id: "veterans",
    name: "Veterans Day",
    shortName: "Veterans",
    dates: "November 1–11",
    starts: 1101,
    ends: 1111,
    image: SEASONAL_ARTWORK.veterans,
    alt: "The silver BHG emblem with a service bolt inside its arch",
    headline: "Honor those who served. Carry their stories with care.",
    message:
      "Five steady lights accompany our gratitude to the people who have served.",
    accent: "The Veterans Day edition begins November 1 and honors November 11.",
    note: "With gratitude to those who served.",
  },
  {
    id: "thanksgiving",
    name: "Thanksgiving",
    shortName: "Thanksgiving",
    dates: "November 12–26",
    starts: 1112,
    ends: 1126,
    image: SEASONAL_ARTWORK.thanksgiving,
    alt: "The silver BHG emblem framed by copper autumn leaves",
    headline: "Make room for gratitude, and for everyone at the table.",
    message:
      "A warm autumn edition for the people, promises, and small moments we are grateful to remember.",
    accent: "The Thanksgiving edition runs through November 26.",
    note: "A little more room for gratitude.",
  },
  {
    id: "christmas",
    name: "Christmas",
    shortName: "Christmas",
    dates: "November 27–December 31",
    starts: 1127,
    ends: 1231,
    image: SEASONAL_ARTWORK.christmas,
    alt: "The silver BHG emblem framed by evergreen branches and berries",
    headline: "Carry a little light into everything that comes next.",
    message:
      "A single winter star above quiet lines offers a pause for light, memory, and home.",
    accent: "The Christmas edition begins November 27 and runs through December 31.",
    note: "A season of light, memory, and home.",
  },
];

const coreEdition: Edition = {
  id: "core",
  name: "BHG",
  shortName: "BHG",
  dates: "Year round",
  starts: 101,
  ends: 1030,
  image: SEASONAL_ARTWORK.core,
  alt: "The classic silver BHG emblem with its brain housing mark",
  headline: "Your context. Your AI. Your call.",
  message:
    "A year-round home for personal context you can inspect, correct, and carry with you.",
  accent: "The BHG core edition is active outside the seasonal dates.",
  note: "Semper Memoria.",
};

const appCopy: Record<
  BHGApp,
  {
    label: string;
    eyebrow: string;
    heading: string;
    description: string;
    principles: Array<{ number: string; title: string; text: string }>;
  }
> = {
  commitments: {
    label: "Commitments",
    eyebrow: "AGREEMENTS · EVIDENCE · HUMAN CHOICE",
    heading: "Keep every decision close to the terms behind it.",
    description:
      "BHG Commitments is being built around source-backed agreements, changes, and carefully reviewed next steps.",
    principles: [
      {
        number: "01",
        title: "Follow the source",
        text: "Keep each important term beside the document and passage that supports it.",
      },
      {
        number: "02",
        title: "Carry changes forward",
        text: "Make an updated commitment visible wherever it affects a later decision.",
      },
      {
        number: "03",
        title: "Keep the choice yours",
        text: "Show the proposed action clearly before a person decides what happens next.",
      },
    ],
  },
  continuity: {
    label: "Continuity",
    eyebrow: "PERSONAL CONTEXT · HISTORY · CHOICE",
    heading: "Carry your own context forward, on your terms.",
    description:
      "BHG Continuity is being built for notes, changing plans, and personal context that stays under the owner's control.",
    principles: [
      {
        number: "01",
        title: "Know what is remembered",
        text: "Keep user-stated facts apart from imported details and system suggestions.",
      },
      {
        number: "02",
        title: "Correct the record",
        text: "Let people update what changed and see where the correction carries forward.",
      },
      {
        number: "03",
        title: "Choose what travels",
        text: "Let the owner decide which details fit a task or a specific share.",
      },
    ],
  },
};

export function getEditionForDate(date: Date): Edition {
  const key = (date.getMonth() + 1) * 100 + date.getDate();
  return editions.find((edition) => key >= edition.starts && key <= edition.ends) ?? coreEdition;
}

function getRequestedEdition(): EditionId | null {
  const value = new URLSearchParams(window.location.search).get("edition");
  return [...editions, coreEdition].find((edition) => edition.id === value)?.id ?? null;
}

function dateKey(date: Date): number {
  return (date.getMonth() + 1) * 100 + date.getDate();
}

export function SeasonalExperience({ app }: { app: BHGApp }) {
  const [today, setToday] = useState(() => new Date());
  const [previewId, setPreviewId] = useState<EditionId | null>(getRequestedEdition);
  const activeEdition = getEditionForDate(today);
  const edition = previewId
    ? [...editions, coreEdition].find((candidate) => candidate.id === previewId) ?? activeEdition
    : activeEdition;
  const copy = appCopy[app];
  const currentKey = dateKey(today);

  useEffect(() => {
    const timer = window.setInterval(() => setToday(new Date()), 30_000);
    return () => window.clearInterval(timer);
  }, []);

  function selectEdition(id: EditionId | null) {
    setPreviewId(id);
    const url = new URL(window.location.href);
    if (id) url.searchParams.set("edition", id);
    else url.searchParams.delete("edition");
    window.history.replaceState({}, "", url);
  }

  return (
    <main className="bhg-page" data-theme={edition.id} data-app={app}>
      <div className="season-glow" aria-hidden="true" />
      <div className="shell">
        <header className="masthead">
          <BrandIdentity className="wordmark" href={app === "commitments" ? "/commitments/" : "/continuity/"} label={app === "commitments" ? "COMMITMENTS" : "CONTINUITY"} />

          <nav className="app-switch" aria-label="BHG applications">
            <a
              className={app === "commitments" ? "app-link selected" : "app-link"}
              aria-current={app === "commitments" ? "page" : undefined}
              href={`/commitments/${window.location.search}`}
            >
              Commitments
            </a>
            <a
              className={app === "continuity" ? "app-link selected" : "app-link"}
              aria-current={app === "continuity" ? "page" : undefined}
              href={`/continuity/${window.location.search}`}
            >
              Continuity
            </a>
          </nav>

          <div className="edition-label">
            <span className="edition-dot" />
            <span>{edition.name} edition</span>
          </div>
        </header>

        <section className="hero" aria-labelledby="hero-title">
          <div className="hero-copy">
            <div className="edition-overline">
              <span>{edition.dates}</span>
              <span className="overline-divider" aria-hidden="true" />
              <span>{copy.label}</span>
            </div>
            <p className="eyebrow">{copy.eyebrow}</p>
            <h1 id="hero-title">{edition.headline}</h1>
            <p className="hero-description">{edition.message}</p>
            <div className="hero-actions">
              <a className="primary-link" href="#the-bhg-promise">
                See the BHG story <span aria-hidden="true">↓</span>
              </a>
              <span className="promise-chip">{edition.note}</span>
            </div>
            <a className="workbench-entry" href="?view=workbench">
              {app === "commitments" ? "Open the local evidence + agent wake workbench" : "Open the local continuity workspace"} <span aria-hidden="true">↗</span>
            </a>
            <p className="preview-notice">
              <span className="notice-mark" aria-hidden="true">✳</span>
              BHG foundation preview · product work is in progress
            </p>
          </div>

          <figure className="artwork-card">
            <img src={edition.image} alt={edition.alt} />
            <figcaption>
              <span>{edition.name}</span>
              <span>NO LIFE LEFT BEHIND</span>
            </figcaption>
            <span className="artwork-corner" aria-hidden="true" />
          </figure>
        </section>

        <section className="edition-section" aria-labelledby="edition-heading">
          <div className="section-intro">
            <div>
              <p className="eyebrow">THE SEASONAL SERIES</p>
              <h2 id="edition-heading">One BHG. Four editions.</h2>
              <p className="section-description">
                Preview the whole sequence now. The live edition changes with the local calendar.
              </p>
            </div>
            {previewId ? (
              <button className="reset-preview" type="button" onClick={() => selectEdition(null)}>
                Use today’s edition <span aria-hidden="true">↗</span>
              </button>
            ) : (
              <span className="live-state">TODAY · {activeEdition.name.toUpperCase()}</span>
            )}
          </div>

          <div className="season-grid" aria-label="Preview seasonal editions">
            {editions.map((candidate, index) => {
              const isSelected = candidate.id === edition.id;
              const isInWindow = currentKey >= candidate.starts && currentKey <= candidate.ends;
              const state = isInWindow ? "LIVE TODAY" : currentKey < candidate.starts ? "UP NEXT" : "ARCHIVE";
              return (
                <button
                  className={isSelected ? "season-card selected" : "season-card"}
                  type="button"
                  key={candidate.id}
                  aria-pressed={isSelected}
                  onClick={() => selectEdition(candidate.id)}
                >
                  <span className="season-card-top">
                    <span className="season-index">0{index + 1}</span>
                    <span className={isInWindow ? "season-status live" : "season-status"}>
                      {previewId === candidate.id && !isInWindow ? "PREVIEW" : state}
                    </span>
                  </span>
                  <span className="season-name">{candidate.name}</span>
                  <span className="season-dates">{candidate.dates}</span>
                  <span className="season-card-bottom">
                    <span>{candidate.shortName === "Veterans" ? "BHG bolt edition" : candidate.note}</span>
                    <span className="season-arrow" aria-hidden="true">↗</span>
                  </span>
                </button>
              );
            })}
          </div>
        </section>

        <section className="promise-section" id="the-bhg-promise" aria-labelledby="promise-heading">
          <div className="promise-heading">
            <p className="eyebrow">WHAT BHG IS BEING BUILT TO DO</p>
            <h2 id="promise-heading">Your context stays yours.</h2>
            <p>{copy.description}</p>
          </div>
          <div className="principle-grid">
            {copy.principles.map((principle) => (
              <article className="principle" key={principle.number}>
                <span className="principle-number">{principle.number}</span>
                <h3>{principle.title}</h3>
                <p>{principle.text}</p>
              </article>
            ))}
          </div>
        </section>

        <footer className="footer">
          <span>BHG · SEMPER MEMORIA</span>
          <span>LOCAL DESIGN PREVIEW · {copy.label.toUpperCase()}</span>
          <span>NO LIFE LEFT BEHIND</span>
        </footer>
      </div>
    </main>
  );
}
