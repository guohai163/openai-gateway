import { ArrowDown, ArrowUp, Database, Info } from "lucide-react";

type Props = {
  row: Record<string, any>;
  locale: string;
  t: (key: string) => string;
};

function money(value: unknown, locale: string, currency = "USD") {
  if (value == null) return "—";
  const code = /^[A-Z]{3}$/.test(currency) ? currency : "USD";
  return new Intl.NumberFormat(locale, {
    style: "currency",
    currency: code,
    minimumFractionDigits: 2,
    maximumFractionDigits: 16,
  }).format(Number(value));
}

export function RequestTokens({ row, locale, t }: Props) {
  const n = (value: number) => new Intl.NumberFormat(locale).format(value);
  const duplicate = row.usage_accounting === "duplicate";
  const known = row.usage_known;
  const cacheApplicable =
    row.endpoint !== "/v1/embeddings" &&
    row.pricing_snapshot?.cache_applicable !== false;
  const cache = !cacheApplicable
    ? "cacheNotApplicable"
    : row.cached_tokens_known
      ? row.cached_tokens > 0
        ? "cacheHit"
        : "cacheMiss"
      : "cacheUnknown";
  return (
    <div className="request-token-cell">
      <div className="request-token-counts">
        <span title={t("input_tokens")}>
          <ArrowDown size={19} className="token-input" />
          {known || row.input_tokens > 0 ? n(row.input_tokens) : "—"}
        </span>
        <span title={t("output_tokens")}>
          <ArrowUp size={19} className="token-output" />
          {known || row.output_tokens > 0 ? n(row.output_tokens) : "—"}
        </span>
      </div>
      {duplicate ? (
        <small>{t("usage_duplicate")}</small>
      ) : (
        <span
          className={`cache-indicator ${row.cached_tokens_known && row.cached_tokens > 0 ? "hit" : ""}`}
        >
          <Database size={12} />
          {t(cache)}
          {cacheApplicable && row.cached_tokens_known && row.cached_tokens > 0
            ? ` · ${n(row.cached_tokens)}`
            : ""}
        </span>
      )}
      {row.cache_write_tokens > 0 && (
        <small>
          {t("cacheWrites")} · {n(row.cache_write_tokens)}
        </small>
      )}
    </div>
  );
}

export function RequestCost({ row, locale, t }: Props) {
  const estimate =
    row.platform === "gemini" &&
    row.pricing_status === "unknown" &&
    row.total_cost == null &&
    row.current_price_estimate?.total_cost != null
      ? row.current_price_estimate
      : null;
  const costs = estimate ?? row;
  const p = estimate ?? row.pricing_snapshot ?? {};
  // Older snapshots used one reason for both absent rates and lifetime usage.
  const reasons = (p.reasons || []).map((reason: string) => {
    if (reason !== "cache_write_price_missing" || !(row.cache_write_tokens > 0))
      return reason;
    const lifetimeKnown =
      p.write_30m_tokens != null &&
      p.write_12h_tokens != null &&
      Number(p.write_30m_tokens) + Number(p.write_12h_tokens) ===
        Number(row.cache_write_tokens);
    return lifetimeKnown
      ? "cache_write_rate_missing"
      : "cache_write_lifetime_missing";
  });
  const currency =
    typeof p.currency === "string" && /^[A-Z]{3}$/.test(p.currency)
      ? p.currency
      : "USD";
  const rate = (value: unknown) =>
    value == null ? t("unknown") : `${money(value, locale, currency)} / 1M`;
  const fmt = (value: unknown) =>
    value == null ? t("unknown") : money(value, locale, currency);
  const statusLabel =
    row.pricing_status === "duplicate"
      ? "usage_duplicate"
      : row.pricing_status === "partial"
        ? "partialEstimate"
        : row.pricing_status === "estimated"
          ? "estimatedCost"
          : "costUnavailable";
  return (
    <div className="request-cost-cell">
      <details>
        <summary>
          <span
            className={costs.total_cost != null ? "cost-total" : "cost-unknown"}
          >
            {estimate && "≈ "}
            {fmt(costs.total_cost)}
          </span>
          <Info size={14} />
        </summary>
        <div className="cost-breakdown">
          <strong>{t("tokenCostEstimate")}</strong>
          {estimate && (
            <small className="cost-note">{t("currentPriceEstimateHint")}</small>
          )}
          <span>
            {t("input_tokens")}
            <b>{fmt(costs.input_cost)}</b>
          </span>
          <span>
            {t("output_tokens")}
            <b>{fmt(costs.output_cost)}</b>
          </span>
          <span>
            {t("cachedInputIncluded")}
            <b>{fmt(costs.cached_input_cost)}</b>
          </span>
          {row.cache_write_tokens > 0 && (
            <span>
              {t("cacheWriteIncluded")}
              <b>{fmt(row.cache_write_cost)}</b>
            </span>
          )}
          <hr />
          {p.image_api ? (
            <>
              {Object.entries(p.modality_prices || {}).map(([name, value]) => {
                const price = value as Record<string, unknown>;
                return (
                  <div className="image-cost-rates" key={name}>
                    <strong>
                      {t(name === "image" ? "imageTokens" : "textTokens")}
                    </strong>
                    <span>
                      {t("inputPrice")}
                      <b>{rate(price.input_price)}</b>
                    </span>
                    {price.output_applicable === true && (
                      <span>
                        {t("outputPrice")}
                        <b>{rate(price.output_price)}</b>
                      </span>
                    )}
                  </div>
                );
              })}
              {p.modality_usage?.input_known && (
                <small>
                  {t("textTokens")}:{" "}
                  {new Intl.NumberFormat(locale).format(
                    p.modality_usage.text_input_tokens,
                  )}{" "}
                  · {t("imageTokens")}:{" "}
                  {new Intl.NumberFormat(locale).format(
                    p.modality_usage.image_input_tokens,
                  )}
                </small>
              )}
            </>
          ) : (
            <>
              <span>
                {t("inputPrice")}
                <b>{rate(p.input_price)}</b>
              </span>
              <span>
                {t("outputPrice")}
                <b>{rate(p.output_price)}</b>
              </span>
              <span>
                {t("cachedInputPrice")}
                <b>{rate(p.cached_input_price)}</b>
              </span>
            </>
          )}
          {row.cache_write_tokens > 0 && (
            <>
              <span>
                {t("cacheWrite30m")}
                <b>{rate(p.cache_write_30m_price)}</b>
              </span>
              <span>
                {t("cacheWrite12h")}
                <b>{rate(p.cache_write_12h_price)}</b>
              </span>
            </>
          )}
          {p.long_context && <small>{t("longContextApplied")}</small>}
          {p.prompt_cache_policy === "first_system" && p.prompt_cache_ttl && <small>{t("promptCacheEffectiveTTL")}: {p.prompt_cache_ttl}</small>}
          {p.cache_write_lifetime_source === "api_default" && (
            <small>{t("cacheWriteDefaultLifetime")}</small>
          )}
          {p.cache_write_lifetime_source === "request" && p.cache_write_ttl && (
            <small>{t("cacheWriteRequestLifetime")}: {p.cache_write_ttl}</small>
          )}
          {p.response_model && p.response_model !== row.model && (
            <small>
              {t("responseModel")}: {p.response_model}
            </small>
          )}
          {reasons.map((reason: string) => (
            <small className="cost-note" key={reason}>
              {t(reason)}
            </small>
          ))}
          {!estimate && <small>{t("costEstimateHint")}</small>}
        </div>
      </details>
      <span className="cost-line">
        <span className="token-input">↓</span> {fmt(costs.input_cost)}{" "}
        <span className="token-output">↑</span> {fmt(costs.output_cost)}
      </span>
      <small className="cost-label">
        {estimate ? (
          <strong>{t("currentPriceEstimate")}</strong>
        ) : (
          t(statusLabel).replace("{currency}", currency)
        )}
      </small>
    </div>
  );
}
