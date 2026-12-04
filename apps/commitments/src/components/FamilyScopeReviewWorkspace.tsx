import { FamilyExactScopeReviewPreview, type FamilyExactScopePreview } from "./FamilyExactScopeReviewPreview";

const syntheticFamilyScopeExample: FamilyExactScopePreview = {
  owner: {
    adultId: "adult-demo-owner",
    deviceId: "device-demo-owner",
    compartmentId: "comp-demo-owner",
  },
  recipient: {
    adultId: "adult-demo-recipient",
    deviceId: "device-demo-recipient",
    compartmentId: "comp-demo-recipient",
  },
  item: {
    id: "item-synthetic-payment-term",
    ownerCompartmentId: "comp-demo-owner",
    version: 1,
    contentSha256: "a".repeat(64),
  },
  purpose: "Review one synthetic source citation for possible recipient access",
  operation: "read",
  fields: ["source.citation", "assertion.value"],
  expiresAt: "2099-11-07T12:30:00.000Z",
};

export function FamilyScopeReviewWorkspace() {
  return <section className="wb-card wb-family-scope-review" aria-label="F22 synthetic family scope review workspace">
    <div className="wb-card-heading">
      <div>
        <span className="wb-overline">F22 · SYNTHETIC EXAMPLE</span>
        <h2>Review one exact family-sharing scope</h2>
      </div>
      <span className="wb-roadmap-current">NO GRANT</span>
    </div>
    <p>This read-only preview uses a fixed synthetic example. It shows how an exact request names two adults, separate private compartments, one item version, a purpose, fields, operation, and requested expiry. It makes no family-sharing API calls and never opens an invitation, approves access, or creates a grant.</p>
    <p className="wb-fineprint">Participant identity and permissions are synthetic and unverified. Trusted time, compartment isolation, and storage readback are also unverified. The digest below is a synthetic format example; it is not recomputed against an item body. No source body or real family data is loaded.</p>
    <FamilyExactScopeReviewPreview scope={syntheticFamilyScopeExample} />
  </section>;
}
