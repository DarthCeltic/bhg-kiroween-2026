import assert from "node:assert/strict";
import test from "node:test";
import { resolveContinuityView } from "./continuity-route.ts";

test("Continuity opens the working shared-core app by default", () => {
  assert.equal(resolveContinuityView(""), "workbench");
  assert.equal(resolveContinuityView("?view=workbench"), "workbench");
  assert.equal(resolveContinuityView("?source=commitments"), "workbench");
});

test("the seasonal presentation preview remains available by explicit route", () => {
  assert.equal(resolveContinuityView("?view=seasonal"), "seasonal");
});
