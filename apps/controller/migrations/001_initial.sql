CREATE TABLE IF NOT EXISTS services (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  node_id TEXT NOT NULL DEFAULT '',
  guest_id TEXT NOT NULL DEFAULT '',
  target_ip INET,
  target_port INTEGER NOT NULL CHECK (target_port BETWEEN 1 AND 65535),
  in_port INTEGER NOT NULL DEFAULT 0,
  out_port INTEGER NOT NULL DEFAULT 0,
  protocol TEXT NOT NULL DEFAULT 'http',
  hostname TEXT NOT NULL UNIQUE,
  tls_enabled BOOLEAN NOT NULL DEFAULT TRUE,
  tunnel_tls BOOLEAN NOT NULL DEFAULT FALSE,
  tls_mode TEXT NOT NULL DEFAULT '',
  cert_email TEXT NOT NULL DEFAULT '',
  certificate_id TEXT NOT NULL DEFAULT '',
  public_access BOOLEAN NOT NULL DEFAULT TRUE,
  status TEXT NOT NULL,
  error_message TEXT,
  desired_config_version BIGINT NOT NULL DEFAULT 1,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS agents (
  id TEXT PRIMARY KEY,
  node_id TEXT NOT NULL,
  version TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  certificate_serial TEXT,
  last_heartbeat_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS audit_logs (
  id BIGSERIAL PRIMARY KEY,
  actor_id TEXT,
  action TEXT NOT NULL,
  resource_type TEXT NOT NULL,
  resource_id TEXT NOT NULL,
  metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS jobs (
  id TEXT PRIMARY KEY,
  service_id TEXT NOT NULL,
  job_type TEXT NOT NULL,
  status TEXT NOT NULL,
  error_message TEXT,
  started_at TIMESTAMPTZ,
  finished_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_services_status ON services(status);
CREATE INDEX IF NOT EXISTS idx_audit_resource ON audit_logs(resource_type, resource_id);
CREATE INDEX IF NOT EXISTS idx_jobs_service ON jobs(service_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_logs(created_at DESC);
