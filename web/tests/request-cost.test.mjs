import assert from "node:assert/strict";
import test, { after } from "node:test";
import { fileURLToPath } from "node:url";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";
import { messages } from "../src/i18n.mjs";

const vite = await createServer({
  root: fileURLToPath(new URL("../", import.meta.url)),
  configFile: false,
  server: { middlewareMode: true, ws: false, watch: null },
  optimizeDeps: { noDiscovery: true },
});
after(() => vite.close());
const { RequestCost } = await vite.ssrLoadModule("/src/RequestUsage.tsx");

const row = {
  platform: "gemini",
  pricing_status: "unknown",
  total_cost: null,
  pricing_snapshot: { reasons: ["price_missing_or_stale"] },
  current_price_estimate: {
    input_cost: "0.012",
    output_cost: "0.075",
    cached_input_cost: "0.002",
    total_cost: "0.087",
    input_price: "1",
    output_price: "5",
    cached_input_price: "0.2",
  },
};

function render(changes = {}, locale = "en") {
  return renderToStaticMarkup(
    createElement(RequestCost, {
      row: { ...row, ...changes },
      locale,
      t: (key) => messages[locale][key],
    }),
  );
}

test("Gemini historical estimates show current rates separately from recorded spending", () => {
  for (const locale of ["en", "zh"]) {
    const html = render({}, locale);
    const t = messages[locale];
    assert.ok(html.includes(t.currentPriceEstimate));
    assert.ok(html.includes(t.currentPriceEstimateHint));
    assert.ok(!html.includes(t.costEstimateHint));
    assert.ok(!html.includes(t.price_missing_or_stale));
    assert.match(html, /≈ [^<]*0\.087</);
  }
  const html = render();
  for (const value of [
    "$0.012",
    "$0.075",
    "$0.002",
    "$1.00 / 1M",
    "$5.00 / 1M",
    "$0.20 / 1M",
  ])
    assert.ok(html.includes(value));
});

test("current rates never replace recorded, partial, duplicate or unrelated costs", () => {
  for (const [changes, expected] of [
    [{ pricing_status: "estimated", total_cost: "0.015" }, "$0.015"],
    [{ total_cost: "0" }, "$0.00"],
    [{ pricing_status: "partial", output_cost: "0.02" }, "$0.02"],
    [{ pricing_status: "duplicate" }, messages.en.usage_duplicate],
    [{ platform: "openai" }, messages.en.costUnavailable],
    [{ current_price_estimate: null }, messages.en.price_missing_or_stale],
  ]) {
    const html = render(changes);
    assert.ok(html.includes(expected));
    assert.ok(!html.includes(messages.en.currentPriceEstimate));
    assert.ok(!html.includes("$0.087"));
  }
});
