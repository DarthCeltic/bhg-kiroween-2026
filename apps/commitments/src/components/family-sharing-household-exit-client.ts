import type { FamilySharingHouseholdExitClient } from "./FamilySharingHouseholdExitPanel";

const contractVersion = "bhg.family-sharing.household-exit.v1";
const endpoint = "/api/v1/family-sharing/v1/household-exit";

type RecordValue = Record<string, unknown>;

function record(value: unknown): RecordValue | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? value as RecordValue
    : null;
}

function exactEnvelope(value: unknown, field: "impact" | "receipt"): RecordValue {
  const candidate = record(value);
  const keys = ["contract_version", field];
  if (!candidate || Object.keys(candidate).length !== keys.length || !keys.every((key) => Object.hasOwn(candidate, key)) ||
    candidate.contract_version !== contractVersion) {
    throw new Error("Household exit returned an unrecognized response; refresh the owner session before continuing.");
  }
  return candidate;
}

async function readJSON(fetcher: typeof fetch, path: string, init: RequestInit): Promise<unknown> {
  const response = await fetcher(path, init);
  if (!response.ok) throw new Error(`Household exit is unavailable (HTTP ${response.status}); no local or session fallback was used.`);
  return response.json();
}

export function createFamilySharingHouseholdExitClient(fetcher: typeof fetch = fetch): FamilySharingHouseholdExitClient {
  const headers = { Accept: "application/json" };
  return {
    async readImpact() {
      const payload = await readJSON(fetcher, `${endpoint}/impact`, {
        method: "GET", credentials: "same-origin", cache: "no-store", headers,
      });
      return exactEnvelope(payload, "impact").impact;
    },
    async readReceipt() {
      const payload = await readJSON(fetcher, `${endpoint}/receipt`, {
        method: "GET", credentials: "same-origin", cache: "no-store", headers,
      });
      const receipt = exactEnvelope(payload, "receipt").receipt;
      if (receipt !== null) return receipt;
      return null;
    },
    async exit(request) {
      if (request.confirmed !== true || !Number.isSafeInteger(request.reviewed_revision) || request.reviewed_revision < 1) {
        throw new Error("Confirm the exact current household-exit revision before sending the request.");
      }
      const payload = await readJSON(fetcher, endpoint, {
        method: "POST", credentials: "same-origin", cache: "no-store",
        headers: { ...headers, "Content-Type": "application/json" },
        body: JSON.stringify({
          contract_version: contractVersion,
          reviewed_revision: request.reviewed_revision,
          confirm_exact_exit: true,
        }),
      });
      const receipt = exactEnvelope(payload, "receipt").receipt;
      if (!receipt || typeof receipt !== "object") throw new Error("Household exit returned no receipt; status is UNKNOWN and was not retried.");
      return receipt;
    },
  };
}

export const familySharingHouseholdExitClient = createFamilySharingHouseholdExitClient();
