package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"time"
)

func (a *App) refreshModels(ctx context.Context, id string) (result error) {
	if _, err := a.DB.Exec(ctx, "UPDATE upstream_keys SET model_sync_attempted_at=now() WHERE id=$1", id); err != nil {
		return err
	}
	defer func() {
		if result != nil {
			_, _ = a.DB.Exec(ctx, "UPDATE upstream_keys SET model_sync_error='model_sync_failed' WHERE id=$1", id)
		}
	}()
	var u Upstream
	e := a.DB.QueryRow(ctx, selectUpstream+"WHERE k.id=$1 AND k.deleted_at IS NULL", id).Scan(&u.ID, &u.Secret, &u.ProbeModel, &u.Platform, &u.ProxyID)
	if e != nil {
		return e
	}
	items, catalog, e := a.fetchModelCatalog(ctx, u)
	if e != nil {
		return e
	}
	tx, e := a.DB.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "DELETE FROM models WHERE upstream_key_id=$1", id); e != nil {
		return e
	}
	for _, raw := range items {
		var m struct {
			ID           string  `json:"id"`
			Model        string  `json:"model"`
			ShutdownDate *string `json:"shutdown_date"`
		}
		if json.Unmarshal(raw, &m) != nil {
			return errors.New("invalid_model_catalog")
		}
		if m.ID == "" {
			m.ID = m.Model
		}
		if m.ID == "" {
			return errors.New("invalid_model_catalog")
		}
		if m.ShutdownDate != nil && *m.ShutdownDate <= time.Now().UTC().Format("2006-01-02") {
			continue
		}
		if _, e = tx.Exec(ctx, "INSERT INTO models VALUES($1,$2,$3) ON CONFLICT DO NOTHING", id, m.ID, raw); e != nil {
			return e
		}
	}
	if _, e = tx.Exec(ctx, "UPDATE upstream_keys SET model_synced_at=now(),model_sync_error='',model_catalog=$2 WHERE id=$1", id, json.RawMessage(catalog)); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `INSERT INTO model_pricing(platform,model,currency) SELECT k.platform,CASE WHEN k.platform='gemini' THEN regexp_replace(m.model, '^models/', '') ELSE m.model END,CASE WHEN k.platform='bailian' THEN 'CNY' ELSE 'USD' END FROM models m JOIN upstream_keys k ON k.id=m.upstream_key_id WHERE k.id=$1 AND k.deleted_at IS NULL ON CONFLICT(platform,model) DO NOTHING`, id); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

func probeDelay(failures int) time.Duration {
	d := 5 * time.Minute
	for i := 0; i < failures && d < time.Hour; i++ {
		d *= 2
	}
	if d > time.Hour {
		d = time.Hour
	}
	return d
}
func (a *App) probe(ctx context.Context, id string) (result error) {
	var blocked, enabled bool
	var failures int
	if e := a.DB.QueryRow(ctx, "SELECT quota_blocked,enabled,probe_failures FROM upstream_keys WHERE id=$1 AND deleted_at IS NULL", id).Scan(&blocked, &enabled, &failures); e != nil {
		return e
	}
	if !blocked || !enabled {
		return errors.New("scope_not_blocked")
	}
	defer func() {
		if result != nil {
			_, _ = a.DB.Exec(ctx, "UPDATE upstream_keys SET probe_failures=probe_failures+1,next_probe_at=$2 WHERE id=$1", id, time.Now().Add(probeDelay(failures+1)))
		}
	}()
	where := `k.id=$1 AND k.enabled AND NOT k.invalid AND k.probe_model<>'' AND k.model_synced_at IS NOT NULL
 AND EXISTS(SELECT 1 FROM models m WHERE m.upstream_key_id=k.id AND m.model=k.probe_model)
 AND NOT EXISTS(SELECT 1 FROM cooldowns c WHERE c.scope='key' AND c.scope_id=k.id AND c.until_at>now() AND c.model IN ('*',k.probe_model))`
	var u Upstream
	if e := a.DB.QueryRow(ctx, selectUpstream+"WHERE k.deleted_at IS NULL AND "+where, id).Scan(&u.ID, &u.Secret, &u.ProbeModel, &u.Platform, &u.ProxyID); e != nil {
		return e
	}

	u.Model = u.ProbeModel
	b, _ := json.Marshal(map[string]any{"model": u.ProbeModel, "input": "Reply OK.", "max_output_tokens": 64, "store": false})
	path := "/v1/responses"
	if u.Platform == "gemini" {
		path = "/v1/chat/completions"
		b, _ = json.Marshal(map[string]any{
			"model":                 u.ProbeModel,
			"messages":              []map[string]string{{"role": "user", "content": "Reply OK."}},
			"max_completion_tokens": 64,
		})
	}
	req, e := a.makeRequest(ctx, u, "POST", path, b)
	if e != nil {
		return e
	}
	start := time.Now()
	resp, e := a.doOutbound(req)
	if e != nil {
		return errors.New("probe_connection_error")
	}
	defer resp.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if e != nil {
		return e
	}
	code := errorCode(raw)
	var v map[string]any
	_ = json.Unmarshal(raw, &v)
	logCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	a.record(logCtx, GatewayKey{}, u, "POST", path, resp.StatusCode, code, start, usageFrom(v), "", 1, "probe")
	if resp.StatusCode != 200 {
		a.classify(ctx, u, resp.StatusCode, code, resp.Header)
		return errors.New("probe_failed")
	}
	status, _ := v["status"].(string)
	valid := v["id"] != nil && (status == "completed" || status == "incomplete")
	if u.Platform == "gemini" {
		choices, _ := v["choices"].([]any)
		valid = len(choices) > 0
	}
	if !valid {
		return errors.New("invalid_probe_response")
	}
	_, e = a.DB.Exec(ctx, "UPDATE upstream_keys SET quota_blocked=false,last_error='',probe_failures=0,next_probe_at=NULL WHERE id=$1", id)
	if e == nil {
		a.audit(ctx, "auto_recovered", "upstream_keys", id)
	}
	return e
}
func (a *App) RunJobs(ctx context.Context) {
	go a.runOAuthJobs(ctx)
	go a.runBackupJobs(ctx)
	go a.runArchiveMigrationJobs(ctx)
	go a.runAlertDelivery(ctx)
	a.runCycle(ctx)
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.runCycle(ctx)
		}
	}
}
func (a *App) runCycle(ctx context.Context) {
	a.jobMu.Lock()
	defer a.jobMu.Unlock()
	runIDs := func(q string, fn func(context.Context, string) error) {
		rows, e := a.DB.Query(ctx, q)
		if e != nil {
			return
		}
		var ids []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			if ctx.Err() != nil {
				return
			}
			jobCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
			if e := fn(jobCtx, id); e != nil {
				slog.Info("background operation deferred", "operation", "upstream_sync_or_probe")
			}
			cancel()
		}
	}
	runIDs(`SELECT id FROM upstream_keys WHERE deleted_at IS NULL AND enabled AND NOT invalid AND (model_sync_attempted_at IS NULL OR model_sync_attempted_at<now()-interval '10 minutes')`, a.refreshModels)
	runIDs(`SELECT id FROM upstream_keys WHERE deleted_at IS NULL AND enabled AND NOT invalid AND quota_blocked AND next_probe_at<=now()`, a.probe)

	_, _ = a.DB.Exec(ctx, "DELETE FROM sessions WHERE expires_at<now(); DELETE FROM login_challenges WHERE expires_at<now(); DELETE FROM cooldowns WHERE until_at<now()")
}
