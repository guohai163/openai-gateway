package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestModerationsProxy(t *testing.T) {
	a, srv := testApp(t)
	seed(t, a)
	ctx := context.Background()
	seedOrdinary(t, a, "moderation-caller")
	const (
		path          = "/v1/moderations"
		defaultModel  = "omni-moderation-latest"
		snapshotModel = "omni-moderation-2024-09-26"
		textInput     = `"A quiet garden"`
		imageInput    = `[{"type":"text","text":"A quiet garden"},{"type":"image_url","image_url":{"url":"data:image/png;base64,aW1hZ2U="}}]`
		result        = `{"id":"modr-test","model":"omni-moderation-2024-09-26","results":[{"flagged":false,"categories":{"violence":false},"category_scores":{"violence":0.0012},"category_applied_input_types":{"violence":["text","image"]}}]}`
	)
	if _, err := a.DB.Exec(ctx, "UPDATE upstream_keys SET platform='bailian' WHERE id='k1'"); err != nil {
		t.Fatal(err)
	}
	models := []string{defaultModel, snapshotModel}
	if _, err := a.DB.Exec(ctx, `INSERT INTO models(upstream_key_id,model,data)
SELECT id,model,jsonb_build_object('id',model,'object','model')
FROM upstream_keys CROSS JOIN unnest($1::text[]) AS model`, models); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO model_pricing(platform,model,currency,input_price,output_price,long_context_policy,source_current)
SELECT platform,model,currency,0,0,'none',true
FROM (VALUES ('openai','USD'),('bailian','CNY')) AS prices(platform,currency)
CROSS JOIN unnest($1::text[]) AS model`, models); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, "UPDATE gateway_keys SET models=$1,user_id='moderation-caller' WHERE id='g1'", models); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != path || r.Header.Get("Authorization") != "Bearer sk-test-k2" {
			t.Errorf("unexpected moderation upstream request: %s %s", r.Method, r.URL.Path)
		}
		var received struct {
			Model string          `json:"model"`
			Input json.RawMessage `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Error(err)
		}
		switch string(received.Input) {
		case textInput:
			if received.Model != snapshotModel {
				t.Errorf("explicit model changed: %q", received.Model)
			}
		case imageInput:
			if received.Model != defaultModel {
				t.Errorf("unexpected default model: %q", received.Model)
			}
		default:
			t.Errorf("moderation input changed: %s", received.Input)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, result)
	}))
	defer upstream.Close()
	a.Config.UpstreamURL = upstream.URL

	for _, body := range []string{
		fmt.Sprintf(`{"model":%q,"input":%s}`, snapshotModel, textInput),
		fmt.Sprintf(`{"input":%s}`, imageInput),
	} {
		status, response := request(t, srv.URL, http.MethodPost, path, "openai-g1", body)
		if status != http.StatusOK || string(response) != result {
			t.Fatalf("moderation response: %d %s", status, response)
		}
	}
	for _, tc := range []struct {
		token, input, code string
		status             int
	}{
		{"", `{"input":"hello"}`, "invalid_api_key", http.StatusUnauthorized},
		{"openai-g2", `{"input":"hello"}`, "model_not_allowed", http.StatusForbidden},
		{"openai-g2", `{"model":"omni-moderation-2024-09-26","input":"hello"}`, "model_not_allowed", http.StatusForbidden},
		{"openai-g1", `{"model":"","input":"hello"}`, "model_required", http.StatusBadRequest},
	} {
		status, response := request(t, srv.URL, http.MethodPost, path, tc.token, tc.input)
		if status != tc.status || !bytes.Contains(response, []byte(tc.code)) {
			t.Errorf("moderation authorization: got %d %s, want %d %s", status, response, tc.status, tc.code)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("unexpected number of upstream moderation requests: %d", calls.Load())
	}
}
