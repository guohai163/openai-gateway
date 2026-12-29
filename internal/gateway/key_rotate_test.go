package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type rotatedKeyResult struct {
	Key               string
	Prefix            string
	ExpiresAt         time.Time  `json:"expires_at"`
	PreviousPrefix    string     `json:"previous_prefix"`
	PreviousExpiresAt *time.Time `json:"previous_expires_at"`
}

func rotationBody(prefix string, hours int) string {
	return fmt.Sprintf(`{"current_prefix":%q,"expires_in_days":90,"grace_hours":%d}`, prefix, hours)
}

func rotateForTest(t *testing.T, s testSession, id, prefix string, hours int) rotatedKeyResult {
	t.Helper()
	status, body := s.call(t, "POST", "gateway_keys/"+id+"/rotate", rotationBody(prefix, hours))
	var result rotatedKeyResult
	if err := json.Unmarshal(body, &result); err != nil || status != 200 || result.Prefix == "" || !strings.HasPrefix(result.Key, result.Prefix) {
		t.Fatal("rotation failed", status, err)
	}
	return result
}

func checkKeyAccess(t *testing.T, server string, want int, tokens ...string) {
	t.Helper()
	for _, token := range tokens {
		if status, _ := request(t, server, "GET", "/v1/models", token, ""); status != want {
			t.Fatalf("model listing returned %d, want %d", status, want)
		}
	}
}

func TestPrivateKeyRotationOverlapAndRevocation(t *testing.T) {
	a, srv := testApp(t)
	seed(t, a)
	seedPricedModel(t, a)
	seedOrdinary(t, a, "alice")
	seedOrdinary(t, a, "bob")
	alice := fixtureSession(t, a, srv.URL, "alice")
	bob := fixtureSession(t, a, srv.URL, "bob")
	status, body := alice.call(t, "POST", "gateway_keys", `{"name":"client","models":["test-model"],"cidrs":["127.0.0.1"],"expires_in_days":30}`)
	var original struct{ ID, Key string }
	if err := json.Unmarshal(body, &original); err != nil || status != 201 {
		t.Fatal("create key", status, err)
	}
	path := "gateway_keys/" + original.ID
	setBudget(t, a, original.ID, spendLimits{"USD": {Daily: "0"}})
	var prefix string
	var expires time.Time
	if err := a.DB.QueryRow(t.Context(), `UPDATE gateway_keys SET expires_at=now()+interval '2 hours' WHERE id=$1 RETURNING prefix,expires_at`, original.ID).Scan(&prefix, &expires); err != nil {
		t.Fatal(err)
	}
	if status, _ := bob.call(t, "POST", path+"/rotate", rotationBody(prefix, 24)); status != 404 {
		t.Fatal("another user could rotate the key", status)
	}
	noCSRF := alice
	noCSRF.csrf = ""
	if status, _ := noCSRF.call(t, "POST", path+"/rotate", rotationBody(prefix, 24)); status != 403 {
		t.Fatal("rotation did not require CSRF", status)
	}
	next := rotateForTest(t, alice, original.ID, prefix, 24)
	if next.Key == original.Key || next.PreviousPrefix != prefix || next.PreviousExpiresAt == nil || !next.PreviousExpiresAt.Equal(expires) {
		t.Fatal("rotation did not respect the original expiry")
	}
	if duration := time.Until(next.ExpiresAt); duration < 90*24*time.Hour-time.Minute || duration > 90*24*time.Hour+time.Minute {
		t.Fatal("incorrect new validity period", duration)
	}
	checkKeyAccess(t, srv.URL, 200, original.Key, next.Key)
	if status, _ := alice.call(t, "PATCH", path, `{"enabled":false}`); status != 200 {
		t.Fatal("disable failed", status)
	}
	checkKeyAccess(t, srv.URL, 401, original.Key, next.Key)
	if status, _ := alice.call(t, "PATCH", path, `{"enabled":true}`); status != 200 {
		t.Fatal("re-enable failed", status)
	}
	for _, token := range []string{original.Key, next.Key} {
		status, body = request(t, srv.URL, "POST", "/v1/chat/completions", token, `{"model":"test-model","messages":[]}`)
		if status != 429 || !bytes.Contains(body, []byte("daily_spend_limit_exceeded")) {
			t.Fatal("credential lost the shared spend limit", status)
		}
	}
	status, body = alice.call(t, "GET", "gateway_keys", "")
	var list struct{ Data []rotatedKeyResult }
	if err := json.Unmarshal(body, &list); err != nil || status != 200 || len(list.Data) != 1 {
		t.Fatal("expected one key for the owner", status, err)
	}
	row := list.Data[0]
	if row.Prefix != next.Prefix || row.PreviousPrefix != prefix || row.PreviousExpiresAt == nil || !row.PreviousExpiresAt.Equal(expires) {
		t.Fatal("incorrect prefixes or old deadline in key list")
	}
	for _, forbidden := range []string{original.Key, next.Key, hash(original.Key), hash(next.Key), "token_hash", `"secret"`} {
		if bytes.Contains(body, []byte(forbidden)) {
			t.Fatal("list exposed credential data")
		}
	}
	if status, body = alice.call(t, "POST", path+"/reveal", "{}"); status != 200 || !bytes.Contains(body, []byte(next.Key)) || bytes.Contains(body, []byte(original.Key)) {
		t.Fatal("reveal should return only the new key")
	}
	if status, _ := alice.call(t, "POST", path+"/rotate", rotationBody(next.Prefix, 0)); status != 409 {
		t.Fatal("second rotation replaced an active pair", status)
	}
	revoke := fmt.Sprintf(`{"previous_prefix":%q}`, prefix)
	if status, _ := noCSRF.call(t, "POST", path+"/revoke_previous", revoke); status != 403 {
		t.Fatal("revocation did not require CSRF", status)
	}
	if status, _ := bob.call(t, "POST", path+"/revoke_previous", revoke); status != 404 {
		t.Fatal("another user could revoke the previous key", status)
	}
	if status, _ := alice.call(t, "POST", path+"/revoke_previous", `{"previous_prefix":"stale"}`); status != 409 {
		t.Fatal("stale revocation accepted", status)
	}
	if status, _ := alice.call(t, "POST", path+"/revoke_previous", revoke); status != 200 {
		t.Fatal("revocation failed", status)
	}
	checkKeyAccess(t, srv.URL, 401, original.Key)
	checkKeyAccess(t, srv.URL, 200, next.Key)
	var rotations, revocations int
	err := a.DB.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE action='rotate'), count(*) FILTER (WHERE action='revoke_previous')
 FROM audit_logs WHERE resource='gateway_keys' AND resource_id=$1 AND actor_id='alice'`, original.ID).Scan(&rotations, &revocations)
	if err != nil || rotations != 1 || revocations != 1 {
		t.Fatal("expected exactly one audit for each successful change", rotations, revocations, err)
	}
}

func TestPrivateKeyRotationExpirationAndDeletion(t *testing.T) {
	a, srv := testApp(t)
	seed(t, a)
	admin := fixtureSession(t, a, srv.URL, "bootstrap")
	if _, err := a.DB.Exec(t.Context(), "UPDATE gateway_keys SET expires_at=now()-interval '1 hour' WHERE id='g1'"); err != nil {
		t.Fatal(err)
	}
	if status, body := admin.call(t, "POST", "gateway_keys/g1/rotate", "{}"); status != 409 || !bytes.Contains(body, []byte("key_rotation_required")) {
		t.Fatal("legacy recovery should direct expired keys to renewal", status)
	}
	first := rotateForTest(t, admin, "g1", "openai-test", 24)
	if first.PreviousPrefix != "" || first.PreviousExpiresAt != nil {
		t.Fatal("already expired key received a grace period")
	}
	checkKeyAccess(t, srv.URL, 401, "openai-g1")
	second := rotateForTest(t, admin, "g1", first.Prefix, 168)
	if second.PreviousExpiresAt == nil || second.ExpiresAt.Sub(*second.PreviousExpiresAt).Round(time.Second) != (90*24-168)*time.Hour {
		t.Fatal("incorrect overlap duration")
	}
	checkKeyAccess(t, srv.URL, 200, first.Key, second.Key)
	if _, err := a.DB.Exec(t.Context(), "UPDATE gateway_keys SET previous_expires_at=now() WHERE id='g1'"); err != nil {
		t.Fatal(err)
	}
	checkKeyAccess(t, srv.URL, 401, first.Key)
	checkKeyAccess(t, srv.URL, 200, second.Key)
	status, body := admin.call(t, "GET", "gateway_keys", "")
	if status != 200 || !bytes.Contains(body, []byte(second.Prefix)) || bytes.Contains(body, []byte(first.Prefix)) {
		t.Fatal("expired credential should no longer appear in the list", status)
	}
	if status, _ := admin.call(t, "POST", "gateway_keys/g1/revoke_previous", fmt.Sprintf(`{"previous_prefix":%q}`, first.Prefix)); status != 409 {
		t.Fatal("expired key still considered active", status)
	}
	third := rotateForTest(t, admin, "g1", second.Prefix, 1)
	checkKeyAccess(t, srv.URL, 200, second.Key, third.Key)
	if status, _ := admin.call(t, "DELETE", "gateway_keys/g1", ""); status != 200 {
		t.Fatal("delete failed", status)
	}
	checkKeyAccess(t, srv.URL, 401, second.Key, third.Key)
	var cleared bool
	if err := a.DB.QueryRow(t.Context(), "SELECT previous_token_hash IS NULL AND previous_prefix IS NULL AND previous_expires_at IS NULL FROM gateway_keys WHERE id='g1'").Scan(&cleared); err != nil || !cleared {
		t.Fatal("deleted key retained the previous credential", err)
	}
}

func TestPrivateKeyRotationValidationAndConcurrentRetry(t *testing.T) {
	a, srv := testApp(t)
	seed(t, a)
	admin := fixtureSession(t, a, srv.URL, "bootstrap")
	const path = "gateway_keys/g1/rotate"
	for _, body := range []string{
		`null`, `{"grace_hours":null}`,
		`{"current_prefix":"openai-test","expires_in_days":30,"grace_hours":null}`,
		`{"current_prefix":"openai-test","expires_in_days":30,"grace_hours":1,"extra":true}`,
		rotationBody("openai-test", -1), rotationBody("openai-test", 169),
		`{"current_prefix":"openai-test","expires_in_days":7,"grace_hours":1}`,
		`{"current_prefix":"openai-test","expires_in_days":30}`,
	} {
		if status, _ := admin.call(t, "POST", path, body); status != 400 {
			t.Fatal("invalid rotation accepted", status, body)
		}
	}
	// No overlap means only the expected current prefix protects against retries.
	var wg sync.WaitGroup
	var statuses [2]int
	var results [2][]byte
	for i := range statuses {
		wg.Go(func() {
			statuses[i], results[i] = admin.call(t, "POST", path, rotationBody("openai-test", 0))
		})
	}
	wg.Wait()
	winner := 0
	if statuses[1] == 200 {
		winner = 1
	}
	if statuses[winner] != 200 || statuses[1-winner] != 409 {
		t.Fatal("expected exactly one rotation", statuses)
	}
	var next rotatedKeyResult
	if err := json.Unmarshal(results[winner], &next); err != nil || next.PreviousPrefix != "" || next.PreviousExpiresAt != nil {
		t.Fatal("unexpected grace period", err)
	}
	checkKeyAccess(t, srv.URL, 401, "openai-g1")
	checkKeyAccess(t, srv.URL, 200, next.Key)
}
