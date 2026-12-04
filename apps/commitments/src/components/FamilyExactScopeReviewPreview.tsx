import "./family-exact-scope-review-preview.css";

export type FamilyScopePreviewActor = {
  adultId: string;
  deviceId: string;
  compartmentId: string;
};

export type FamilyExactScopePreview = {
  owner: FamilyScopePreviewActor;
  recipient: FamilyScopePreviewActor;
  item: {
    id: string;
    ownerCompartmentId: string;
    version: number;
    contentSha256: string;
  };
  purpose: string;
  operation: "read" | "propose-change";
  fields: string[];
  expiresAt: string;
};

const syntheticAdultID = /^adult-[a-z0-9][a-z0-9._-]{0,47}$/;
const syntheticDeviceID = /^device-[a-z0-9][a-z0-9._-]{0,47}$/;
const syntheticCompartmentID = /^comp-[a-z0-9][a-z0-9._-]{0,47}$/;
const syntheticItemID = /^item-[a-z0-9][a-z0-9._-]{0,63}$/;
const fieldName = /^[a-z][a-z0-9_.-]{0,63}$/;

function matches(pattern: RegExp, value: unknown): value is string {
  return typeof value === "string" && pattern.test(value);
}

export function familyExactScopePreviewBlockers(
  scope: FamilyExactScopePreview | null | undefined,
  now = new Date(),
): string[] {
  if (!scope || typeof scope !== "object") return ["The exact scope record is missing or malformed."];
  const blockers: string[] = [];
  const owner = scope.owner;
  const recipient = scope.recipient;
  const item = scope.item;

  if (!owner || !recipient || !item) {
    blockers.push("Both synthetic participants and the exact item reference are required.");
    return blockers;
  }
  if (!matches(syntheticAdultID, owner.adultId) || !matches(syntheticAdultID, recipient.adultId)) {
    blockers.push("Only explicitly labeled synthetic adult identifiers are accepted in this preview.");
  }
  if (owner.adultId === recipient.adultId) blockers.push("The owner and recipient must be distinct adults.");
  if (!matches(syntheticDeviceID, owner.deviceId) || !matches(syntheticDeviceID, recipient.deviceId)) {
    blockers.push("Two explicit synthetic device records are required for review.");
  }
  if (owner.deviceId === recipient.deviceId) blockers.push("The owner and recipient device records must be distinct.");
  if (!matches(syntheticCompartmentID, owner.compartmentId) || !matches(syntheticCompartmentID, recipient.compartmentId)) {
    blockers.push("Both private compartment references must be explicit.");
  }
  if (owner.compartmentId === recipient.compartmentId) blockers.push("The adults must retain separate private compartments.");
  if (!matches(syntheticItemID, item.id)) blockers.push("The exact synthetic item identifier is missing or malformed.");
  if (!matches(syntheticCompartmentID, item.ownerCompartmentId) || item.ownerCompartmentId !== owner.compartmentId) {
    blockers.push("The item owner compartment does not match the named data owner.");
  }
  if (!Number.isSafeInteger(item.version) || item.version < 1) blockers.push("A positive exact item version is required.");
  if (typeof item.contentSha256 !== "string" || !/^[0-9a-f]{64}$/.test(item.contentSha256)) {
    blockers.push("The exact item content digest must be a lowercase 64-character SHA-256 value.");
  }
  if (typeof scope.purpose !== "string" || !scope.purpose.trim() || scope.purpose.trim().length > 160) {
    blockers.push("A specific purpose of at most 160 characters is required.");
  }
  if (scope.operation !== "read" && scope.operation !== "propose-change") {
    blockers.push("Only an explicitly named read or propose-change operation can be previewed.");
  }
  if (!Array.isArray(scope.fields) || scope.fields.length < 1 || scope.fields.length > 32 ||
    scope.fields.some((field) => typeof field !== "string" || !fieldName.test(field)) ||
    new Set(scope.fields).size !== scope.fields.length) {
    blockers.push("The scope must list one to 32 unique, explicit field names; wildcard or duplicate fields are not accepted.");
  }
  const expiry = typeof scope.expiresAt === "string" ? Date.parse(scope.expiresAt) : Number.NaN;
  if (!Number.isFinite(expiry)) {
    blockers.push("A parseable expiry is required; an unbounded grant cannot be previewed.");
  } else if (!(now instanceof Date) || !Number.isFinite(now.getTime()) || expiry <= now.getTime()) {
    blockers.push("The supplied expiry is not in the future according to this preview clock.");
  }

  return blockers;
}

function valueOrMissing(value: unknown): string {
  return typeof value === "string" && value.length > 0 ? value : "Not supplied";
}

function displayFields(value: unknown): string {
  return Array.isArray(value) && value.every((field) => typeof field === "string") && value.length > 0
    ? value.join(", ")
    : "No valid fields supplied";
}

export function FamilyExactScopeReviewPreview({
  scope,
  now = new Date(),
}: {
  scope: FamilyExactScopePreview | null;
  now?: Date;
}) {
  const blockers = familyExactScopePreviewBlockers(scope, now);
  return <section className="family-exact-scope-review" aria-label="Synthetic exact family scope review">
    <header className="family-exact-scope-review__header">
      <p className="family-exact-scope-review__eyebrow">F22 | SYNTHETIC CONTRACT PREVIEW</p>
      <h2>Review an exact compartment scope</h2>
      <p>This display checks that a proposed scope is explicit. It does not create an invitation, grant, approval, or access.</p>
    </header>

    <dl className="family-exact-scope-review__details">
      <div><dt>Data owner adult</dt><dd><code>{valueOrMissing(scope?.owner?.adultId)}</code> <span>synthetic, unverified</span></dd></div>
      <div><dt>Owner device record</dt><dd><code>{valueOrMissing(scope?.owner?.deviceId)}</code> <span>synthetic, unverified</span></dd></div>
      <div><dt>Owner private compartment</dt><dd><code>{valueOrMissing(scope?.owner?.compartmentId)}</code></dd></div>
      <div><dt>Recipient adult</dt><dd><code>{valueOrMissing(scope?.recipient?.adultId)}</code> <span>synthetic, unverified</span></dd></div>
      <div><dt>Recipient device record</dt><dd><code>{valueOrMissing(scope?.recipient?.deviceId)}</code> <span>synthetic, unverified</span></dd></div>
      <div><dt>Recipient private compartment</dt><dd><code>{valueOrMissing(scope?.recipient?.compartmentId)}</code></dd></div>
      <div><dt>Exact item</dt><dd><code>{valueOrMissing(scope?.item?.id)}</code></dd></div>
      <div><dt>Item owner compartment</dt><dd><code>{valueOrMissing(scope?.item?.ownerCompartmentId)}</code></dd></div>
      <div><dt>Item version and content digest</dt><dd><code>{scope?.item && Number.isSafeInteger(scope.item.version) ? `v${scope.item.version}` : "Version missing"} | {valueOrMissing(scope?.item?.contentSha256)}</code></dd></div>
      <div><dt>Purpose</dt><dd>{valueOrMissing(scope?.purpose)}</dd></div>
      <div><dt>Allowed operation</dt><dd>{valueOrMissing(scope?.operation)}</dd></div>
      <div><dt>Exact fields</dt><dd><code>{displayFields(scope?.fields)}</code></dd></div>
      <div><dt>Requested expiry</dt><dd><time dateTime={typeof scope?.expiresAt === "string" ? scope.expiresAt : undefined}>{valueOrMissing(scope?.expiresAt)}</time></dd></div>
    </dl>

    {blockers.length > 0 ? <section className="family-exact-scope-review__blocked" role="alert" aria-label="Scope review blocked">
      <h3>Review blocked</h3>
      <ul>{blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}</ul>
    </section> : <section className="family-exact-scope-review__ready" role="status" aria-label="Scope fields present">
      <h3>Scope fields are present for review</h3>
      <p>The supplied adult, device, compartment, item, version, digest, purpose, fields, operation, and expiry are internally consistent. Grant duration policy is unresolved. No permission is established.</p>
    </section>}

    <p className="family-exact-scope-review__boundary">Identity, separate authentication, current authority, trusted time, compartment isolation, and storage readback are not verified here. The preview clock cannot establish trusted expiry. This preview makes no network or storage calls and never displays the item body.</p>
  </section>;
}
