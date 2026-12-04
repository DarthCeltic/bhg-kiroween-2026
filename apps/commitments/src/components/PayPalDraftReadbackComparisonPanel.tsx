import "./paypal-invoice-read.css";

// This component compares a supplied synthetic observation. It has no provider
// transport, credential, create, retry, send, or payment-recording capability.
export type PayPalDraftReadbackReview = {
  operation_id: string;
  account_reference: string;
  payload_sha256: string;
  expected_provider_id: string;
  payload: unknown;
};

export type PayPalDraftReadbackObservation = {
  operation_id: string;
  account_reference: string;
  requested_provider_id: string;
  result_count: number;
  invoice: unknown;
  // A future execution projection must derive this from strict raw JSON decoding.
  duplicate_fields_detected: false;
  read_only: true;
  provider_state_change_attempted: false;
  synthetic_fake: true;
};

export type PayPalDraftReadbackCheck = { field: string; matched: boolean };
export type PayPalDraftReadbackReceipt = {
  operation_id: string;
  payload_sha256: string;
  status: "matched_draft" | "review_required";
  checks: PayPalDraftReadbackCheck[];
  read_only: true;
  provider_state_change_attempted: false;
  durable: false;
};

const currencyExponent: Record<string, number> = {
  AUD: 2, BRL: 2, CAD: 2, CNY: 2, CZK: 2, DKK: 2, EUR: 2, HKD: 2,
  HUF: 0, ILS: 2, JPY: 0, MYR: 2, MXN: 2, TWD: 0, NZD: 2, NOK: 2,
  PHP: 2, PLN: 2, GBP: 2, SGD: 2, SEK: 2, CHF: 2, THB: 2, USD: 2,
};

function record(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value) ? value as Record<string, unknown> : null;
}

function field(value: unknown, ...path: Array<string | number>): unknown {
  let current: unknown = value;
  for (const part of path) {
    if (typeof part === "number") {
      if (!Array.isArray(current) || part >= current.length) return undefined;
      current = current[part];
    } else {
      const object = record(current);
      if (!object || !Object.hasOwn(object, part)) return undefined;
      current = object[part];
    }
  }
  return current;
}

function exactString(expected: unknown, actual: unknown): boolean {
  return typeof expected === "string" && typeof actual === "string" && expected === actual;
}

function minorUnits(value: unknown, exponent: number | undefined): bigint | null {
  if (typeof value !== "string" || exponent === undefined || !/^\d+(?:\.\d+)?$/.test(value)) return null;
  const [whole, fraction = ""] = value.split(".");
  if (fraction.length > exponent && /[1-9]/.test(fraction.slice(exponent))) return null;
  try {
    const units = BigInt(whole) * 10n ** BigInt(exponent) + BigInt((fraction.slice(0, exponent) || "0").padEnd(exponent, "0"));
    return units <= 9223372036854775807n ? units : null;
  } catch {
    return null;
  }
}

function expectedTotal(payload: unknown, exponent: number | undefined): bigint | null {
  const items = field(payload, "items");
  if (!Array.isArray(items) || items.length < 1 || items.length > 100) return null;
  let total = 0n;
  for (const item of items) {
    const quantity = field(item, "quantity");
    const unit = minorUnits(field(item, "unit_amount", "value"), exponent);
    if (typeof quantity !== "string" || !/^[1-9]\d{0,4}$/.test(quantity) || unit === null) return null;
    total += BigInt(quantity) * unit;
    if (total > 9223372036854775807n) return null;
  }
  return total;
}

export function comparePayPalDraftReadback(
  review: PayPalDraftReadbackReview,
  observation: PayPalDraftReadbackObservation,
): PayPalDraftReadbackReceipt {
  const checks: PayPalDraftReadbackCheck[] = [];
  const check = (name: string, matched: boolean) => { checks.push({ field: name, matched }); };
  const payload = record(review?.payload);
  const invoice = record(observation?.invoice);
  const reviewIdentityValid = /^op_[a-f0-9]{32}$/.test(review?.operation_id ?? "") &&
    /^acct-[a-f0-9]{16}$/.test(review?.account_reference ?? "") &&
    /^[a-f0-9]{64}$/.test(review?.payload_sha256 ?? "") &&
    /^[A-Za-z0-9_-]{1,128}$/.test(review?.expected_provider_id ?? "") && payload !== null;
  check("review identity", reviewIdentityValid);
  check("operation and account binding", reviewIdentityValid && observation?.operation_id === review.operation_id &&
    observation?.account_reference === review.account_reference &&
    observation?.requested_provider_id === review.expected_provider_id);
  check("read-only synthetic observation", observation?.read_only === true &&
    observation?.provider_state_change_attempted === false && observation?.synthetic_fake === true);
  check("no duplicate provider fields", observation?.duplicate_fields_detected === false);
  check("one exact invoice result", observation?.result_count === 1 && invoice !== null);
  check("provider invoice ID", exactString(review?.expected_provider_id, field(invoice, "id")));
  check("DRAFT status", field(invoice, "status") === "DRAFT");

  const scalarFields: Array<[string, Array<string | number>]> = [
    ["invoice number", ["detail", "invoice_number"]],
    ["invoice date", ["detail", "invoice_date"]],
    ["currency", ["detail", "currency_code"]],
    ["memo", ["detail", "memo"]],
    ["payment term", ["detail", "payment_term", "term_type"]],
    ["merchant email", ["invoicer", "email_address"]],
    ["merchant business", ["invoicer", "business_name"]],
    ["merchant given name", ["invoicer", "name", "given_name"]],
    ["merchant surname", ["invoicer", "name", "surname"]],
    ["recipient email", ["primary_recipients", 0, "billing_info", "email_address"]],
    ["recipient given name", ["primary_recipients", 0, "billing_info", "name", "given_name"]],
    ["recipient surname", ["primary_recipients", 0, "billing_info", "name", "surname"]],
  ];
  for (const [name, path] of scalarFields) check(name, exactString(field(payload, ...path), field(invoice, ...path)));

  const expectedRecipients = field(payload, "primary_recipients");
  const actualRecipients = field(invoice, "primary_recipients");
  check("one recipient", Array.isArray(expectedRecipients) && expectedRecipients.length === 1 &&
    Array.isArray(actualRecipients) && actualRecipients.length === 1);
  const expectedItems = field(payload, "items");
  const actualItems = field(invoice, "items");
  const itemCountMatches = Array.isArray(expectedItems) && expectedItems.length > 0 && expectedItems.length <= 100 &&
    Array.isArray(actualItems) && actualItems.length === expectedItems.length;
  check("line count", itemCountMatches);
  const exponent = currencyExponent[String(field(payload, "detail", "currency_code"))];
  if (Array.isArray(expectedItems)) {
    for (let index = 0; index < Math.min(expectedItems.length, 100); index++) {
      const expected = expectedItems[index];
      const actual = Array.isArray(actualItems) ? actualItems[index] : undefined;
      for (const name of ["name", "description", "quantity", "unit_of_measure"]) {
        check(`line ${index + 1} ${name.replaceAll("_", " ")}`, exactString(field(expected, name), field(actual, name)));
      }
      check(`line ${index + 1} currency`, exactString(field(expected, "unit_amount", "currency_code"),
        field(actual, "unit_amount", "currency_code")) &&
        field(expected, "unit_amount", "currency_code") === field(payload, "detail", "currency_code"));
      const expectedMinor = minorUnits(field(expected, "unit_amount", "value"), exponent);
      check(`line ${index + 1} unit amount`, expectedMinor !== null &&
        minorUnits(field(actual, "unit_amount", "value"), exponent) === expectedMinor);
    }
  }
  const total = expectedTotal(payload, exponent);
  check("total currency", exactString(field(payload, "detail", "currency_code"), field(invoice, "amount", "currency_code")));
  check("total amount", total !== null && minorUnits(field(invoice, "amount", "value"), exponent) === total);

  return {
    operation_id: /^op_[a-f0-9]{32}$/.test(review?.operation_id ?? "") ? review.operation_id : "unavailable",
    payload_sha256: reviewIdentityValid ? review.payload_sha256 : "unavailable",
    status: checks.every((item) => item.matched) ? "matched_draft" : "review_required",
    checks, read_only: true, provider_state_change_attempted: false, durable: false,
  };
}

export default function PayPalDraftReadbackComparisonPanel({ review, observation }: {
  review: PayPalDraftReadbackReview;
  observation: PayPalDraftReadbackObservation;
}) {
  const receipt = comparePayPalDraftReadback(review, observation);
  return <section className="bhg-paypal-invoice-read" aria-label="Synthetic draft readback comparison">
    <h3>{receipt.status === "matched_draft" ? "Synthetic DRAFT readback matched" : "Draft readback requires review"}</h3>
    <p role={receipt.status === "review_required" ? "alert" : "status"}>
      {receipt.status === "matched_draft"
        ? "The supplied fake-provider fields match this reviewed draft. This is not live Sandbox qualification or payment evidence."
        : "A field, identity, duplicate result, or DRAFT state did not match. Keep the operation in owner review; do not retry creation."}
    </p>
    <p>Redacted comparison receipt · operation <code>{receipt.operation_id}</code> · reviewed payload SHA-256 <code>{receipt.payload_sha256}</code>.</p>
    <ul>{receipt.checks.map((item) => <li key={item.field}>{item.field}: {item.matched ? "match" : "review required"}</li>)}</ul>
    <p>Read only · no provider state change attempted by this comparison · response-only, not durable. Invoice send and payment recording remain disabled.</p>
  </section>;
}
