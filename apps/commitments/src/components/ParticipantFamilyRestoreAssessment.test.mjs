import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
let restore;

before(async () => {
  vite = await createServer({
    configFile: "vite.config.ts",
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true, ws: false },
  });
  restore = await vite.ssrLoadModule("/src/components/ParticipantFamilyRestoreAssessment.tsx");
});

after(async () => {
  await vite?.close();
});

const digestA = "a".repeat(64);
const digestB = "b".repeat(64);

function participantCandidate(overrides = {}) {
  return {
    participant_id: "adult-synth-recipient-a",
    compartment_id: "fcomp-synth-recipient-a",
    revision: 12,
    backup_reference: "backup-synth-family-12",
    manifest_sha256: digestA,
    history_chain_reference: "history-synth-checkpoint-12",
    history_chain_status: "complete",
    items: [{
      item_reference: "fitem-synth-appointment-1",
      version: 3,
      content_sha256: digestB,
      source_reference: "source-synth-record-1",
      source_sha256: digestA,
    }],
    ...overrides,
  };
}

function participantCheckpoint(overrides = {}) {
  return {
    participant_id: "adult-synth-recipient-a",
    compartment_id: "fcomp-synth-recipient-a",
    revision: 12,
    deletion_checkpoint_status: "current",
    deleted_item_references: [],
    ...overrides,
  };
}

function renderAssessment(candidate, checkpoint) {
  return renderToStaticMarkup(React.createElement(restore.ParticipantFamilyRestoreAssessment, {
    candidate,
    currentCheckpoint: checkpoint,
  }));
}

test("complete synthetic participant evidence remains quarantined with activation disabled", () => {
  const assessment = restore.assessParticipantFamilyRestore(participantCandidate(), participantCheckpoint());
  assert.equal(assessment.state, "synthetic_evidence_complete");
  assert.equal(assessment.provenance_status, "complete");
  assert.deepEqual(assessment.source_relationships, [{
    item_reference: "fitem-synth-appointment-1",
    source_reference: "source-synth-record-1",
    status: "unverified",
  }]);
  assert.equal(assessment.deletion_checkpoint_status, "current");
  assert.equal(assessment.activation_allowed, false);
  assert.deepEqual(assessment.blockers, []);

  const markup = renderAssessment(participantCandidate(), participantCheckpoint());
  assert.match(markup, /Synthetic evidence fields complete/);
  assert.match(markup, /adult-synth-recipient-a/);
  assert.match(markup, /fcomp-synth-recipient-a/);
  assert.match(markup, /Provenance fields<\/dt><dd>complete/);
  assert.match(markup, /Source relationship<\/dt><dd>unverified/);
  assert.match(markup, /source-synth-record-1/);
  assert.match(markup, /relationship is unverified/);
  assert.match(markup, /No separately hashed quote or provenance object was supplied/);
  assert.match(markup, /Activation<\/dt><dd>Disabled/);
  assert.match(markup, /does not authenticate archive origin/);
  assert.doesNotMatch(markup, /<button|Restore now|Activate restore/);
});

test("missing item source provenance blocks the participant backup visibly", () => {
  const candidate = participantCandidate({
    items: [{
      item_reference: "fitem-synth-appointment-1",
      version: 3,
      content_sha256: digestB,
      source_reference: "",
      source_sha256: "",
    }],
  });
  const assessment = restore.assessParticipantFamilyRestore(candidate, participantCheckpoint());
  assert.equal(assessment.state, "blocked");
  assert.equal(assessment.provenance_status, "incomplete");
  assert.equal(assessment.activation_allowed, false);
  assert.ok(assessment.blockers.some((blocker) => /incomplete source provenance/.test(blocker)));

  const markup = renderAssessment(candidate, participantCheckpoint());
  assert.match(markup, /Blocked.*remains quarantined/);
  assert.match(markup, /Provenance fields<\/dt><dd>incomplete/);
  assert.match(markup, /incomplete source provenance/);
  assert.match(markup, /Activation<\/dt><dd>Disabled/);
});

test("checkpoint freshness and participant scope failures keep the candidate quarantined", () => {
  const cases = [
    [participantCheckpoint({ deletion_checkpoint_status: "missing" }), /checkpoint is missing; freshness is not established/],
    [participantCheckpoint({ deletion_checkpoint_status: "stale" }), /checkpoint is stale; freshness is not established/],
    [participantCheckpoint({ deletion_checkpoint_status: "not_qualified" }), /checkpoint is not_qualified; freshness is not established/],
    [participantCheckpoint({ participant_id: "adult-synth-recipient-b" }), /does not match the current checkpoint participant/],
    [participantCheckpoint({ compartment_id: "fcomp-synth-recipient-b" }), /does not match the current checkpoint compartment/],
    [participantCheckpoint({ revision: 11 }), /candidate revision is stale relative to the current checkpoint/],
  ];

  for (const [checkpoint, blockerPattern] of cases) {
    const assessment = restore.assessParticipantFamilyRestore(participantCandidate(), checkpoint);
    assert.equal(assessment.state, "blocked");
    assert.equal(assessment.activation_allowed, false);
    assert.ok(assessment.blockers.some((blocker) => blockerPattern.test(blocker)), String(blockerPattern));
    const markup = renderAssessment(participantCandidate(), checkpoint);
    assert.match(markup, /Blocked.*remains quarantined/);
    assert.match(markup, /Activation<\/dt><dd>Disabled/);
    assert.doesNotMatch(markup, /<button|Restore now|Activate restore/);
  }
});

test("distinct item and source digests remain unverified while history and deletion conflicts block", () => {
  const distinctDigests = restore.assessParticipantFamilyRestore(participantCandidate(), participantCheckpoint());
  const deletedCandidate = restore.assessParticipantFamilyRestore(participantCandidate(), participantCheckpoint({
    deleted_item_references: ["fitem-synth-appointment-1"],
  }));
  const changedHistory = participantCandidate({ history_chain_status: "contradictory" });
  const historyAssessment = restore.assessParticipantFamilyRestore(changedHistory, participantCheckpoint());

  assert.equal(distinctDigests.state, "synthetic_evidence_complete");
  assert.equal(distinctDigests.provenance_status, "complete");
  assert.deepEqual(distinctDigests.blockers, []);
  assert.equal(distinctDigests.source_relationships[0].source_reference, "source-synth-record-1");
  assert.equal(distinctDigests.source_relationships[0].status, "unverified");
  assert.equal(deletedCandidate.state, "blocked");
  assert.ok(deletedCandidate.blockers.some((blocker) => /recorded as deleted/.test(blocker)));
  assert.equal(historyAssessment.state, "blocked");
  assert.equal(historyAssessment.provenance_status, "incomplete");
  assert.ok(historyAssessment.blockers.some((blocker) => /history-chain evidence is incomplete or contradictory/.test(blocker)));

  const markup = renderAssessment(participantCandidate(), participantCheckpoint({
    deleted_item_references: ["fitem-synth-appointment-1"],
  }));
  assert.match(markup, /source-synth-record-1/);
  assert.match(markup, /relationship is unverified/);
  assert.match(markup, /recorded as deleted/);
  assert.doesNotMatch(markup, /<button|Restore now|Activate restore/);
});

test("missing or malformed item digests block independently without replacing source references", () => {
  const cases = [
    {
      name: "missing saved-item digest",
      item: { item_reference: "fitem-synth-appointment-1", version: 3, source_reference: "source-synth-record-1", source_sha256: digestA },
    },
    {
      name: "malformed saved-item digest",
      item: { item_reference: "fitem-synth-appointment-1", version: 3, content_sha256: "invalid", source_reference: "source-synth-record-1", source_sha256: digestA },
    },
    {
      name: "missing source digest",
      item: { item_reference: "fitem-synth-appointment-1", version: 3, content_sha256: digestB, source_reference: "source-synth-record-1" },
    },
    {
      name: "malformed source digest",
      item: { item_reference: "fitem-synth-appointment-1", version: 3, content_sha256: digestB, source_reference: "source-synth-record-1", source_sha256: "invalid" },
    },
  ];
  for (const { name, item } of cases) {
    const assessment = restore.assessParticipantFamilyRestore(participantCandidate({ items: [item] }), participantCheckpoint());
    assert.equal(assessment.state, "blocked", name);
    assert.equal(assessment.provenance_status, "incomplete", name);
    assert.ok(assessment.blockers.some((blocker) => /incomplete source provenance/.test(blocker)), name);
    assert.equal(assessment.source_relationships[0].source_reference, "source-synth-record-1", name);
    assert.equal(assessment.source_relationships[0].status, "unverified", name);
  }
});

test("malformed checkpoint inventory and missing provenance references are visible blockers", () => {
  const candidate = participantCandidate({
    manifest_sha256: "",
    history_chain_reference: "",
  });
  const assessment = restore.assessParticipantFamilyRestore(candidate, participantCheckpoint({
    deleted_item_references: ["fitem-synth-duplicate", "fitem-synth-duplicate"],
  }));
  assert.equal(assessment.state, "blocked");
  assert.equal(assessment.provenance_status, "incomplete");
  assert.ok(assessment.blockers.some((blocker) => /manifest digest is missing or invalid/.test(blocker)));
  assert.ok(assessment.blockers.some((blocker) => /history-chain reference is missing/.test(blocker)));
  assert.ok(assessment.blockers.some((blocker) => /deletion checkpoint item list is missing or malformed/.test(blocker)));
  assert.equal(assessment.activation_allowed, false);
});

test("a missing candidate cannot be reported as having complete provenance", () => {
  const assessment = restore.assessParticipantFamilyRestore(null, null);
  assert.equal(assessment.state, "blocked");
  assert.equal(assessment.provenance_status, "incomplete");
  assert.equal(assessment.deletion_checkpoint_status, "missing");
  assert.equal(assessment.activation_allowed, false);

  const markup = renderAssessment(null, null);
  assert.match(markup, /candidate manifest is missing or malformed/);
  assert.match(markup, /current participant deletion checkpoint is missing or malformed/);
  assert.match(markup, /Provenance fields<\/dt><dd>incomplete/);
  assert.match(markup, /Activation<\/dt><dd>Disabled/);
});
