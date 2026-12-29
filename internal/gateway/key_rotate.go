package gateway

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

func validGatewayKeyDays(days int) bool {
	return days == 30 || days == 90 || days == 120
}

// The empty request is the original recovery action for hash-only keys. It
// replaces a lost credential immediately without changing its expiration.
func (a *App) rotateGatewayKey(w http.ResponseWriter, r *http.Request, id string) {
	// Only {} requests legacy recovery. In particular, a null field must
	// never be interpreted as an instruction to revoke a credential.
	var in map[string]json.RawMessage
	if !decode(w, r, &in) {
		return
	}
	if in == nil {
		writeError(w, 400, "invalid_request")
		return
	}
	var expectedPrefix string
	var days int
	var hours *int
	recovery := len(in) == 0
	if !recovery {
		if len(in) != 3 || json.Unmarshal(in["current_prefix"], &expectedPrefix) != nil || expectedPrefix == "" {
			writeError(w, 400, "invalid_request")
			return
		}
		if json.Unmarshal(in["expires_in_days"], &days) != nil || !validGatewayKeyDays(days) {
			writeError(w, 400, "invalid_expiry")
			return
		}
		if json.Unmarshal(in["grace_hours"], &hours) != nil || hours == nil || *hours < 0 || *hours > 7*24 {
			writeError(w, 400, "invalid_grace_hours")
			return
		}
	}
	ctx := r.Context()
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		adminDBError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	var currentPrefix string
	var recoverable, overlapping bool
	var expiry *time.Time
	var now time.Time
	err = tx.QueryRow(ctx, `SELECT prefix,secret IS NOT NULL,expires_at,coalesce(previous_expires_at>now(),false),now()
 FROM gateway_keys WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&currentPrefix, &recoverable, &expiry, &overlapping, &now)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "not_found")
		return
	}
	if err != nil {
		adminDBError(w, err)
		return
	}
	// Check the displayed prefix under the lock, even for immediate rotations.
	// A retry or a stale console must never invalidate a newly issued key.
	if recovery && recoverable {
		writeError(w, 409, "key_already_recoverable")
		return
	}
	if !recovery && expectedPrefix != currentPrefix {
		writeError(w, 409, "key_changed")
		return
	}
	if overlapping {
		writeError(w, 409, "key_rotation_in_progress")
		return
	}
	var previousExpiry *time.Time
	if !recovery {
		until := now.Add(time.Duration(*hours) * time.Hour)
		if expiry != nil && expiry.Before(until) {
			until = *expiry
		}
		if until.After(now) {
			previousExpiry = &until
		}
		next := now.Add(time.Duration(days) * 24 * time.Hour)
		expiry = &next
	} else if expiry != nil && !expiry.After(now) {
		writeError(w, 409, "key_rotation_required")
		return
	}
	token := gatewayKeyPrefix + randomToken(32)
	prefix := token[:len(gatewayKeyPrefix)+8]
	secret, err := seal(a.Config.MasterKey, token)
	if err != nil {
		adminDBError(w, err)
		return
	}
	var previousPrefix *string
	err = tx.QueryRow(ctx, `UPDATE gateway_keys SET token_hash=$2,prefix=$3,secret=$4,expires_at=$5,
 previous_token_hash=CASE WHEN $6::timestamptz IS NOT NULL THEN token_hash END,
 previous_prefix=CASE WHEN $6::timestamptz IS NOT NULL THEN prefix END,previous_expires_at=$6
 WHERE id=$1 RETURNING previous_prefix`, id, hash(token), prefix, secret, expiry, previousExpiry).Scan(&previousPrefix)
	if err != nil {
		adminDBError(w, err)
		return
	}
	if _, err = tx.Exec(ctx, "INSERT INTO audit_logs(id,action,resource,resource_id,actor_id) VALUES($1,'rotate','gateway_keys',$2,$3)", newID(), id, actorID(ctx)); err != nil {
		adminDBError(w, err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		adminDBError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"key": token, "prefix": prefix, "expires_at": expiry,
		"previous_prefix": previousPrefix, "previous_expires_at": previousExpiry,
	})
}

func (a *App) revokePreviousGatewayKey(w http.ResponseWriter, r *http.Request, id string) {
	var in struct {
		PreviousPrefix string `json:"previous_prefix"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.PreviousPrefix == "" {
		writeError(w, 400, "invalid_request")
		return
	}
	ctx := r.Context()
	tag, err := a.DB.Exec(ctx, `WITH revoked AS (
 UPDATE gateway_keys SET previous_token_hash=NULL,previous_prefix=NULL,previous_expires_at=NULL
 WHERE id=$1 AND deleted_at IS NULL AND previous_prefix=$2 AND previous_expires_at>now() RETURNING id
)
INSERT INTO audit_logs(id,action,resource,resource_id,actor_id)
SELECT $3,'revoke_previous','gateway_keys',id,$4 FROM revoked`, id, in.PreviousPrefix, newID(), actorID(ctx))
	if err != nil {
		adminDBError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, 409, "key_changed")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
