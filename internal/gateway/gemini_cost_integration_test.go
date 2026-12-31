package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGeminiPriceSyncAndHistoricalEstimate(t *testing.T) {
	a, _ := testApp(t)
	seed(t, a)
	ctx := context.Background()
	if _, err := a.DB.Exec(ctx, `UPDATE upstream_keys SET platform='gemini' WHERE id='k1';
		INSERT INTO models VALUES('k1','models/gemini-4-helium','{"name":"models/gemini-4-helium"}');
		INSERT INTO model_pricing(platform,model) VALUES('gemini','gemini-4-helium')`); err != nil {
		t.Fatal(err)
	}

	const model = "gemini-4-helium"
	const want = "0.0740535000000000" // (4899 × 1.50 + 8894 × 7.50) / 1,000,000
	standard := geminiUsage(map[string]any{"usageMetadata": map[string]any{
		"promptTokenCount": float64(4899), "candidatesTokenCount": float64(8894), "serviceTier": "standard",
	}})
	record := func(usage Usage) {
		t.Helper()
		upstream := Upstream{ID: "k1", Model: model, Platform: "gemini"}
		if err := a.persistRecord(ctx, GatewayKey{ID: "g1"}, upstream, "POST", "/v1beta/models/"+model+":generateContent",
			http.StatusOK, "", time.Now(), usage, "", 1, "inference"); err != nil {
			t.Fatal(err)
		}
	}
	record(standard)
	var oldID, originalSnapshot string
	if err := a.DB.QueryRow(ctx, `SELECT id,pricing_snapshot::text FROM request_logs
		WHERE usage_known AND cached_tokens_known AND pricing_status='unknown' AND total_cost IS NULL`).Scan(&oldID, &originalSnapshot); err != nil {
		t.Fatal("expected an unpriced request before sync", err)
	}
	flex := standard
	flex.ServiceTier = "flex"
	record(flex)
	record(Usage{})
	// Before normalization, Gemini's default tier was stored as unsupported.
	legacy := standard
	legacy.ServiceTier = "unspecified"
	legacy.Cached = 1000
	record(legacy)

	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/broken" {
			fmt.Fprint(w, "<html>unrecognized pricing page</html>")
			return
		}
		fmt.Fprint(w, geminiHTMLFixture)
		fmt.Fprint(w, strings.NewReplacer("gemini-helium", "gemini-split", "$1.50", "$1.50 (text)\n$3.00 (audio)").Replace(geminiHTMLFixture))
	}))
	defer source.Close()
	if _, err := a.syncPricing(ctx, "gemini", source.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := a.syncPricing(ctx, "gemini", source.URL+"/broken"); err == nil || err.Error() != "pricing_format_changed" {
		t.Fatal("expected invalid pricing page to be rejected", err)
	}

	// A failed refresh must leave the last successful rates available for both paths.
	w := httptest.NewRecorder()
	a.listRequestLogs(w, httptest.NewRequest("GET", "/admin/api/logs?model="+model, nil), 10, 0)
	var result struct {
		Data []struct {
			ID            string          `json:"id"`
			Cached        int64           `json:"cached_tokens"`
			PricingStatus string          `json:"pricing_status"`
			Total         json.RawMessage `json:"total_cost"`
			Estimate      *struct {
				Total string `json:"total_cost"`
			} `json:"current_price_estimate"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != http.StatusOK || len(result.Data) != 4 {
		t.Fatal("failed to list historical request", w.Code, w.Body.String(), err)
	}
	estimates := 0
	for _, old := range result.Data {
		if old.PricingStatus != "unknown" || string(old.Total) != "null" {
			t.Fatal("current estimate must be separate from the original cost", w.Body.String())
		}
		if old.Estimate != nil {
			estimates++
			switch {
			case old.ID == oldID && old.Estimate.Total == want:
			case old.Cached == 1000 && old.Estimate.Total == "0.0726285000000000":
			default:
				t.Fatal("only complete standard usage should be estimated", w.Body.String())
			}
		}
	}
	if estimates != 2 {
		t.Fatal("expected current estimates for both historical standard requests", w.Body.String())
	}

	record(standard)
	var total string
	if err := a.DB.QueryRow(ctx, `SELECT total_cost::text FROM request_logs WHERE id<>$1 AND pricing_status='estimated'`, oldID).Scan(&total); err != nil || total != want {
		t.Fatal("unexpected new request cost", total, err)
	}
	var snapshot string
	if err := a.DB.QueryRow(ctx, `SELECT pricing_snapshot::text FROM request_logs
		WHERE id=$1 AND pricing_status='unknown' AND total_cost IS NULL`, oldID).Scan(&snapshot); err != nil || snapshot != originalSnapshot {
		t.Fatal("historical request was rewritten", err)
	}

	tx, err := a.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	audio := geminiUsage(map[string]any{"usageMetadata": map[string]any{
		"promptTokenCount": float64(4899), "candidatesTokenCount": float64(8894),
		"promptTokensDetails": []any{map[string]any{"modality": "AUDIO", "tokenCount": float64(4899)}},
	}})
	for name, status := range map[string]string{model: "estimated", "gemini-split": "unknown"} {
		cost, err := estimateRequest(ctx, tx, "gemini", name, audio, "standard")
		if err != nil || cost.Status != status {
			t.Fatalf("audio usage on %s: %+v %v", name, cost, err)
		}
	}
}
