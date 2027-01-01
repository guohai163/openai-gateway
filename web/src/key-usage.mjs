export const exampleModel = "gpt-6-luna";

// Text and audio parts can appear in either order. Only decode an audio part.
export const extractLyriaAudio = `(
  audio=$(jq -er 'first(
    .candidates[0].content.parts[]?.inlineData
    | select(.mimeType // "" | startswith("audio/"))
    | .data | select(length > 0)
  ) // error("No audio in lyria.json")' lyria.json) &&
    printf '%s' "$audio" | base64 -d > lyria.mp3
)`;

const imagePrompt = "A watercolor painting of an otter sitting on a cloud";
const musicPrompt =
  "Compose a short original instrumental piece with gentle piano, warm bass and brushed drums.";
const bailianImageModels = new Set([
  "qwen-image-3.0-pro",
  "qwen-image-3.0",
  "qwen-image-2.1-pro",
  "qwen-image-2.1-turbo",
]);
const openAIModerationModels = new Set([
  "omni-moderation-latest",
  "omni-moderation-2024-09-26",
  "text-moderation-latest",
  "text-moderation-stable",
]);
const openAICompatiblePaths = {
  responses: "/v1/responses",
  chat: "/v1/chat/completions",
  embeddings: "/v1/embeddings",
  moderations: "/v1/moderations",
  image: "/v1/images/generations",
};

/**
 * @typedef {"responses" | "chat" | "embeddings" | "moderations" | "image" | "gemini" | "geminiImage" | "geminiMusic"} CurlTemplate
 * @typedef {{model: string, platform: string, methods?: string[], capabilities?: string[]}} CatalogModel
 */

/** @param {CatalogModel} entry @returns {CurlTemplate | null} */
function modelTemplate({ model, platform, methods, capabilities }) {
  if (platform === "gemini") {
    const id = model.replace(/^models\//, "");
    if (!/^[a-z0-9][a-zA-Z0-9_.-]*$/.test(id)) return null;
    if (methods?.length && !methods.includes("generateContent")) return null;
    if (/^lyria(?:-|$)/.test(id))
      return /-realtime(?:-|$)/.test(id) ? null : "geminiMusic";
    if (/^gemini-.*-image(?:-|$)/.test(id)) return "geminiImage";
    if (
      /^gemini-(?:embedding|robotics)(?:-|$)|-(?:tts|live|audio|deep-research|computer-use)(?:-|$)/.test(
        id,
      )
    )
      return null;
    return methods?.includes("generateContent") || /^gemini-/.test(id)
      ? "gemini"
      : null;
  }

  if (platform === "bailian") {
    if (bailianImageModels.has(model)) return "image";
    if (capabilities?.length) {
      if (capabilities.includes("TR")) return "embeddings";
      return capabilities.includes("TG") ? "chat" : null;
    }
    // Previously synced catalogs may contain only the model ID.
    if (/^text-embedding-v\d+$|^qwen[\d.]+-text-embedding(?:-|$)/.test(model))
      return "embeddings";
    if (/-(?:tts|asr|realtime|audio|translate)(?:-|$)/.test(model)) return null;
    return /^(?:qwen(?:[\d.]+)?-(?:turbo|plus|max|flash|coder)(?:-|$)|deepseek-(?:v\d|r\d))/.test(
      model,
    )
      ? "chat"
      : null;
  }

  if (platform === "openai") {
    if (openAIModerationModels.has(model)) return "moderations";
    if (/^text-embedding-/.test(model)) return "embeddings";
    if (
      /^(?:gpt-image-|dall-e-[23](?:-|$))/.test(model) ||
      model === "chatgpt-image-latest"
    )
      return "image";
    const id = model.startsWith("ft:") ? model.split(":")[1] : model;
    if (
      /(?:^|-)(?:audio|transcribe|tts|realtime|instruct|deep-research|search)(?:-|$)/.test(
        id,
      )
    )
      return null;
    if (/^(?:gpt-3\.5-turbo(?:-|$)|chat-latest$)/.test(id)) return "chat";
    if (/^(?:gpt-[4-9]|o[1-9])(?:[.-]|$)/.test(id)) return "responses";
  }
  return null;
}

/**
 * @param {CatalogModel[]} rows
 * @returns {{model: string, template: CurlTemplate | null}[]}
 */
export function getCurlExampleModels(rows) {
  /** @type {Map<string, Set<CurlTemplate | null>>} */
  const byModel = new Map();
  for (const entry of rows) {
    const model =
      entry.platform === "gemini"
        ? `models/${entry.model.replace(/^models\//, "")}`
        : entry.model;
    if (!byModel.has(model)) byModel.set(model, new Set());
    byModel.get(model)?.add(modelTemplate(entry));
  }
  return Array.from(byModel, ([model, templates]) => {
    // Moderations routes only to OpenAI, even when another provider lists the ID.
    if (templates.has("moderations")) return { model, template: "moderations" };
    if (templates.size === 1) return { model, template: [...templates][0] };
    // OpenAI and Bailian share the /v1 pool. Plain chat works for either
    // provider when they both offer the same conversational model ID.
    const sharedChat =
      templates.size === 2 &&
      templates.has("responses") &&
      templates.has("chat") &&
      !/-(?:codex|pro)(?:-|$)/.test(model);
    return {
      model,
      template: sharedChat ? "chat" : null,
    };
  });
}

function shellQuote(value) {
  return "'" + String(value).replaceAll("'", "'\\''") + "'";
}

/** @param {string} origin @param {string} model @param {string} key @param {CurlTemplate} template */
export function buildCurlExample(origin, model, key, template) {
  const id = model.trim();
  const gemini =
    template === "gemini" ||
    template === "geminiImage" ||
    template === "geminiMusic";
  const path = gemini
    ? `/v1beta/models/${encodeURIComponent(id.replace(/^models\//, ""))}:generateContent`
    : openAICompatiblePaths[template];
  const endpoint = origin.replace(/\/$/, "") + path;
  const header = gemini ? "X-Goog-Api-Key: " : "Authorization: Bearer ";
  const authorization = key.trim()
    ? shellQuote(header + key.trim())
    : `"${header}$GATEWAY_API_KEY"`;
  let payload;
  switch (template) {
    case "chat":
      payload = { model: id, messages: [{ role: "user", content: "hi" }] };
      break;
    case "image":
      payload = { model: id, prompt: imagePrompt };
      break;
    case "gemini":
    case "geminiMusic": {
      const text = template === "geminiMusic" ? musicPrompt : "hi";
      payload = { contents: [{ parts: [{ text }] }] };
      break;
    }
    case "geminiImage":
      payload = {
        contents: [
          {
            parts: [
              { text: `Generate an image of ${imagePrompt.toLowerCase()}` },
            ],
          },
        ],
        generationConfig: { responseModalities: ["TEXT", "IMAGE"] },
      };
      break;
    default:
      payload = { model: id, input: "hi" };
  }
  const body = JSON.stringify(payload, null, 2);
  return [
    `curl --request POST ${shellQuote(endpoint)} \\`,
    `  --header ${authorization} \\`,
    "  --header 'Content-Type: application/json' \\",
    ...(template === "geminiMusic"
      ? [
          "  --max-time 300 --output lyria.json --write-out 'HTTP %{http_code}\\n' \\",
        ]
      : []),
    `  --data-raw ${shellQuote(body)}`,
  ].join("\n");
}
