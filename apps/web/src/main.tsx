import { FormEvent, useEffect, useMemo, useState } from "react";
import { createRoot } from "react-dom/client";
import "./style.css";

type Service = { id: string; name: string; hostname: string; guest_id: string; node_id?: string; target_ip: string; target_port: number; in_port: number; out_port: number; status: string; tunnel_tls?: boolean; tls_mode?: string; error?: string };
type Job = { id: string; service_id: string; type: string; status: string; error?: string };
type Guest = { id: string; name: string; type: string; status: string; ip?: string; nodeId: string };
type InventoryNode = { node: { id: string; name: string; status: string }; guests: { id: string; name: string; type: string; status: string; ip?: string }[] };
type ApiError = Error & { status?: number };

const api = async <T,>(path: string, init: RequestInit = {}): Promise<T> => {
  const headers = new Headers(init.headers);
  const token = localStorage.getItem("edgebridge_token");
  if (token) headers.set("Authorization", `Bearer ${token}`);
  const response = await fetch(`/api/v1${path}`, { ...init, headers });
  if (!response.ok) { const error = new Error(await response.text()) as ApiError; error.status = response.status; throw error; }
  return response.json();
};

function Login({ onLogin }: { onLogin: () => void }) {
  const [username, setUsername] = useState(""), [password, setPassword] = useState(""), [error, setError] = useState("");
  const submit = async (e: FormEvent) => { e.preventDefault(); try { const r = await fetch("/api/v1/auth/login", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ username, password }) }); if (!r.ok) throw new Error("Invalid credentials"); const data = await r.json(); localStorage.setItem("edgebridge_token", data.token); onLogin(); } catch (err) { setError(String(err)); } };
  return <main className="login"><section className="card"><h2>Sign in to EdgeBridge</h2>{error && <div className="error">{error}</div>}<form onSubmit={submit}><input required placeholder="Username" value={username} onChange={e => setUsername(e.target.value)} /><input required type="password" placeholder="Password" value={password} onChange={e => setPassword(e.target.value)} /><button>Sign in</button></form></section></main>;
}

function Dashboard() {
  const [services, setServices] = useState<Service[]>([]), [jobs, setJobs] = useState<Job[]>([]), [inventory, setInventory] = useState<InventoryNode[]>([]), [error, setError] = useState(""), [loggedIn, setLoggedIn] = useState(true);
  const [form, setForm] = useState({ name: "", hostname: "", guest: "", in_port: "", out_port: "80", protocol: "http", tunnel_tls: true, tls_mode: "acme", cert_email: "" });
  const guests = useMemo<Guest[]>(() => inventory.flatMap(n => n.guests.map(g => ({ ...g, nodeId: n.node.id }))), [inventory]);
  const selected = guests.find(g => `${g.nodeId}/${g.id}` === form.guest);
  const refresh = async () => { try { const [s, j] = await Promise.all([api<Service[]>("/services"), api<Job[]>("/jobs")]); setServices(s); setJobs(j); setError(""); } catch (e) { const err = e as ApiError; if (err.status === 401) setLoggedIn(false); else setError(String(e)); } };
  const loadInventory = async () => { try { setInventory(await api<InventoryNode[]>("/inventory")); } catch (e) { setError(String(e)); } };
  useEffect(() => { refresh(); loadInventory(); }, []);
  const create = async (e: FormEvent) => { e.preventDefault(); if (!selected) { setError("Select a VM or CT first"); return; } try { await api("/services", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name: form.name, hostname: form.hostname, node_id: selected.nodeId, guest_id: selected.id, target_ip: selected.ip || "", in_port: Number(form.in_port) || 0, out_port: Number(form.out_port), target_port: Number(form.out_port), protocol: form.protocol, tls: form.tls_mode !== "off", tunnel_tls: form.tunnel_tls, tls_mode: form.tls_mode, cert_email: form.cert_email, public: true }) }); setForm({ ...form, name: "", hostname: "", guest: "" }); refresh(); } catch (e) { setError(String(e)); } };
  const publish = async (id: string) => { try { await api(`/services/${id}/publish`, { method: "POST" }); refresh(); } catch (e) { setError(String(e)); } };
  if (!loggedIn) return <Login onLogin={() => { setLoggedIn(true); refresh(); }} />;
  return <><header><span>EdgeBridge</span><small>Proxmox service publishing</small><button className="logout" onClick={() => { localStorage.removeItem("edgebridge_token"); setLoggedIn(false); }}>Sign out</button></header><main>{error && <div className="error">{error}</div>}<section className="stats"><div><b>{services.length}</b><span>Services</span></div><div><b>{services.filter(s => s.status === "Active").length}</b><span>Active</span></div><div><b>{jobs.filter(j => j.status === "Failed").length}</b><span>Failed jobs</span></div></section><section className="card"><h2>Publish VM / CT service</h2><form onSubmit={create}><input required placeholder="Service name" value={form.name} onChange={e => setForm({ ...form, name: e.target.value })} /><input required placeholder="Hostname, e.g. app.example.com" value={form.hostname} onChange={e => setForm({ ...form, hostname: e.target.value })} /><select required value={form.guest} onChange={e => setForm({ ...form, guest: e.target.value })}><option value="">Select VM / CT</option>{inventory.map(n => <optgroup key={n.node.id} label={n.node.name}>{n.guests.map(g => <option key={g.id} value={`${n.node.id}/${g.id}`}>{g.type.toUpperCase()} {g.id} · {g.name} · {g.ip || "no IP"}</option>)}</optgroup>)}</select><input type="number" min="1" max="65535" placeholder="Public in port (auto)" value={form.in_port} onChange={e => setForm({ ...form, in_port: e.target.value })} /><input required type="number" min="1" max="65535" placeholder="Guest out port" value={form.out_port} onChange={e => setForm({ ...form, out_port: e.target.value })} /><select value={form.tls_mode} onChange={e => setForm({ ...form, tls_mode: e.target.value })}><option value="acme">Automatic ACME TLS</option><option value="wildcard">Wildcard certificate (DNS-01)</option><option value="off">HTTP only</option></select>{form.tls_mode === "wildcard" && <input required type="email" placeholder="ACME account email" value={form.cert_email} onChange={e => setForm({ ...form, cert_email: e.target.value })} />}<label className="check"><input type="checkbox" checked={form.tunnel_tls} onChange={e => setForm({ ...form, tunnel_tls: e.target.checked })} /> Encrypt server-to-server tunnel</label><button>Create draft</button></form></section><section className="card"><div className="title"><h2>Published services</h2><button onClick={refresh}>Refresh</button></div><table><thead><tr><th>Name</th><th>Hostname</th><th>VM/CT</th><th>Ports</th><th>Status</th><th></th></tr></thead><tbody>{services.map(s => <tr key={s.id}><td>{s.name}</td><td>{s.hostname}</td><td>{s.guest_id || "—"}</td><td>{s.in_port || "auto"} → {s.out_port || s.target_port}</td><td><span className="pill">{s.status}</span>{s.error && <em>{s.error}</em>}</td><td>{s.status === "Draft" && <button onClick={() => publish(s.id)}>Publish</button>}</td></tr>)}</tbody></table></section><section className="card"><div className="title"><h2>Proxmox inventory</h2><button onClick={loadInventory}>Reload</button></div>{inventory.map(n => <div className="node" key={n.node.id}><strong>{n.node.name}</strong><span>{n.node.status}</span>{n.guests.map(g => <div className="guest" key={g.id}>{g.type.toUpperCase()} {g.id} — {g.name} — {g.ip || "IP unavailable"}</div>)}</div>)}</section></main></>;
}

createRoot(document.getElementById("root")!).render(<Dashboard />);
