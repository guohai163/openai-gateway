package gateway

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type smtpSettings struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	ImplicitTLS bool   `json:"implicit_tls"`
	Username    string `json:"username"`
	Sender      string `json:"sender"`
	Recipient   string `json:"recipient"`
	HasPassword bool   `json:"has_password"`
}

func (a *App) smtpAdmin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	switch r.Method {
	case http.MethodGet:
		settings := smtpSettings{Port: 587}
		err := a.DB.QueryRow(ctx, "SELECT host,port,implicit_tls,username,sender,recipient,password IS NOT NULL FROM smtp_settings").Scan(&settings.Host, &settings.Port, &settings.ImplicitTLS, &settings.Username, &settings.Sender, &settings.Recipient, &settings.HasPassword)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			adminDBError(w, err)
			return
		}
		writeJSON(w, 200, settings)
	case http.MethodPut:
		var in struct {
			smtpSettings
			Password string `json:"password"`
		}
		if !decode(w, r, &in) {
			return
		}
		in.Host = strings.TrimSpace(in.Host)
		sender, senderErr := mail.ParseAddress(in.Sender)
		recipient, recipientErr := mail.ParseAddress(in.Recipient)
		if in.Host == "" || strings.ContainsAny(in.Host, " \t\r\n/@") || in.Port < 1 || in.Port > 65535 || senderErr != nil || recipientErr != nil {
			writeError(w, 400, "invalid_smtp_settings")
			return
		}
		var password []byte
		if in.Password != "" {
			var err error
			password, err = seal(a.Config.MasterKey, in.Password)
			if err != nil {
				writeError(w, 500, "encryption_failed")
				return
			}
		}
		_, err := a.DB.Exec(ctx, `INSERT INTO smtp_settings(host,port,implicit_tls,username,password,sender,recipient)
 VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(id) DO UPDATE SET host=$1,port=$2,implicit_tls=$3,username=$4,
 password=CASE WHEN smtp_settings.host=$1 AND smtp_settings.username=$4 THEN coalesce($5,smtp_settings.password) ELSE $5 END,
 sender=$6,recipient=$7`, in.Host, in.Port, in.ImplicitTLS, in.Username, password, sender.Address, recipient.Address)
		if err != nil {
			adminDBError(w, err)
			return
		}
		a.audit(ctx, "update", "smtp_settings", "smtp")
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		writeError(w, 405, "method_not_allowed")
	}
}

func (a *App) disableUpstream(ctx context.Context, id, reason string, quota bool) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err := a.DB.Exec(ctx, `WITH disabled AS (
 UPDATE upstream_keys SET enabled=false,quota_blocked=$3,invalid=NOT $3,last_error=$2,next_probe_at=NULL
 WHERE id=$1 AND enabled AND deleted_at IS NULL RETURNING name,platform
 )
 INSERT INTO upstream_alerts(id,name,platform,reason) SELECT $4,name,platform,$2 FROM disabled`, id, reason, quota, newID())
	return err == nil
}

func (a *App) testSMTP(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	var s smtpSettings
	var blob []byte
	err := a.DB.QueryRow(ctx, "SELECT host,port,implicit_tls,username,password,sender,recipient FROM smtp_settings").Scan(
		&s.Host, &s.Port, &s.ImplicitTLS, &s.Username, &blob, &s.Sender, &s.Recipient)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 400, "smtp_not_configured")
		return
	}
	if err != nil {
		adminDBError(w, err)
		return
	}
	var password string
	if len(blob) > 0 {
		password, err = openSecret(a.Config.MasterKey, blob)
		if err != nil {
			writeError(w, 500, "smtp_credentials_unavailable")
			return
		}
	}
	err = sendSMTP(ctx, s, password, "Gateway SMTP test", "This test email was sent from the gateway's email alert settings.\r\n")
	if err != nil {
		writeError(w, 502, err.Error())
		return
	}
	a.audit(ctx, "test", "smtp_settings", "smtp")
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func sendSMTP(ctx context.Context, s smtpSettings, password, subject, body string) error {
	addr := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	config := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	dialer := net.Dialer{}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return errors.New("smtp_connection_failed")
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err = conn.SetDeadline(deadline); err != nil {
		return errors.New("smtp_connection_failed")
	}
	if s.ImplicitTLS {
		conn = tls.Client(conn, config)
	}
	client, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return errors.New("smtp_connection_failed")
	}
	defer client.Close()
	if !s.ImplicitTLS {
		if err = client.StartTLS(config); err != nil {
			return errors.New("smtp_tls_failed")
		}
	}
	if s.Username != "" {
		if err = client.Auth(smtp.PlainAuth("", s.Username, password, s.Host)); err != nil {
			return errors.New("smtp_auth_failed")
		}
	}
	if err = client.Mail(s.Sender); err != nil {
		return errors.New("smtp_sender_rejected")
	}
	if err = client.Rcpt(s.Recipient); err != nil {
		return errors.New("smtp_recipient_rejected")
	}
	out, err := client.Data()
	if err != nil {
		return errors.New("smtp_delivery_failed")
	}
	_, err = fmt.Fprintf(out, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s", s.Sender, s.Recipient, subject, body)
	if err != nil {
		return errors.New("smtp_delivery_failed")
	}
	if err := out.Close(); err != nil {
		return errors.New("smtp_delivery_failed")
	}
	return nil
}

func (a *App) runAlertDelivery(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		if err := a.deliverUpstreamAlert(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("upstream email alert delivery deferred")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (a *App) deliverUpstreamAlert(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var s smtpSettings
	var blob []byte
	var id, name, platform, reason string
	var created time.Time
	err = tx.QueryRow(ctx, `SELECT s.host,s.port,s.implicit_tls,s.username,s.password,s.sender,s.recipient,
 a.id,a.name,a.platform,a.reason,a.created_at FROM upstream_alerts a CROSS JOIN smtp_settings s
 WHERE a.next_attempt<=now() ORDER BY a.created_at LIMIT 1 FOR UPDATE OF a SKIP LOCKED`).Scan(
		&s.Host, &s.Port, &s.ImplicitTLS, &s.Username, &blob, &s.Sender, &s.Recipient, &id, &name, &platform, &reason, &created)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var password string
	if len(blob) > 0 {
		password, err = openSecret(a.Config.MasterKey, blob)
	}
	if err == nil {
		sendCtx, sendCancel := context.WithTimeout(ctx, 8*time.Second)
		err = sendSMTP(sendCtx, s, password, "Gateway upstream account disabled", fmt.Sprintf("Account: %s\r\nPlatform: %s\r\nReason: %s\r\nTime: %s\r\n", name, platform, reason, created.UTC().Format(time.RFC3339)))
		sendCancel()
	}
	if err != nil {
		if _, updateErr := tx.Exec(ctx, "UPDATE upstream_alerts SET next_attempt=now()+interval '5 minutes' WHERE id=$1", id); updateErr != nil {
			return updateErr
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return commitErr
		}
		return err
	}
	if _, err = tx.Exec(ctx, "DELETE FROM upstream_alerts WHERE id=$1", id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
