import React, { useEffect, useState, useRef } from "react";
import { createRoot } from "react-dom/client";
import {
  Activity,
  ArrowUpRight,
  Coins,
  Check,
  ChevronLeft,
  ChevronRight,
  Copy,
  Database,
  Globe,
  KeyRound,
  LayoutDashboard,
  LogOut,
  Monitor,
  Moon,
  Plus,
  RefreshCw,
  Search,
  Settings,
  ShieldCheck,
  Sun,
  Terminal,
  X,
} from "lucide-react";
import { messages, resolveLanguage } from "./i18n.mjs";
import { formatDateTime as date } from "./date-time.mjs";
import { ModelMultiSelect } from "./ModelMultiSelect";
import { KeyRotationDialog } from "./KeyRotationDialog";
import { KeyUsageDialog } from "./KeyUsageDialog";
import { IPAllowlistField } from "./IPAllowlistField";
import {
  expiryDayOptions,
  fetchAllModels,
  hasPreviousKey,
  isKeyExpired,
  parseConcurrencyInput,
} from "./gateway-key-form.mjs";
import {
  readThemePreference,
  resolveTheme,
  themeStorageKey,
} from "./theme.mjs";
import { ModelPricing } from "./ModelPricing";
import { PlatformIdentity, PlatformSelector } from "./PlatformIdentity";
import { RequestTokens, RequestCost } from "./RequestUsage";
import { ClientIPDetails } from "./ClientIPDetails";
import { ArchiveDetails } from "./ArchiveDetails";
import { LogColumnPicker, useLogColumns } from "./LogColumnPicker";
import {
  LogFilters,
  emptyLogFilters,
  type LogFilterValues,
  type LogFilterOptions,
} from "./LogFilters";
import { SpendingDetails } from "./SpendingDetails";
import { StorageSettings } from "./StorageSettings";
import { SMTPSettings } from "./SMTPSettings";
import { BackupSettings } from "./BackupSettings";
import { OverviewAnalytics } from "./OverviewAnalytics";
import { LoginForm } from "./LoginForm";
import { KeyRoutingFields } from "./KeyRoutingFields";
import { KeyCacheFields } from "./KeyCacheFields";
import { KeyBudgetFields, KeyBudgetSummary } from "./KeyBudgetFields";
import { KeyConcurrencyFields, KeyConcurrencySummary } from "./KeyConcurrencyFields";
import { RequestStatus } from "./RequestStatus";
import { UserManagement, AccountSettings } from "./UserManagement";
import { OAuthAccounts } from "./OAuthAccounts";
import { BillingCycleField, KeySpendButton } from "./BillingCycleFields";
import { ProxySettings } from "./ProxySettings";
import { ProxySelect } from "./ProxySelect";
import { ModelRequestTest } from "./ModelRequestTest";
import { subscribeRequestLogs } from "./log-live.mjs";
import "./style.css";
type Row = Record<string, any>;
type Page =
  | "overview"
  | "pricing"
  | "upstream_keys"
  | "oauth_accounts"
  | "proxies"
  | "gateway_keys"
  | "logs"
  | "settings"
  | "audit"
  | "users"
  | "account";
let csrf = "";
async function api(path: string, options: RequestInit = {}) {
  const sentCSRF = csrf;
  let res: Response;
  try {
    res = await fetch("./admin/api/" + path, {
      ...options,
      headers: {
        "Content-Type": "application/json",
        "X-CSRF-Token": csrf,
        ...options.headers,
      },
    });
  } catch {
    throw Error("network_error");
  }
  const token = res.headers.get("X-CSRF-Token");
  if (token && csrf === sentCSRF) csrf = token;
  const v = await res.json().catch(() => ({}));
  if (v.csrf && (csrf === sentCSRF || csrf === token)) csrf = v.csrf;
  if (!res.ok) throw Error(v.error?.code || "unexpected_error");
  return v;
}
async function downloadSiteBackup(password: string, signal: AbortSignal) {
  const sentCSRF = csrf;
  let res: Response;
  try {
    res = await fetch("./admin/api/backups", {method:"POST", signal, headers:{"Content-Type":"application/json","X-CSRF-Token":sentCSRF}, body:JSON.stringify({password})});
  } catch {throw Error("network_error");}
  const token=res.headers.get("X-CSRF-Token");if(token && csrf===sentCSRF)csrf=token;
  if(!res.ok){const body=await res.json().catch(()=>({}));throw Error(body.error?.code || "backup_failed");}
  if(!res.headers.get("Content-Type")?.includes("application/octet-stream"))throw Error("backup_failed");
  const data=await res.blob(),url=URL.createObjectURL(data),anchor=document.createElement("a");
  anchor.href=url;anchor.download=res.headers.get("Content-Disposition")?.match(/filename="(gateway-backup-[0-9A-Za-z_-]+\.aigw)"/)?.[1] || "gateway-backup.aigw";
  document.body.appendChild(anchor);anchor.click();anchor.remove();setTimeout(()=>URL.revokeObjectURL(url),1000);
  return {object_key:res.headers.get("X-Gateway-Backup-Object-Key") || "",warning:res.headers.get("X-Gateway-Backup-Warning") || ""};
}
function App() {
  const [preference, setPreference] = useState(
      localStorage.getItem("openai-language") || "auto"
    ),
    [browser, setBrowser] = useState(navigator.languages as readonly string[]);
  const language = resolveLanguage(preference, [...browser]) as "en" | "zh",
    locale = language === "zh" ? "zh-CN" : "en-US",
    t = (k: string) => (messages[language] as Record<string, string>)[k] || k;
  const [themePreference, setThemePreference] = useState<
    "system" | "light" | "dark"
  >(readThemePreference);
  useEffect(() => {
    const media = matchMedia("(prefers-color-scheme: dark)");
    const update = () => {
      const theme = resolveTheme(themePreference, media.matches);
      document.documentElement.dataset.theme = theme;
      document
        .querySelector('meta[name="theme-color"]')
        ?.setAttribute("content", theme === "dark" ? "#212121" : "#ffffff");
    };
    update();
    media.addEventListener("change", update);
    try {
      localStorage.setItem(themeStorageKey, themePreference);
    } catch {}
    return () => media.removeEventListener("change", update);
  }, [themePreference]);
  const [gatewayVersion, setGatewayVersion] = useState("");
  const [session, setSession] = useState<string | null | undefined>(),
    [page, setPage] = useState<Page>("overview"),
    [data, setData] = useState<Row[]>([]),
    [dashboard, setDashboard] = useState<Row>({}),
    [settings, setSettings] = useState<Row>({});
  const [identity, setIdentity] = useState<Row>({});
  const isAdmin = identity.role === "admin";
  const [settingsSection, setSettingsSection] = useState<"deployment" | "backup" | "storage" | "smtp">("deployment");
  const activeSettingsSection = (!isAdmin && settingsSection !== "deployment") || (settingsSection === "storage" && !settings.storage) ? "deployment" : settingsSection;
  const [models, setModels] = useState<Row[]>([]);
  const [loading, setLoading] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [modal, setModal] = useState<Row | null>(null),
    [catalog, setCatalog] = useState<Row | null>(null),
    [upstreamTest, setUpstreamTest] = useState<Row | null>(null),
    [usage, setUsage] = useState<Row | null>(null),
    [rotation, setRotation] = useState<{ row: Row; revoke: boolean } | null>(null),
    [deleteTarget, setDeleteTarget] = useState<Row | null>(null),
    [newKeyInfo, setNewKeyInfo] = useState<Row | null>(null),
    [secret, setSecret] = useState(""),
    [copied, setCopied] = useState(false),
    [offset, setOffset] = useState(0),
    [query, setQuery] = useState("");
  const [expandedKey, setExpandedKey] = useState<string | null>(null),
    [keyCopied, setKeyCopied] = useState<string | null>(null);
  const sessionGeneration = useRef(0);
  const loadGeneration = useRef(0);
  const [logFilters, setLogFilters] = useState<LogFilterValues>({
    ...emptyLogFilters,
  });
  const logColumns = useLogColumns(isAdmin, identity.id || "anonymous", page === "logs", logFilters.kind === "anomaly");
  const [logOptions, setLogOptions] = useState<LogFilterOptions>({});
  const [logTotal, setLogTotal] = useState(0);
  const [logAutoRefresh, setLogAutoRefresh] = useState(true);
  const [logLiveStatus, setLogLiveStatus] = useState("connecting");
  const liveLogLoad = useRef<() => Promise<void>>(async () => {});
  const authChannel = useRef<BroadcastChannel | null>(null);
  useEffect(() => {
    if (typeof BroadcastChannel === "undefined") return;
    const channel = new BroadcastChannel("openai-auth");
    authChannel.current = channel;
    channel.onmessage = () => window.location.reload();
    return () => {
      authChannel.current = null;
      channel.close();
    };
  }, []);
  function clearAccountData() {
    sessionGeneration.current++;
    setData([]);
    setDashboard({});
    setSettings({});
    setSettingsSection("deployment");
    setModels([]);
    setLogFilters({ ...emptyLogFilters });
    setLogOptions({});
    setLogTotal(0);
    setModal(null);
    setCatalog(null);
    setUpstreamTest(null);
    setUsage(null);
    setRotation(null);
    setDeleteTarget(null);
    setNewKeyInfo(null);
    setSecret("");
    setExpandedKey(null);
    setKeyCopied(null);
    setOffset(0);
    setQuery("");
    setNotice("");
    setError("");
  }
  function signOut() {
    const hadSession = !!session;
    clearAccountData();
    setIdentity({});
    setSession(null);
    csrf = "";
    if (hadSession) {
      authChannel.current?.postMessage("changed");
      window.location.reload();
    }
  }
  function acceptSession(v: Row, announce = false) {
    clearAccountData();
    setIdentity(v.user);
    setSession(v.username);
    setGatewayVersion(typeof v.version === "string" ? v.version : "");
    setPage(v.user.role === "admin" ? "overview" : "gateway_keys");
    if (announce) authChannel.current?.postMessage("changed");
  }
  useEffect(() => {
    const fn = () => setBrowser(navigator.languages);
    addEventListener("languagechange", fn);
    return () => removeEventListener("languagechange", fn);
  }, []);
  useEffect(() => {
    document.documentElement.lang = locale;
    document.title = `${t("brand")} · ${t("product")}`;
    localStorage.setItem("openai-language", preference);
  }, [preference, language]);
  function fail(e: unknown) {
    const code = e instanceof Error ? e.message : "unexpected_error";
    setError(code);
    if (code === "unauthorized") signOut();
  }
  useEffect(() => {
    api("session")
      .then((v) => acceptSession(v))
      .catch(() => signOut());
  }, []);
  async function load(silent = false) {
    if (page === "pricing" || page === "users" || page === "account" || page === "oauth_accounts" || page === "proxies") return;
    const generation = sessionGeneration.current;
    const requestGeneration = ++loadGeneration.current;
    if (!silent) {
      setLoading(true);
      setError("");
    }
    try {
      const q = new URLSearchParams({ limit: "100", offset: String(offset) });
      if (page === "logs")
        Object.entries(logFilters).forEach(([key, value]) => {
          if (value) q.set(key, value);
        });
      const path =
        page === "overview"
          ? "dashboard"
          : page === "settings"
            ? "settings"
            : page + "?" + q;
      if (page === "logs") {
        const result = await api(path);
        if (
          generation === sessionGeneration.current &&
          requestGeneration === loadGeneration.current
        ) {
          setData(result.data);
          setLogTotal(result.total);
          setLogOptions(result.options || {});
        }
        return;
      }
      const settingsPromise = isAdmin ? api("settings") : Promise.resolve({});
      const [catalog, result, configuration] = await Promise.all([
        fetchAllModels(api),
        page === "settings" ? settingsPromise : api(path),
        settingsPromise,
      ]);
      if (
        generation !== sessionGeneration.current ||
        requestGeneration !== loadGeneration.current
      )
        return;
      setSettings(configuration);
      setModels(catalog);
      if (page === "overview") setDashboard(result);
      else if (page === "settings") setSettings(result);
      else {
        setData(result.data);
      }
    } catch (e) {
      if (
        generation === sessionGeneration.current &&
        requestGeneration === loadGeneration.current
      )
        fail(e);
    } finally {
      if (
        generation === sessionGeneration.current &&
        requestGeneration === loadGeneration.current
      )
        setLoading(false);
    }
  }
  useEffect(() => {
    if (session) void load();
    return () => {
      loadGeneration.current++;
    };
  }, [session, page, offset, logFilters]);
  // Keep the visible actions in sync when a key expires while the page is open.
  const [keyClock, setKeyClock] = useState(Date.now);
  useEffect(() => {
    if (page !== "gateway_keys") return;
    const now = Date.now();
    const next = Math.min(
      ...data
        .flatMap((row) => [row.expires_at, row.previous_expires_at])
        .map(Date.parse)
        .filter((time) => time > now)
    );
    if (!Number.isFinite(next)) return;
    const timer = window.setTimeout(
      () => setKeyClock(Date.now()),
      Math.min(next - now, 86400000)
    );
    return () => window.clearTimeout(timer);
  }, [page, data, keyClock]);
  liveLogLoad.current = () => load(true);
  useEffect(() => {
    if (!session || page !== "logs" || !logAutoRefresh) return;
    const generation = sessionGeneration.current;
    return subscribeRequestLogs({
      onRefresh: () => liveLogLoad.current(),
      onStatus: setLogLiveStatus,
      onUnauthorized: signOut,
      onError: () => {
        void api("session").catch((e) => {
          if (
            generation === sessionGeneration.current &&
            e instanceof Error &&
            e.message === "unauthorized"
          ) signOut();
        });
      },
    });
  }, [session, page, logAutoRefresh]);
  async function action(id: string, name: string) {
    setBusy(true);
    setError("");
    try {
      await api(`${page}/${id}/${name}`, { method: "POST", body: "{}" });
      setNotice("successful");
      await load();
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  }
  async function showCatalog(row: Row) {
    setBusy(true);
    setError("");
    try {
      const result = await api(`upstream_keys/${row.id}/model_catalog`);
      setCatalog({ ...result, name: row.name });
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  }
  async function deleteAccountOrKey() {
    if (!deleteTarget) return;
    setBusy(true);
    setError("");
    try {
      await api(`${page}/${deleteTarget.id}`, { method: "DELETE" });
      setDeleteTarget(null);
      setNotice(page === "upstream_keys" ? "successful" : "keyDeleted");
      await load();
    } catch (error) {
      fail(error);
    } finally {
      setBusy(false);
    }
  }
  async function confirmRotation(input: object) {
    if (!rotation || busy) return;
    const { row, revoke } = rotation;
    const generation = sessionGeneration.current;
    setBusy(true);
    setError("");
    try {
      const action = revoke ? "revoke_previous" : "rotate";
      const result = await api(
        `gateway_keys/${encodeURIComponent(row.id)}/${action}`,
        { method: "POST", body: JSON.stringify(input) }
      );
      if (generation !== sessionGeneration.current) return;
      setRotation(null);
      setKeyCopied(null);
      if (revoke) setNotice("previousKeyRevoked");
      else
        setUsage({
          id: row.id,
          name: row.name,
          initialKey: result.key,
          expires_at: result.expires_at,
          previous_expires_at: result.previous_expires_at,
          rotated: true,
        });
      await load();
    } catch (error) {
      if (generation !== sessionGeneration.current) return;
      if (
        error instanceof Error &&
        ["key_changed", "key_rotation_in_progress", "not_found", "network_error"].includes(error.message)
      ) {
        setRotation(null);
        void load(true);
      }
      fail(error);
    } finally {
      setBusy(false);
    }
  }
  async function save(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!modal) return;
    const form = new FormData(e.currentTarget);
    const input: Row = Object.fromEntries(form);
    input.enabled = input.enabled === "true";
    if (page === "upstream_keys") {
      if (input.proxy_ready !== "true") { setError("proxy_load_failed"); return; }
      delete input.proxy_ready;
      input.billing_cycle_day = Number(input.billing_cycle_day);
    }
    if (page === "gateway_keys") {
      if (isAdmin) {
        try {
          input.max_concurrent_requests = parseConcurrencyInput(input.max_concurrent_requests);
        } catch {
          setError("invalid_concurrency_limit");
          return;
        }
        input.spend_limits = {};
        for (const currency of ["USD", "CNY"]) {
          const limits: Row = {};
          for (const period of ["daily", "weekly"]) {
            const name = `budget_${currency}_${period}`;
            const amount = String(input[name] ?? "").trim();
            if (amount !== "") limits[period] = amount;
            delete input[name];
          }
          if (Object.keys(limits).length) input.spend_limits[currency] = limits;
        }
        input.upstream_key_ids = input.routing_all === "true" ? [] : form.getAll("upstream_key_ids");
        if (input.routing_ready !== "true" || (input.routing_mode === "primary_backup" && input.upstream_key_ids.length < 2) || (input.routing_all !== "true" && !input.upstream_key_ids.length) || input.upstream_key_ids.length > 64) {
          setError("invalid_routing_pool");
          return;
        }
        delete input.routing_all;
        delete input.routing_ready;
      }
      if (isAdmin && settings.storage) {
        input.store_input = form.has("store_input");
        input.store_output = form.has("store_output");
      }
      input.models = form.getAll("models");
      if (!input.models.length) {
        setError("models_required");
        return;
      }
      input.cidrs = input.cidrs
        .split(/[\n,]/)
        .map((s: string) => s.trim())
        .filter(Boolean);
      if (input.expires_in_days)
        input.expires_in_days = Number(input.expires_in_days);
      else delete input.expires_in_days;
    }
    setBusy(true);
    setError("");
    try {
      const v = await api(page + (modal.id ? "/" + modal.id : ""), {
        method: modal.id ? "PATCH" : "POST",
        body: JSON.stringify(input),
      });
      setModal(null);
      if (v.key) {
        setSecret(v.key);
        setNewKeyInfo({
          id: v.id,
          name: input.name,
        });
        setCopied(false);
      }
      setNotice(v.warning || "updated");
      await load();
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  }
  function navigate(p: Page) {
    loadGeneration.current++;
    setPage(p);
    setOffset(0);
    setQuery("");
    setError("");
    setNotice("");
  }
  const number = (v: any) =>
    new Intl.NumberFormat(locale, { maximumFractionDigits: 4 }).format(
      Number(v || 0)
    );
  const languages = (
    <label className="language">
      <Globe size={15} />
      <select
        aria-label="Language / 语言"
        value={preference}
        onChange={(e) => setPreference(e.target.value)}
      >
        <option value="auto">{t("auto")}</option>
        <option value="zh">简体中文</option>
        <option value="en">English</option>
      </select>
    </label>
  );
  const ThemeIcon =
    themePreference === "system"
      ? Monitor
      : themePreference === "dark"
        ? Moon
        : Sun;
  const appearance = (
    <label className="appearance">
      <ThemeIcon size={16} aria-hidden="true" />
      <select
        aria-label={t("appearance")}
        value={themePreference}
        onChange={(e) =>
          setThemePreference(e.target.value as "system" | "light" | "dark")
        }
      >
        <option value="system">{t("themeSystem")}</option>
        <option value="light">{t("themeLight")}</option>
        <option value="dark">{t("themeDark")}</option>
      </select>
    </label>
  );
  const displayControls = (
    <div className="display-controls">
      {appearance}
      {languages}
    </div>
  );
  const alert = error && (
    <div className="alert" role="alert">
      {(messages[language] as Record<string, string>)[error] ||
        t("unexpected_error")}
      <button onClick={() => setError("")}>
        <X size={16} />
      </button>
    </div>
  );
  const mark = (
    <span className="wordmark">
      <span className="logo">
        <img src="./openai-icon.png" alt="" />
      </span>
      <span>
        {t("brand")}
        <small>{t("product")}</small>
      </span>
    </span>
  );
  if (session === undefined)
    return (
      <div className="boot">
        <img src="./openai-icon.png" alt="" />
        {t("loading")}
      </div>
    );
  if (session === null)
    return (
      <div className="login-layout">
        <header className="login-header">
          {mark}
          {displayControls}
        </header>
        <main className="login-main">
          <LoginForm api={api} t={t} onLogin={(v) => acceptSession(v, true)} />
        </main>
      </div>
    );
  const nav: [Page, React.ReactNode][] = [
    ["overview", <LayoutDashboard size={18} />],
    ["upstream_keys", <KeyRound size={18} />],
    ["oauth_accounts", <Globe size={18} />],
    ["proxies", <Globe size={18} />],
    ["pricing", <Coins size={18} />],
    ["gateway_keys", <ShieldCheck size={18} />],
    ["logs", <Activity size={18} />],
    ["audit", <Terminal size={18} />],
    ["settings", <Settings size={18} />],
    ["users", <ShieldCheck size={18} />],
    ["account", <KeyRound size={18} />],
  ];
  const canAdd = ["upstream_keys", "gateway_keys"].includes(page);
  const status = (r: Row) => {
    if (!r.enabled) return "disabled";
    if (page === "gateway_keys" && isKeyExpired(r.expires_at)) return "keyExpired";
    if (r.invalid) return "invalid";
    if (r.quota_blocked) return "blocked";
    if (page === "upstream_keys" && !r.model_synced_at) return "pending";
    return "active";
  };
  const columns: Record<string, string[]> = {
    upstream_keys: [
      "name",
      "note",
      "platform",
      "proxy_name",
      "enabled",
      "month_cost",
      "models",
      "status",
      "model_synced_at",
      "next_probe_at",
    ],
    gateway_keys: [
      "name",
      "expires_at",
      "status",
      "note",
      ...(isAdmin ? ["owner_email"] : []),
      "month_cost",
      "keyBudget",
      "keyConcurrency",
      "models",
      "cidrs",
      ...(isAdmin ? ["keyRouting"] : []),
    ],
    logs: logColumns.columns,
    audit: ["created_at", "action", "resource", "resource_id"],
  };
  function cell(c: string, r: Row) {
    const v = r[c];
    if (c === "note") return <span className="resource-note" title={v || ""}>{v || "—"}</span>;
    if (c === "keyConcurrency") return <KeyConcurrencySummary row={r} t={t} />;
    if (c === "keyBudget") return <KeyBudgetSummary row={r} t={t} locale={locale} />;
    if (c === "keyRouting") return <span>{t(r.routing_mode === "primary_backup" ? "routingPrimaryBackup" : "routingRoundRobin")}<small className="routing-summary">{r.upstream_key_ids?.length ? t("routingSelectedCount").replace("{count}", String(r.upstream_key_ids.length)) : t("routingAllUpstreams")}</small></span>;
    if (c === "enabled" && page === "upstream_keys") return <button type="button" role="switch" aria-checked={!!r.enabled} aria-label={`${t("enabled")} ${r.name}`} className={`upstream-toggle ${r.enabled ? "is-on" : ""}`} disabled={busy || loading} onClick={async () => {
      setBusy(true);
      setError("");
      try { await api(`upstream_keys/${encodeURIComponent(r.id)}`, {method: "PATCH", body: JSON.stringify({enabled: !r.enabled})}); await load(); }
      catch (error) { fail(error); }
      finally { setBusy(false); }
    }}><span aria-hidden="true" />{t(r.enabled ? "on" : "off")}</button>;
    if (c === "platform")
      return <PlatformIdentity platform={r.platform} t={t} />;
    if (c === "proxy_name") return v || t("proxyDefault");
    if (c === "ip" && page === "logs")
      return <ClientIPDetails key={r.id} logId={r.id} ip={v} api={api} t={t} />;
    if (c === "user_agent")
      return <span className="request-user-agent" title={v}>{v || "—"}</span>;
    if (c === "month_cost")
      return <KeySpendButton row={r} locale={locale} t={t} expanded={expandedKey === r.id}
        billingCycle={page === "upstream_keys"} onClick={() => setExpandedKey(expandedKey === r.id ? null : r.id)} />;
    if (c === "request_uuid" || c === "credential_fingerprint") return <code title={v}>{v || "—"}</code>;
    if (r.kind === "anomaly" && c === "error_code") return <span title={v}>{t(`anomaly_${v}`)}</span>;
    if (r.kind === "anomaly" && c === "endpoint") return <code>{r.method} {v}</code>;
    if (c === "archive_status")
      return r.input_status || r.output_status ? (
        <ArchiveDetails key={r.id} row={r} api={api} t={t} />
      ) : (
        "—"
      );
    if (r.kind === "anomaly" && ["token_usage", "request_cost"].includes(c)) return "—";
    if (c === "token_usage")
      return <RequestTokens row={r} locale={locale} t={t} />;
    if (c === "request_cost")
      return <RequestCost row={r} locale={locale} t={t} />;
    if (c === "status")
      return page === "logs" ? (
        <RequestStatus row={r} t={t} />
      ) : (
        <span className={"badge " + status(r)}>
          <i />
          {t(status(r))}
        </span>
      );
    if (
      ["created_at", "expires_at", "model_synced_at", "next_probe_at"].includes(
        c
      )
    )
      return c === "expires_at" && !v ? t("never") : date(v);
    if (c === "models" && page === "upstream_keys")
      return (
        <button
          className="text-button"
          disabled={busy}
          onClick={() => void showCatalog(r)}
        >
          {number(v?.length || 0)} {t("modelCount")}
          <ChevronRight size={14} />
        </button>
      );
    if (c === "models" || c === "cidrs")
      return (
        <div className="model-tags">
          {(v || []).slice(0, 3).map((s: string) => (
            <code key={s}>
              {c === "models" && s === "*"
                ? t(isAdmin ? "allModels" : "allPricedModels")
                : s}
            </code>
          ))}
          {v?.length > 3 && <small>+{v.length - 3}</small>}
        </div>
      );
    if (c === "duration_ms") return number(v) + " ms";
    if (["input_tokens", "output_tokens"].includes(c)) return number(v);
    if (c === "kind") return t(v === "probe" ? "probeKind" : v);
    if (c === "name")
      return (
        <div className="resource-name">
          <strong>{v}</strong>
          <div className="key-prefix">
            <small>{r.prefix ? r.prefix + "…" : ""}</small>
            {page === "gateway_keys" && (
              <button
                type="button"
                title={t(keyCopied === r.id ? "copied" : "copy")}
                aria-label={t(keyCopied === r.id ? "copied" : "copy")}
                disabled={busy}
                onClick={async () => {
                  try {
                    const result = await api(`gateway_keys/${r.id}/reveal`, {
                      method: "POST",
                      body: "{}",
                    });
                    await navigator.clipboard.writeText(result.key);
                    setKeyCopied(r.id);
                  } catch (error) {
                    if (
                      error instanceof Error &&
                      error.message === "key_not_recoverable"
                    )
                      setUsage(r);
                    else fail(error);
                  }
                }}
              >
                {keyCopied === r.id ? <Check size={14} /> : <Copy size={14} />}
              </button>
            )}
          </div>
          {page === "gateway_keys" && hasPreviousKey(r) && (
            <small className="previous-key">
              {t("previousKey")} · {r.previous_prefix}…<br />
              {t("expires_at")} {date(r.previous_expires_at)}
            </small>
          )}
        </div>
      );
    return v || "—";
  }
  const field = (n: string, type = "text", hint = "", required = false) => (
    <label key={n}>
      {t(n)}
      <input
        name={n}
        type={type}
        required={required}
        defaultValue={modal?.[n] || ""}
        pattern={
          page === "gateway_keys" && n === "name" ? "[a-z0-9\\-]+" : undefined
        }
        maxLength={page === "gateway_keys" && n === "name" ? 120 : undefined}
        title={
          page === "gateway_keys" && n === "name"
            ? t("invalid_key_name")
            : undefined
        }
        autoCapitalize={
          page === "gateway_keys" && n === "name" ? "none" : undefined
        }
        spellCheck={page === "gateway_keys" && n === "name" ? false : undefined}
        autoComplete={type === "password" ? "new-password" : "off"}
      />
      {hint && <small>{t(hint)}</small>}
    </label>
  );
  return (
    <div className="app">
      <aside className="sidebar">
        <button
          className="brand-button"
          aria-label={t("brand")}
          onClick={() => navigate(isAdmin ? "overview" : "gateway_keys")}
        >
          {mark}
        </button>
        <div className="sidebar-label">{t("workspace")}</div>
        <nav>
          {nav
            .filter(
              ([p]) =>
                isAdmin || ["gateway_keys", "logs", "account"].includes(p)
            )
            .map(([p, icon]) => (
              <React.Fragment key={p}>
                {p === "audit" && (
                  <div className="sidebar-label administration">
                    {t("administration")}
                  </div>
                )}
                <button
                  className={page === p ? "selected" : ""}
                  aria-current={page === p ? "page" : undefined}
                  aria-label={t(p)}
                  title={t(p)}
                  onClick={() => navigate(p)}
                >
                  {icon}
                  <span>{t(p)}</span>
                </button>
              </React.Fragment>
            ))}
        </nav>
        <div className="sidebar-footer">
          <div className="health">
            <i />
            {t("health")}
            {gatewayVersion && <span className="health-version">v{gatewayVersion}</span>}
          </div>
          <div className="profile">
            <div className="avatar">{session[0].toUpperCase()}</div>
            <div>
              <strong>{session}</strong>
              <small>{t(isAdmin ? "roleAdmin" : "roleUser")}</small>
            </div>
            <button
              title={t("logout")}
              onClick={async () => {
                try {
                  await api("logout", { method: "POST" });
                  signOut();
                } catch (e) {
                  fail(e);
                }
              }}
            >
              <LogOut size={17} />
            </button>
          </div>
        </div>
      </aside>
      <div className="main-shell">
        <header className="topbar">
          <span className="breadcrumbs">
            {t("workspace")}
            <span className="slash">/</span>
            <strong>{t(page)}</strong>
          </span>
          {displayControls}
        </header>
        <main className="main">
          <div className="page-heading">
            <div>
              <h1>{t(page)}</h1>
              <p>
                {t(
                  page === "overview"
                    ? "introduction"
                    : page === "settings"
                    ? "settingsHint"
                    : page === "pricing"
                    ? "pricingDescription"
                    : page === "oauth_accounts"
                    ? "oauthDescription"
                    : page === "gateway_keys" && !isAdmin
                    ? "userKeysHint"
                    : "subtitle"
                )}
              </p>
            </div>
            <div className="heading-actions">
              {page === "logs" && (
                <div className="log-live-control">
                  <button
                    type="button"
                    className={`upstream-toggle ${logAutoRefresh ? "is-on" : ""}`}
                    aria-pressed={logAutoRefresh}
                    onClick={() => setLogAutoRefresh(!logAutoRefresh)}
                  >
                    <span aria-hidden="true" />
                    {t("logAutoRefresh")}
                  </button>
                  <small className="muted" role="status">
                    {t(
                      !logAutoRefresh
                        ? "logLivePaused"
                        : {
                            live: "logLiveConnected",
                            connecting: "logLiveConnecting",
                            reconnecting: "logLiveReconnecting",
                            unavailable: "logLiveUnavailable",
                          }[logLiveStatus] || "logLiveConnecting"
                    )}
                  </small>
                </div>
              )}
              {!["pricing", "users", "account", "oauth_accounts", "proxies"].includes(page) && (
                <button
                  className="secondary"
                  disabled={loading || busy}
                  onClick={() => void load()}
                >
                  <RefreshCw size={16} className={loading ? "spinning" : ""} />
                  {t("refresh")}
                </button>
              )}
              {canAdd && (
                <button
                  className="primary"
                  disabled={
                    !isAdmin && page === "gateway_keys" && data.length >= 3
                  }
                  onClick={() => {
                    setModal({});
                    setError("");
                  }}
                >
                  <Plus size={17} />
                  {t("add")}
                </button>
              )}
            </div>
          </div>
          {alert}
          {notice && (
            <div className="notice">
              <Check size={16} />
              {t(notice)}
              <button onClick={() => setNotice("")}>
                <X size={16} />
              </button>
            </div>
          )}
          {page === "proxies" ? (
            <ProxySettings api={api} t={t} onUnauthorized={signOut} />
          ) : page === "oauth_accounts" ? (
            <OAuthAccounts api={api} t={t} locale={locale} onUnauthorized={signOut} />
          ) : page === "pricing" ? (
            <ModelPricing
              api={api}
              t={t}
              locale={locale}
              onUnauthorized={signOut}
            />
          ) : page === "users" ? (
            <UserManagement api={api} t={t} />
          ) : page === "account" ? (
            <AccountSettings api={api} t={t} />
          ) : page === "overview" ? (
            <>
              <div className="stats-grid">
                {[
                  ["available", dashboard.available_keys],
                  ["requests", dashboard.requests_today],
                  [
                    "tokens",
                    Number(dashboard.input_tokens || 0) +
                      Number(dashboard.output_tokens || 0),
                  ],
                  ["blockedScopes", dashboard.blocked_scopes],
                ].map(([label, value]: any) => (
                  <section className="stat-card" key={label}>
                    <div className="stat-label">{t(label)}</div>
                    <strong>{value === null ? "→" : number(value)}</strong>
                    {(label === "available" || label === "tokens") && (
                      <small>
                        {label === "available"
                          ? t("total") + " " + number(dashboard.upstream_keys)
                          : t("input_tokens") +
                            " " +
                            number(dashboard.input_tokens)}
                      </small>
                    )}
                  </section>
                ))}
              </div>
              <div className="overview-grid">
                <section className="panel">
                  <div className="panel-heading">
                    <h2>{t("infrastructure")}</h2>
                    <span className="muted">{t("total")}</span>
                  </div>
                  {[
                    ["upstream_keys", KeyRound, dashboard.upstream_keys],
                    ["pricing", Coins, null],
                    ["gateway_keys", KeyRound, dashboard.gateway_keys],
                  ].map(([label, Icon, value]: any) => (
                    <button
                      key={label}
                      className="infrastructure-row"
                      onClick={() => navigate(label)}
                    >
                      <div className="resource-icon">
                        <Icon size={20} />
                      </div>
                      <span>{t(label)}</span>
                      <strong>{value === null ? "→" : number(value)}</strong>
                      <ChevronRight size={17} />
                    </button>
                  ))}
                </section>
              </div>
              <SpendingDetails api={api} t={t} locale={locale} />
              <OverviewAnalytics
                hourly={dashboard.hourly || []}
                models={dashboard.models || []}
                locale={locale}
                t={t}
              />
              <div className="connection-panel">
                <div className="resource-icon">
                  <Terminal size={23} />
                </div>
                <div>
                  <span className="eyebrow">{t("apiEndpoint")}</span>
                  <code>{location.origin}/v1</code>
                </div>
                <span className="openai-chip">OPENAI COMPATIBLE</span>
              </div>
              {!dashboard.upstream_keys && (
                <section className="setup-panel">
                  <h3>{t("setup")}</h3>
                  <p>{t("setupHint")}</p>
                  <button
                    className="primary"
                    onClick={() => navigate("upstream_keys")}
                  >
                    {t("add")} {t("upstream_keys")}
                    <ArrowUpRight size={15} />
                  </button>
                </section>
              )}
            </>
          ) : page === "settings" ? (
            <>
              <nav className="settings-tabs" aria-label={t("settingsSections")}>
                {([
                  ["deployment", "settingsDeployment"],
                  ...(isAdmin ? [["backup", "settingsBackup"], ["smtp", "smtpSettings"]] : []),
                  ...(isAdmin && settings.storage ? [["storage", "settingsStorage"]] : []),
                ] as ["deployment" | "backup" | "storage" | "smtp", string][]).map(([section, label]) => (
                  <button key={section} type="button" aria-pressed={activeSettingsSection === section} onClick={() => setSettingsSection(section)}>{t(label)}</button>
                ))}
              </nav>
              {isAdmin && <div hidden={activeSettingsSection !== "backup"}><BackupSettings api={api} download={downloadSiteBackup} t={t} onUnauthorized={signOut} /></div>}
              {isAdmin && activeSettingsSection === "smtp" && <SMTPSettings api={api} t={t} />}
              <div hidden={activeSettingsSection !== "deployment"}>
              <section className="panel">
                <div className="panel-heading">
                  <h2>{t("deploymentSettings")}</h2>
                  <Settings size={18} />
                </div>
                <div className="settings-list">
                  {Object.entries(settings)
                    .filter(([k]) => k !== "storage")
                    .map(([k, v]) => (
                      <div key={k}>
                        <span>{t(k)}</span>
                        <code>
                          {typeof v === "boolean"
                            ? t(v ? "on" : "off")
                            : Array.isArray(v)
                              ? v.join(", ") || "—"
                              : String(v)}
                        </code>
                      </div>
                    ))}
                </div>
              </section>
              <section className="privacy">
                <ShieldCheck size={24} />
                <div>
                  <h3>{t("security")}</h3>
                  <p>{t("securityHint")}</p>
                </div>
              </section>
              </div>
              {isAdmin && settings.storage && (
                <div hidden={activeSettingsSection !== "storage"}><StorageSettings storage={settings.storage} api={api} t={t} /></div>
              )}
            </>
          ) : (
            <section className="panel data-panel">
              {page === "logs" && (
                <LogFilters
                  columnControl={<LogColumnPicker columns={logColumns.columns} automatic={logColumns.automatic} admin={isAdmin} onChange={logColumns.onChange} t={t} />}
                  totalText={`${number(logTotal)} ${t("total")}`}
                  value={logFilters}
                  options={logOptions}
                  isAdmin={isAdmin}
                  loading={loading}
                  t={t}
                  onChange={(filters) => {
                    loadGeneration.current++;
                    setData([]);
                    setLogTotal(0);
                    setOffset(0);
                    setLogFilters(filters);
                  }}
                />
              )}
              {page !== "logs" && (
                <div className="table-toolbar">
                  <label className="search">
                    <Search size={16} />
                    <input
                      aria-label={t("name")}
                      placeholder={t("name") + " / ID"}
                      value={query}
                      onChange={(e) => setQuery(e.target.value)}
                    />
                  </label>
                  <span className="record-count">
                    {number(data.length)} {t("total")}
                  </span>
                </div>
              )}
              <div className="table-scroll" ref={logColumns.containerRef}>
                <table
                  className={
                    page === "logs"
                      ? "request-log-table"
                      : page === "gateway_keys"
                        ? "gateway-key-table"
                        : undefined
                  }
                  style={page === "logs" && !logColumns.automatic ? { minWidth: `${logColumns.columns.length * 150}px` } : undefined}
                >
                  <thead>
                    <tr>
                      {columns[page]?.map((c) => (
                        <th key={c} data-column={c}>{t(page === "logs" && logFilters.kind === "anomaly" && c === "error_code" ? "anomalyReason" : page === "upstream_keys" && c === "month_cost" ? "billingCycleCost" : c)}</th>
                      ))}
                      {canAdd && (
                        <th className="actions-column">{t("actions")}</th>
                      )}
                    </tr>
                  </thead>
                  <tbody>
                    {data
                      .filter(
                        (r) =>
                          page === "logs" ||
                          !query ||
                          JSON.stringify(r)
                            .toLowerCase()
                            .includes(query.toLowerCase())
                      )
                      .map((r, i) => (
                        <React.Fragment key={r.id || i}>
                          <tr>
                            {columns[page]?.map((c) => (
                              <td key={c} data-column={c}>{cell(c, r)}</td>
                            ))}
                            {canAdd && (
                              <td className="actions-column">
                                <div className="row-actions">
                                  <button
                                    type="button"
                                    onClick={() => {
                                      setModal(r);
                                      setError("");
                                    }}
                                  >
                                    {t("edit")}
                                  </button>
                                  {page === "gateway_keys" && (
                                    <>
                                      <button
                                        type="button"
                                        onClick={() => setUsage(r)}
                                      >
                                        {t("keyAndUsage")}
                                      </button>
                                      <button
                                        type="button"
                                        disabled={busy || loading}
                                        onClick={() => {
                                          setNotice("");
                                          setError("");
                                          setRotation({ row: r, revoke: hasPreviousKey(r) });
                                        }}
                                      >
                                        {t(hasPreviousKey(r) ? "revokePreviousKey" : "rotateKey")}
                                      </button>
                                    </>
                                  )}
                                  {(page === "upstream_keys" || page === "gateway_keys") && (
                                      <button
                                        type="button"
                                        className="danger-link"
                                        disabled={busy}
                                        onClick={() => {
                                          setError("");
                                          setDeleteTarget(r);
                                        }}
                                      >
                                        {t("delete")}
                                      </button>
                                  )}
                                  {page === "upstream_keys" && (
                                    <>
                                      <button
                                        type="button"
                                        disabled={busy}
                                        onClick={() => setUpstreamTest(r)}
                                      >
                                        {t("oauthTest")}
                                      </button>
                                      <button
                                        disabled={busy}
                                        onClick={() => action(r.id, "refresh")}
                                      >
                                        {t("refresh")}
                                      </button>
                                      {r.invalid && (
                                        <button
                                          disabled={busy}
                                          onClick={() =>
                                            action(r.id, "reset_auth")
                                          }
                                        >
                                          {t("reset_auth")}
                                        </button>
                                      )}
                                      {r.quota_blocked && (
                                        <button
                                          disabled={busy}
                                          onClick={() => action(r.id, "probe")}
                                        >
                                          {t("probe")}
                                        </button>
                                      )}
                                    </>
                                  )}
                                </div>
                                {r.model_sync_error && (
                                  <small className="error-hint">
                                    {t(r.model_sync_error)}
                                  </small>
                                )}
                                {r.last_error && (
                                  <small className="error-hint">
                                    {r.last_error}
                                  </small>
                                )}
                              </td>
                            )}
                          </tr>
                          {canAdd && expandedKey === r.id && (
                            <tr className="key-spending-row">
                              <td colSpan={(columns[page]?.length || 0) + 1}>
                                <SpendingDetails
                                  key={`${r.id}-${r.billing_cycle_day || 1}`}
                                  api={api}
                                  t={t}
                                  locale={locale}
                                  resource={page}
                                  resourceId={r.id}
                                  compact
                                />
                              </td>
                            </tr>
                          )}
                        </React.Fragment>
                      ))}
                  </tbody>
                </table>
                {!data.length && (
                  <div className="empty-state">
                    <Database size={28} />
                    <h3>{t(loading ? "loading" : "empty")}</h3>
                    <p>{t(page === "logs" ? "logEmptyHint" : "emptyHint")}</p>
                  </div>
                )}
              </div>
              <footer className="table-footer">
                <span>
                  {t("page")} {number(offset / 100 + 1)}
                </span>
                <div>
                  <button
                    disabled={!offset || loading}
                    onClick={() => setOffset(offset - 100)}
                  >
                    <ChevronLeft size={16} />
                    {t("previous")}
                  </button>
                  <button
                    disabled={
                      (page === "logs"
                        ? offset + 100 >= logTotal
                        : data.length < 100) || loading
                    }
                    onClick={() => setOffset(offset + 100)}
                  >
                    {t("next")}
                    <ChevronRight size={16} />
                  </button>
                </div>
              </footer>
            </section>
          )}
          <footer className="main-footer">
            <span>
              © {new Date().getFullYear()} {t("brand")} · {t("product")}
            </span>
            <span>
              <ShieldCheck size={13} />
              {t("secure")}
            </span>
          </footer>
        </main>
      </div>
      {upstreamTest && (
        <ModelRequestTest
          key={`upstream:${upstreamTest.id}`}
          resource="upstream_keys"
          account={{ id: upstreamTest.id, name: upstreamTest.name, models: upstreamTest.models }}
          api={api}
          t={t}
          onUnauthorized={signOut}
          onClose={() => setUpstreamTest(null)}
        />
      )}
      {modal && (
        <div className="modal-overlay">
          <section
            className="modal form-modal"
            role="dialog"
            aria-modal="true"
            aria-labelledby="modal-title"
          >
            <div className="modal-heading">
              <div>
                <span className="eyebrow">{t(page)}</span>
                <h2 id="modal-title">
                  {t(modal.id ? "edit" : "add")} {t(page)}
                </h2>
              </div>
              <button aria-label={t("close")} onClick={() => setModal(null)}>
                <X size={20} />
              </button>
            </div>
            <form onSubmit={save}>
              {alert}
              <div className="form-fields">
                {field(
                  "name",
                  "text",
                  page === "gateway_keys" ? "keyNameHint" : "",
                  !modal.id || page === "gateway_keys"
                )}
                <label>{t("note")}<textarea name="note" maxLength={2000} rows={3} defaultValue={modal.note || ""} placeholder={t("notePlaceholder")} /></label>
                {page === "upstream_keys" && (
                  <>
                    <div className="platform-field">
                      <PlatformSelector
                        key={modal.id || "new"}
                        name="platform"
                        includeGemini
                        defaultValue={modal.platform || "openai"}
                        disabled={!!modal.id}
                        label={t("channel")}
                        t={t}
                      />
                      <small>{t("channelHint")}</small>
                    </div>
                    <ProxySelect key={`proxy-${modal.id || "new"}`} api={api} initialValue={modal.proxy_id} t={t} />
                    <BillingCycleField defaultValue={modal.billing_cycle_day || 1} t={t} />
                    {!modal.id &&
                      field("key", "password", "upstreamHint", true)}
                    {field("probe_model", "text", "probeHint")}
                  </>
                )}
                {page === "gateway_keys" && (
                  <>
                    {isAdmin && <KeyConcurrencyFields key={`concurrency-${modal.id || "new"}`} row={modal} t={t} />}
                    {isAdmin && <KeyBudgetFields key={`budget-${modal.id || "new"}`} row={modal} t={t} locale={locale} />}
                    {isAdmin && <KeyRoutingFields key={modal.id || "new"} row={modal} api={api} t={t} />}
                    {isAdmin && <KeyCacheFields key={`cache-${modal.id || "new"}`} row={modal} t={t} />}
                    {isAdmin && settings.storage && (
                      <fieldset className="archive-preferences">
                        <legend>{t("storePayloads")}</legend>
                        <p>{t("storePayloadsHint")}</p>
                        <label>
                          <input
                            type="checkbox"
                            name="store_input"
                            defaultChecked={!!modal.store_input}
                          />
                          {t("storeInputJSON")}
                        </label>
                        <label>
                          <input
                            type="checkbox"
                            name="store_output"
                            defaultChecked={!!modal.store_output}
                          />
                          {t("storeOutputJSON")}
                        </label>
                      </fieldset>
                    )}
                    <ModelMultiSelect
                      models={models.map((row) => row.model)}
                      defaultValue={modal.models || ["*"]}
                      pricedOnly={!isAdmin}
                      t={t}
                    />
                    <IPAllowlistField
                      restricted={!isAdmin}
                      editing={!!modal.id}
                      savedCIDRs={modal.cidrs}
                      request={api}
                      t={t}
                    />
                    {modal.id ? (
                      <div className="key-expiry">
                        {t("expires_at")} {modal.expires_at ? date(modal.expires_at) : t("never")}
                        <small>{t("key_rotation_required")}</small>
                      </div>
                    ) : (
                      <label>
                        {t("expires_in_days")}
                        <select name="expires_in_days" required defaultValue="30">
                          {expiryDayOptions.map((days) => (
                            <option key={days} value={days}>
                              {t("expiryDays").replace("{days}", String(days))}
                            </option>
                          ))}
                        </select>
                        <small>{t("expiresHint")}</small>
                      </label>
                    )}
                  </>
                )}
                <label>
                  {t("status")}
                  <select
                    name="enabled"
                    defaultValue={String(modal.enabled !== false)}
                  >
                    <option value="true">{t("enabled")}</option>
                    <option value="false">{t("disabled")}</option>
                  </select>
                </label>
              </div>
              <div className="modal-footer">
                <button
                  className="secondary"
                  type="button"
                  onClick={() => setModal(null)}
                >
                  {t("cancel")}
                </button>
                <button className="primary" disabled={busy}>
                  {t(busy ? "loading" : "save")}
                </button>
              </div>
            </form>
          </section>
        </div>
      )}
      {catalog && (
        <div className="modal-overlay">
          <section
            className="modal catalog-modal"
            role="dialog"
            aria-modal="true"
            aria-labelledby="catalog-title"
          >
            <div className="modal-heading">
              <div>
                <span className="eyebrow">{catalog.name}</span>
                <h2 id="catalog-title">{t("modelCatalog")}</h2>
              </div>
              <button aria-label={t("close")} onClick={() => setCatalog(null)}>
                <X size={20} />
              </button>
            </div>
            <div className="catalog-body">
              <p>
                {t("model_synced_at")}: {date(catalog.synced_at)}
              </p>
              {catalog.catalog ? (
                <>
                  <p>
                    {number(catalog.catalog.data.length)} {t("modelCount")}
                  </p>
                  <div className="catalog-models">
                    {catalog.catalog.data.map((m: Row) => {
                      const id = m.id || m.model;
                      return <code key={id}>{id}</code>;
                    })}
                  </div>
                  <details className="catalog-response">
                    <summary>{t("rawModelCatalog")}</summary>
                    <pre>{JSON.stringify(catalog.catalog, null, 2)}</pre>
                  </details>
                </>
              ) : (
                <p>{t("noCatalog")}</p>
              )}
            </div>
          </section>
        </div>
      )}
      {secret && (
        <div className="modal-overlay">
          <section
            className="modal secret-modal"
            role="dialog"
            aria-modal="true"
          >
            <div className="resource-icon">
              <KeyRound size={27} />
            </div>
            <h2>{t("newKey")}</h2>
            <p>{t("keyOnce")}</p>
            <code className="new-secret">{secret}</code>
            <button
              className="primary"
              onClick={async () => {
                try {
                  await navigator.clipboard.writeText(secret);
                  setCopied(true);
                } catch {
                  setCopied(false);
                }
              }}
            >
              {copied ? <Check size={17} /> : <Copy size={17} />}{" "}
              {t(copied ? "copied" : "copy")}
            </button>
            <button
              className="secondary"
              onClick={() => {
                setUsage({ ...newKeyInfo, initialKey: secret });
                setSecret("");
                setNewKeyInfo(null);
              }}
            >
              {t("howToUse")}
            </button>
            <button
              className="secondary"
              onClick={() => {
                setSecret("");
                setNewKeyInfo(null);
              }}
            >
              {t("close")}
            </button>
          </section>
        </div>
      )}
      {deleteTarget && (
        <div className="modal-overlay">
          <section
            className="modal delete-key-modal"
            role="alertdialog"
            aria-modal="true"
            aria-labelledby="delete-key-title"
            aria-describedby="delete-key-description"
          >
            <div className="modal-heading">
              <h2 id="delete-key-title">{t(page === "upstream_keys" ? "deleteUpstreamAccount" : "deletePrivateKey")}</h2>
              <button
                type="button"
                aria-label={t("close")}
                disabled={busy}
                onClick={() => setDeleteTarget(null)}
              >
                <X size={20} />
              </button>
            </div>
            <div className="delete-key-body">
              <strong>{deleteTarget.name}</strong>
              {deleteTarget.prefix && <code>{deleteTarget.prefix}…</code>}
              <p id="delete-key-description">{t(page === "upstream_keys" ? "deleteUpstreamHint" : "deleteKeyHint")}</p>
              {alert}
            </div>
            <div className="modal-footer">
              <button
                type="button"
                className="secondary"
                disabled={busy}
                onClick={() => setDeleteTarget(null)}
              >
                {t("cancel")}
              </button>
              <button
                type="button"
                className="danger-button"
                disabled={busy}
                onClick={() => void deleteAccountOrKey()}
              >
                {t(busy ? "loading" : page === "upstream_keys" ? "delete" : "confirmDeleteKey")}
              </button>
            </div>
          </section>
        </div>
      )}
      {rotation && (
        <KeyRotationDialog
          row={rotation.row}
          revoke={rotation.revoke}
          busy={busy}
          error={error}
          onClose={() => {
            setError("");
            setRotation(null);
          }}
          onConfirm={confirmRotation}
          t={t}
        />
      )}
      {usage && (
        <KeyUsageDialog
          key={usage.id}
          name={usage.name || t("gateway_keys")}
          keyId={usage.id}
          api={api}
          initialKey={usage.initialKey}
          expiresAt={usage.expires_at}
          previousExpiresAt={usage.previous_expires_at}
          rotated={usage.rotated}
          onRegenerated={() => void load()}
          onClose={() => setUsage(null)}
          t={t}
        />
      )}
    </div>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
