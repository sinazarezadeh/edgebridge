package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type PostgresRepository struct{ db *sql.DB }

func NewPostgresRepository(ctx context.Context, dsn string) (*PostgresRepository, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	if err = db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	r := &PostgresRepository{db: db}
	if err = r.ensureSchema(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return r, nil
}

func (r *PostgresRepository) ensureSchema(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS services (
id TEXT PRIMARY KEY, name TEXT NOT NULL, node_id TEXT NOT NULL DEFAULT '', guest_id TEXT NOT NULL DEFAULT '', target_ip INET,
target_port INTEGER NOT NULL CHECK (target_port BETWEEN 1 AND 65535), in_port INTEGER NOT NULL DEFAULT 0, out_port INTEGER NOT NULL DEFAULT 0, protocol TEXT NOT NULL DEFAULT 'http',
hostname TEXT NOT NULL UNIQUE, tls_enabled BOOLEAN NOT NULL DEFAULT TRUE, tunnel_tls BOOLEAN NOT NULL DEFAULT FALSE, tls_mode TEXT NOT NULL DEFAULT '', cert_email TEXT NOT NULL DEFAULT '', certificate_id TEXT NOT NULL DEFAULT '', public_access BOOLEAN NOT NULL DEFAULT TRUE,
status TEXT NOT NULL, error_message TEXT, created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL)`)
	if err != nil {
		return err
	}
	for _, stmt := range []string{
		`ALTER TABLE services ADD COLUMN IF NOT EXISTS node_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE services ADD COLUMN IF NOT EXISTS in_port INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE services ADD COLUMN IF NOT EXISTS out_port INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE services ADD COLUMN IF NOT EXISTS tunnel_tls BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE services ADD COLUMN IF NOT EXISTS tls_mode TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE services ADD COLUMN IF NOT EXISTS cert_email TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE services ADD COLUMN IF NOT EXISTS certificate_id TEXT NOT NULL DEFAULT ''`,
	} {
		if _, err = r.db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	_, err = r.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS jobs (id TEXT PRIMARY KEY, service_id TEXT NOT NULL, job_type TEXT NOT NULL, status TEXT NOT NULL, error_message TEXT, started_at TIMESTAMPTZ, finished_at TIMESTAMPTZ)`)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS audit_logs (id BIGSERIAL PRIMARY KEY,actor_id TEXT,action TEXT NOT NULL,resource_type TEXT NOT NULL,resource_id TEXT NOT NULL,metadata JSONB NOT NULL DEFAULT '{}'::jsonb,created_at TIMESTAMPTZ NOT NULL)`)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS domains (hostname TEXT PRIMARY KEY, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS host_service_actions (agent_id TEXT NOT NULL, service_name TEXT NOT NULL, action TEXT NOT NULL, status TEXT NOT NULL, error_message TEXT, updated_at TIMESTAMPTZ NOT NULL, PRIMARY KEY(agent_id, service_name))`)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS idempotency_records (key TEXT PRIMARY KEY, status INTEGER NOT NULL, response_body BYTEA NOT NULL, created_at TIMESTAMPTZ NOT NULL)`)
	return err
}

func (r *PostgresRepository) GetIdempotencyRecord(key string) (IdempotencyRecord, error) {
	var x IdempotencyRecord
	err := r.db.QueryRow(`SELECT key,status,response_body,created_at FROM idempotency_records WHERE key=$1`, key).Scan(&x.Key, &x.Status, &x.Body, &x.CreatedAt)
	return x, err
}

func (r *PostgresRepository) SaveIdempotencyRecord(x IdempotencyRecord) error {
	_, err := r.db.Exec(`INSERT INTO idempotency_records(key,status,response_body,created_at) VALUES($1,$2,$3,$4) ON CONFLICT(key) DO NOTHING`, x.Key, x.Status, x.Body, x.CreatedAt)
	return err
}

func (r *PostgresRepository) ListPendingHostServiceActions(agentID string) ([]HostServiceAction, error) {
	rows, err := r.db.Query(`SELECT agent_id,service_name,action,status,COALESCE(error_message,''),updated_at FROM host_service_actions WHERE agent_id=$1 AND status='Pending' ORDER BY updated_at`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HostServiceAction{}
	for rows.Next() {
		var x HostServiceAction
		if err := rows.Scan(&x.AgentID, &x.ServiceName, &x.Action, &x.Status, &x.Error, &x.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (r *PostgresRepository) GetHostServiceAction(agentID, serviceName string) (HostServiceAction, error) {
	var x HostServiceAction
	err := r.db.QueryRow(`SELECT agent_id,service_name,action,status,COALESCE(error_message,''),updated_at FROM host_service_actions WHERE agent_id=$1 AND service_name=$2`, agentID, serviceName).Scan(&x.AgentID, &x.ServiceName, &x.Action, &x.Status, &x.Error, &x.UpdatedAt)
	return x, err
}

func (r *PostgresRepository) SaveHostServiceAction(x HostServiceAction) error {
	_, err := r.db.Exec(`INSERT INTO host_service_actions(agent_id,service_name,action,status,error_message,updated_at) VALUES($1,$2,$3,$4,NULLIF($5,''),$6) ON CONFLICT(agent_id,service_name) DO UPDATE SET action=EXCLUDED.action,status=EXCLUDED.status,error_message=EXCLUDED.error_message,updated_at=EXCLUDED.updated_at`, x.AgentID, x.ServiceName, x.Action, x.Status, x.Error, x.UpdatedAt)
	return err
}
func (r *PostgresRepository) ListDomains() ([]string, error) {
	rows, err := r.db.Query(`SELECT hostname FROM domains ORDER BY hostname`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var x string
		if err := rows.Scan(&x); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
func (r *PostgresRepository) SaveDomain(x string) error {
	_, err := r.db.Exec(`INSERT INTO domains(hostname) VALUES($1) ON CONFLICT DO NOTHING`, x)
	return err
}
func (r *PostgresRepository) DeleteDomain(x string) error {
	_, err := r.db.Exec(`DELETE FROM domains WHERE hostname=$1`, x)
	return err
}

func (r *PostgresRepository) ListAuditLogs() ([]AuditLog, error) {
	rows, err := r.db.Query(`SELECT id,COALESCE(actor_id,''),action,resource_type,resource_id,metadata,created_at FROM audit_logs ORDER BY created_at DESC LIMIT 1000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditLog{}
	for rows.Next() {
		var a AuditLog
		var raw []byte
		if err := rows.Scan(&a.ID, &a.ActorID, &a.Action, &a.ResourceType, &a.ResourceID, &raw, &a.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &a.Metadata)
		out = append(out, a)
	}
	return out, rows.Err()
}
func (r *PostgresRepository) SaveAuditLog(a AuditLog) error {
	raw, _ := json.Marshal(a.Metadata)
	_, err := r.db.Exec(`INSERT INTO audit_logs(actor_id,action,resource_type,resource_id,metadata,created_at) VALUES(NULLIF($1,''),$2,$3,$4,$5,$6)`, a.ActorID, a.Action, a.ResourceType, a.ResourceID, raw, a.CreatedAt)
	return err
}

func (r *PostgresRepository) ListJobs() ([]Job, error) {
	rows, err := r.db.Query(`SELECT id,service_id,job_type,status,COALESCE(error_message,''),COALESCE(started_at,'epoch'::timestamptz),finished_at FROM jobs ORDER BY COALESCE(started_at,'epoch'::timestamptz) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.ID, &j.ServiceID, &j.Type, &j.Status, &j.Error, &j.StartedAt, &j.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}
func (r *PostgresRepository) SaveJob(j Job) error {
	_, err := r.db.Exec(`INSERT INTO jobs(id,service_id,job_type,status,error_message,started_at,finished_at) VALUES($1,$2,$3,$4,NULLIF($5,''),NULLIF($6,'0001-01-01 00:00:00+00'::timestamptz),$7) ON CONFLICT(id) DO UPDATE SET status=EXCLUDED.status,error_message=EXCLUDED.error_message,started_at=EXCLUDED.started_at,finished_at=EXCLUDED.finished_at`, j.ID, j.ServiceID, j.Type, j.Status, j.Error, j.StartedAt, j.FinishedAt)
	return err
}

func (r *PostgresRepository) ListServices() ([]Service, error) {
	rows, err := r.db.Query(`SELECT id,name,node_id,guest_id,COALESCE(host(target_ip),''),hostname,target_port,in_port,out_port,protocol,tls_enabled,tunnel_tls,tls_mode,cert_email,certificate_id,public_access,status,COALESCE(error_message,''),created_at,updated_at FROM services ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Service{}
	for rows.Next() {
		var x Service
		if err := rows.Scan(&x.ID, &x.Name, &x.NodeID, &x.GuestID, &x.TargetIP, &x.Hostname, &x.TargetPort, &x.InPort, &x.OutPort, &x.Protocol, &x.TLS, &x.TunnelTLS, &x.TLSMode, &x.CertEmail, &x.CertificateID, &x.Public, &x.Status, &x.Error, &x.CreatedAt, &x.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
func (r *PostgresRepository) GetService(id string) (Service, error) {
	var x Service
	err := r.db.QueryRow(`SELECT id,name,node_id,guest_id,COALESCE(host(target_ip),''),hostname,target_port,in_port,out_port,protocol,tls_enabled,tunnel_tls,tls_mode,cert_email,certificate_id,public_access,status,COALESCE(error_message,''),created_at,updated_at FROM services WHERE id=$1`, id).Scan(&x.ID, &x.Name, &x.NodeID, &x.GuestID, &x.TargetIP, &x.Hostname, &x.TargetPort, &x.InPort, &x.OutPort, &x.Protocol, &x.TLS, &x.TunnelTLS, &x.TLSMode, &x.CertEmail, &x.CertificateID, &x.Public, &x.Status, &x.Error, &x.CreatedAt, &x.UpdatedAt)
	return x, err
}
func (r *PostgresRepository) SaveService(x Service) error {
	_, err := r.db.Exec(`INSERT INTO services(id,name,node_id,guest_id,target_ip,hostname,target_port,in_port,out_port,protocol,tls_enabled,tunnel_tls,tls_mode,cert_email,certificate_id,public_access,status,error_message,created_at,updated_at) VALUES($1,$2,$3,$4,NULLIF($5,'')::inet,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,NULLIF($17,''),$18,$19,$20) ON CONFLICT(id) DO UPDATE SET name=EXCLUDED.name,node_id=EXCLUDED.node_id,guest_id=EXCLUDED.guest_id,target_ip=EXCLUDED.target_ip,hostname=EXCLUDED.hostname,target_port=EXCLUDED.target_port,in_port=EXCLUDED.in_port,out_port=EXCLUDED.out_port,protocol=EXCLUDED.protocol,tls_enabled=EXCLUDED.tls_enabled,tunnel_tls=EXCLUDED.tunnel_tls,tls_mode=EXCLUDED.tls_mode,cert_email=EXCLUDED.cert_email,certificate_id=EXCLUDED.certificate_id,public_access=EXCLUDED.public_access,status=EXCLUDED.status,error_message=EXCLUDED.error_message,updated_at=EXCLUDED.updated_at`, x.ID, x.Name, x.NodeID, x.GuestID, x.TargetIP, x.Hostname, x.TargetPort, x.InPort, x.OutPort, x.Protocol, x.TLS, x.TunnelTLS, x.TLSMode, x.CertEmail, x.CertificateID, x.Public, string(x.Status), x.Error, x.CreatedAt, x.UpdatedAt)
	return err
}
func (r *PostgresRepository) DeleteService(id string) error {
	_, err := r.db.Exec(`UPDATE services SET status='Deleted',updated_at=$2 WHERE id=$1`, id, time.Now().UTC())
	return err
}
func (r *PostgresRepository) Close() error { return r.db.Close() }

func openRepository() (ServiceRepository, func(), error) {
	dsn := getenv("EDGE_DATABASE_URL")
	if dsn == "" {
		return nil, func() {}, nil
	}
	r, err := NewPostgresRepository(context.Background(), dsn)
	if err != nil {
		return nil, func() {}, fmt.Errorf("postgres: %w", err)
	}
	return r, func() { _ = r.Close() }, nil
}
