CREATE TABLE smtp_settings (
 id boolean PRIMARY KEY DEFAULT true CHECK (id),
 host text NOT NULL, port integer NOT NULL, implicit_tls boolean NOT NULL,
 username text NOT NULL, password bytea, sender text NOT NULL, recipient text NOT NULL
);
CREATE TABLE upstream_alerts (
 id text PRIMARY KEY, name text NOT NULL, platform text NOT NULL, reason text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), next_attempt timestamptz NOT NULL DEFAULT now()
);
