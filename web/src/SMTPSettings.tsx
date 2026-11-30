import { useEffect, useState } from "react";

export function SMTPSettings({ api, t }: {
  api: (path: string, options?: RequestInit) => Promise<any>;
  t: (key: string) => string;
}) {
  const [settings, setSettings] = useState<Record<string, any> | null>(null);
  const [message, setMessage] = useState("");
  const [testing, setTesting] = useState(false);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api("settings/smtp").then(setSettings).catch((error) => setMessage(error.message));
  }, [api]);

  async function sendTest() {
    setTesting(true);
    setMessage("");
    try {
      await api("settings/smtp/test", { method: "POST" });
      setMessage("smtp_test_accepted");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "unexpected_error");
    } finally {
      setTesting(false);
    }
  }

  return (
    <section className="panel">
      <h2>{t("smtpSettings")}</h2>
      {settings && (
        <form className="modal-form" onSubmit={async (event) => {
          event.preventDefault();
          const form = event.currentTarget;
          const fields = new FormData(form);
          setBusy(true);
          setMessage("");
          try {
            await api("settings/smtp", { method: "PUT", body: JSON.stringify({
              ...Object.fromEntries(fields),
              port: Number(fields.get("port")),
              implicit_tls: fields.get("implicit_tls") === "true",
            }) });
            (form.elements.namedItem("password") as HTMLInputElement).value = "";
            setSettings(await api("settings/smtp"));
            setMessage("successful");
          } catch (error) {
            setMessage(error instanceof Error ? error.message : "unexpected_error");
          } finally {
            setBusy(false);
          }
        }}>
          <label>{t("smtpHost")}<input name="host" required defaultValue={settings.host} /></label>
          <label>{t("smtpPort")}<input name="port" type="number" required min={1} max={65535} defaultValue={settings.port} /></label>
          <label>{t("smtpEncryption")}<select name="implicit_tls" defaultValue={String(settings.implicit_tls)}>
            <option value="false">STARTTLS</option>
            <option value="true">TLS</option>
          </select></label>
          <label>{t("username")}<input name="username" autoComplete="off" defaultValue={settings.username} /></label>
          <label>{t("password")}<input name="password" type="password" autoComplete="new-password" placeholder={settings.has_password ? "••••••••" : undefined} /></label>
          <label>{t("smtpSender")}<input name="sender" type="email" required defaultValue={settings.sender} /></label>
          <label>{t("smtpRecipient")}<input name="recipient" type="email" required defaultValue={settings.recipient} /></label>
          <div className="row-actions">
            <button disabled={busy || testing}>{t("save")}</button>
            <button type="button" className="secondary" disabled={busy || testing || !settings.host} onClick={() => void sendTest()}>
              {t(testing ? "loading" : "smtpSendTest")}
            </button>
          </div>
          <small>{t("smtpTestSavedSettings")}</small>
        </form>
      )}
      {message && <p role="status">{t(message)}</p>}
    </section>
  );
}
