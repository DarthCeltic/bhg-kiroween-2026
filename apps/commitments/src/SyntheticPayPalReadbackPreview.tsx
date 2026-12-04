import PayPalDraftReadbackComparisonPanel, {
  comparePayPalDraftReadback,
  type PayPalDraftReadbackObservation,
  type PayPalDraftReadbackReview,
} from "./components/PayPalDraftReadbackComparisonPanel";

export type SyntheticPayPalPreviewState = "review" | "matched" | "changed" | "unknown";
export type SyntheticPayPalPreviewAction = "SIMULATE_MATCH" | "SIMULATE_CHANGED" | "SIMULATE_UNKNOWN" | "RESET";

export const syntheticPayPalReviewedDraft: PayPalDraftReadbackReview = {
  operation_id: `op_${"b".repeat(32)}`,
  account_reference: "acct-89abcdef01234567",
  payload_sha256: "a4f6c639afec1379235f15260650edd52ca4947cd38422f9a2f815877e70e2ad",
  expected_provider_id: "INV2-SYNTHETIC-BHG-2026-0042",
  payload: {
    detail: {
      invoice_number: "BHG-2026-0042",
      invoice_date: "2026-11-08",
      currency_code: "USD",
      memo: "[SYNTHETIC] November design review",
      payment_term: { term_type: "DUE_ON_RECEIPT" },
    },
    invoicer: {
      email_address: "merchant@example.test",
      business_name: "Synthetic BHG Studio",
      name: { given_name: "Casey", surname: "Merchant" },
    },
    primary_recipients: [{
      billing_info: {
        email_address: "recipient@example.test",
        name: { given_name: "Avery", surname: "Client" },
      },
    }],
    items: [{
      name: "Synthetic design review",
      description: "Four hours of review",
      quantity: "4",
      unit_amount: { currency_code: "USD", value: "125.00" },
      unit_of_measure: "HOURS",
    }],
  },
};

export function makeSyntheticPayPalObservation(state: Exclude<SyntheticPayPalPreviewState, "review">): PayPalDraftReadbackObservation {
  if (state === "unknown") {
    return {
      operation_id: syntheticPayPalReviewedDraft.operation_id,
      account_reference: syntheticPayPalReviewedDraft.account_reference,
      requested_provider_id: syntheticPayPalReviewedDraft.expected_provider_id,
      result_count: 0,
      invoice: null,
      duplicate_fields_detected: false,
      read_only: true,
      provider_state_change_attempted: false,
      synthetic_fake: true,
    };
  }

  const invoice = structuredClone(syntheticPayPalReviewedDraft.payload) as Record<string, unknown>;
  invoice.id = syntheticPayPalReviewedDraft.expected_provider_id;
  invoice.status = "DRAFT";
  invoice.amount = { currency_code: "USD", value: "500.00" };
  if (state === "changed") {
    const detail = invoice.detail as Record<string, unknown>;
    detail.memo = "[SYNTHETIC] Changed after review";
  }

  return {
    operation_id: syntheticPayPalReviewedDraft.operation_id,
    account_reference: syntheticPayPalReviewedDraft.account_reference,
    requested_provider_id: syntheticPayPalReviewedDraft.expected_provider_id,
    result_count: 1,
    invoice,
    duplicate_fields_detected: false,
    read_only: true,
    provider_state_change_attempted: false,
    synthetic_fake: true,
  };
}

export function advanceSyntheticPayPalPreview(
  _state: SyntheticPayPalPreviewState,
  action: SyntheticPayPalPreviewAction,
): SyntheticPayPalPreviewState {
  if (action === "RESET") return "review";
  if (action === "SIMULATE_MATCH") return "matched";
  if (action === "SIMULATE_CHANGED") return "changed";
  return "unknown";
}

export default function SyntheticPayPalReadbackPreview({ state, onAction }: {
  state: SyntheticPayPalPreviewState;
  onAction: (action: SyntheticPayPalPreviewAction) => void;
}) {
  const observation = state === "review" ? null : makeSyntheticPayPalObservation(state);
  const outcome = observation ? comparePayPalDraftReadback(syntheticPayPalReviewedDraft, observation) : null;

  return <div className="synthetic-paypal-preview">
    <p className="synthetic-paypal-boundary" role="note">
      Synthetic fixture only. The buttons below do not call PayPal, BHG APIs, or any provider. No invoice is created.
    </p>
    <section aria-labelledby="synthetic-paypal-review-title">
      <h3 id="synthetic-paypal-review-title">Review the exact draft</h3>
      <dl>
        <div><dt>Environment</dt><dd>Local synthetic scenario</dd></div>
        <div><dt>Merchant</dt><dd>Synthetic BHG Studio</dd></div>
        <div><dt>Recipient</dt><dd>Avery Client · recipient@example.test</dd></div>
        <div><dt>Invoice</dt><dd>BHG-2026-0042 · 2026-11-08 · USD</dd></div>
        <div><dt>Line</dt><dd>Synthetic design review · 4 hours × $125.00</dd></div>
        <div><dt>Total</dt><dd>$500.00 · due on receipt</dd></div>
        <div><dt>Operation</dt><dd><code>{syntheticPayPalReviewedDraft.operation_id}</code></dd></div>
        <div><dt>Reviewed payload</dt><dd><code>SHA-256 {syntheticPayPalReviewedDraft.payload_sha256}</code></dd></div>
      </dl>
    </section>

    <section aria-label="Synthetic readback scenarios">
      <h3>Simulate a read-only lookup</h3>
      <div className="synthetic-paypal-controls">
        <button type="button" className="synthetic-preview-action" onClick={() => onAction("SIMULATE_MATCH")}>
          Show matching DRAFT
        </button>
        <button type="button" className="synthetic-preview-action" onClick={() => onAction("SIMULATE_CHANGED")}>
          Show changed field
        </button>
        <button type="button" className="synthetic-preview-action" onClick={() => onAction("SIMULATE_UNKNOWN")}>
          Show uncertain result
        </button>
        {state !== "review" && <button type="button" className="synthetic-preview-action" onClick={() => onAction("RESET")}>
          Reset scenario
        </button>}
      </div>
      {!outcome && <p role="status">Choose a fake response to see the field-by-field comparison.</p>}
      {outcome?.status === "review_required" && <p role="alert">
        No matching approval or retry is offered. Keep the draft in review and reconcile through a separate read-only check.
      </p>}
      {observation && <PayPalDraftReadbackComparisonPanel review={syntheticPayPalReviewedDraft} observation={observation} />}
    </section>
  </div>;
}
