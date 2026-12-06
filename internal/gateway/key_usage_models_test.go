package gateway

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func TestKeyUsageModelsMatchOwnerPoolAndPermissions(t *testing.T) {
	a, srv := testApp(t)
	seed(t, a)
	exec := func(query string) {
		t.Helper()
		if _, err := a.DB.Exec(context.Background(), query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users(id,email,password_hash) VALUES('owner','owner@example.com','unused'),('other','other@example.com','unused');
		UPDATE gateway_keys SET user_id='owner',models='{test-model,unpriced,flash,models/blocked}' WHERE id='g1';
		UPDATE upstream_keys SET platform='bailian' WHERE id='k2';
		INSERT INTO upstream_keys(id,name,secret,fingerprint,platform,model_synced_at)
			VALUES('k3','secret account','','k3','gemini',now()),('k4','second account','','k4','gemini',now());
		UPDATE models SET data='{"capabilities":["TG","private-value"],"internal":"private-value"}' WHERE upstream_key_id='k2';
		INSERT INTO models VALUES('k1','unpriced','{}'),('k1','forbidden','{}'),
			('k3','models/flash','{"supportedGenerationMethods":["generateContent","private-value"]}'),
			('k4','flash','{"supportedGenerationMethods":["countTokens"]}'),
			('k3','models/blocked','{}');
		INSERT INTO cooldowns VALUES('key','k3','blocked',now()+interval '1 hour');
		INSERT INTO model_pricing(platform,model,currency,input_price,output_price,source_current,long_context_policy) VALUES
			('openai','test-model','USD',1,1,true,'none'),('openai','forbidden','USD',1,1,true,'none'),
			('bailian','test-model','CNY',1,1,true,'none'),
			('gemini','flash','USD',1,1,true,'none'),('gemini','blocked','USD',1,1,true,'none')`)
	owner := fixtureSession(t, a, srv.URL, "owner")
	admin := fixtureSession(t, a, srv.URL, "bootstrap")
	other := fixtureSession(t, a, srv.URL, "other")
	const path = "gateway_keys/g1/usage_models"
	check := func(session testSession, want string) {
		t.Helper()
		status, body := session.call(t, "GET", path, "")
		var gotData, wantData any
		if status != 200 || json.Unmarshal(body, &gotData) != nil || json.Unmarshal([]byte(want), &wantData) != nil || !reflect.DeepEqual(gotData, wantData) {
			t.Fatalf("usage models: status %d got %s want %s", status, body, want)
		}
	}
	all := `{"data":[{"model":"models/flash","platform":"gemini","methods":["countTokens","generateContent"]},
		{"model":"test-model","platform":"bailian","capabilities":["TG"]},{"model":"test-model","platform":"openai"}]}`
	check(owner, all)
	check(admin, all)
	if status, _ := other.call(t, "GET", path, ""); status != 404 {
		t.Fatalf("other user's key status %d", status)
	}
	exec(`UPDATE gateway_keys SET upstream_key_ids='{k3}',models='{models/flash,models/blocked}' WHERE id='g1'`)
	check(owner, `{"data":[{"model":"models/flash","platform":"gemini","methods":["generateContent"]}]}`)
	exec(`UPDATE upstream_keys SET enabled=false WHERE id='k3'`)
	check(owner, `{"data":[]}`)
	exec(`UPDATE gateway_keys SET upstream_key_ids='{k1}',models='{*}',expires_at=now() WHERE id='g1'`)
	check(admin, `{"data":[]}`)
	exec(`UPDATE gateway_keys SET deleted_at=now() WHERE id='g1'`)
	for _, path := range []string{path, "gateway_keys/missing/usage_models"} {
		if status, _ := admin.call(t, "GET", path, ""); status != 404 {
			t.Fatalf("%s status %d", path, status)
		}
	}
}
