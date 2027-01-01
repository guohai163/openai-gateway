import test from "node:test";
import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  buildCurlExample,
  exampleModel,
  extractLyriaAudio,
  getCurlExampleModels,
} from "../src/key-usage.mjs";

function curlArguments(command) {
  // Capture curl's arguments locally; never make a network request.
  const shim = 'curl() { printf "%s\\0" "$@"; }\n';
  return execFileSync("sh", ["-c", shim + command], {
    encoding: "utf8",
    env: { ...process.env, GATEWAY_API_KEY: "gk-ai-test-from-environment" },
  })
    .split("\0")
    .slice(0, -1);
}

test("copyable example uses the current gateway, requested model and hi input", () => {
  const args = curlArguments(
    buildCurlExample(
      "https://openai.dev",
      exampleModel,
      "gk-ai-example-key",
      "responses",
    ),
  );
  assert.equal(exampleModel, "gpt-6-luna");
  assert.ok(args.includes("https://openai.dev/v1/responses"));
  assert.ok(args.includes("Authorization: Bearer gk-ai-example-key"));
  assert.ok(args.includes("Content-Type: application/json"));
  assert.deepEqual(JSON.parse(args[args.indexOf("--data-raw") + 1]), {
    model: "gpt-6-luna",
    input: "hi",
  });
});

test("saved-key help supports an environment variable without inventing a secret", () => {
  const command = buildCurlExample(
    "https://gateway.example/",
    "gpt-4.1",
    "",
    "responses",
  );
  assert.ok(command.includes("$GATEWAY_API_KEY"));
  const args = curlArguments(command);
  assert.ok(args.includes("Authorization: Bearer gk-ai-test-from-environment"));
  assert.ok(args.includes("https://gateway.example/v1/responses"));
});

test("quotes and shell expressions in fields remain literal curl arguments", () => {
  const model = "model'$(printf unexpected)";
  const key = "gk-ai-test'$(printf unexpected)";
  const args = curlArguments(
    buildCurlExample("https://gateway.example", model, key, "responses"),
  );
  assert.ok(args.includes(`Authorization: Bearer ${key}`));
  assert.deepEqual(JSON.parse(args[args.indexOf("--data-raw") + 1]), {
    model,
    input: "hi",
  });
});

test("catalog model type chooses the endpoint, auth header and minimal payload", () => {
  const prompt = "A watercolor painting of an otter sitting on a cloud";
  const cases = [
    {
      entry: { model: "gpt-6-luna", platform: "openai" },
      path: "/v1/responses",
      body: { model: "gpt-6-luna", input: "hi" },
    },
    {
      entry: {
        model: "qwen4-max",
        platform: "bailian",
        capabilities: ["TG", "VU"],
      },
      path: "/v1/chat/completions",
      body: { model: "qwen4-max", messages: [{ role: "user", content: "hi" }] },
    },
    {
      entry: { model: "text-embedding-3-small", platform: "openai" },
      path: "/v1/embeddings",
      body: { model: "text-embedding-3-small", input: "hi" },
    },
    {
      entry: { model: "omni-moderation-latest", platform: "openai" },
      path: "/v1/moderations",
      body: { model: "omni-moderation-latest", input: "hi" },
    },
    {
      entry: {
        model: "qwen3.7-text-embedding",
        platform: "bailian",
        capabilities: ["TR"],
      },
      path: "/v1/embeddings",
      body: { model: "qwen3.7-text-embedding", input: "hi" },
    },
    {
      entry: { model: "gpt-image-2.5-flare", platform: "openai" },
      path: "/v1/images/generations",
      body: { model: "gpt-image-2.5-flare", prompt },
    },
    {
      entry: {
        model: "qwen-image-3.0-pro",
        platform: "bailian",
        capabilities: ["IG"],
      },
      path: "/v1/images/generations",
      body: { model: "qwen-image-3.0-pro", prompt },
    },
    {
      entry: { model: "models/gemini-3.8-flash", platform: "gemini" },
      path: "/v1beta/models/gemini-3.8-flash:generateContent",
      body: { contents: [{ parts: [{ text: "hi" }] }] },
    },
    {
      entry: {
        model: "gemini-3.1-flash-image",
        platform: "gemini",
        methods: ["generateContent"],
      },
      path: "/v1beta/models/gemini-3.1-flash-image:generateContent",
      body: {
        contents: [
          { parts: [{ text: `Generate an image of ${prompt.toLowerCase()}` }] },
        ],
        generationConfig: { responseModalities: ["TEXT", "IMAGE"] },
      },
    },
  ];
  for (const { entry, path, body } of cases) {
    const [{ model, template }] = getCurlExampleModels([entry]);
    assert.ok(template, entry.model);
    const args = curlArguments(
      buildCurlExample("https://gateway.example/", model, "", template),
    );
    assert.ok(args.includes(`https://gateway.example${path}`), model);
    const header =
      entry.platform === "gemini" ? "X-Goog-Api-Key:" : "Authorization: Bearer";
    assert.ok(args.includes(`${header} gk-ai-test-from-environment`), model);
    assert.deepEqual(
      JSON.parse(args[args.indexOf("--data-raw") + 1]),
      body,
      model,
    );
  }
});

test("Lyria uses the music prompt and saves the Gemini response for decoding", () => {
  const options = getCurlExampleModels([
    { model: "models/lyria-4", platform: "gemini" },
    { model: "lyria-4", platform: "gemini", methods: ["generateContent"] },
    { model: "lyria-3.5", platform: "gemini", methods: ["generateContent"] },
    { model: "models/lyria-3-clip-preview", platform: "gemini" },
  ]);
  assert.deepEqual(
    options.map(({ model }) => model),
    ["models/lyria-4", "models/lyria-3.5", "models/lyria-3-clip-preview"],
  );
  for (const { model, template } of options) {
    assert.equal(template, "geminiMusic");
    for (const key of ["", "gk-ai-music"]) {
      const args = curlArguments(
        buildCurlExample("https://gateway.example/", model, key, template),
      );
      assert.ok(
        args.includes(
          `https://gateway.example/v1beta/${model}:generateContent`,
        ),
      );
      assert.ok(
        args.includes(
          `X-Goog-Api-Key: ${key || "gk-ai-test-from-environment"}`,
        ),
      );
      assert.equal(args[args.indexOf("--output") + 1], "lyria.json");
      const payload = JSON.parse(args[args.indexOf("--data-raw") + 1]);
      assert.match(payload.contents[0].parts[0].text, /instrumental/i);
      assert.equal(payload.model, undefined);
    }
  }
});

test("Lyria extraction skips non-audio parts and preserves the file when audio is absent", (t) => {
  if (spawnSync("sh", ["-c", "command -v jq && command -v base64"]).status)
    return t.skip("MP3 extraction requires jq and base64");

  const cwd = mkdtempSync(join(tmpdir(), "lyria-"));
  t.after(() => rmSync(cwd, { recursive: true, force: true }));
  const mp3 = join(cwd, "lyria.mp3");
  function extract(parts) {
    const response = { candidates: [{ content: { parts } }] };
    writeFileSync(join(cwd, "lyria.json"), JSON.stringify(response));
    return spawnSync("sh", ["-c", extractLyriaAudio], {
      cwd,
      encoding: "utf8",
    });
  }
  const text = { text: "Song plan" };
  const image = { inlineData: { mimeType: "image/jpeg", data: "AQ==" } };
  const bytes = Buffer.from([0xff, 0xfb, 0x00, 0x41]);
  const audio = {
    inlineData: { mimeType: "audio/mpeg", data: bytes.toString("base64") },
  };
  const success = extract([text, image, audio]);
  assert.equal(success.status, 0, success.stderr);
  assert.deepEqual(readFileSync(mp3), bytes);
  const missing = extract([text, image]);
  assert.notEqual(missing.status, 0);
  assert.match(missing.stderr, /No audio/);
  assert.deepEqual(readFileSync(mp3), bytes);
});

test("models without a compatible request get no template", () => {
  const options = getCurlExampleModels([
    { model: "gpt-realtime", platform: "openai" },
    { model: "qwen3-vl-embedding", platform: "bailian", capabilities: ["ME"] },
    { model: "wan2.7-image", platform: "bailian", capabilities: ["IG"] },
    { model: "gemini-embedding-001", platform: "gemini" },
    { model: "models/lyria-realtime-exp", platform: "gemini" },
    { model: "lyria-4", platform: "gemini", methods: ["predict"] },
    { model: "lyria-3.5", platform: "openai" },
    {
      model: "gemini-2.5-flash",
      platform: "gemini",
      methods: ["embedContent"],
    },
    {
      model: "imagen-4.0-generate-001",
      platform: "gemini",
      methods: ["predict"],
    },
  ]);
  assert.equal(options.length, 9);
  assert.ok(options.every(({ template }) => template === null));
});

test("deduplicates catalog aliases and chooses a common route for shared model IDs", () => {
  assert.deepEqual(
    getCurlExampleModels([
      { model: "gpt-4.1", platform: "openai" },
      { model: "gpt-4.1", platform: "bailian", capabilities: ["TG"] },
      { model: "omni-moderation-latest", platform: "openai" },
      { model: "omni-moderation-latest", platform: "bailian" },
      { model: "gemini-3.8-flash", platform: "gemini" },
      {
        model: "models/gemini-3.8-flash",
        platform: "gemini",
        methods: ["generateContent"],
      },
    ]),
    [
      { model: "gpt-4.1", template: "chat" },
      { model: "omni-moderation-latest", template: "moderations" },
      { model: "models/gemini-3.8-flash", template: "gemini" },
    ],
  );
});
