import test from "node:test";
import assert from "node:assert/strict";
import {
  fetchAllModels,
  graceHourOptions,
  hasPreviousKey,
  isKeyExpired,
  normalizeModelSelection,
  rotationInput,
  toggleModelSelection,
  parseConcurrencyInput,
} from "../src/gateway-key-form.mjs";
import { messages } from "../src/i18n.mjs";

test("rotation submits the chosen durations regardless of browser clock skew", () => {
  const row = {
    prefix: "gk-ai-example",
    expires_at: "2026-12-31T08:00:00+08:00",
    id: "client",
  };
  const expiry = Date.parse("2026-12-31T00:00:00Z");
  assert.deepEqual(rotationInput(row, 90, 24), {
    current_prefix: row.prefix,
    expires_in_days: 90,
    grace_hours: 24,
  });
  assert.equal(rotationInput(row, 30, 0).grace_hours, 0);
  assert.equal(isKeyExpired(row.expires_at, expiry - 1), false);
  assert.equal(isKeyExpired(row.expires_at, expiry), true);
  assert.equal(isKeyExpired(null, expiry), false);
  assert.equal(
    rotationInput({ ...row, expires_at: "2000-01-01" }, 120, 168).grace_hours,
    168,
  );
});

test("the revoke action is available only during an active overlap", () => {
  const row = {
    previous_prefix: "gk-ai-older",
    previous_expires_at: "2026-12-31T00:00:00Z",
  };
  const expiry = Date.parse(row.previous_expires_at);
  assert.equal(hasPreviousKey(row, expiry - 1), true);
  assert.equal(hasPreviousKey(row, expiry), false);
  assert.equal(hasPreviousKey({}, expiry), false);
  assert.equal(
    hasPreviousKey({ ...row, previous_prefix: null }, expiry - 1),
    false,
  );
});

test("both languages cover short overlap options", () => {
  for (const hours of graceHourOptions.filter((value) => value <= 24))
    for (const dict of Object.values(messages))
      assert.ok(dict[`keyGrace${hours}h`]);
});

test("concurrency form keeps automatic, unlimited and explicit limits distinct", () => {
  assert.equal(parseConcurrencyInput(""), null);
  assert.equal(parseConcurrencyInput("  "), null);
  assert.equal(parseConcurrencyInput("0"), 0);
  assert.equal(parseConcurrencyInput("5"), 5);
  assert.equal(parseConcurrencyInput("1000"), 1000);
  for (const value of ["-1", "1.5", "1e2", "1001", "NaN"])
    assert.throws(
      () => parseConcurrencyInput(value),
      /invalid_concurrency_limit/,
    );
});

test("model options include every page and deduplicate overlapping upstream catalogs", async () => {
  const rows = Array.from({ length: 735 }, (_, i) => ({ model: `model-${i}` }));
  const pages = [rows.slice(0, 500), [...rows.slice(450, 735)]];
  const requests = [];
  const result = await fetchAllModels(async (path) => {
    requests.push(path);
    return { data: pages.shift() };
  });
  assert.deepEqual(requests, [
    "models?limit=500&offset=0",
    "models?limit=500&offset=500",
  ]);
  assert.equal(result.length, 735);
  assert.equal(result.at(-1).model, "model-734");
});

test("choosing specific models removes the all-model permission and keeps multiple choices", () => {
  let selected = toggleModelSelection(["*"], "gpt-4.1");
  selected = toggleModelSelection(selected, "gpt-4.1-mini");
  assert.deepEqual(selected, ["gpt-4.1", "gpt-4.1-mini"]);
  selected = toggleModelSelection(selected, "gpt-4.1");
  assert.deepEqual(selected, ["gpt-4.1-mini"]);
  assert.deepEqual(toggleModelSelection(selected, "*"), ["*"]);
  assert.deepEqual(toggleModelSelection(["*"], "*"), []);
});

test("saved unavailable model permissions survive reopening the editor", () => {
  assert.deepEqual(
    normalizeModelSelection(["legacy-model", "legacy-model", "gpt-4.1"]),
    ["legacy-model", "gpt-4.1"],
  );
  assert.deepEqual(normalizeModelSelection(["*", "legacy-model"]), ["*"]);
});
