import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { after, before, test } from "node:test";
import { createServer } from "vite";

let vite;
let panel;
let corpusDigest;
let oracleDigest;
const modelA = { name: "synthetic-local-a", digest: "a".repeat(64) };
const modelB = { name: "synthetic-local-b", digest: "b".repeat(64) };

const mountedReactPlugin = {
  name: "model-evaluation-preflight-mounted-react",
  enforce: "pre",
  resolveId(id) {
    if (id === "react") return "\0model-preflight-react";
    if (id === "react/jsx-runtime" || id === "react/jsx-dev-runtime") return "\0model-preflight-jsx";
    return null;
  },
  load(id) {
    if (id === "\0model-preflight-react") return [
      "const host = () => globalThis.__modelPreflightHookHost;",
      "export function useState(initial) { return host().useState(initial); }",
      "export function useEffect(effect, dependencies) { return host().useEffect(effect, dependencies); }",
      "export function useRef(initial) { return host().useRef(initial); }",
    ].join("\n");
    if (id === "\0model-preflight-jsx") return [
      "export const Fragment = Symbol.for('react.fragment');",
      "const element = (type, props, key) => ({ type, props: props || {}, key });",
      "export const jsx = element; export const jsxs = element; export const jsxDEV = element;",
    ].join("\n");
    return null;
  },
};

before(async () => {
  vite = await createServer({ configFile: "vite.config.ts", appType: "custom", logLevel: "silent",
    ssr: { noExternal: true }, server: { middlewareMode: true, ws: false }, plugins: [mountedReactPlugin] });
  panel = await vite.ssrLoadModule("/src/components/ModelEvaluationPreflightPanel.tsx");
  const corpus = await vite.ssrLoadModule("/src/generated/modelOracleCorpus.ts");
  corpusDigest = corpus.V3_MODEL_ORACLE_CORPUS_SHA256;
  oracleDigest = corpus.V3_MODEL_ORACLE_PACKET_SHA256;
});
after(async () => { await vite?.close(); });

function sameDependencies(left, right) {
  return Array.isArray(left) && Array.isArray(right) && left.length === right.length &&
    left.every((value, index) => Object.is(value, right[index]));
}
function resolveTree(node) {
  if (node == null || typeof node === "boolean" || typeof node === "string" || typeof node === "number") return node;
  if (Array.isArray(node)) return node.map(resolveTree);
  if (node.type === Symbol.for("react.fragment")) return resolveTree(node.props?.children);
  if (typeof node.type === "function") return resolveTree(node.type(node.props ?? {}));
  return { ...node, props: { ...node.props, children: resolveTree(node.props?.children) } };
}
function createHost(initialModel, options = {}) {
  const slots = [];
  let cursor = 0;
  let effects = [];
  let model = initialModel;
  const host = {
    useState(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: typeof initial === "function" ? initial() : initial };
      return [slots[index].value, (next) => { slots[index].value = typeof next === "function" ? next(slots[index].value) : next; }];
    },
    useRef(initial) {
      const index = cursor++;
      if (!slots[index]) slots[index] = { value: { current: initial } };
      return slots[index].value;
    },
    useEffect(effect, dependencies) {
      const index = cursor++;
      if (!slots[index] || !sameDependencies(slots[index].dependencies, dependencies)) {
        slots[index]?.cleanup?.();
        slots[index] = { dependencies, cleanup: null };
        effects.push(() => { slots[index].cleanup = effect(); });
      }
    },
    select(next) { model = next; },
    render() {
      cursor = 0;
      globalThis.__modelPreflightHookHost = host;
      return resolveTree(panel.ModelEvaluationPreflightPanel({ model, ...options }));
    },
    async runEffects() {
      const pending = effects;
      effects = [];
      for (const effect of pending) effect();
      await flush();
    },
  };
  return host;
}
async function flush() { for (let turn = 0; turn < 8; turn += 1) await new Promise((resolve) => setImmediate(resolve)); }
async function waitFor(predicate, timeoutMs = 3000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) return true;
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
  return predicate();
}
function text(node) {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(text).join("");
  return text(node.props?.children);
}
function nodes(root, predicate, found = []) {
  if (root == null || typeof root !== "object") return found;
  if (Array.isArray(root)) { root.forEach((child) => nodes(child, predicate, found)); return found; }
  if (predicate(root)) found.push(root);
  nodes(root.props?.children, predicate, found);
  return found;
}
function retained(model) {
  return {
    id: "eval-synthetic-current", status: "completed", qualification_status: "exploratory_only",
    provider_writes_enabled: false, assertions_created: false, updated_at: "2026-11-08T12:00:00Z",
    acceptance_policy: "bhg.local-model-acceptance.v1", model,
    dataset: { classification: "synthetic_only", version: "synthetic-contract-proposals-v3-candidate", sha256: corpusDigest, total_cases: 52 },
    runtime_version: "synthetic-runtime-v1", build: { source_revision: "synthetic-revision", binary_sha256: "c".repeat(64) },
    evaluation: { model, protocol: "controlled_cold_warm_v1", cases: Array.from({ length: 52 }, () => ({})),
      summary: { runs: 52, passed: 30, failed: 22, errors: 0, expected_facts: 51, matched_facts: 30, unexpected_candidates: 0 } },
  };
}
function unadoptedStatus() {
  return { state: "unadopted", corpus_version: "synthetic-contract-proposals-v3-candidate", corpus_sha256: corpusDigest, oracle_sha256: oracleDigest,
    acceptance_policy: "bhg.local-model-acceptance.v1",
    reviewed_cases: 0, owner_session_sha256: "", owner_verified: false, receipt_id: "", receipt_sha256: "" };
}
function sha256(value) { return createHash("sha256").update(value).digest("hex"); }
function adoptionChallenge() {
  const payload = { decision: "adopted", confirm_exact_review: true };
  const evidence = {
    corpus_version: "synthetic-contract-proposals-v3-candidate", corpus_sha256: corpusDigest,
    oracle_sha256: oracleDigest, acceptance_policy: "bhg.local-model-acceptance.v1",
    reviewed_cases: 52, owner_session_sha256: "e".repeat(64),
  };
  const payloadSHA = sha256(JSON.stringify(payload));
  const evidenceSHA = sha256(JSON.stringify(evidence));
  const action = {
    action_id: `model-oracle-adoption:${payloadSHA}:${evidenceSHA}`,
    operation: "model.oracle_adoption.adopted", account_identity: "bhg-local:model-evaluation-oracle",
    payload_sha256: payloadSHA, evidence_sha256: evidenceSHA,
    policy_id: "bhg.model-oracle-adoption.v2", policy_version: 2,
  };
  return {
    ceremony_id: "synthetic-mounted-ceremony-001", action,
    action_sha256: sha256(`BHG-OWNER-ACTION-V1\n${JSON.stringify(action)}`),
    options: { publicKey: { challenge: "c3ludGhldGljLWNoYWxsZW5nZQ", rpId: "localhost", userVerification: "required" } },
    payload, evidence, expires_at: new Date(Date.now() + 60_000).toISOString(),
  };
}
function deferred() {
  let resolve;
  const promise = new Promise((done) => { resolve = done; });
  return { promise, resolve };
}

test("owner adoption UI requires two explicit reviews, a fresh challenge, and supports cancel plus readback", async () => {
  const originalFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (input, init = {}) => {
    const url = String(input);
    calls.push({ url, method: init.method ?? "GET", body: init.body ? JSON.parse(init.body) : null });
    if (url === "/api/v1/models/evaluations") return Response.json([]);
    if (url === "/api/v1/models/evaluations/oracle-adoption") return Response.json(unadoptedStatus());
    if (url === "/api/v1/models/evaluations/oracle-adoption/options") return Response.json(adoptionChallenge(), { status: 201 });
    if (url === "/api/v1/models/evaluations/oracle-adoption/cancel") return new Response(null, { status: 204 });
    throw new Error(`unexpected synthetic request: ${url}`);
  };
  try {
    const host = createHost(modelA);
    host.render();
    await host.runEffects();
    let tree = host.render();
    let review = nodes(tree, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    const prepare = nodes(tree, (node) => node.type === "button" && text(node).includes("Prepare exact adoption challenge"))[0];
    let packet = nodes(tree, (node) => node.props?.["aria-label"] === "Complete exact 52-case oracle review packet")[0];
    assert.ok(review);
    assert.ok(packet);
    assert.match(text(tree), /Both bundled artifacts match their pinned SHA-256 digests/);
    assert.match(text(tree), /Service-owned oracle adoption: service reports no exact adopted receipt/);
    assert.equal(prepare.props.disabled, true, "no challenge is issued before exact packet review");
    assert.equal(calls.some((call) => call.url.endsWith("/options")), false, "initial render cannot start an owner challenge");

    packet.props.onScroll({ currentTarget: { scrollTop: 0, clientHeight: 420, scrollHeight: 500 } });
    tree = host.render();
    assert.equal(nodes(tree, (node) => node.type === "input" && node.props.type === "checkbox")[0].props.disabled, true,
      "scrolling through only the start of the packet cannot confirm adoption");
    assert.equal(nodes(tree, (node) => node.type === "button" && text(node).includes("Prepare exact adoption challenge"))[0].props.disabled, true,
      "the owner challenge stays disabled until the complete pinned packet is read to its end");

    packet = nodes(tree, (node) => node.props?.["aria-label"] === "Complete exact 52-case oracle review packet")[0];
    packet.props.onScroll({ currentTarget: { scrollTop: 82, clientHeight: 420, scrollHeight: 500 } });
    tree = host.render();
    assert.match(text(tree), /reached the end of all 52 cases/);
    review = nodes(tree, (node) => node.type === "input" && node.props.type === "checkbox")[0];
    assert.equal(review.props.disabled, false, "explicit adoption review is enabled only after the full packet is reached");
    review.props.onChange({ target: { checked: true } });
    tree = host.render();
    const prepared = nodes(tree, (node) => node.type === "button" && text(node).includes("Prepare exact adoption challenge"))[0];
    assert.equal(prepared.props.disabled, false);
    prepared.props.onClick();
    const preparationSettled = await waitFor(() => {
      tree = host.render();
      return !text(tree).includes("Preparing fresh owner challenge");
    });
    assert.ok(preparationSettled, "exact owner challenge preparation should settle");
    assert.equal(calls.filter((call) => call.url.endsWith("/options")).length, 1, "one explicit review starts one fresh challenge");
    const challengeText = text(tree);
    assert.ok(challengeText.includes("Fresh service challenge"), challengeText.slice(-1200));
    assert.match(text(tree), new RegExp("e".repeat(64)));
    const confirm = nodes(tree, (node) => node.type === "button" && text(node).includes("Adopt exact packet with Windows Hello or FIDO"))[0];
    assert.equal(confirm.props.disabled, true, "authenticator action needs a second exact-action review");
    assert.equal(calls.some((call) => call.url.endsWith("/complete")), false, "rendering the challenge does not complete it");
    const cancel = nodes(tree, (node) => node.type === "button" && text(node).includes("Cancel challenge and read back status"))[0];
    cancel.props.onClick();
    await flush();
    tree = host.render();
    assert.doesNotMatch(text(tree), /Fresh service challenge/);
    assert.ok(calls.some((call) => call.url.endsWith("/cancel") && call.method === "POST"));
    assert.ok(calls.filter((call) => call.url.endsWith("/oracle-adoption") && call.method === "GET").length >= 2,
      "cancel is followed by a fresh protected status readback");
    assert.equal(calls.some((call) => call.url.endsWith("/complete")), false);
  } finally {
    globalThis.fetch = originalFetch;
    delete globalThis.__modelPreflightHookHost;
  }
});

test("checked model metadata and readiness disappear across an immediate A-B-A selection cycle", async () => {
  const originalFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (input, init = {}) => {
    const url = String(input);
    calls.push([init.method, url]);
    if (url === "/api/v1/models/evaluations") return Response.json([retained(modelA)]);
    if (url === "/api/v1/models/evaluations/oracle-adoption") return Response.json({
      state: "adopted", corpus_version: "synthetic-contract-proposals-v3-candidate", corpus_sha256: corpusDigest, oracle_sha256: oracleDigest,
      acceptance_policy: "bhg.local-model-acceptance.v1",
      reviewed_cases: 52, owner_session_sha256: "e".repeat(64), owner_verified: true, receipt_id: "synthetic-service-receipt", receipt_sha256: "f".repeat(64),
    });
    if (url.startsWith("/api/v1/models/evaluations/preflight?")) return Response.json({
      scope: "read_only_metadata_only", inference_attempted: false, qualification_status: "NOT_QUALIFIED",
      model_name: modelA.name, requested_model_digest: modelA.digest,
      runtime: "synthetic-local", runtime_available: true, runtime_version: "synthetic-v1",
      installed: true, installed_model_digest: modelA.digest, residency_known: true, resident: true,
      observed_at: "2026-11-08T12:00:00Z", blockers: [], oracle_sha256: oracleDigest,
      dataset: { classification: "synthetic_only", version: "synthetic-contract-proposals-v3-candidate",
        sha256: corpusDigest, total_cases: 52 },
    });
    throw new Error("unexpected synthetic preflight request");
  };
  try {
    const plan = { model_name: modelA.name, model_digest: modelA.digest,
      corpus_version: "synthetic-contract-proposals-v3-candidate", corpus_sha256: corpusDigest,
      oracle_sha256: oracleDigest, acceptance_policy: "bhg.local-model-acceptance.v1", full_suite_repetitions: 3, cold_warm_pairs: 3,
      resource_samples: { gpu: true, system_ram: true, runtime_process_memory: true } };
    const adoption = { state: "adopted", corpus_version: "synthetic-contract-proposals-v3-candidate", corpus_sha256: corpusDigest, oracle_sha256: oracleDigest,
      acceptance_policy: "bhg.local-model-acceptance.v1",
      reviewed_cases: 52, owner_session_sha256: "e".repeat(64), owner_verified: true, receipt_id: "forged-renderer-claim", receipt_sha256: "d".repeat(64) };
    const readiness = [];
    const host = createHost(modelA, { plan, adoption, onRunReadinessChange: (...args) => readiness.push(args) });
    host.render();
    await host.runEffects();
    const check = nodes(host.render(), (node) => node.type === "button" && text(node).includes("Check model status"))[0];
    assert.ok(check);
    check.props.onClick();
    await flush();
    assert.match(text(host.render()), /synthetic-local synthetic-v1/);
    assert.match(text(host.render()), /Loaded model: exact selected digest observed loaded at the metadata check/);
    assert.match(text(host.render()), /Inference run: completed synthetic evaluation reported for this exact model/);
    assert.match(text(host.render()), /Controlled run readiness: exact handoff ready/);
    assert.match(text(host.render()), /Retained benchmark status: exploratory report only/);
    await host.runEffects();
    assert.equal(readiness.at(-1)?.[0], true, "readiness uses the exact protected service receipt, not the renderer claim");
    assert.match(text(host.render()), /untrusted renderer receipt claim was ignored/);
    assert.match(text(host.render()), /synthetic-service-receipt/);

    host.select(modelB);
    assert.doesNotMatch(text(host.render()), /synthetic-local synthetic-v1|Requested SHA-256 a{64}/,
      "the old A metadata must vanish synchronously for B, before effects run");
    assert.match(text(host.render()), /Controlled run readiness: blocked/);
    assert.doesNotMatch(text(host.render()), /eval-synthetic-current|30\/51 expected facts matched/);
    host.select(modelA);
    assert.doesNotMatch(text(host.render()), /synthetic-local synthetic-v1|Requested SHA-256 a{64}/,
      "returning to A still requires a fresh exact metadata read, not the earlier result");
    assert.match(text(host.render()), /Controlled run readiness: blocked/);
    assert.doesNotMatch(text(host.render()), /eval-synthetic-current|30\/51 expected facts matched/,
      "A's old run report also needs a fresh read after returning to its digest");
    await host.runEffects();
    assert.equal(readiness.at(-1)?.[0], false, "old A readiness is withdrawn after the selection boundary");
    assert.ok(calls.every(([method, url]) => method === "GET" && url.startsWith("/api/v1/models/evaluations")),
      "selection changes do not start inference or write to a provider");
  } finally {
    globalThis.fetch = originalFetch;
    delete globalThis.__modelPreflightHookHost;
  }
});

test("mounted preflight reads reports and service adoption separately and drops late prior-model evidence", async () => {
  const originalFetch = globalThis.fetch;
  const first = deferred();
  const requests = [];
  globalThis.fetch = (input, init) => {
    const url = String(input);
    requests.push([url, init?.method, init?.cache]);
    if (url === "/api/v1/models/evaluations/oracle-adoption") return Promise.resolve(Response.json(unadoptedStatus()));
    if (url === "/api/v1/models/evaluations" && requests.filter(([path]) => path === url).length === 1) return first.promise;
    if (url === "/api/v1/models/evaluations") return Promise.resolve(Response.json([]));
    throw new Error(`unexpected synthetic request: ${url}`);
  };
  try {
    const host = createHost(modelA);
    host.render();
    await host.runEffects();
    assert.match(text(host.render()), /Checking retained session reports/);
    assert.deepEqual(requests, [
      ["/api/v1/models/evaluations", "GET", "no-store"],
      ["/api/v1/models/evaluations/oracle-adoption", "GET", "no-store"],
    ]);

    host.select(modelB);
    assert.doesNotMatch(text(host.render()), /eval-synthetic-current|exploratory report only/);
    await host.runEffects();
    assert.match(text(host.render()), /No run report is retained in this core session for the selected model/);
    first.resolve(Response.json([retained(modelA)]));
    await flush();
    const afterLateResponse = text(host.render());
    assert.match(afterLateResponse, /No run report is retained in this core session for the selected model/);
    assert.doesNotMatch(afterLateResponse, /eval-synthetic-current|30\/51 expected facts matched/);
    assert.deepEqual(requests, [
      ["/api/v1/models/evaluations", "GET", "no-store"],
      ["/api/v1/models/evaluations/oracle-adoption", "GET", "no-store"],
      ["/api/v1/models/evaluations", "GET", "no-store"],
    ]);
  } finally {
    globalThis.fetch = originalFetch;
    delete globalThis.__modelPreflightHookHost;
  }
});

test("mounted preflight shows only exact exploratory evidence and no qualification", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => Response.json([retained(modelA)]);
  try {
    const host = createHost(modelA);
    host.render();
    await host.runEffects();
    const visible = text(host.render());
    assert.match(visible, /Retained benchmark status: exploratory report only/);
    assert.match(visible, /eval-synthetic-current/);
    assert.match(visible, /30\/51 expected facts matched/);
    assert.match(visible, /source revision synthetic-revision/);
    assert.match(visible, new RegExp("c".repeat(64)));
    assert.match(visible, new RegExp(modelA.digest));
    assert.match(visible, /does not bind the oracle packet digest/);
    assert.match(visible, /Model qualification remains blocked/);
    assert.doesNotMatch(visible, /exact handoff ready/);
  } finally {
    globalThis.fetch = originalFetch;
    delete globalThis.__modelPreflightHookHost;
  }
});

test("mounted preflight hides a stale corpus report rather than presenting its benchmark counts", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => Response.json([{
    ...retained(modelA), dataset: { ...retained(modelA).dataset, sha256: "d".repeat(64) },
  }]);
  try {
    const host = createHost(modelA);
    host.render();
    await host.runEffects();
    const visible = text(host.render());
    assert.match(visible, /Retained benchmark status: no verified run evidence/);
    assert.match(visible, /changed or unverifiable corpus, policy, or safety scope/);
    assert.doesNotMatch(visible, /eval-synthetic-current|30\/51 expected facts matched/);
  } finally {
    globalThis.fetch = originalFetch;
    delete globalThis.__modelPreflightHookHost;
  }
});

test("mounted preflight withholds benchmark counts when latest selected-model reports tie at browser precision", async () => {
  const originalFetch = globalThis.fetch;
  const completed = { ...retained(modelA), updated_at: "2026-11-08T12:00:00.123111111Z" };
  const unfinished = { ...retained(modelA), id: "eval-synthetic-unfinished", status: "running",
    updated_at: "2026-11-08T12:00:00.123999999Z" };
  let jobs = [completed, unfinished];
  globalThis.fetch = async () => Response.json(jobs);
  try {
    const host = createHost(modelA);
    host.render();
    await host.runEffects();
    const visible = text(host.render());
    assert.match(visible, /Retained benchmark status: no verified run evidence/);
    assert.match(visible, /same latest observation time|ambiguous/i);
    assert.doesNotMatch(visible, /eval-synthetic-current|30\/51 expected facts matched/);

    jobs = [unfinished, completed];
    const refresh = nodes(host.render(), (node) => node.type === "button" &&
      text(node).includes("Refresh retained reports"))[0];
    refresh.props.onClick();
    await flush();
    const reversed = text(host.render());
    assert.match(reversed, /Retained benchmark status: no verified run evidence/);
    assert.match(reversed, /same latest observation time|ambiguous/i);
    assert.doesNotMatch(reversed, /eval-synthetic-current|30\/51 expected facts matched/);
  } finally {
    globalThis.fetch = originalFetch;
    delete globalThis.__modelPreflightHookHost;
  }
});

test("mounted evidence treats malformed optional build metadata as unavailable", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => Response.json([{
    ...retained(modelA), runtime_version: { private_text: "must-not-render" },
    build: { source_revision: { private_text: "must-not-render" }, binary_sha256: { private_text: "must-not-render" } },
  }]);
  try {
    const host = createHost(modelA);
    host.render();
    await host.runEffects();
    const visible = text(host.render());
    assert.match(visible, /Retained benchmark status: exploratory report only/);
    assert.match(visible, /Runtime version unavailable; source revision unavailable; binary SHA-256 unavailable/);
    assert.doesNotMatch(visible, /must-not-render/);
  } finally {
    globalThis.fetch = originalFetch;
    delete globalThis.__modelPreflightHookHost;
  }
});

test("mounted unavailable model separates selected metadata, loaded state, inference evidence, and qualification", async () => {
  const originalFetch = globalThis.fetch;
  const calls = [];
  const syntheticSourceText = "synthetic-source-text-must-not-appear";
  const syntheticCredential = "synthetic-credential-must-not-appear";
  globalThis.fetch = async (input, init = {}) => {
    calls.push([String(input), init.method]);
    if (String(input) === "/api/v1/models/evaluations") return Response.json([]);
    if (String(input).startsWith("/api/v1/models/evaluations/preflight?")) return Response.json({
      scope: "read_only_metadata_only", inference_attempted: false, qualification_status: "NOT_QUALIFIED",
      model_name: modelA.name, requested_model_digest: modelA.digest,
      runtime_available: false, installed: false, residency_known: false, resident: false,
      observed_at: "2026-11-08T12:00:00Z", blockers: ["local_runtime_metadata_unavailable", "selected_model_name_not_installed"],
      oracle_sha256: oracleDigest,
      dataset: { classification: "synthetic_only", version: "synthetic-contract-proposals-v3-candidate",
        sha256: corpusDigest, total_cases: 52 },
      source_text: syntheticSourceText, credential: syntheticCredential,
    });
    throw new Error("unexpected synthetic preflight request");
  };
  try {
    const host = createHost(modelA);
    host.render();
    await host.runEffects();
    const check = nodes(host.render(), (node) => node.type === "button" && text(node).includes("Check model status"))[0];
    check.props.onClick();
    await flush();
    const visible = text(host.render());
    assert.match(visible, /Selection metadata: .*synthetic-local-a.*selected digest only/);
    assert.match(visible, /Loaded model: unavailable for this exact digest/);
    assert.match(visible, /Inference run: no completed exact-model session report/);
    assert.match(visible, /Qualification: NOT QUALIFIED/);
    assert.doesNotMatch(visible, /synthetic-source-text-must-not-appear|synthetic-credential-must-not-appear/);
    assert.ok(calls.every(([url, method]) => method === "GET" && url.startsWith("/api/v1/models/evaluations")),
      "a status check must not send a prompt or write to a provider");
  } finally {
    globalThis.fetch = originalFetch;
    delete globalThis.__modelPreflightHookHost;
  }
});

test("mounted inconsistent residency metadata cannot claim the selected digest is loaded", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (input) => String(input) === "/api/v1/models/evaluations"
    ? Response.json([])
    : Response.json({
      scope: "read_only_metadata_only", inference_attempted: false, qualification_status: "NOT_QUALIFIED",
      model_name: modelA.name, requested_model_digest: modelA.digest,
      runtime: "synthetic-local", runtime_available: true, runtime_version: "synthetic-v1",
      installed: false, installed_model_digest: "e".repeat(64), residency_known: true, resident: true,
      observed_at: "2026-11-08T12:00:00Z", blockers: ["selected_model_digest_changed"],
      oracle_sha256: oracleDigest,
      dataset: { classification: "synthetic_only", version: "synthetic-contract-proposals-v3-candidate",
        sha256: corpusDigest, total_cases: 52 },
    });
  try {
    const host = createHost(modelA);
    host.render();
    await host.runEffects();
    nodes(host.render(), (node) => node.type === "button" && text(node).includes("Check model status"))[0].props.onClick();
    await flush();
    const visible = text(host.render());
    assert.match(visible, /Loaded model: unavailable for this exact digest/);
    assert.doesNotMatch(visible, /synthetic-local-a · loaded/);
    assert.match(visible, /Qualification: NOT QUALIFIED/);
  } finally {
    globalThis.fetch = originalFetch;
    delete globalThis.__modelPreflightHookHost;
  }
});
