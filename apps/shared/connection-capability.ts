export type ConnectionReadiness = "local" | "synthetic" | "implemented-read-only" | "blocked" | "not-added";

export type ConnectionCapabilityDefinition = {
  id: string;
  provider: string;
  family: string;
  operation: string;
  readiness: ConnectionReadiness;
  defaultAccess: "none";
  scope: string;
  custody: string;
  revoke: string;
  reason?: string;
  nextStep?: string;
  route?: "money" | "watch" | "paypal" | "gmail" | "context" | "models" | "calendar";
};

export type ConnectionCapability = ConnectionCapabilityDefinition & {
  contractVersion: "bhg.connection-capability.v1";
  capabilityVersion: 1;
  adapterVersion: string;
  sourceKind: string;
  declaredOperations: string[];
  providerPermission: string;
  requestedFields: string;
  purpose: string;
  recipient: string;
  frequency: string;
  historyWindow: string;
  freshness: string;
  retention: string;
  offlineFallback: string;
  fixtureIDs: string[];
  conformance: string;
  phaseReceipt: string;
};

// This is a discovery/readiness catalog. It does not create connections or grants.
const CONNECTION_CAPABILITY_DEFINITIONS: readonly ConnectionCapabilityDefinition[] = [
  {
    id: "local-file",
    provider: "A selected local document",
    family: "Files and research",
    operation: "Read one .txt or .md file you choose",
    readiness: "local",
    defaultAccess: "none",
    scope: "One file · up to 1 MiB · UTF-8 text · no folder crawl",
    custody: "Current BHG session only after you choose to import it; otherwise this page's memory",
    revoke: "Clear this page preview. Once imported, the source follows current BHG session retention; exact deletion is not exposed by this picker.",
  },
  {
    id: "plaid",
    provider: "Plaid Transactions",
    family: "Banks and wallets",
    operation: "Read selected accounts and transaction history",
    readiness: "blocked",
    defaultAccess: "none",
    scope: "One Item, selected accounts, shortest history appropriate to the job",
    custody: "Would require a confidential token exchange service and a qualified protected store",
    revoke: "Pause local reads, revoke the provider Item, then erase BHG copies and dependent forecasts",
    reason: "A fixed Plaid Sandbox owner flow and protected-store token path are implemented, but the installed broker, provider availability, and real account access have not been qualified. Live account linking remains off.",
    nextStep: "Keep synthetic Sandbox checks separate from real-account qualification. At connection time, verify the exact institution, product, country, application access, OAuth flow, and protected-store boundary.",
    route: "money",
  },
  {
    id: "chime",
    provider: "Chime through Plaid",
    family: "Banks and wallets",
    operation: "Read only the eligible Chime account(s) selected in the provider flow",
    readiness: "blocked",
    defaultAccess: "none",
    scope: "Institution, product, country, environment and selected account must be confirmed at connection time",
    custody: "Provider login stays with Chime/Plaid; BHG would retain only scoped read data and a protected token",
    revoke: "Revoke the Plaid Item and separately erase BHG copies",
    reason: "Chime is not a direct BHG API. Chime's use of Plaid in its own account-linking flows does not prove this BHG application can link a Chime account. No Chime credentials are requested here.",
    nextStep: "At connection time, check Plaid's exact Chime institution record, Transactions support, country, application access, and OAuth flow; offer a local statement if unavailable.",
    route: "money",
  },
  {
    id: "paypal",
    provider: "PayPal reporting",
    family: "Money, commerce and billing",
    operation: "Search transaction reports and inspect balances in the existing PayPal workspace",
    readiness: "synthetic",
    defaultAccess: "none",
    scope: "Explicit reporting/read operation; invoice drafting and all payment operations are separate",
    custody: "Current candidate screens and receipts are synthetic; no live PayPal API request runs here",
    revoke: "Disconnect PayPal permission, then erase BHG copies; an unsent draft is not a payment",
    reason: "The visible PayPal surfaces do not establish a live provider connection in this candidate.",
    nextStep: "Qualify reporting transaction search and balance reads with their own read scopes; keep them separate from PayPal invoice scopes and account mutations.",
    route: "paypal",
  },
  {
    id: "cash-app",
    provider: "Cash App consumer activity",
    family: "Banks and wallets",
    operation: "Use an owner-selected local statement or enter activity manually",
    readiness: "not-added",
    defaultAccess: "none",
    scope: "One owner-selected statement; no account link or payment permissions",
    custody: "No BHG provider connection is configured",
    revoke: "Remove a local preview separately from any provider-side account controls",
    reason: "No provider-supported BHG consumer read adapter is selected. Cash App account statements remain owner-accessible; this does not establish a BHG API connection.",
    nextStep: "Keep an owner-selected statement or manual entry until a supported consumer read API, terms, retention, and deletion path are verified.",
    route: "money",
  },
  {
    id: "venmo",
    provider: "Venmo consumer activity",
    family: "Banks and wallets",
    operation: "Use an owner-selected local statement or enter activity manually",
    readiness: "not-added",
    defaultAccess: "none",
    scope: "One owner-selected statement; no consumer account link or payment permissions",
    custody: "No BHG consumer connection is configured",
    revoke: "Remove a local preview separately from any provider-side account controls",
    reason: "No consumer transaction-read adapter is enabled in this candidate; merchant/payment APIs are not treated as a consumer finance feed.",
    nextStep: "Keep an owner-selected statement or manual entry until a consumer read source and its exact access scope are verified.",
    route: "money",
  },
  {
    id: "payroll",
    provider: "Payroll and income records",
    family: "Money and income",
    operation: "Use one owner-selected pay statement or enter expected income manually",
    readiness: "not-added",
    defaultAccess: "none",
    scope: "One selected statement or manually entered expected amount; no payroll account link",
    custody: "No BHG payroll provider connection is configured",
    revoke: "Remove the local statement preview or manual expectation; provider access is not established",
    reason: "No payroll API, provider, or income-verification product has been selected for this candidate.",
    nextStep: "Keep expected pay separate from cleared funds; choose a provider only after its exact fields, permission, terms, and deletion behavior are reviewed.",
    route: "money",
  },
  {
    id: "gmail",
    provider: "Gmail",
    family: "Email and communication",
    operation: "Review a bounded Gmail thread selection, capture exact messages, and prepare a local draft",
    readiness: "blocked",
    defaultAccess: "none",
    scope: "Read-only gmail.readonly · 1–7 inclusive UTC days · selected label IDs · up to 20 threads · attachments excluded",
    custody: "Private Gmail routes are locked on this development host; synthetic mailbox lifecycle is session-only",
    revoke: "Cancel consent or disconnect future reads; remove a captured BHG source separately through its exact-source review",
    reason: "The provider consent flow and this host's protected owner boundary are not qualified.",
    route: "gmail",
  },
  {
    id: "google-drive",
    provider: "Google Drive",
    family: "Cloud files and business documents",
    operation: "Read a file selected through a provider picker",
    readiness: "not-added",
    defaultAccess: "none",
    scope: "Would require an exact file picker and a read-only BHG allowlist",
    custody: "Not configured",
    revoke: "Provider access and BHG copies would be removed separately",
    reason: "No Drive adapter is enabled in this candidate.",
  },
  {
    id: "microsoft-365",
    provider: "Microsoft 365 · Outlook, OneDrive and SharePoint",
    family: "Work and cloud documents",
    operation: "Selected mail or files; each resource family needs a separate permission",
    readiness: "not-added",
    defaultAccess: "none",
    scope: "Delegated tenant and selected-resource scope must be reviewed independently",
    custody: "Not configured",
    revoke: "Remove delegated provider access and separately erase BHG copies",
    reason: "No Microsoft Graph adapter or tenant consent flow is enabled in this candidate.",
  },
  {
    id: "google-calendar",
    provider: "Google Calendar",
    family: "Calendars, tasks and reminders",
    operation: "Read selected event fields from the owner-selected calendar in Life Pulse",
    readiness: "blocked",
    defaultAccess: "none",
    scope: "Google Calendar list and event read-only access; exact calendar and bounded event range are selected in Life Pulse",
    custody: "BHG setup readiness is public status metadata; imported event details stay in the Life Pulse page session",
    revoke: "Disconnect the BHG Google token and separately review provider revocation and BHG-side Calendar-derived plan rows",
    reason: "A Google Calendar read-only path exists in Life Pulse. The live BHG setup blocker is refreshed below; this directory does not read the Google account or start consent.",
    nextStep: "Refresh BHG setup readiness here, then open Life Pulse to review the owner-started consent and read steps if setup becomes ready.",
    route: "calendar",
  },
  {
    id: "microsoft-calendar",
    provider: "Microsoft Calendar",
    family: "Calendars, tasks and reminders",
    operation: "Read selected Microsoft Graph event fields or free/busy data",
    readiness: "not-added",
    defaultAccess: "none",
    scope: "No Microsoft calendar selection, Graph permission, or tenant consent flow is implemented",
    custody: "Not configured",
    revoke: "No Microsoft Calendar connection is configured; any future provider access and BHG copies must be revoked separately",
    reason: "No Microsoft Graph calendar adapter or tenant consent flow is enabled in this candidate. Google Calendar readiness does not describe Microsoft availability.",
    nextStep: "Keep Microsoft Calendar unavailable until a distinct Graph adapter, exact read-only scopes, tenant consent, and revoke/readback behavior are implemented and qualified.",
  },
  {
    id: "cisco-catalyst",
    provider: "Cisco Catalyst Center",
    family: "Networks and devices",
    operation: "One bounded read of at most one device family and software version",
    readiness: "implemented-read-only",
    defaultAccess: "none",
    scope: "Fixed Always On origin · explicit owner-started read · no configuration changes",
    custody: "Redacted observation and receipt are imported into the current BHG session",
    revoke: "Stop further reads and erase the session source; this is not a standing connection",
    reason: "The adapter pins sandboxdnac2.cisco.com:443 and keeps TLS checks enabled. A reported ROG preflight failed hostname and chain validation before HTTP; live success is unverified.",
    route: "watch",
  },
  {
    id: "github",
    provider: "GitHub and Kiro tools",
    family: "Code, projects and research",
    operation: "Selected repository or named tool operations only",
    readiness: "not-added",
    defaultAccess: "none",
    scope: "Repository, permission and operation must be listed separately",
    custody: "No general GitHub connection is enabled by this catalog",
    revoke: "Revoke the installation and erase BHG copies separately",
    reason: "Existing MCP/agent features are task-specific and do not authorize repository writes, shell commands or deployment.",
  },
  {
    id: "models",
    provider: "Local and external AI models",
    family: "Local and external AI",
    operation: "Run one reviewed task with an explicitly selected model",
    readiness: "synthetic",
    defaultAccess: "none",
    scope: "Exact excerpt, model, purpose, recipient, run count and cost require a separate grant",
    custody: "No model is invoked by opening this directory; remote egress stays separately gated",
    revoke: "Revoke the task grant and clear its result according to the selected retention policy",
    reason: "A source connection does not grant model access. The existing model workspace retains its own grant and qualification gates.",
    route: "models",
  },
  {
    id: "devices-capsules",
    provider: "Paired devices, capsules and backups",
    family: "Portable context and household sources",
    operation: "Review a selected local packet or device observation",
    readiness: "synthetic",
    defaultAccess: "none",
    scope: "One selected item; importing, sharing, restoring and acting are separate decisions",
    custody: "Preview and current candidate state only; protected recovery remains unqualified",
    revoke: "Forget the exact source; a downloaded export or prior recipient copy is separate",
    reason: "No device or capsule source is connected by default.",
  },
];

const providerPermissions: Record<string, string> = {
  "local-file": "The OS file picker returns only the one file the owner selected; BHG does not crawl its directory.",
  plaid: "Would use the provider-supported account-selection flow for Transactions; not configured and no permission is requested.",
  chime: "Would use Chime/Plaid-supported institution authentication; coverage for this app and account is unverified.",
  "cash-app": "No account permission is requested; manual owner-selected statements remain separate from a provider connection.",
  venmo: "No consumer account permission is requested; merchant/payment capabilities do not establish transaction-read access.",
  paypal: "Future reads require https://uri.paypal.com/services/reporting/search/read for transactions and https://uri.paypal.com/services/reporting/balances/read for balances; current panels are synthetic.",
  payroll: "No payroll access or income-verification permission is requested.",
  gmail: "The existing gated route requests Google's gmail.readonly scope only; this directory emits no consent request. Gmail send and contacts permissions are not requested.",
  "google-drive": "Would require a provider file picker and the narrowest supported read permission; not configured.",
  "microsoft-365": "Would require tenant consent; delegated and application permissions remain distinct and are not configured.",
  "google-calendar": "Google Calendar read-only access is reviewed in Life Pulse; this catalog requests no consent or provider operation.",
  "microsoft-calendar": "No Microsoft Graph calendar permission or tenant consent is configured by this candidate.",
  "cisco-catalyst": "One explicit local BHG read operation; the sandbox credentials are submitted only to the execution route and not retained.",
  github: "Would require an installation scoped to selected repositories and exact operations; not configured.",
  models: "A separate BHG source/model/purpose grant is required for each inference; opening this directory creates none.",
  "devices-capsules": "Would require selection or pairing for one exact item; not configured by this directory.",
};

const requestedFields: Record<string, string> = {
  "local-file": "Exact UTF-8 bytes of one selected .txt or .md file.",
  plaid: "Proposed transaction fields and selected-account balances only; real product response and returned fields require provider review.",
  chime: "No fields selected; institution and account support have not been checked for this application.",
  "cash-app": "No fields are fetched; an owner may select a local statement in a separate import flow.",
  venmo: "No fields are fetched; an owner may enter activity manually or select local evidence in a future flow.",
  paypal: "The candidate examples use synthetic balance and transaction fixtures; no live account fields are returned.",
  payroll: "No provider fields are fetched; an owner may select a pay statement or enter expected income manually.",
  gmail: "The directory loads no fields. The separately gated route can list subject, sender, date and snippet for up to 20 selected threads, then capture an exact source after review; attachments are excluded.",
  "cisco-catalyst": "family and softwareVersion only; one device maximum; raw response and provider identifiers are discarded.",
};

function catalogManifest(definition: ConnectionCapabilityDefinition): ConnectionCapability {
  const isLocal = definition.id === "local-file";
  const isCisco = definition.id === "cisco-catalyst";
  const isMoney = definition.id === "plaid" || definition.id === "chime" || definition.id === "paypal" || definition.id === "cash-app" || definition.id === "venmo" || definition.id === "payroll";
  return {
    contractVersion: "bhg.connection-capability.v1",
    capabilityVersion: 1,
    adapterVersion: `catalog-${definition.id}-v1`,
    sourceKind: definition.family,
    declaredOperations: [definition.operation],
    providerPermission: providerPermissions[definition.id] ?? "No provider or OS permission is configured by this directory.",
    requestedFields: requestedFields[definition.id] ?? "No source fields are read by this catalog.",
    purpose: `Use ${definition.provider} only for the task and purpose shown in its own review screen.`,
    recipient: isLocal ? "The current page or local BHG session, only after the owner accepts the exact file scope." : "No data recipient is configured by this directory; no data leaves when it opens.",
    frequency: isCisco ? "One owner-started read; no background schedule." : definition.id === "gmail" ? "The directory starts no read. Gmail review and sync are owner-started in the separately gated workspace; no recurring poll is started here." : "No background watch or recurring read is enabled by this directory.",
    historyWindow: definition.id === "local-file"
      ? "Exactly one selected file; no sibling files or previous versions are opened."
      : definition.id === "plaid" ? "No provider history is fetched here; a future connection must request the shortest supported window for the reviewed job."
        : definition.id === "paypal" ? "No provider history is fetched here; future transaction report requests must use a reviewed window of no more than 31 days."
        : definition.id === "google-calendar" ? "The directory fetches only BHG setup readiness. Life Pulse requires an owner-selected calendar and bounded event range for any later read."
        : definition.id === "gmail" ? "The existing route bounds selection to 1–7 inclusive UTC days and at most 20 threads; exact capture follows separate review, with attachments excluded."
        : definition.id === "cisco-catalyst" ? "One live inventory result maximum; imported synthetic pair is a separate choice."
          : "No provider history is fetched by this directory entry.",
    freshness: isCisco
      ? "One reported ROG TLS preflight failed certificate hostname and chain validation before HTTP; live read status is unverified."
      : definition.id === "google-calendar" ? "BHG setup readiness is refreshed from its own status endpoint; provider event freshness begins only with a separate owner-started Life Pulse read."
      : definition.id === "gmail" ? "The directory does not contact Gmail. The separate route shows its own account readback and sync receipt when that boundary is available."
      : isLocal ? "Read time is the explicit file selection and accept action; no refresh is scheduled." : "No live source freshness is established by the current directory entry.",
    retention: definition.custody,
    offlineFallback: isLocal ? "A page-only preview is available without importing into the BHG core." : isMoney ? "Manual cashflow entry remains available; the synthetic sample is separate from provider data." : definition.id === "gmail" ? "Use a local/manual source-review path when available; provider mailbox data is not loaded offline by this directory." : "Use the current manual, synthetic, or local task path when its domain supports it.",
    fixtureIDs: definition.id === "plaid" || definition.id === "chime"
      ? ["fixture:financial-account-activity-v1", "fixture:financial-account-activity-v2"]
      : definition.id === "paypal" ? ["candidate PayPal examples are synthetic"]
        : definition.id === "cisco-catalyst" ? ["synthetic inventory parser fixture", "single-read receipt contract"]
          : [],
    conformance: definition.id === "google-calendar"
      ? "The separate Life Pulse Calendar path reads Google events only after owner start; this catalog uses readiness metadata only and does not establish consent, account connection, or provider access."
      : definition.id === "microsoft-calendar"
        ? "No Microsoft Graph Calendar adapter or tenant-consent path is implemented; Google readiness is not evidence for Microsoft."
      : definition.id === "gmail"
      ? "The catalog invokes no provider. Existing isolated connector tests do not establish live Gmail access or this host's owner/protected-storage boundary."
      : definition.readiness === "local"
      ? "Selected-file scope is implemented; focused file-picker conformance remains to be recorded. A session import follows the current Evidence retention boundary."
      : definition.readiness === "synthetic"
        ? "Synthetic/manual surface only; this catalog does not establish provider conformance or a provider connection."
        : definition.readiness === "implemented-read-only"
          ? "A bounded read adapter exists; live status is unverified. Focused mock-transport results remain to be recorded."
          : "No provider adapter conformance result is claimed.",
    phaseReceipt: isCisco
      ? "Authentication token POST and inventory GET are separate. A TLS failure during inventory means authentication credentials were already sent, while no inventory request was sent over the unverified connection."
      : definition.id === "google-calendar" ? "The directory's readiness GET is BHG metadata only. Google consent, account readback, calendar selection, event read, disconnect, and BHG-side forget remain separate owner-reviewed phases."
      : definition.id === "microsoft-calendar" ? "No Microsoft connection phase is available in this candidate."
      : definition.id === "gmail" ? "Consent start, account readback, bounded list/sync, exact-source capture, and source deletion are separate phases; this catalog emits none of them."
      : "No provider request is emitted from this catalog; adapter phases and receipts must be declared before implementation.",
    ...definition,
  };
}

export const CONNECTION_CAPABILITIES: readonly ConnectionCapability[] = CONNECTION_CAPABILITY_DEFINITIONS.map(catalogManifest);

export function connectionReadinessLabel(readiness: ConnectionReadiness): string {
  switch (readiness) {
    case "local": return "Local · user-selected";
    case "synthetic": return "Synthetic · no provider call";
    case "implemented-read-only": return "Read adapter · live status unverified";
    case "blocked": return "Unavailable · boundary not qualified";
    case "not-added": return "Not enabled in this candidate";
  }
}
