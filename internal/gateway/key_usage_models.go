package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

type keyUsageModel struct {
	Model        string   `json:"model"`
	Platform     string   `json:"platform"`
	Methods      []string `json:"methods,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// Catalogs are supplied by upstream services. Only expose recognized operation
// identifiers to key owners, even when other properties contain account data.
var geminiCatalogMethods = []string{
	"generateContent", "streamGenerateContent", "embedContent", "batchEmbedContents", "embedText",
	"predict", "predictLongRunning", "bidiGenerateContent", "countTokens", "createCachedContent", "batchGenerateContent",
}
var bailianCatalogCapabilities = []string{
	"TG", "Reasoning", "VU", "IG", "VG", "ASR", "TTS", "ME", "TR", "Multimodal-Omni", "Realtime-Omni",
	"Realtime-Text-to-Speech", "Realtime-ASR", "Realtime-Audio-Translate", "3D-generation", "Realtime-Chatting",
}

func mergeCatalogHints(current []string, raw []byte, known []string) []string {
	var values []string
	if json.Unmarshal(raw, &values) != nil {
		return current
	}
	for _, value := range values {
		if slices.Contains(known, value) && !slices.Contains(current, value) {
			current = append(current, value)
		}
	}
	slices.Sort(current)
	return current
}

func (a *App) keyUsageModels(w http.ResponseWriter, r *http.Request, id string) {
	var key GatewayKey
	var active bool
	err := a.DB.QueryRow(r.Context(), `SELECT g.models,g.upstream_key_ids,u.role='user',
		g.enabled AND u.enabled AND (g.expires_at IS NULL OR g.expires_at>now())
		FROM gateway_keys g JOIN users u ON u.id=g.user_id WHERE g.id=$1 AND g.deleted_at IS NULL`, id).
		Scan(&key.Models, &key.UpstreamKeyIDs, &key.PricedOnly, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "not_found")
		return
	}
	if err != nil {
		adminDBError(w, err)
		return
	}
	models := []keyUsageModel{}
	if active {
		models, err = a.availableUsageModels(r.Context(), key)
		if err != nil {
			adminDBError(w, err)
			return
		}
	}
	writeJSON(w, 200, map[string]any{"data": models})
}

func (a *App) availableUsageModels(ctx context.Context, key GatewayKey) ([]keyUsageModel, error) {
	const query = `SELECT DISTINCT ` + catalogModelID + ` AS model_id,k.platform,
		CASE k.platform WHEN 'gemini' THEN m.data->'supportedGenerationMethods'
		WHEN 'bailian' THEN m.data->'capabilities' END AS hints` + modelCatalogScope + `
		AND NOT EXISTS(SELECT 1 FROM cooldowns c WHERE c.scope='key' AND c.scope_id=k.id AND c.until_at>now()
			AND (c.model IN ('*',m.model) OR (k.platform='gemini' AND c.model IN (` + catalogModelID + `,'models/'||` + catalogModelID + `))))
		ORDER BY model_id,k.platform`
	rows, err := a.DB.Query(ctx, query, key.PricedOnly, key.UpstreamKeyIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	models := []keyUsageModel{}
	for rows.Next() {
		var id, platform string
		var hints []byte
		if err := rows.Scan(&id, &platform, &hints); err != nil {
			return nil, err
		}
		name := id
		if platform == "gemini" {
			name = "models/" + id
			if !modelIdentifier.MatchString(id) || strings.ContainsAny(id, "/:") {
				continue
			}
		}
		if !allowedModel(key, id) && !allowedModel(key, name) {
			continue
		}
		// The ORDER BY keeps copies from different accounts together.
		last := len(models) - 1
		if last < 0 || models[last].Model != name || models[last].Platform != platform {
			models = append(models, keyUsageModel{Model: name, Platform: platform})
			last++
		}
		model := &models[last]
		switch platform {
		case "gemini":
			model.Methods = mergeCatalogHints(model.Methods, hints, geminiCatalogMethods)
		case "bailian":
			model.Capabilities = mergeCatalogHints(model.Capabilities, hints, bailianCatalogCapabilities)
		}
	}
	return models, rows.Err()
}
