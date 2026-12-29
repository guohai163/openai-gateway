package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/guohai163/openai-gateway/web"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type resourceInput struct {
	Name                  string          `json:"name"`
	Note                  *string         `json:"note"`
	Key                   string          `json:"key"`
	Platform              string          `json:"platform"`
	ProbeModel            *string         `json:"probe_model"`
	Enabled               *bool           `json:"enabled"`
	Models                *[]string       `json:"models"`
	CIDRs                 *[]string       `json:"cidrs"`
	ExpiresInDays         *int            `json:"expires_in_days"`
	StoreInput            *bool           `json:"store_input"`
	StoreOutput           *bool           `json:"store_output"`
	RoutingMode           *string         `json:"routing_mode"`
	UpstreamKeyIDs        *[]string       `json:"upstream_key_ids"`
	PromptCacheMode       *string         `json:"prompt_cache_mode"`
	PromptCacheTTL        *string         `json:"prompt_cache_ttl"`
	SpendLimits           *spendLimits    `json:"spend_limits"`
	MaxConcurrentRequests json.RawMessage `json:"max_concurrent_requests,omitempty"`
	ProxyID               *string         `json:"proxy_id"`
	BillingCycleDay       *int            `json:"billing_cycle_day"`
}

var privateKeyNamePattern = regexp.MustCompile(`^[a-z0-9-]{1,120}$`)

func (a *App) admin(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, adminAPIPath+"/"), "/"), "/")
	resource := parts[0]
	if !a.userAccess(w, r, parts) {
		return
	}
	if resource == "backups" && len(parts) == 1 {
		a.backupRoutes(w, r)
		return
	}
	if resource == "backups" && len(parts) == 2 {
		if parts[1] == "settings" && r.Method == http.MethodPatch {
			a.backupSettings(w, r)
			return
		}
		if parts[1] == "run" && r.Method == http.MethodPost {
			a.backupRunNow(w, r)
			return
		}
	}
	if resource == "proxies" {
		a.proxyRoutes(w, r, parts)
		return
	}
	if resource == "oauth_accounts" {
		a.oauthRoutes(w, r, parts)
		return
	}
	if resource == "users" || resource == "account" {
		a.accountRoutes(w, r, parts)
		return
	}
	if resource == "spending" && len(parts) == 1 && r.Method == "GET" {
		a.spending(w, r, "", "")
		return
	}
	if resource == "storage" && len(parts) == 2 && parts[1] == "test" && r.Method == "POST" {
		a.storageTest(w, r)
		return
	}
	if resource == "logs" && len(parts) == 4 && parts[2] == "archive" && r.Method == "GET" {
		a.readLogArchive(w, r, parts[1], parts[3])
		return
	}
	if resource == "logs" && len(parts) == 2 && parts[1] == "stream" && r.Method == http.MethodGet {
		a.streamRequestLogs(w, r)
		return
	}
	if resource == "pricing" {
		a.pricingAdmin(w, r, parts)
		return
	}
	if resource == "client_ip" && len(parts) == 1 && r.Method == "GET" {
		ip, err := clientIP(r, a.Config.TrustedProxies)
		if err != nil {
			writeError(w, 400, "client_ip_unavailable")
			return
		}
		bits := 64
		if ordinary(r) {
			bits = ip.BitLen()
		}
		if ip.Is4() && !ordinary(r) {
			bits = 24
		}
		writeJSON(w, 200, map[string]string{"client_ip": ip.String(), "default_cidr": netip.PrefixFrom(ip, bits).String()})
		return
	}
	if resource == "session" && r.Method == "GET" {
		me := actor(r)
		result := map[string]any{"username": me.Email, "version": web.Version(), "user": me, "csrf": w.Header().Get("X-CSRF-Token")}
		if me.Role == "admin" {
			result["storage_enabled"] = a.Storage != nil
		}
		writeJSON(w, 200, result)
		return
	}
	if resource == "logout" && r.Method == "POST" {
		cookie, _ := r.Cookie("openai_session")
		_, e := a.DB.Exec(r.Context(), "DELETE FROM sessions WHERE token_hash=$1", hash(cookie.Value))
		if e != nil {
			adminDBError(w, e)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "openai_session", Value: "", Path: a.adminCookiePath(), MaxAge: -1, HttpOnly: true, Secure: a.Config.SecureCookies, SameSite: http.SameSiteStrictMode})
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	if resource == "dashboard" && r.Method == "GET" {
		a.dashboard(w, r)
		return
	}
	if resource == "settings" && len(parts) == 3 && parts[1] == "smtp" && parts[2] == "test" && r.Method == http.MethodPost {
		a.testSMTP(w, r)
		return
	}
	if resource == "settings" && len(parts) == 2 && parts[1] == "smtp" {
		a.smtpAdmin(w, r)
		return
	}
	if resource == "settings" && r.Method == "GET" {
		proxies := []string{}
		for _, p := range a.Config.TrustedProxies {
			proxies = append(proxies, p.String())
		}
		settings := map[string]any{"upstream": "OpenAI: https://api.openai.com; Bailian: https://dashscope.aliyuncs.com", "trusted_proxies": proxies, "secure_cookies": a.Config.SecureCookies, "model_sync_minutes": 10, "probe_initial_minutes": 5, "probe_max_minutes": 60, "request_timeout_seconds": a.Config.RequestTimeout.Seconds(), "report_timezone": a.reportLocation().String()}
		if a.Storage != nil {
			settings["storage"] = map[string]any{"endpoint": a.Config.S3.Endpoint, "bucket": a.Config.S3.Bucket, "region": a.Config.S3.Region, "json_prefix": keyJSONPrefix, "backup_prefix": backupDataPrefix}
		}
		writeJSON(w, 200, settings)
		return
	}
	if len(parts) == 3 && parts[2] == "spending" && r.Method == "GET" {
		a.spending(w, r, resource, parts[1])
		return
	}
	if len(parts) == 3 {
		if resource == "gateway_keys" && parts[2] == "usage_models" && r.Method == http.MethodGet {
			a.keyUsageModels(w, r, parts[1])
			return
		}
		if resource == "upstream_keys" && parts[2] == "test" && r.Method == http.MethodPost {
			a.testUpstreamKey(w, r, parts[1])
			return
		}
		if resource == "logs" && parts[2] == "ip_lookup" && r.Method == "POST" {
			a.lookupLogIP(w, r, parts[1])
			return
		}
		if resource == "gateway_keys" && parts[2] == "reveal" && r.Method == "POST" {
			a.revealGatewayKey(w, r, parts[1])
			return
		}
		if resource == "gateway_keys" && parts[2] == "rotate" && r.Method == "POST" {
			a.rotateGatewayKey(w, r, parts[1])
			return
		}
		if resource == "gateway_keys" && parts[2] == "revoke_previous" && r.Method == "POST" {
			a.revokePreviousGatewayKey(w, r, parts[1])
			return
		}
		if resource == "upstream_keys" && parts[2] == "model_catalog" && r.Method == "GET" {
			var b []byte
			err := a.DB.QueryRow(r.Context(), "SELECT json_build_object('catalog',model_catalog,'synced_at',model_synced_at) FROM upstream_keys WHERE id=$1 AND deleted_at IS NULL", parts[1]).Scan(&b)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					writeError(w, 404, "not_found")
				} else {
					adminDBError(w, err)
				}
				return
			}
			writeRaw(w, b)
			return
		}
		if r.Method == "POST" {
			a.adminAction(w, r, resource, parts[1], parts[2])
			return
		}
	}
	switch resource {
	case "upstream_keys", "gateway_keys", "logs", "audit", "models", "cooldowns":
	default:
		writeError(w, 404, "not_found")
		return
	}
	if resource == "upstream_keys" && len(parts) == 2 && r.Method == http.MethodDelete {
		a.deleteUpstreamKey(w, r, parts[1])
		return
	}
	if resource == "gateway_keys" && len(parts) == 2 && r.Method == "DELETE" {
		a.deleteGatewayKey(w, r, parts[1])
		return
	}
	if len(parts) == 1 && r.Method == "GET" {
		a.adminList(w, r, resource)
		return
	}
	if (len(parts) == 1 && r.Method == "POST") || (len(parts) == 2 && r.Method == "PATCH") {
		var in resourceInput
		if !decode(w, r, &in) {
			return
		}
		id := ""
		if len(parts) == 2 {
			id = parts[1]
		}
		a.saveResource(w, r, resource, id, in)
		return
	}
	writeError(w, 404, "not_found")
}
func (a *App) dashboard(w http.ResponseWriter, r *http.Request) {
	var b []byte
	e := a.DB.QueryRow(r.Context(), `WITH recent AS (
 SELECT *,coalesce(nullif(pricing_snapshot->>'currency',''),'USD') AS currency FROM request_logs
 WHERE kind='inference' AND created_at>=date_trunc('hour',now())-interval '23 hours'
), hourly_costs AS (
 SELECT date_trunc('hour',created_at) AS hour,currency,sum(total_cost)::text AS cost FROM recent GROUP BY hour,currency
), model_costs AS (
 SELECT model,currency,sum(total_cost)::text AS cost FROM request_logs
 CROSS JOIN LATERAL (SELECT coalesce(nullif(pricing_snapshot->>'currency',''),'USD') AS currency) c
 WHERE kind='inference' AND created_at>=now()-interval '24 hours' GROUP BY model,currency
) SELECT json_build_object(
 'upstream_keys',(SELECT count(*) FROM upstream_keys WHERE deleted_at IS NULL),'gateway_keys',(SELECT count(*) FROM gateway_keys WHERE deleted_at IS NULL),
 'available_keys',(SELECT count(*) `+upstreamJoins+`WHERE `+available+`),
 'requests_today',(SELECT count(DISTINCT id) FROM request_logs WHERE created_at>=date_trunc('day',now()) AND kind='inference'),
 'input_tokens',(SELECT coalesce(sum(input_tokens),0) FROM request_logs WHERE kind='inference'),
 'output_tokens',(SELECT coalesce(sum(output_tokens),0) FROM request_logs WHERE kind='inference'),
 'blocked_scopes',(SELECT count(*) FROM upstream_keys WHERE quota_blocked AND deleted_at IS NULL),
 'hourly',coalesce((SELECT json_agg(row_to_json(bucket) ORDER BY bucket.hour) FROM (
   SELECT h AS hour,count(l.id)::bigint AS requests,
     coalesce(sum(l.input_tokens),0)::bigint AS input_tokens,
     coalesce(sum(l.output_tokens),0)::bigint AS output_tokens,
     CASE WHEN count(DISTINCT l.currency)=1 THEN min(l.currency) END AS currency,
     CASE WHEN count(DISTINCT l.currency)<=1 THEN sum(l.total_cost)::text END AS total_cost,
     (SELECT coalesce(json_object_agg(c.currency,c.cost) FILTER(WHERE c.cost IS NOT NULL),'{}'::json) FROM hourly_costs c WHERE c.hour=h) AS totals_by_currency
   FROM generate_series(date_trunc('hour',now())-interval '23 hours',date_trunc('hour',now()),interval '1 hour') h
   LEFT JOIN recent l ON l.created_at>=h AND l.created_at<h+interval '1 hour'
   GROUP BY h
 ) bucket),'[]'::json),
 'models',coalesce((SELECT json_agg(row_to_json(model_row) ORDER BY model_row.requests DESC,model_row.model) FROM (
   SELECT model,count(*)::bigint AS requests,coalesce(sum(input_tokens),0)::bigint AS input_tokens,
     coalesce(sum(output_tokens),0)::bigint AS output_tokens,
     CASE WHEN count(DISTINCT currency)=1 THEN min(currency) END AS currency,
     CASE WHEN count(DISTINCT currency)<=1 THEN sum(total_cost)::text END AS total_cost,
     (SELECT coalesce(json_object_agg(c.currency,c.cost) FILTER(WHERE c.cost IS NOT NULL),'{}'::json) FROM model_costs c WHERE c.model=l.model) AS totals_by_currency
   FROM request_logs l CROSS JOIN LATERAL (SELECT coalesce(nullif(l.pricing_snapshot->>'currency',''),'USD') AS currency) cur
   WHERE kind='inference' AND created_at>=now()-interval '24 hours' GROUP BY model
 ) model_row),'[]'::json))`).Scan(&b)
	if e != nil {
		adminDBError(w, e)
		return
	}
	writeRaw(w, b)
}
func (a *App) adminList(w http.ResponseWriter, r *http.Request, resource string) {
	queries := map[string]string{
		"upstream_keys": `SELECT k.id,k.platform,k.name,k.probe_model,k.enabled,k.invalid,k.quota_blocked,k.last_error,k.model_synced_at,k.model_sync_error,k.next_probe_at,k.probe_failures,k.created_at,(SELECT coalesce(json_agg(model ORDER BY model),'[]') FROM models WHERE upstream_key_id=k.id) AS models FROM upstream_keys k WHERE k.deleted_at IS NULL ORDER BY k.created_at DESC`,
		"gateway_keys":  `SELECT id,name,prefix,enabled,models,ARRAY(SELECT x::text FROM unnest(cidrs) x) AS cidrs,expires_at,created_at,secret IS NOT NULL AS can_reveal FROM gateway_keys WHERE deleted_at IS NULL ORDER BY created_at DESC`,
		"audit":         `SELECT * FROM audit_logs ORDER BY created_at DESC`,
		"models":        `SELECT DISTINCT model FROM models m JOIN upstream_keys k ON k.id=m.upstream_key_id WHERE k.deleted_at IS NULL ORDER BY model`,
		"cooldowns":     `SELECT * FROM cooldowns WHERE until_at>now() ORDER BY until_at DESC`,
	}
	q, ok := queries[resource]
	if !ok && resource != "logs" {
		writeError(w, 404, "not_found")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 || limit > 500 {
		limit = 100
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 {
		offset = 0
	}
	if resource == "logs" {
		a.listRequestLogs(w, r, limit, offset)
		return
	}
	if a.userList(w, r, resource, limit, offset) {
		return
	}
	args := []any{limit, offset}
	var b []byte
	var e error
	if resource == "upstream_keys" || resource == "gateway_keys" {
		if resource == "gateway_keys" {
			start, end := a.monthRange()
			args = append(args, start, end)
		}
		e = a.DB.QueryRow(r.Context(), a.keyMonthlyQuery(resource), args...).Scan(&b)
	} else {
		e = a.DB.QueryRow(r.Context(), "SELECT coalesce(json_agg(t),'[]'::json) FROM ("+q+" LIMIT $1 OFFSET $2) t", args...).Scan(&b)
	}
	if e != nil {
		adminDBError(w, e)
		return
	}
	if resource == "gateway_keys" {
		b, e = a.withKeyBudgetUsage(r.Context(), b)
		if e != nil {
			adminDBError(w, e)
			return
		}
	}
	var data json.RawMessage = b
	writeJSON(w, 200, map[string]any{"data": data, "limit": limit, "offset": offset})
}
func writeRaw(w http.ResponseWriter, b []byte) { writeJSON(w, 200, json.RawMessage(b)) }
func adminDBError(w http.ResponseWriter, e error) {
	var p *pgconn.PgError
	if errors.As(e, &p) {
		switch p.Code {
		case "23505":
			writeError(w, 409, "already_exists")
			return
		case "23503", "23514", "22P02":
			writeError(w, 400, "invalid_reference")
			return
		}
	}
	writeError(w, 503, "database_unavailable")
}
func enabled(p *bool) bool { return p == nil || *p }
func (a *App) saveResource(w http.ResponseWriter, r *http.Request, resource, id string, in resourceInput) {
	ctx := r.Context()
	create := id == ""
	if create {
		id = newID()
	}
	if in.Note != nil && len(*in.Note) > 2000 {
		writeError(w, 400, "note_too_long")
		return
	}
	name := strings.TrimSpace(in.Name)
	if create && (name == "" || len(name) > 120) {
		writeError(w, 400, "name_required")
		return
	}
	if !create && in.Key != "" {
		writeError(w, 400, "immutable_ownership")
		return
	}
	var e error
	var tag pgconn.CommandTag
	var token string
	var keyTx pgx.Tx
	var writer interface {
		Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	} = a.DB
	switch resource {
	case "upstream_keys":
		if in.BillingCycleDay != nil && (*in.BillingCycleDay < 1 || *in.BillingCycleDay > 31) {
			writeError(w, 400, "invalid_billing_cycle_day")
			return
		}
		if in.ProxyID != nil {
			if err := a.validateProxySelection(ctx, *in.ProxyID); err != nil {
				proxyAdminError(w, err)
				return
			}
		}
		if create {
			platform := strings.TrimSpace(in.Platform)
			if platform == "" {
				platform = "openai"
			}
			if platform != "openai" && platform != "bailian" && platform != "gemini" {
				writeError(w, 400, "unsupported_upstream_platform")
				return
			}
			if platform == "gemini" {
				in.Key = strings.TrimSpace(in.Key)
			}
			if in.Key == "" || (platform != "gemini" && (!strings.HasPrefix(in.Key, "sk-") || strings.HasPrefix(in.Key, "sk-admin-"))) {
				writeError(w, 400, "upstream_key_required")
				return
			}
			secret, err := seal(a.Config.MasterKey, in.Key)
			if err != nil {
				writeError(w, 500, "encryption_failed")
				return
			}
			tag, e = a.DB.Exec(ctx, "INSERT INTO upstream_keys(id,name,secret,fingerprint,platform,enabled,probe_model,proxy_id,note,billing_cycle_day) VALUES($1,$2,$3,$4,$5,$6,$7,nullif($8,''),coalesce($9,''),coalesce($10,1))", id, name, secret, hash(in.Key), platform, enabled(in.Enabled), optionalString(in.ProbeModel), in.ProxyID, in.Note, in.BillingCycleDay)
		} else {
			if in.Platform != "" {
				var platform string
				if err := a.DB.QueryRow(ctx, "SELECT platform FROM upstream_keys WHERE id=$1 AND deleted_at IS NULL", id).Scan(&platform); err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						writeError(w, 404, "not_found")
					} else {
						adminDBError(w, err)
					}
					return
				}
				if in.Platform != platform {
					writeError(w, 400, "upstream_platform_immutable")
					return
				}
			}
			tag, e = a.DB.Exec(ctx, "UPDATE upstream_keys SET name=coalesce(nullif($2,''),name),enabled=coalesce($3,enabled),invalid=CASE WHEN $3 IS TRUE AND NOT enabled THEN false ELSE invalid END,quota_blocked=CASE WHEN $3 IS TRUE AND NOT enabled THEN false ELSE quota_blocked END,last_error=CASE WHEN $3 IS TRUE AND NOT enabled THEN '' ELSE last_error END,probe_model=coalesce($4,probe_model),proxy_id=CASE WHEN $5::text IS NULL THEN proxy_id ELSE nullif($5,'') END,note=coalesce($6,note),billing_cycle_day=coalesce($7,billing_cycle_day) WHERE id=$1 AND deleted_at IS NULL", id, name, in.Enabled, in.ProbeModel, in.ProxyID, in.Note, in.BillingCycleDay)
		}
	case "gateway_keys":
		if ordinary(r) && (in.StoreInput != nil || in.StoreOutput != nil || in.RoutingMode != nil || in.UpstreamKeyIDs != nil || in.PromptCacheMode != nil || in.PromptCacheTTL != nil || in.SpendLimits != nil || len(in.MaxConcurrentRequests) != 0) {
			writeError(w, 403, "forbidden")
			return
		}
		if !a.ownsKey(r, id) && !create {
			writeError(w, 404, "not_found")
			return
		}
		if len(in.MaxConcurrentRequests) != 0 {
			if _, err := parseConcurrencyLimit(in.MaxConcurrentRequests); err != nil {
				writeError(w, 400, "invalid_concurrency_limit")
				return
			}
		}
		if (in.StoreInput != nil && *in.StoreInput || in.StoreOutput != nil && *in.StoreOutput) && a.Storage == nil {
			writeError(w, 400, "storage_not_configured")
			return
		}
		if (create || in.Name != "") && (!privateKeyNamePattern.MatchString(name) || name != in.Name) {
			writeError(w, 400, "invalid_key_name")
			return
		}
		var cidrs, models any
		if in.CIDRs != nil {
			parsed, err := parseCIDRs(*in.CIDRs)
			// Restrictions follow the owner, even when an administrator edits.
			var ownerRole string
			if !create {
				if err := a.DB.QueryRow(ctx, "SELECT u.role FROM gateway_keys g JOIN users u ON u.id=g.user_id WHERE g.id=$1", id).Scan(&ownerRole); err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						writeError(w, 404, "not_found")
					} else {
						adminDBError(w, err)
					}
					return
				}
			}
			if ordinary(r) || ownerRole == "user" {
				parsed, err = userCIDRs(*in.CIDRs)
			}
			if err != nil {
				writeError(w, 400, err.Error())
				return
			}
			cidrs = parsed
		} else if create {
			writeError(w, 400, "cidrs_required")
			return
		}
		if in.Models != nil {
			if len(*in.Models) == 0 {
				writeError(w, 400, "models_required")
				return
			}
			selected := []string{}
			seen := map[string]bool{}
			for _, m := range *in.Models {
				if m == "" || strings.TrimSpace(m) != m || (m == "*" && len(*in.Models) != 1) {
					writeError(w, 400, "models_required")
					return
				}
				if ordinary(r) && m != "*" && !a.pricedModel(ctx, m) {
					writeError(w, 400, "priced_model_required")
					return
				}
				if !seen[m] {
					selected = append(selected, m)
					seen[m] = true
				}
			}
			var supported bool
			if err := a.DB.QueryRow(ctx, `SELECT NOT EXISTS(
 SELECT 1 FROM unnest($1::text[]) AS chosen(model)
 WHERE chosen.model<>'*'
 AND NOT EXISTS(SELECT 1 FROM models m JOIN upstream_keys k ON k.id=m.upstream_key_id WHERE k.deleted_at IS NULL AND m.model=chosen.model)
 AND NOT EXISTS(SELECT 1 FROM gateway_keys g WHERE g.id=$2 AND chosen.model=ANY(g.models))
)`, selected, id).Scan(&supported); err != nil {
				adminDBError(w, err)
				return
			}
			if !supported {
				writeError(w, 400, "model_not_available")
				return
			}
			models = selected
		} else if create {
			models = []string{"*"}
		}
		if create {
			if in.ExpiresInDays == nil {
				writeError(w, 400, "expiry_required")
				return
			}
			if !validGatewayKeyDays(*in.ExpiresInDays) {
				writeError(w, 400, "invalid_expiry")
				return
			}
		} else if in.ExpiresInDays != nil {
			writeError(w, 400, "key_rotation_required")
			return
		}
		keyTx, e = a.DB.Begin(ctx)
		if e != nil {
			adminDBError(w, e)
			return
		}
		defer keyTx.Rollback(ctx)
		writer = keyTx
		if in.SpendLimits != nil {
			limits, err := normalizeSpendLimits(*in.SpendLimits)
			if err != nil {
				writeError(w, 400, "invalid_spend_limits")
				return
			}
			in.SpendLimits = &limits
		}
		mode, ids := "round_robin", []string{}
		cacheMode, cacheTTL := "inherit", "30m"
		if !create {
			e = keyTx.QueryRow(ctx, "SELECT routing_mode,upstream_key_ids,prompt_cache_mode,prompt_cache_ttl FROM gateway_keys WHERE id=$1 AND deleted_at IS NULL FOR UPDATE", id).Scan(&mode, &ids, &cacheMode, &cacheTTL)
			if e != nil {
				if errors.Is(e, pgx.ErrNoRows) {
					writeError(w, 404, "not_found")
				} else {
					adminDBError(w, e)
				}
				return
			}
		}
		if in.PromptCacheMode != nil {
			cacheMode = *in.PromptCacheMode
		}
		if in.PromptCacheTTL != nil {
			cacheTTL = *in.PromptCacheTTL
		}
		if (cacheMode != "inherit" && cacheMode != "first_system") || (cacheTTL != "30m" && cacheTTL != "12h") {
			writeError(w, 400, "invalid_prompt_cache_policy")
			return
		}
		if in.RoutingMode != nil {
			mode = *in.RoutingMode
		}
		if in.UpstreamKeyIDs != nil {
			ids = *in.UpstreamKeyIDs
		}
		if ids == nil {
			ids = []string{}
		}
		if !validRoutingPool(mode, ids) {
			writeError(w, 400, "invalid_routing_pool")
			return
		}
		if in.UpstreamKeyIDs != nil && len(ids) > 0 {
			var count, families int
			if e = keyTx.QueryRow(ctx, "SELECT count(*),count(DISTINCT (platform='gemini')) FROM upstream_keys WHERE deleted_at IS NULL AND id=ANY($1::text[])", ids).Scan(&count, &families); e != nil {
				adminDBError(w, e)
				return
			}
			if count != len(ids) {
				writeError(w, 400, "invalid_routing_pool")
				return
			}
			if families > 1 {
				writeError(w, 400, "mixed_upstream_protocols")
				return
			}
		}
		if create && ordinary(r) {
			var owner string
			e = keyTx.QueryRow(ctx, "SELECT id FROM users WHERE id=$1 AND enabled FOR UPDATE", actor(r).ID).Scan(&owner)
			if e != nil {
				writeError(w, 401, "unauthorized")
				return
			}
			var count int
			e = keyTx.QueryRow(ctx, "SELECT count(*) FROM gateway_keys WHERE user_id=$1 AND deleted_at IS NULL", owner).Scan(&count)
			if e != nil {
				adminDBError(w, e)
				return
			}
			if count >= 3 {
				writeError(w, 409, "user_key_limit")
				return
			}
			writer = keyTx
		}
		if create {
			expiry := time.Now().UTC().Add(time.Duration(*in.ExpiresInDays) * 24 * time.Hour)
			token = gatewayKeyPrefix + randomToken(32)
			var secret []byte
			secret, e = seal(a.Config.MasterKey, token)
			if e == nil {
				tag, e = writer.Exec(ctx, "INSERT INTO gateway_keys(id,name,token_hash,prefix,enabled,models,cidrs,expires_at,secret,store_input,store_output,user_id,routing_mode,upstream_key_ids,prompt_cache_mode,prompt_cache_ttl,note) VALUES($1,$2,$3,$4,$5,$6,$7::cidr[],$8,$9,coalesce($10,false),coalesce($11,false),$12,$13,$14,$15,$16,coalesce($17,''))", id, name, hash(token), token[:len(gatewayKeyPrefix)+8], enabled(in.Enabled), models, cidrs, expiry, secret, in.StoreInput, in.StoreOutput, keyOwner(r), mode, ids, cacheMode, cacheTTL, in.Note)
			}
		} else {
			tag, e = writer.Exec(ctx, `UPDATE gateway_keys SET name=coalesce(nullif($2,''),name),enabled=coalesce($3,enabled),
 models=coalesce($4,models),cidrs=coalesce($5::cidr[],cidrs),store_input=coalesce($6,store_input),store_output=coalesce($7,store_output),
 routing_started_at=CASE WHEN routing_mode<>$8 OR upstream_key_ids<>$9::text[] THEN now() ELSE routing_started_at END,
 routing_mode=$8,upstream_key_ids=$9,prompt_cache_mode=$10,prompt_cache_ttl=$11,note=coalesce($12,note)
 WHERE id=$1 AND deleted_at IS NULL`, id, name, in.Enabled, models, cidrs, in.StoreInput, in.StoreOutput, mode, ids, cacheMode, cacheTTL, in.Note)
		}
	default:
		writeError(w, 404, "not_found")
		return
	}
	if e == nil && resource == "gateway_keys" && in.SpendLimits != nil {
		_, e = keyTx.Exec(ctx, "UPDATE gateway_keys SET spend_limits=$2 WHERE id=$1 AND deleted_at IS NULL", id, *in.SpendLimits)
	}
	if e == nil && resource == "gateway_keys" && len(in.MaxConcurrentRequests) != 0 {
		limit, _ := parseConcurrencyLimit(in.MaxConcurrentRequests)
		_, e = keyTx.Exec(ctx, "UPDATE gateway_keys SET max_concurrent_requests=$2 WHERE id=$1 AND deleted_at IS NULL", id, limit)
	}
	if e == nil && keyTx != nil {
		e = keyTx.Commit(ctx)
	}
	if e != nil {
		adminDBError(w, e)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, 404, "not_found")
		return
	}
	action := "update"
	if create {
		action = "create"
	}
	a.audit(ctx, action, resource, id)
	result := map[string]any{"id": id}
	if token != "" {
		result["key"] = token
	}
	if create && resource == "upstream_keys" {
		err := a.refreshModels(ctx, id)
		result["models_synced"] = err == nil
		if err != nil {
			result["warning"] = "model_sync_failed"
		}
	}
	status := 200
	if create {
		status = 201
	}
	writeJSON(w, status, result)
}
func (a *App) adminAction(w http.ResponseWriter, r *http.Request, resource, id, action string) {
	if resource != "upstream_keys" {
		writeError(w, 404, "not_found")
		return
	}
	var e error
	switch action {
	case "refresh":
		if resource != "upstream_keys" {
			writeError(w, 404, "not_found")
			return
		}
		e = a.refreshModels(r.Context(), id)
	case "probe":
		a.jobMu.Lock()
		e = a.probe(r.Context(), id)
		a.jobMu.Unlock()
	case "reset_auth":
		if resource != "upstream_keys" {
			writeError(w, 404, "not_found")
			return
		}
		_, e = a.DB.Exec(r.Context(), "UPDATE upstream_keys SET invalid=false,last_error='' WHERE id=$1 AND deleted_at IS NULL", id)
	default:
		writeError(w, 404, "not_found")
		return
	}
	a.audit(r.Context(), action, resource, id)
	if e != nil {
		writeError(w, 502, "upstream_operation_failed")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (a *App) deleteUpstreamKey(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	tag, err := a.DB.Exec(ctx, `WITH deleted AS (
 UPDATE upstream_keys SET enabled=false,deleted_at=now(),proxy_id=NULL
 WHERE id=$1 AND deleted_at IS NULL RETURNING id
)
INSERT INTO audit_logs(id,action,resource,resource_id,actor_id)
SELECT $2,'delete','upstream_keys',id,$3 FROM deleted`, id, newID(), actorID(ctx))
	if err != nil {
		adminDBError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, 404, "not_found")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (a *App) deleteGatewayKey(w http.ResponseWriter, r *http.Request, id string) {
	ctx := r.Context()
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		adminDBError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	// Destroy the original credential hash as well as disabling the key, so an
	// accidental enable or rollback to an older binary cannot restore the token.
	tag, err := tx.Exec(ctx, `UPDATE gateway_keys SET enabled=false,deleted_at=now(),token_hash=$2,secret=NULL,
 previous_token_hash=NULL,previous_prefix=NULL,previous_expires_at=NULL WHERE id=$1 AND deleted_at IS NULL`, id, hash(randomToken(32)))
	if err != nil {
		adminDBError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, 404, "not_found")
		return
	}
	if _, err = tx.Exec(ctx, "INSERT INTO audit_logs(id,action,resource,resource_id,actor_id) VALUES($1,'delete','gateway_keys',$2,$3)", newID(), id, actorID(ctx)); err != nil {
		adminDBError(w, err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		adminDBError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func optionalString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
