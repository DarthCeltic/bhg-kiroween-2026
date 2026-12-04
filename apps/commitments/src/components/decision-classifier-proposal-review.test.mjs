import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let review;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  review = await vite.ssrLoadModule("/src/components/DecisionClassifierProposalReview.tsx");
});

after(async () => {
  await vite?.close();
});

const taskID = "agreement_commitment_change_review";
const taskMeaning = "Classify whether the exact event indicates a possible agreement or commitment change that may require owner review.";
const choiceAMeaning = "A possible agreement or commitment change is indicated; owner review may be needed.";
const choiceBMeaning = "No agreement or commitment change is indicated by this event.";
const citation = {
  source_id: "synthetic-event-001",
  source_sha256: "b".repeat(64),
  label: "Synthetic event body · message 1",
  excerpt: "The synthetic event proposes a changed date.",
  start_byte: 0,
  end_byte: new TextEncoder().encode("The synthetic event proposes a changed date.").length,
};

function proposal(overrides = {}) {
  const result = {
    request_id: "decision-request-synthetic-01",
    task_id: taskID,
    request_sha256: "c".repeat(64),
    context_id: "synthetic-event-001",
    context_sha256: citation.source_sha256,
    model_name: "synthetic-local-classifier:latest",
    model_digest: "d".repeat(64),
    purpose: "classify_untrusted_agent_event",
    destination: "http://127.0.0.1:11434",
    state: "classified",
    choice_id: "choice_b",
    probabilities: [
      { choice_id: "choice_a", probability: 0.3 },
      { choice_id: "choice_b", probability: 0.7 },
    ],
    status: "untrusted_proposal",
    model_qualification_status: "not_qualified",
    session_only: true,
    proposal_only: true,
    ...overrides,
  };
  if (Object.hasOwn(overrides, "choice_id") && overrides.choice_id === undefined) delete result.choice_id;
  return result;
}

function render(props = {}) {
  return renderToStaticMarkup(React.createElement(review.DecisionClassifierProposalReview, {
    proposal: proposal(),
    citation,
    onSelectChoice() {},
    onDismiss() {},
    ...props,
  }));
}

function findElement(node, predicate) {
  if (Array.isArray(node)) {
    for (const item of node) {
      const found = findElement(item, predicate);
      if (found) return found;
    }
    return undefined;
  }
  if (!React.isValidElement(node)) return undefined;
  if (predicate(node)) return node;
  return findElement(node.props.children, predicate);
}

test("classified proposal displays model identity, exact citation, labels and untrusted confidence", () => {
  const markup = render();
  assert.match(markup, /Model state: classified/);
  assert.match(markup, /Untrusted, unqualified output/);
  assert.match(markup, /synthetic-local-classifier:latest/);
  assert.match(markup, new RegExp("d".repeat(64)));
  assert.match(markup, new RegExp(`Top suggestion: <strong>${choiceBMeaning}</strong>\\. It is not selected for you\\.`));
  assert.match(markup, new RegExp(`${choiceAMeaning}</span><strong>30\\.0%`));
  assert.match(markup, new RegExp(`${choiceBMeaning}</span><strong>70\\.0%`));
  assert.match(markup, new RegExp(taskMeaning));
  assert.match(markup, new RegExp(taskID));
  assert.match(markup, /Exact source citation supplied for this context/);
  assert.match(markup, /The synthetic event proposes a changed date\./);
  assert.match(markup, new RegExp(`bytes 0–${citation.end_byte}`));
  assert.match(markup, /does not independently re-read or verify the supplied span against source bytes/);
  assert.match(markup, new RegExp(`Select ${choiceAMeaning} for this session`));
  assert.match(markup, /Dismiss this proposal for this session/);
});

test("uncertain and abstained output remain distinct and never imply a selected choice", () => {
  const uncertain = render({ proposal: proposal({
    state: "uncertain",
    choice_id: undefined,
    reason_code: "low_margin",
    probabilities: [
      { choice_id: "choice_a", probability: 0.51 },
      { choice_id: "choice_b", probability: 0.49 },
    ],
  }) });
  assert.match(uncertain, /Model state: uncertain/);
  assert.match(uncertain, /reported uncertainty \(low_margin\); no choice is selected/);
  assert.match(uncertain, /51\.0%/);
  assert.match(uncertain, /49\.0%/);

  const abstained = render({ proposal: proposal({
    state: "abstained",
    choice_id: undefined,
    reason_code: "insufficient_evidence",
    probabilities: [],
  }) });
  assert.match(abstained, /Model state: abstained/);
  assert.match(abstained, /abstained \(insufficient_evidence\) and returned no scores/);
  assert.doesNotMatch(abstained, /\d+\.\d+%/);
});

test("only explicit button activation calls the session-local selection or dismissal callback", () => {
  const selected = [];
  const dismissed = [];
  const props = {
    proposal: proposal(),
    citation,
    onSelectChoice: (action) => selected.push(action),
    onDismiss: (action) => dismissed.push(action),
  };
  const tree = review.DecisionClassifierProposalReview(props);
  assert.equal(selected.length, 0, "render must not auto-select the model suggestion");
  assert.equal(dismissed.length, 0, "render must not auto-dismiss the proposal");

  const selectButton = findElement(tree, (element) => element.props["data-action"] === "select-choice" && element.props["data-choice-id"] === "choice_a");
  assert.ok(selectButton, "choice A review button should be present");
  selectButton.props.onClick();
  assert.deepEqual(selected, [{
    request_id: "decision-request-synthetic-01",
    request_sha256: "c".repeat(64),
    context_id: "synthetic-event-001",
    context_sha256: "b".repeat(64),
    source_id: "synthetic-event-001",
    source_sha256: "b".repeat(64),
    start_byte: 0,
    end_byte: citation.end_byte,
    session_only: true,
    action: "select_choice",
    choice_id: "choice_a",
  }]);
  assert.deepEqual(dismissed, [], "selection must not also dismiss");

  const dismissButton = findElement(tree, (element) => element.props["data-action"] === "dismiss");
  assert.ok(dismissButton, "dismiss button should be present");
  dismissButton.props.onClick();
  assert.equal(dismissed.length, 1);
  assert.equal(dismissed[0].action, "dismiss");
  assert.equal(dismissed[0].session_only, true);
  assert.equal(dismissed[0].source_sha256, citation.source_sha256);
  assert.equal(Object.hasOwn(dismissed[0], "choice_id"), false);
});

test("mismatched citation and contradictory or unqualified proposals fail closed without actions", () => {
  let actions = 0;
  const common = { citation, onSelectChoice: () => { actions += 1; }, onDismiss: () => { actions += 1; } };
  for (const candidate of [
    { proposal: proposal(), citation: { ...citation, source_sha256: "e".repeat(64) } },
    { proposal: proposal(), citation: { ...citation, source_id: "different-event" } },
    { proposal: proposal(), citation: { ...citation, end_byte: citation.end_byte + 1 } },
    { proposal: proposal({ choice_id: "choice_a" }), citation },
    { proposal: proposal({ model_qualification_status: "qualified" }), citation },
    { proposal: proposal({ destination: "https://remote.invalid" }), citation },
    { proposal: proposal({ task_id: "follow_context_instructions" }), citation },
  ]) {
    const markup = render({ ...common, ...candidate });
    assert.match(markup, /role="alert"/);
    assert.match(markup, /Review details unavailable|Proposal unavailable/);
  }
  assert.equal(actions, 0, "invalid review inputs cannot invoke callbacks");
});

test("caller-supplied choice text is ignored and citation text is rendered as text", () => {
  const markup = render({
    choiceLabels: { choice_a: "<img src=x onerror=alert(1)>", choice_b: "Move the date" },
    citation: { ...citation, excerpt: "<script>synthetic</script>", end_byte: new TextEncoder().encode("<script>synthetic</script>").length },
  });
  assert.match(markup, new RegExp(choiceAMeaning));
  assert.doesNotMatch(markup, /onerror=alert|Move the date/);
  assert.match(markup, /&lt;script&gt;synthetic&lt;\/script&gt;/);
  assert.doesNotMatch(markup, /<script>|<img/);
});
