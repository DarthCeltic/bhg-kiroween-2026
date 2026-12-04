const PLAID_ITEM_ID_PATTERN = /^[A-Za-z0-9_-]{1,128}$/u;

// Plaid Item IDs are opaque and case-sensitive. Validate without rewriting so
// the exact provider value remains stable in storage, routes, and readback.
export function isPlaidItemID(value: unknown): value is string {
  return typeof value === "string" && PLAID_ITEM_ID_PATTERN.test(value);
}
