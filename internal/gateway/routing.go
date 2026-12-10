package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Upstream struct {
	ID, Model, ProbeModel, Platform, ServiceTier string
	ProxyID                                      string
	Secret                                       []byte
}

const upstreamJoins = `FROM upstream_keys k `
const selectUpstream = `SELECT k.id,k.secret,k.probe_model,k.platform,coalesce(k.proxy_id,'') ` + upstreamJoins
const available = `k.deleted_at IS NULL AND k.enabled AND NOT k.invalid AND NOT k.quota_blocked AND k.model_synced_at IS NOT NULL`

// Bailian exposes OpenAI-compatible inference under compatible-mode/v1 while
// its account-scoped model discovery endpoint lives under /api/v1. The
// generic DashScope endpoint works for API keys from the default Beijing
// region; tests can continue to override Config.UpstreamURL with a local
// server in the same way as OpenAI requests.
const bailianBaseURL = "https://dashscope.aliyuncs.com"

func (a *App) upstreamBaseURL(platform string) string {
	base := strings.TrimRight(a.Config.UpstreamURL, "/")
	if platform == "gemini" && base == "https://api.openai.com" {
		return "https://generativelanguage.googleapis.com"
	}
	if platform == "bailian" && base == "https://api.openai.com" {
		return bailianBaseURL
	}
	return base
}

func upstreamRequestPath(platform, path string) string {
	if platform == "gemini" && strings.HasPrefix(path, "/v1/") {
		return "/v1beta/openai/" + strings.TrimPrefix(path, "/v1/")
	}
	if platform != "bailian" {
		return path
	}
	if path == "/v1/models" || strings.HasPrefix(path, "/v1/models?") {
		return "/api/v1/models" + strings.TrimPrefix(path, "/v1/models")
	}
	if strings.HasPrefix(path, "/v1/") {
		return "/compatible-mode" + path
	}
	return path
}

func (a *App) candidates(ctx context.Context, model, pin string) ([]Upstream, error) {
	return a.keyCandidates(ctx, model, pin, GatewayKey{})
}

// Keep the configured pool order and denominator even when a member is down.
func primaryPoolOrder(ids []string, started, now time.Time) []string {
	if len(ids) == 0 {
		return nil
	}
	elapsed := now.Sub(started)
	if elapsed < 0 {
		elapsed = 0
	}
	period := 24 * time.Hour
	index := int((elapsed % period) / (period / time.Duration(len(ids))))
	if index >= len(ids) {
		index = len(ids) - 1
	}
	ordered := append([]string{}, ids[index:]...)
	return append(ordered, ids[:index]...)
}

func (a *App) keyCandidates(ctx context.Context, model, pin string, key GatewayKey, protocols ...string) ([]Upstream, error) {
	protocol := ""
	if len(protocols) > 0 {
		protocol = protocols[0]
	}
	ids := key.UpstreamKeyIDs
	if ids == nil {
		ids = []string{}
	}
	rows, e := a.DB.Query(ctx, selectUpstream+`WHERE `+available+` AND ($2='' OR k.id=$2) AND (cardinality($3::text[])=0 OR k.id=ANY($3::text[]))
 AND CASE $5 WHEN '' THEN true WHEN 'gemini' THEN k.platform='gemini' WHEN 'openai_only' THEN k.platform='openai' ELSE k.platform<>'gemini' END
 AND EXISTS(SELECT 1 FROM models m WHERE m.upstream_key_id=k.id AND (m.model=$1 OR ($5='gemini' AND m.model='models/'||$1)))
 AND NOT EXISTS(SELECT 1 FROM cooldowns c WHERE c.until_at>now() AND c.model IN ('*',$1,CASE WHEN $5='gemini' THEN 'models/'||$1 ELSE $1 END) AND c.scope='key' AND c.scope_id=k.id)
 AND ($4::boolean=false OR EXISTS(SELECT 1 FROM (`+pricedModels+`) p WHERE p.platform=k.platform AND p.model=$1)) ORDER BY k.id`, model, pin, ids, key.PricedOnly, protocol)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Upstream{}
	for rows.Next() {
		var u Upstream
		if e = rows.Scan(&u.ID, &u.Secret, &u.ProbeModel, &u.Platform, &u.ProxyID); e != nil {
			return nil, e
		}
		u.Model = model
		out = append(out, u)
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	if key.RoutingMode == "primary_backup" && pin == "" {
		byID := make(map[string]Upstream, len(out))
		for _, u := range out {
			byID[u.ID] = u
		}
		out = []Upstream{}
		for _, id := range primaryPoolOrder(ids, key.RoutingStartedAt, time.Now()) {
			if u, ok := byID[id]; ok {
				out = append(out, u)
			}
		}
	} else if len(out) > 1 && pin == "" {
		counter := key.ID + ":" + protocol + ":" + model
		a.mu.Lock()
		n := a.rr[counter]
		a.rr[counter] = n + 1
		a.mu.Unlock()
		i := int(n % uint64(len(out)))
		out = append(out[i:], out[:i]...)
	}
	return out, nil
}
func (a *App) makeRequest(ctx context.Context, u Upstream, method, path string, body []byte) (*http.Request, error) {
	ctx = withOutboundProxy(ctx, u.ProxyID)
	// 优化：避免将 []byte 强制转换为 string 导致的内存拷贝（减少大请求的 GC 压力）
	base := a.upstreamBaseURL(u.Platform)
	path = upstreamRequestPath(u.Platform, path)
	req, e := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(body))
	if e != nil {
		return nil, e
	}
	secret, e := openSecret(a.Config.MasterKey, u.Secret)
	if e != nil {
		return nil, e
	}
	if u.Platform == "gemini" && strings.HasPrefix(path, "/v1beta/models/") {
		req.Header.Set("X-Goog-Api-Key", secret)
	} else {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	// The API key determines its upstream scope.

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept-Encoding", "identity")
	return req, nil
}

type upstreamError struct {
	Error struct {
		Code    string `json:"code"`
		Type    string `json:"type"`
		Param   string `json:"param"`
		Message string `json:"message"`
		Details []struct {
			Reason string `json:"reason"`
		} `json:"details"`
	} `json:"error"`
}

func errorCode(b []byte) string {
	var v upstreamError
	_ = json.Unmarshal(b, &v)
	for _, detail := range v.Error.Details {
		switch detail.Reason {
		case "API_KEY_EXPIRED", "API_KEY_INVALID", "API_KEY_NOT_FOUND":
			return "invalid_api_key"
		}
	}
	if v.Error.Code != "" {
		return v.Error.Code
	}
	if v.Error.Type != "" {
		return v.Error.Type
	}
	// Bailian's native model catalog API reports errors at the top level,
	// unlike the nested OpenAI error envelope.
	var top struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(b, &top)
	return top.Code
}
func retryAfter(s string) time.Duration {
	if n, e := strconv.ParseFloat(s, 64); e == nil && n >= 0 {
		d := time.Duration(n * float64(time.Second))
		if d < time.Second {
			return time.Second
		}
		return d
	}
	if t, e := http.ParseTime(s); e == nil && time.Until(t) > 0 {
		return time.Until(t)
	}
	return 30 * time.Second
}
func (a *App) classify(ctx context.Context, u Upstream, status int, code string, h http.Header) bool {
	// Normalize the native error names returned by Bailian's /api/v1 catalog
	// and compatible endpoints to the gateway's shared state transitions.
	if u.Platform == "bailian" {
		switch strings.ToLower(code) {
		case "invalidapikey", "invalid_api_key", "apikeyexpired", "invalidapikey.expired":
			code = "invalid_api_key"
		case "throttling.ratequota", "throttling.allocationquota", "limit_requests", "resourceexhausted":
			code = "rate_limit_exceeded"
		case "modelnotfound":
			code = "model_not_found"
		case "arrearage", "accountoverdue", "arrearage.accessdenied":
			code = "insufficient_quota"
		}
	}
	if status == http.StatusUnauthorized {
		return a.disableUpstream(ctx, u.ID, "invalid_authentication", false)
	}
	switch code {
	case "credit_balance_exhausted", "billing_hard_limit_reached", "organization_spend_limit_exceeded", "organization_usage_limit_exceeded", "project_spend_limit_exceeded", "insufficient_quota":
		return a.disableUpstream(ctx, u.ID, code, true)
	case "invalid_api_key", "expired_api_key", "api_key_expired", "invalid_authentication", "account_deactivated", "organization_deactivated", "account_suspended", "organization_suspended":
		return a.disableUpstream(ctx, u.ID, code, false)
	case "rate_limit_exceeded", "slow_down", "rate_limit_error":
		_, e := a.DB.Exec(ctx, `INSERT INTO cooldowns VALUES('key',$1,$2,$3) ON CONFLICT(scope,scope_id,model) DO UPDATE SET until_at=GREATEST(cooldowns.until_at,EXCLUDED.until_at)`, u.ID, u.Model, time.Now().Add(retryAfter(h.Get("Retry-After"))))
		return e == nil
	case "model_not_found":
		_, e := a.DB.Exec(ctx, "DELETE FROM models WHERE upstream_key_id=$1 AND model=$2", u.ID, u.Model)
		return e == nil
	}
	return false
}
func (a *App) bind(ctx context.Context, k GatewayKey, u Upstream, id, model string) error {
	if id == "" {
		return nil
	}
	e := a.DB.QueryRow(ctx, `INSERT INTO response_bindings(response_id,gateway_key_id,upstream_key_id,model) VALUES($1,$2,$3,$4) ON CONFLICT(response_id) DO UPDATE SET response_id=EXCLUDED.response_id WHERE response_bindings.gateway_key_id=EXCLUDED.gateway_key_id AND response_bindings.upstream_key_id=EXCLUDED.upstream_key_id RETURNING response_id`, id, k.ID, u.ID, model).Scan(&id)
	return e
}
