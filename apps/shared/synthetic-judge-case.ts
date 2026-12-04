export const SYNTHETIC_JUDGE_CASE_ID = "northstar-workshop-001" as const;
export const SYNTHETIC_JUDGE_CASE_QUERY = "case_id" as const;
export const SYNTHETIC_JUDGE_CASE_STORAGE_KEY = "bhg.synthetic-judge-case.v1" as const;

export type SyntheticJudgeStep =
  | "intro"
  | "v1"
  | "v1-review"
  | "v1-saved"
  | "v2-review"
  | "impact"
  | "corrected-draft"
  | "approved-corrected-draft"
  | "receipt"
  | "disconnected";

export type SyntheticJudgeCommitmentsState = {
  step: SyntheticJudgeStep;
  connected: boolean;
  importedVersions: Array<"v1" | "v2">;
  proposedRateCents: number;
  dependentApproval: "not-created" | "current" | "stale";
  unrelatedApproval: "current";
  correctedApproval: "not-approved" | "approved";
};

export type SyntheticJudgeContinuityState = {
  entranceVersion: 1 | 2;
  entrance: "North entrance" | "East service entrance" | "South service entrance";
  previousEntrance?: "North entrance";
};

export type SyntheticJudgeCase = {
  schemaVersion: 1;
  caseId: typeof SYNTHETIC_JUDGE_CASE_ID;
  commitments: SyntheticJudgeCommitmentsState;
  continuity: SyntheticJudgeContinuityState;
};

const validSteps = new Set<SyntheticJudgeStep>([
  "intro", "v1", "v1-review", "v1-saved", "v2-review", "impact",
  "corrected-draft", "approved-corrected-draft", "receipt", "disconnected",
]);
const validEntrances = new Set<SyntheticJudgeContinuityState["entrance"]>([
  "North entrance", "East service entrance", "South service entrance",
]);

function hasExactKeys(value: Record<string, unknown>, keys: readonly string[]): boolean {
  const actual = Object.keys(value).sort();
  const expected = [...keys].sort();
  return actual.length === expected.length && actual.every((key, index) => key === expected[index]);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

export function initialSyntheticJudgeCase(): SyntheticJudgeCase {
  return {
    schemaVersion: 1,
    caseId: SYNTHETIC_JUDGE_CASE_ID,
    commitments: {
      step: "intro",
      connected: false,
      importedVersions: [],
      proposedRateCents: 10_000,
      dependentApproval: "not-created",
      unrelatedApproval: "current",
      correctedApproval: "not-approved",
    },
    continuity: { entranceVersion: 1, entrance: "North entrance" },
  };
}

export function validateSyntheticJudgeCase(value: unknown): SyntheticJudgeCase {
  if (!isRecord(value) || !hasExactKeys(value, ["schemaVersion", "caseId", "commitments", "continuity"]) ||
      value.schemaVersion !== 1 || value.caseId !== SYNTHETIC_JUDGE_CASE_ID ||
      !isRecord(value.commitments) || !isRecord(value.continuity)) {
    throw new Error("The saved browser-profile judge case does not match its fixed schema.");
  }

  const commitments = value.commitments;
  if (!hasExactKeys(commitments, ["step", "connected", "importedVersions", "proposedRateCents", "dependentApproval", "unrelatedApproval", "correctedApproval"]) ||
      typeof commitments.step !== "string" || !validSteps.has(commitments.step as SyntheticJudgeStep) ||
      typeof commitments.connected !== "boolean" || !Array.isArray(commitments.importedVersions) ||
      !Number.isSafeInteger(commitments.proposedRateCents) || Number(commitments.proposedRateCents) < 1 || Number(commitments.proposedRateCents) > 999_999 ||
      !["not-created", "current", "stale"].includes(String(commitments.dependentApproval)) ||
      commitments.unrelatedApproval !== "current" || !["not-approved", "approved"].includes(String(commitments.correctedApproval))) {
    throw new Error("The saved Commitments state is outside the fixed synthetic judge case.");
  }

  const versions = commitments.importedVersions;
  const validVersions = versions.length === 0 || (versions.length === 1 && versions[0] === "v1") ||
    (versions.length === 2 && versions[0] === "v1" && versions[1] === "v2");
  const fixtureConnectedSteps = new Set(["v1", "v1-review", "v1-saved", "v2-review", "impact", "corrected-draft", "approved-corrected-draft", "receipt"]);
  if (!validVersions ||
      commitments.connected !== fixtureConnectedSteps.has(String(commitments.step)) ||
      (versions.length === 0 && commitments.dependentApproval !== "not-created") ||
      (versions.length === 1 && commitments.dependentApproval !== "current") ||
      (versions.length === 2 && commitments.dependentApproval !== "stale") ||
      (commitments.correctedApproval === "approved" && !["approved-corrected-draft", "receipt"].includes(String(commitments.step)) &&
        !(commitments.step === "disconnected" && commitments.connected === false && versions.length === 2 && commitments.dependentApproval === "stale")) ||
      (commitments.step === "receipt" && commitments.correctedApproval !== "approved")) {
    throw new Error("The saved Commitments history is inconsistent with its synthetic approvals.");
  }

  const continuity = value.continuity;
  if (!hasExactKeys(continuity, continuity.entranceVersion === 1 ? ["entranceVersion", "entrance"] : ["entranceVersion", "entrance", "previousEntrance"]) ||
      (continuity.entranceVersion !== 1 && continuity.entranceVersion !== 2) ||
      typeof continuity.entrance !== "string" || !validEntrances.has(continuity.entrance as SyntheticJudgeContinuityState["entrance"]) ||
      (continuity.entranceVersion === 1 && continuity.entrance !== "North entrance") ||
      (continuity.entranceVersion === 2 && (continuity.previousEntrance !== "North entrance" || continuity.entrance === "North entrance"))) {
    throw new Error("The saved Continuity state is outside the fixed synthetic entrance correction.");
  }

  return {
    schemaVersion: 1,
    caseId: SYNTHETIC_JUDGE_CASE_ID,
    commitments: {
      step: commitments.step as SyntheticJudgeStep,
      connected: commitments.connected,
      importedVersions: versions as Array<"v1" | "v2">,
      proposedRateCents: Number(commitments.proposedRateCents),
      dependentApproval: commitments.dependentApproval as SyntheticJudgeCommitmentsState["dependentApproval"],
      unrelatedApproval: "current",
      correctedApproval: commitments.correctedApproval as SyntheticJudgeCommitmentsState["correctedApproval"],
    },
    continuity: continuity.entranceVersion === 1
      ? { entranceVersion: 1, entrance: continuity.entrance as "North entrance" }
      : { entranceVersion: 2, entrance: continuity.entrance as SyntheticJudgeContinuityState["entrance"], previousEntrance: "North entrance" },
  };
}

export function readSyntheticJudgeCase(storage: Pick<Storage, "getItem"> = window.localStorage): SyntheticJudgeCase {
  const raw = storage.getItem(SYNTHETIC_JUDGE_CASE_STORAGE_KEY);
  if (raw === null) return initialSyntheticJudgeCase();
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    throw new Error("The saved browser-profile judge case is unreadable. It was left untouched.");
  }
  return validateSyntheticJudgeCase(parsed);
}

export function writeSyntheticJudgeCase(
  item: SyntheticJudgeCase,
  storage: Pick<Storage, "setItem"> = window.localStorage,
): void {
  const validated = validateSyntheticJudgeCase(item);
  storage.setItem(SYNTHETIC_JUDGE_CASE_STORAGE_KEY, JSON.stringify(validated));
}

export function clearSyntheticJudgeCase(storage: Pick<Storage, "removeItem"> = window.localStorage): void {
  storage.removeItem(SYNTHETIC_JUDGE_CASE_STORAGE_KEY);
}

export function resolveSyntheticJudgeCaseId(search: string): typeof SYNTHETIC_JUDGE_CASE_ID | null {
  const requested = new URLSearchParams(search).get(SYNTHETIC_JUDGE_CASE_QUERY);
  return requested === null || requested === SYNTHETIC_JUDGE_CASE_ID ? SYNTHETIC_JUDGE_CASE_ID : null;
}
