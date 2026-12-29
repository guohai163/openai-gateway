import { useEffect, useId, useRef, useState } from "react";
import { X } from "lucide-react";
import { formatDateTime as date } from "./date-time.mjs";
import {
  expiryDayOptions,
  graceHourOptions,
  isKeyExpired,
  rotationInput,
} from "./gateway-key-form.mjs";

type Props = {
  row: Record<string, any>;
  revoke: boolean;
  busy: boolean;
  error: string;
  onClose: () => void;
  onConfirm: (input: object) => void;
  t: (key: string) => string;
};

export function KeyRotationDialog({
  row,
  revoke,
  busy,
  error,
  onClose,
  onConfirm,
  t,
}: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const [days, setDays] = useState(30);
  const [hours, setHours] = useState(24);
  const expired = isKeyExpired(row.expires_at);
  const immediate = revoke || (!expired && hours === 0);
  const confirm = revoke ? "revokePreviousKey" : "confirmKeyRotation";

  function graceHint() {
    if (expired) return t("rotateExpiredHint");
    if (immediate) return t("rotateImmediateHint");
    const hint = t("keyGraceHint");
    if (!row.expires_at) return hint;
    return (
      hint + " " + t("keyGraceLimit").replace("{date}", date(row.expires_at))
    );
  }

  useEffect(() => {
    dialog.current?.showModal();
  }, []);

  return (
    <dialog
      className="modal key-rotation-modal"
      ref={dialog}
      aria-labelledby={titleId}
      onCancel={(event) => {
        event.preventDefault();
        if (!busy) onClose();
      }}
    >
      <div className="modal-heading">
        <div>
          <span className="eyebrow">
            {row.name} · {revoke ? row.previous_prefix : row.prefix}…
          </span>
          <h2 id={titleId}>{t(revoke ? "revokePreviousKey" : "rotateKey")}</h2>
        </div>
        <button
          type="button"
          disabled={busy}
          onClick={onClose}
          aria-label={t("close")}
        >
          <X size={20} />
        </button>
      </div>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          if (busy) return;
          onConfirm(
            revoke
              ? { previous_prefix: row.previous_prefix }
              : rotationInput(row, days, hours),
          );
        }}
      >
        <div className="form-fields">
          {revoke ? (
            <p>
              {t("revokePreviousHint").replace(
                "{date}",
                date(row.previous_expires_at),
              )}
            </p>
          ) : (
            <>
              <p>{t("rotateKeyHint")}</p>
              <label>
                {t("newKeyValidity")}
                <select
                  autoFocus
                  disabled={busy}
                  value={days}
                  onChange={(event) => setDays(Number(event.target.value))}
                >
                  {expiryDayOptions.map((value) => (
                    <option key={value} value={value}>
                      {t("expiryDays").replace("{days}", String(value))}
                    </option>
                  ))}
                </select>
              </label>
              {!expired && (
                <label>
                  {t("keyGracePeriod")}
                  <select
                    disabled={busy}
                    value={hours}
                    onChange={(event) => setHours(Number(event.target.value))}
                  >
                    {graceHourOptions.map((value) => (
                      <option key={value} value={value}>
                        {value <= 24
                          ? t(`keyGrace${value}h`)
                          : t("expiryDays").replace(
                              "{days}",
                              String(value / 24),
                            )}
                      </option>
                    ))}
                  </select>
                </label>
              )}
              <p className="key-rotation-hint" aria-live="polite">
                {graceHint()}
              </p>
            </>
          )}
          {error && (
            <p role="alert" className="alert">
              {t(error)}
            </p>
          )}
        </div>
        <div className="modal-footer">
          <button
            type="button"
            className="secondary"
            disabled={busy}
            onClick={onClose}
          >
            {t("cancel")}
          </button>
          <button
            className={immediate ? "danger-button" : "primary"}
            disabled={busy}
          >
            {t(busy ? "loading" : confirm)}
          </button>
        </div>
      </form>
    </dialog>
  );
}
