import { useEffect, useId, useState } from "react";
import { Check, Copy, Eye, EyeOff, X } from "lucide-react";
import { formatDateTime as date } from "./date-time.mjs";
import { isKeyExpired } from "./gateway-key-form.mjs";
import {
  buildCurlExample,
  exampleModel,
  extractLyriaAudio,
  getCurlExampleModels,
} from "./key-usage.mjs";

type Props = {
  name: string;
  keyId: string;
  api: (path: string, options?: RequestInit) => Promise<any>;
  initialKey?: string;
  rotated?: boolean;
  expiresAt?: string | null;
  previousExpiresAt?: string | null;
  onRegenerated: () => void;
  onClose: () => void;
  t: (key: string) => string;
};

export function KeyUsageDialog({
  name,
  keyId,
  api,
  initialKey = "",
  rotated,
  expiresAt,
  previousExpiresAt,
  onRegenerated,
  onClose,
  t,
}: Props) {
  const [key, setKey] = useState(initialKey);
  const [model, setModel] = useState("");
  const [options, setOptions] = useState<
    ReturnType<typeof getCurlExampleModels>
  >([]);
  const [catalogStatus, setCatalogStatus] = useState<
    "loading" | "ready" | "error"
  >("loading");
  const [catalogAttempt, setCatalogAttempt] = useState(0);
  const [copyStatus, setCopyStatus] = useState("");
  const [visible, setVisible] = useState(false);
  const [keyLoading, setKeyLoading] = useState(!initialKey);
  const [keyError, setKeyError] = useState("");
  const [legacy, setLegacy] = useState(false);
  const [rotating, setRotating] = useState(false);
  const expired = isKeyExpired(expiresAt);
  const id = useId();
  const selected = options.find((option) => option.model === model);
  const commandPreview = selected?.template
    ? buildCurlExample(
        location.origin,
        selected.model,
        visible ? key : "",
        selected.template,
      )
    : "";
  const keyPath = `gateway_keys/${keyId}`;

  async function copy(value: string, target: "key" | "curl" | "audio") {
    try {
      await navigator.clipboard.writeText(value);
      setCopyStatus(target);
    } catch {
      setCopyStatus("error");
    }
  }

  useEffect(() => {
    let active = true;
    setCatalogStatus("loading");
    api(`${keyPath}/usage_models`)
      .then(({ data }) => {
        if (!active) return;
        const models = getCurlExampleModels(data);
        const first =
          models.find((item) => item.model === exampleModel && item.template) ??
          models.find((item) => item.template) ??
          models[0];
        setOptions(models);
        setModel(first?.model ?? "");
        setCatalogStatus("ready");
      })
      .catch(() => {
        if (active) setCatalogStatus("error");
      });
    return () => {
      active = false;
    };
  }, [api, keyPath, catalogAttempt]);

  useEffect(() => {
    if (initialKey) return;
    let active = true;
    api(`${keyPath}/reveal`, { method: "POST", body: "{}" })
      .then((result) => {
        if (active) {
          setKey(result.key);
          setLegacy(false);
        }
      })
      .catch((error: Error) => {
        if (active) {
          setLegacy(error.message === "key_not_recoverable");
          setKeyError(error.message);
        }
      })
      .finally(() => {
        if (active) setKeyLoading(false);
      });
    return () => {
      active = false;
    };
  }, [api, keyPath, initialKey]);

  useEffect(() => {
    const escape = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    document.addEventListener("keydown", escape);
    return () => document.removeEventListener("keydown", escape);
  }, [onClose]);

  return (
    <div className="modal-overlay">
      <section
        className="modal usage-modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby={`${id}-title`}
      >
        <div className="modal-heading">
          <div>
            <span className="eyebrow">{name}</span>
            <h2 id={`${id}-title`}>{t("keyAndUsage")}</h2>
          </div>
          <button type="button" aria-label={t("close")} onClick={onClose}>
            <X size={20} />
          </button>
        </div>
        <div className="usage-body">
          {expired ? (
            <p className="key-rotation-hint" role="status">
              {t("keyExpired")} · {t("key_rotation_required")}
            </p>
          ) : (
            rotated && (
              <div className="notice" role="status">
                <div>
                  <strong>{t("keyRotated")}</strong>
                  <br />
                  {t("newKeyExpiry").replace("{date}", date(expiresAt))}
                  <br />
                  {previousExpiresAt && !isKeyExpired(previousExpiresAt)
                    ? t("previousKeyExpiry").replace(
                        "{date}",
                        date(previousExpiresAt),
                      )
                    : t("previousKeyRevoked")}
                </div>
              </div>
            )
          )}
          {!expired && <p>{t("usageIntro")}</p>}
          <div className="usage-fields">
            <label>
              {t("usagePrivateKey")}
              <div className="key-reveal-field">
                <input
                  type={visible ? "text" : "password"}
                  value={key}
                  placeholder={keyLoading ? t("loading") : "gk-ai-..."}
                  disabled={keyLoading}
                  autoFocus={!initialKey}
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  onChange={(event) => {
                    setKey(event.target.value);
                    setCopyStatus("");
                  }}
                />
                <button
                  type="button"
                  title={t(visible ? "hideKey" : "revealKey")}
                  aria-label={t(visible ? "hideKey" : "revealKey")}
                  onClick={() => setVisible(!visible)}
                >
                  {visible ? <EyeOff size={17} /> : <Eye size={17} />}
                </button>
                <button
                  type="button"
                  autoFocus={!!initialKey}
                  disabled={!key.trim()}
                  title={t("copy")}
                  aria-label={t("copy")}
                  onClick={() => copy(key, "key")}
                >
                  <Copy size={17} />
                </button>
              </div>
              <small>{t("usageKeyHint")}</small>
              {keyError && (
                <small className={legacy ? "" : "error-hint"} role="status">
                  {t(keyError)}
                </small>
              )}
              {legacy && (
                <div className="legacy-key-actions">
                  <button
                    type="button"
                    className="secondary"
                    disabled={!key.trim() || keyLoading || rotating}
                    onClick={async () => {
                      setKeyLoading(true);
                      setKeyError("");
                      try {
                        const result = await api(`${keyPath}/reveal`, {
                          method: "POST",
                          body: JSON.stringify({ key: key.trim() }),
                        });
                        setKey(result.key);
                        setLegacy(false);
                      } catch (error) {
                        setKeyError(
                          error instanceof Error
                            ? error.message
                            : "unexpected_error",
                        );
                      } finally {
                        setKeyLoading(false);
                      }
                    }}
                  >
                    {t("rememberOriginalKey")}
                  </button>
                  <button
                    type="button"
                    className="danger-button"
                    disabled={expired || keyLoading || rotating}
                    onClick={async () => {
                      setRotating(true);
                      setKeyError("");
                      try {
                        const result = await api(`${keyPath}/rotate`, {
                          method: "POST",
                          body: "{}",
                        });
                        setKey(result.key);
                        setVisible(true);
                        setLegacy(false);
                        onRegenerated();
                      } catch (error) {
                        setKeyError(
                          error instanceof Error
                            ? error.message
                            : "unexpected_error",
                        );
                      } finally {
                        setRotating(false);
                      }
                    }}
                  >
                    {t(rotating ? "loading" : "regenerateKey")}
                  </button>
                </div>
              )}
            </label>
            <label>
              {t("model")}
              <select
                value={model}
                disabled={catalogStatus !== "ready" || !options.length}
                onChange={(event) => {
                  setModel(event.target.value);
                  setCopyStatus("");
                }}
              >
                {!options.length && <option value="">—</option>}
                {options.map(({ model }) => (
                  <option key={model} value={model}>
                    {model}
                  </option>
                ))}
              </select>
            </label>
          </div>
          {catalogStatus === "loading" && <p role="status">{t("loading")}</p>}
          {catalogStatus === "error" && (
            <p className="usage-model-hint" role="alert">
              {t("usageCatalogError")}{" "}
              <button
                type="button"
                className="text-button"
                onClick={() => setCatalogAttempt((attempt) => attempt + 1)}
              >
                {t("usageCatalogRetry")}
              </button>
            </p>
          )}
          {catalogStatus === "ready" && !commandPreview && (
            <p className="usage-model-hint" role="status">
              {t(options.length ? "usageNoTemplate" : "usageNoModels")}
            </p>
          )}
          {commandPreview && (!visible || !key.trim()) && (
            <p className="usage-env-hint">{t("usageEnvironmentHint")}</p>
          )}
          {commandPreview && (
            <pre className="usage-code">
              <code>{commandPreview}</code>
            </pre>
          )}
          {selected?.template === "geminiMusic" && (
            <>
              <p className="usage-music-hint">
                {t("usageMusicHint")}
                <button
                  type="button"
                  className="text-button"
                  onClick={() => copy(extractLyriaAudio, "audio")}
                >
                  {copyStatus === "audio" ? (
                    <Check size={15} />
                  ) : (
                    <Copy size={15} />
                  )}
                  {t(copyStatus === "audio" ? "copied" : "copyAudioCommand")}
                </button>
              </p>
              <pre className="usage-code">
                <code>{extractLyriaAudio}</code>
              </pre>
            </>
          )}
          {copyStatus === "error" && (
            <p className="error-hint" role="alert">
              {t("copyCommandFailed")}
            </p>
          )}
          {["curl", "key", "audio"].includes(copyStatus) && (
            <p className="usage-copy-status" role="status">
              {t("copied")}
            </p>
          )}
        </div>
        <div className="modal-footer">
          <button type="button" className="secondary" onClick={onClose}>
            {t("close")}
          </button>
          <button
            type="button"
            className="primary"
            disabled={catalogStatus !== "ready" || !selected?.template}
            onClick={() => {
              if (!selected?.template) return;
              return copy(
                buildCurlExample(
                  location.origin,
                  selected.model,
                  key,
                  selected.template,
                ),
                "curl",
              );
            }}
          >
            {copyStatus === "curl" ? <Check size={16} /> : <Copy size={16} />}
            {t(copyStatus === "curl" ? "copied" : "copyCommand")}
          </button>
        </div>
      </section>
    </div>
  );
}
