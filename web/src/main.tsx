import React, { useEffect, useMemo, useState } from "react";
import { createRoot } from "react-dom/client";
import {
  Activity,
  ArrowDown,
  ArrowUp,
  Check as CheckIcon,
  ChevronRight,
  CircleHelp,
  Copy,
  Cpu,
  Database,
  HardDrive,
  LayoutDashboard,
  LogOut,
  Menu,
  MoreHorizontal,
  Network,
  Plus,
  RefreshCw,
  Search,
  Server as ServerIcon,
  Settings,
  Shield,
  SlidersHorizontal,
  Terminal,
  Users,
  X,
  Sun,
  Moon,
  Eye,
  Clock,
  Wifi,
  ExternalLink,
} from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { api, useResource, bytes, percent, date, ago, uptime } from "./api";
import { Chart, type ChartSeries } from "./Chart";
import type {
  User,
  Server,
  Point,
  Forecast,
  Audit,
  Check,
  Sample,
} from "./types";
import "./style.css";
import { CheckHistory } from "./CheckHistory";
import { withGaps } from "./chart-data";

type Page = "overview" | "servers" | "services" | "network" | "settings";
type Toast = { message: string; error: boolean };
const pageInfo: Record<Page, [string, string]> = {
  overview: ["Overview", "A clear view of your infrastructure."],
  servers: ["Servers", "Every machine, in one place."],
  services: ["Services", "Keep an eye on the applications that matter."],
  network: ["Network", "Connectivity and traffic across your fleet."],
  settings: ["Settings", "Manage your workspace and account."],
};
const nav: [Page, string, LucideIcon][] = [
  ["overview", "Overview", LayoutDashboard],
  ["servers", "Servers", ServerIcon],
  ["services", "Services", Activity],
  ["network", "Network", Network],
];

function Status({ value }: { value: string }) {
  return (
    <span className={`status status-${value}`}>
      <span />
      {(
        {
          online: "Online",
          offline: "Offline",
          stale: "Stale data",
          pending: "Pending",
          revoked: "Revoked",
          healthy: "Healthy",
          unhealthy: "Failed",
          unknown: "Unknown",
        } as Record<string, string>
      )[value] || value}
    </span>
  );
}
function ErrorBox({ message }: { message: string }) {
  return message ? (
    <div className="error-box" role="alert">
      {message}
    </div>
  ) : null;
}
function Spinner() {
  return (
    <div className="loading">
      <RefreshCw size={20} className="spin" /> Loading…
    </div>
  );
}
function Empty({
  icon: Icon = ServerIcon,
  title,
  detail,
  action,
}: {
  icon?: LucideIcon;
  title: string;
  detail: string;
  action?: React.ReactNode;
}) {
  return (
    <div className="empty">
      <div className="empty-icon">
        <Icon size={28} />
      </div>
      <h3>{title}</h3>
      <p>{detail}</p>
      {action}
    </div>
  );
}
function Metric({
  title,
  value,
  foot,
  icon: Icon,
}: {
  title: string;
  value: React.ReactNode;
  foot: React.ReactNode;
  icon: LucideIcon;
}) {
  return (
    <div className="metric">
      <div className="metric-top">
        <span>{title}</span>
        <Icon size={18} />
      </div>
      <strong>{value}</strong>
      <div className="metric-foot">{foot}</div>
    </div>
  );
}
function Bar({ value, label }: { value?: number | null; label?: string }) {
  return (
    <div className="bar-cell">
      <span>{label || percent(value)}</span>
      <div className="bar">
        <i
          style={{
            width: `${Math.min(100, Math.max(0, value ?? 0))}%`,
            background: (value ?? 0) > 90 ? "#e99453" : undefined,
          }}
        />
      </div>
    </div>
  );
}

function Modal({
  title,
  onClose,
  children,
}: {
  title: string;
  onClose: () => void;
  children: React.ReactNode;
}) {
  useEffect(() => {
    const prior = document.activeElement as HTMLElement;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
      if (e.key === "Tab") {
        const nodes = Array.from(
          document.querySelectorAll<HTMLElement>(
            ".modal button:not(:disabled), .modal input, .modal select, .modal textarea, .modal a",
          ),
        );
        const first = nodes[0],
          last = nodes[nodes.length - 1];
        if (e.shiftKey && document.activeElement === first) {
          e.preventDefault();
          last?.focus();
        } else if (!e.shiftKey && document.activeElement === last) {
          e.preventDefault();
          first?.focus();
        }
      }
    };
    document.addEventListener("keydown", onKey);
    document.querySelector<HTMLElement>(".modal input, .modal button")?.focus();
    return () => {
      document.removeEventListener("keydown", onKey);
      prior?.focus();
    };
  }, [onClose]);
  return (
    <div
      className="modal-backdrop"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <section
        className="modal"
        role="dialog"
        aria-modal="true"
        aria-label={title}
      >
        <div className="modal-title">
          <h2>{title}</h2>
          <button
            className="icon-button"
            aria-label="Close dialog"
            onClick={onClose}
          >
            <X size={20} />
          </button>
        </div>
        {children}
      </section>
    </div>
  );
}

function Auth({ onUser }: { onUser: (u: User) => void }) {
  const invitation = new URLSearchParams(location.search).get("token");
  const accepting = location.pathname === "/accept-invite" && !!invitation;
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setBusy(true);
    setError("");
    const form = new FormData(e.currentTarget);
    try {
      const u = await api<User>(
        accepting ? "/invites/accept" : "/login",
        "POST",
        accepting
          ? {
              token: invitation,
              name: form.get("name"),
              password: form.get("password"),
            }
          : {
              email: form.get("email"),
              password: form.get("password"),
              code: form.get("code") || "",
            },
      );
      history.replaceState({}, "", "/");
      onUser(u);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="auth-page">
      <div className="auth-brand">
        <div className="brand-mark">
          <Activity />
        </div>
        InfMonitor
      </div>
      <div className="auth-card">
        <div className="eyebrow">YOUR INFRASTRUCTURE, AT A GLANCE</div>
        <h1>{accepting ? "Join your team" : "Welcome back"}</h1>
        <p>
          {accepting
            ? "Create your account to access the monitoring workspace."
            : "Sign in to your monitoring workspace."}
        </p>
        <form onSubmit={submit}>
          {accepting ? (
            <label>
              Your name
              <input name="name" required maxLength={100} autoComplete="name" />
            </label>
          ) : (
            <label>
              Email address
              <input
                name="email"
                type="email"
                placeholder="you@example.com"
                required
                autoComplete="username"
              />
            </label>
          )}
          <label>
            Password
            <input
              name="password"
              type="password"
              required
              minLength={accepting ? 12 : undefined}
              autoComplete={accepting ? "new-password" : "current-password"}
            />
          </label>
          {!accepting && (
            <label>
              Authenticator code <span className="muted">if enabled</span>
              <input
                name="code"
                inputMode="numeric"
                autoComplete="one-time-code"
                maxLength={6}
                placeholder="000000"
              />
            </label>
          )}
          <ErrorBox message={error} />
          <button className="button primary full" disabled={busy}>
            {busy ? "Please wait…" : accepting ? "Create account" : "Sign in"}
          </button>
        </form>
      </div>
      <div className="auth-footer">
        <Shield size={14} /> Privately hosted. Built for your fleet.
      </div>
    </div>
  );
}

function Enrollment({
  onClose,
  notify,
}: {
  onClose: () => void;
  notify: (s: string, error?: boolean) => void;
}) {
  const [result, setResult] = useState<{ token: string; serverURL: string }>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [os, setOS] = useState<"linux" | "windows">("linux");
  async function submit(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setBusy(true);
    const f = new FormData(e.currentTarget);
    try {
      setResult(
        await api("/enrollment", "POST", {
          name: f.get("name"),
          tags: f.get("tags") || "",
        }),
      );
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  const url = result?.serverURL || location.origin;
  const command = result
    ? os === "windows"
      ? `$env:INFMONITOR_ENROLLMENT_TOKEN = '${result.token}'\n.\\infmonitor-agent.exe enroll --server '${url}' --config agent.json\nRemove-Item Env:INFMONITOR_ENROLLMENT_TOKEN\n.\\infmonitor-agent.exe run --config agent.json`
      : `read -rs INFMONITOR_ENROLLMENT_TOKEN\nexport INFMONITOR_ENROLLMENT_TOKEN\n./infmonitor-agent enroll --server '${url}' --config agent.json\nunset INFMONITOR_ENROLLMENT_TOKEN\n./infmonitor-agent run --config agent.json`
    : "";
  return (
    <Modal title="Add a server" onClose={onClose}>
      {!result ? (
        <form onSubmit={submit}>
          <p className="muted">
            Create a single-use enrollment token, then run the agent on your
            server.
          </p>
          <label>
            Server name
            <input
              name="name"
              placeholder="e.g. edge-europe-01"
              required
              maxLength={100}
            />
          </label>
          <label>
            Tags
            <input
              name="tags"
              placeholder="production, europe"
              maxLength={500}
            />
            <small>Separate tags with commas.</small>
          </label>
          <ErrorBox message={error} />
          <button className="button primary full" disabled={busy}>
            {busy ? "Creating…" : "Create enrollment token"}
          </button>
        </form>
      ) : (
        <>
          <div className="notice">
            <CheckIcon size={18} />
            <span>
              Token ready. It expires in 15 minutes and can be used once.
            </span>
          </div>
          <p>
            Place the matching agent executable on your server, then run these
            commands. For Linux, paste the token after the first command and
            press Enter.
          </p>
          <div className="segmented">
            <button
              className={os === "linux" ? "active" : ""}
              onClick={() => setOS("linux")}
            >
              Linux
            </button>
            <button
              className={os === "windows" ? "active" : ""}
              onClick={() => setOS("windows")}
            >
              Windows Server
            </button>
          </div>
          <pre>{command}</pre>
          <div className="button-row">
            <button
              className="button"
              onClick={() => {
                void navigator.clipboard.writeText(command).then(
                  () => notify("Commands copied"),
                  () =>
                    notify(
                      "Clipboard unavailable; select the commands to copy",
                      true,
                    ),
                );
              }}
            >
              <Copy size={15} />
              Copy commands
            </button>
            <button
              className="button"
              onClick={() => {
                void navigator.clipboard.writeText(result.token).then(
                  () => notify("Enrollment token copied"),
                  () => notify("Clipboard unavailable", true),
                );
              }}
            >
              <Copy size={15} />
              Copy token
            </button>
          </div>
          <p className="muted">
            Use the included installation scripts to keep the agent running as a
            system service. Protect agent.json: it contains the agent
            credential.
          </p>
        </>
      )}
    </Modal>
  );
}

function ServerTable({
  servers,
  select,
}: {
  servers: Server[];
  select: (id: string) => void;
}) {
  return (
    <div className="table-wrap">
      <table className="server-table">
        <thead>
          <tr>
            <th>Server</th>
            <th>Status</th>
            <th>CPU</th>
            <th>Memory</th>
            <th>Storage</th>
            <th>Last sample</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {servers.map((s) => {
            const v = s.latest;
            const disk = v?.disks.reduce(
              (a, d) => ({ total: a.total + d.total, used: a.used + d.used }),
              { total: 0, used: 0 },
            );
            return (
              <tr key={s.id} onClick={() => select(s.id)}>
                <td>
                  <div className="server-identity">
                    <span
                      className={`os-icon ${v?.os === "windows" ? "windows" : ""}`}
                    >
                      <ServerIcon size={18} />
                    </span>
                    <div>
                      <button
                        className="text-link server-name"
                        onClick={() => select(s.id)}
                      >
                        {s.name}
                      </button>
                      <small>
                        {v
                          ? `${v.os === "windows" ? "Windows" : "Linux"} · ${v.cores} vCPU`
                          : "Waiting for agent"}
                      </small>
                    </div>
                  </div>
                </td>
                <td>
                  <Status value={s.status} />
                </td>
                <td>
                  <Bar value={v?.cpu} />
                </td>
                <td>
                  <Bar
                    value={
                      v?.memoryTotal
                        ? (100 * v.memoryUsed) / v.memoryTotal
                        : null
                    }
                  />
                </td>
                <td>
                  <Bar
                    value={disk?.total ? (100 * disk.used) / disk.total : null}
                  />
                </td>
                <td className="muted">{ago(v?.time || 0)}</td>
                <td>
                  <ChevronRight size={16} className="muted" />
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

function Overview({
  servers,
  select,
  enroll,
  canEdit,
}: {
  servers: Server[];
  select: (id: string) => void;
  enroll: () => void;
  canEdit: boolean;
}) {
  const online = servers.filter((s) => s.status === "online");
  const samples = online.flatMap((s) => (s.latest ? [s.latest] : []));
  const cpu = samples.filter((s) => s.cpu != null);
  const mem = samples.reduce((a, s) => a + s.memoryUsed, 0);
  const totalMem = samples.reduce((a, s) => a + s.memoryTotal, 0);
  const checkCount = samples.flatMap((s) => s.checks);
  const issues = servers.filter((s) => s.status !== "online");
  return (
    <>
      <div className="metrics">
        <Metric
          title="Monitored servers"
          value={
            <>
              {online.length}
              <span className="metric-denom"> / {servers.length}</span>
            </>
          }
          foot={
            <>
              <span className="dot green" />
              {online.length === servers.length && servers.length
                ? "All agents reporting"
                : `${servers.length - online.length} not reporting current data`}
            </>
          }
          icon={ServerIcon}
        />
        <Metric
          title="Average CPU"
          value={percent(
            cpu.length
              ? cpu.reduce((a, s) => a + s.cpu!, 0) / cpu.length
              : null,
          )}
          foot="Across online servers"
          icon={Cpu}
        />
        <Metric
          title="Memory in use"
          value={samples.length ? bytes(mem) : "—"}
          foot={
            totalMem
              ? `of ${bytes(totalMem)} available capacity`
              : "Waiting for metrics"
          }
          icon={Database}
        />
        <Metric
          title="Service checks"
          value={
            <>
              {checkCount.filter((c) => c.status === "healthy").length}
              <span className="metric-denom"> / {checkCount.length}</span>
            </>
          }
          foot={
            checkCount.length
              ? "Healthy checks on online servers"
              : "Configure checks in each agent"
          }
          icon={Activity}
        />
      </div>
      <section className="panel">
        <div className="panel-title">
          <div>
            <h2>
              Your infrastructure{" "}
              <span className="count">{servers.length}</span>
            </h2>
            <p>Live resource usage from your connected agents</p>
          </div>
          <span className="live-label">
            <span className="dot green" />
            30s refresh
          </span>
        </div>
        {servers.length ? (
          <ServerTable servers={servers} select={select} />
        ) : (
          <Empty
            title="Your first server starts here"
            detail="Connect a lightweight agent to start seeing CPU, memory, storage, and network metrics. Windows Server and Linux are supported."
            action={
              canEdit && (
                <button className="button primary" onClick={enroll}>
                  <Plus size={16} />
                  Add your first server
                </button>
              )
            }
          />
        )}
      </section>
      <div className="two-col">
        <section className="panel">
          <div className="panel-title">
            <h2>Resource pressure</h2>
            <Cpu size={17} className="muted" />
          </div>
          {samples.length ? (
            <div className="ranking">
              {[...online]
                .sort((a, b) => (b.latest?.cpu || 0) - (a.latest?.cpu || 0))
                .slice(0, 5)
                .map((s) => (
                  <button key={s.id} onClick={() => select(s.id)}>
                    <span>
                      {s.name}
                      <small>CPU utilization</small>
                    </span>
                    <Bar value={s.latest?.cpu} />
                  </button>
                ))}
            </div>
          ) : (
            <div className="compact-empty">
              Resource usage will appear when an agent connects.
            </div>
          )}
        </section>
        <section className="panel">
          <div className="panel-title">
            <h2>Connection status</h2>
            <Wifi size={17} className="muted" />
          </div>
          {issues.length ? (
            <div className="ranking">
              {issues.slice(0, 5).map((s) => (
                <button key={s.id} onClick={() => select(s.id)}>
                  <span>
                    {s.name}
                    <small>Last contact {ago(s.lastSeen)}</small>
                  </span>
                  <Status value={s.status} />
                </button>
              ))}
            </div>
          ) : (
            <div className="connection-ok">
              <div className="check-circle">
                <CheckIcon size={22} />
              </div>
              <strong>
                {servers.length
                  ? "All connections are up to date"
                  : "Ready to connect"}
              </strong>
              <p>
                {servers.length
                  ? "Every enrolled agent is reporting current metrics."
                  : "Your workspace is ready for its first agent."}
              </p>
            </div>
          )}
        </section>
      </div>
    </>
  );
}

function CheckList({
  servers,
  networkOnly = false,
  select,
}: {
  servers: Server[];
  networkOnly?: boolean;
  select: (id: string) => void;
}) {
  const [query, setQuery] = useState("");
  const checks = servers
    .flatMap((server) =>
      (server.latest?.checks || [])
        .filter((c) =>
          networkOnly
            ? ["http", "tcp", "dns"].includes(c.kind)
            : !["http", "tcp", "dns"].includes(c.kind),
        )
        .map((check) => ({ server, check })),
    )
    .filter(({ server, check }) =>
      `${server.name} ${check.name} ${check.target}`
        .toLowerCase()
        .includes(query.toLowerCase()),
    );
  return (
    <section className="panel">
      <div className="panel-title">
        <div>
          <h2>
            {networkOnly ? "Connectivity checks" : "Service checks"}{" "}
            <span className="count">{checks.length}</span>
          </h2>
          <p>
            {networkOnly
              ? "Checks run from each agent’s network location."
              : "Configured in each agent’s local configuration file."}
          </p>
        </div>
        <div className="search">
          <Search size={16} />
          <input
            aria-label="Filter checks"
            placeholder="Filter checks…"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </div>
      </div>
      {checks.length ? (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>Check</th>
                <th>Server</th>
                <th>State</th>
                <th>Duration</th>
                <th>Details</th>
              </tr>
            </thead>
            <tbody>
              {checks.map(({ server, check }, i) => (
                <tr key={`${server.id}-${i}`}>
                  <td>
                    <strong>{check.name}</strong>
                    <small>
                      {check.kind} · {check.target}
                    </small>
                  </td>
                  <td>
                    <button
                      className="text-link"
                      onClick={() => select(server.id)}
                    >
                      {server.name}
                    </button>
                  </td>
                  <td>
                    <Status
                      value={
                        server.status === "online" ? check.status : "unknown"
                      }
                    />
                  </td>
                  <td>{check.latencyMs.toFixed(1)} ms</td>
                  <td className="muted details-cell">
                    {server.status === "online"
                      ? check.message || "Check passed"
                      : "Agent not reporting current data"}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <Empty
          icon={networkOnly ? Network : Activity}
          title={query ? "No matching checks" : "No checks configured yet"}
          detail={
            networkOnly
              ? "Add HTTP, TCP, or DNS checks to agent.json and restart the agent. Results will appear here."
              : "Add service, process, Caddy, or Xray checks to agent.json and restart the agent."
          }
        />
      )}
    </section>
  );
}

function NetworkPage({
  servers,
  select,
}: {
  servers: Server[];
  select: (id: string) => void;
}) {
  const s = servers
    .filter((s) => s.status === "online")
    .flatMap((s) =>
      s.latest && s.latest.networkAvailable !== false ? [s.latest] : [],
    );
  return (
    <>
      <div className="metrics three">
        <Metric
          title="Incoming traffic"
          value={
            s.length
              ? `${bytes(s.reduce((n, s) => n + s.networkIn, 0))}/s`
              : "—"
          }
          foot="Combined interface traffic"
          icon={ArrowDown}
        />
        <Metric
          title="Outgoing traffic"
          value={
            s.length
              ? `${bytes(s.reduce((n, s) => n + s.networkOut, 0))}/s`
              : "—"
          }
          foot="Across online servers"
          icon={ArrowUp}
        />
        <Metric
          title="Network interfaces"
          value={s.reduce((n, s) => n + s.interfaces.length, 0)}
          foot="Reported by online agents"
          icon={Network}
        />
      </div>
      <CheckList servers={servers} select={select} networkOnly />
    </>
  );
}

function historySeries(
  points: Point[],
  field: keyof Point,
  name: string,
  divisor = 1,
): ChartSeries {
  const values: [number, number | null][] = [];
  for (let i = 0; i < points.length; i++) {
    const p = points[i];
    values.push([
      p.time * 1000,
      p[field] == null ? null : Number(p[field]) / divisor,
    ]);
  }
  return {
    name,
    values: withGaps(values, (points[0]?.bucketSeconds || 60) * 1000),
  };
}

function ResourceCharts({ id }: { id: string }) {
  const [range, setRange] = useState(86400);
  const history = useResource<Point[]>(`/servers/${id}/history?range=${range}`);
  const data = history.data || [];
  const cpu = useMemo(
    () => [
      historySeries(data, "cpu", "Average"),
      historySeries(data, "cpuMax", "Peak"),
    ],
    [history.data],
  );
  const memory = useMemo(
    () => [historySeries(data, "memory", "Memory")],
    [history.data],
  );
  const network = useMemo(
    () =>
      [
        historySeries(data, "networkIn", "Receive"),
        historySeries(data, "networkOut", "Send"),
      ].map((s) => ({
        ...s,
        values: s.values.map(
          ([t, v]) =>
            [t, v == null ? null : v / 1024] as [number, number | null],
        ),
      })),
    [history.data],
  );
  const disk = useMemo(
    () => [
      historySeries(data, "diskRead", "Read", 1024),
      historySeries(data, "diskWrite", "Write", 1024),
    ],
    [history.data],
  );
  return (
    <>
      <div className="section-toolbar">
        <div className="muted">
          <Clock size={14} />
          Historical metrics · local time
        </div>
        <select
          aria-label="History time range"
          value={range}
          onChange={(e) => {
            const v = Number(e.target.value);
            setRange(v);
          }}
        >
          {[
            [3600, "Last hour"],
            [21600, "Last 6 hours"],
            [86400, "Last 24 hours"],
            [604800, "Last 7 days"],
            [2592000, "Last 30 days"],
            [7776000, "Last 90 days"],
            [31536000, "Last year"],
          ].map(([v, label]) => (
            <option key={v} value={v}>
              {label}
            </option>
          ))}
        </select>
      </div>
      <ErrorBox message={history.error} />
      {history.loading ? (
        <Spinner />
      ) : data.length ? (
        <div className="two-col charts">
          <section className="panel">
            <div className="panel-title">
              <h2>CPU utilization</h2>
              <span className="muted">%</span>
            </div>
            <Chart series={cpu} percent />
          </section>
          <section className="panel">
            <div className="panel-title">
              <h2>Memory utilization</h2>
              <span className="muted">%</span>
            </div>
            <Chart series={memory} percent />
          </section>
          <section className="panel">
            <div className="panel-title">
              <h2>Network traffic</h2>
              <span className="muted">KiB/s</span>
            </div>
            <Chart series={network} />
          </section>
          <section className="panel">
            <div className="panel-title">
              <h2>Disk throughput</h2>
              <span className="muted">KiB/s</span>
            </div>
            <Chart series={disk} />
          </section>
        </div>
      ) : (
        <section className="panel">
          <Empty
            icon={Activity}
            title="History is building"
            detail="Charts appear after the first metric sample is stored. Gaps indicate missing measurements."
          />
        </section>
      )}
    </>
  );
}

function Storage({ server }: { server: Server }) {
  const forecasts = useResource<Forecast[]>(
    `/servers/${server.id}/forecast`,
    300000,
  );
  const [mount, setMount] = useState(server.latest?.disks[0]?.mount || "");
  const history = useResource<{ time: number; used: number; total: number }[]>(
    mount
      ? `/servers/${server.id}/disks?mount=${encodeURIComponent(mount)}&range=604800`
      : null,
    300000,
  );
  const chart = useMemo(
    () => [
      {
        name: "Disk used",
        values: (history.data || []).map(
          (p) =>
            [p.time * 1000, p.total ? (p.used / p.total) * 100 : null] as [
              number,
              number | null,
            ],
        ),
      },
    ],
    [history.data],
  );
  return (
    <>
      <ErrorBox message={forecasts.error || history.error} />
      <section className="panel">
        <div className="panel-title">
          <div>
            <h2>Filesystems & volumes</h2>
            <p>
              Capacity forecasting uses up to seven days of observed growth.
            </p>
          </div>
          <HardDrive size={19} className="muted" />
        </div>
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>Volume</th>
                <th>Usage</th>
                <th>Free space</th>
                <th>Time to 90%</th>
              </tr>
            </thead>
            <tbody>
              {server.latest?.disks.map((d) => {
                const f = forecasts.data?.find((f) => f.mount === d.mount);
                const forecastText =
                  !f || f.status === "insufficient-data"
                    ? "Learning · needs 24h+"
                    : f.status === "stable"
                      ? "No sustained growth"
                      : f.status === "uncertain"
                        ? "Trend uncertain"
                        : f.status === "beyond-one-year"
                          ? "More than one year"
                          : f.days === 0
                            ? "Already at threshold"
                            : `~${Math.ceil(f.days || 0)} days`;
                return (
                  <tr key={d.mount}>
                    <td>
                      <strong>{d.mount}</strong>
                      <small>
                        {d.filesystem} · {bytes(d.total)}
                      </small>
                    </td>
                    <td>
                      <Bar value={(100 * d.used) / d.total} />
                    </td>
                    <td>
                      {bytes(d.free)}
                      {d.inodesPercent != null && (
                        <small>Inodes {percent(d.inodesPercent)} used</small>
                      )}
                    </td>
                    <td>
                      {forecastText}
                      <small>
                        {f?.status === "growing"
                          ? `${bytes(f.growthPerDay)}/day · fit ${Math.round(f.confidence * 100)}%`
                          : "Estimate, not a guarantee"}
                      </small>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </section>
      <section className="panel">
        <div className="panel-title">
          <h2>Storage history · 7 days</h2>
          <select
            value={mount}
            onChange={(e) => setMount(e.target.value)}
            aria-label="Select filesystem"
          >
            {server.latest?.disks.map((d) => (
              <option key={d.mount} value={d.mount}>
                {d.mount}
              </option>
            ))}
          </select>
        </div>
        {history.loading ? (
          <Spinner />
        ) : history.data?.length ? (
          <Chart series={chart} percent />
        ) : (
          <div className="compact-empty">No disk samples yet.</div>
        )}
      </section>
    </>
  );
}

function ServerDetail({
  server,
  user,
  refresh,
  notify,
}: {
  server: Server;
  user: User;
  refresh: () => void;
  notify: (s: string, error?: boolean) => void;
}) {
  const [tab, setTab] = useState("Summary");
  const [edit, setEdit] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const s = server.latest;
  async function save(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setBusy(true);
    const f = new FormData(e.currentTarget);
    try {
      await api(`/servers/${server.id}`, "PATCH", {
        name: f.get("name"),
        tags: f.get("tags") || "",
      });
      setEdit(false);
      refresh();
      notify("Server updated");
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  async function revoke() {
    if (
      !confirm(
        `Revoke the agent for ${server.name}? It will need a new enrollment to send metrics.`,
      )
    )
      return;
    try {
      await api(`/servers/${server.id}/revoke`, "POST");
      refresh();
      notify("Agent credential revoked");
    } catch (e) {
      notify((e as Error).message, true);
    }
  }
  return (
    <>
      <div className="server-banner">
        <span className="os-icon large">
          <ServerIcon size={25} />
        </span>
        <div>
          <h2>{server.name}</h2>
          <div className="server-meta">
            {s?.platform || "Awaiting agent"}
            <span>·</span>
            {s?.arch || "—"}
            <span>·</span>
            {s?.hostname || "—"}
          </div>
        </div>
        <Status value={server.status} />
        <div className="banner-actions">
          {user.role !== "viewer" && (
            <button className="button" onClick={() => setEdit(true)}>
              <SlidersHorizontal size={15} />
              Edit server
            </button>
          )}
        </div>
      </div>
      {server.status !== "online" && (
        <div className="notice warning">
          <Clock size={18} />
          <span>
            These are the last reported values. Last contact:{" "}
            {date(server.lastSeen)}. Sample: {date(s?.time || 0)}.
          </span>
        </div>
      )}
      <div className="tabs">
        {["Summary", "Resources", "Storage", "Network", "Services"].map((t) => (
          <button
            className={tab === t ? "active" : ""}
            key={t}
            onClick={() => setTab(t)}
          >
            {t}
          </button>
        ))}
      </div>
      {!s ? (
        <section className="panel">
          <Empty
            title="Waiting for the first sample"
            detail="Start the enrolled agent on your server. This page refreshes automatically."
          />
        </section>
      ) : (
        <>
          {tab === "Summary" && (
            <>
              <div className="metrics">
                <Metric
                  title="CPU usage"
                  value={percent(s.cpu)}
                  foot={`${s.cores} logical processors`}
                  icon={Cpu}
                />
                <Metric
                  title="Memory usage"
                  value={
                    s.memoryTotal
                      ? percent((100 * s.memoryUsed) / s.memoryTotal)
                      : "—"
                  }
                  foot={`${bytes(s.memoryUsed)} / ${bytes(s.memoryTotal)}`}
                  icon={Database}
                />
                <Metric
                  title="Uptime"
                  value={uptime(s.uptime)}
                  foot={`Agent v${s.agentVersion}`}
                  icon={Clock}
                />
                <Metric
                  title="Network throughput"
                  value={
                    s.networkAvailable === false
                      ? "—"
                      : `${bytes(s.networkIn + s.networkOut)}/s`
                  }
                  foot="Combined receive and send"
                  icon={Network}
                />
              </div>
              {s.errors.length > 0 && (
                <div className="notice warning">
                  <CircleHelp size={18} />
                  <span>{s.errors.join(" · ")}</span>
                </div>
              )}
              <ResourceCharts id={server.id} />
            </>
          )}
          {tab === "Resources" && (
            <>
              <div className="two-col">
                <section className="panel">
                  <div className="panel-title">
                    <h2>CPU cores</h2>
                    <span className="muted">
                      {s.load1 != null
                        ? `Load average ${s.load1.toFixed(2)}`
                        : `${s.cores} logical processors`}
                    </span>
                  </div>
                  <div className="cores">
                    {s.perCore?.length ? (
                      s.perCore.map((v, i) => (
                        <div key={i}>
                          <span>Core {i + 1}</span>
                          <Bar value={v} />
                        </div>
                      ))
                    ) : (
                      <p className="muted">
                        Per-core measurements are warming up or unavailable.
                      </p>
                    )}
                  </div>
                </section>
                <section className="panel">
                  <div className="panel-title">
                    <h2>Memory breakdown</h2>
                  </div>
                  <dl className="facts">
                    <div>
                      <dt>Installed RAM</dt>
                      <dd>{bytes(s.memoryTotal)}</dd>
                    </div>
                    <div>
                      <dt>Used RAM</dt>
                      <dd>{bytes(s.memoryUsed)}</dd>
                    </div>
                    <div>
                      <dt>Available RAM</dt>
                      <dd>{bytes(s.memoryAvailable)}</dd>
                    </div>
                    <div>
                      <dt>Swap / pagefile</dt>
                      <dd>
                        {bytes(s.swapUsed)} / {bytes(s.swapTotal)}
                      </dd>
                    </div>
                  </dl>
                </section>
              </div>
              <ResourceCharts id={server.id} />
            </>
          )}
          {tab === "Storage" && <Storage server={server} />}
          {tab === "Network" && (
            <>
              <section className="panel">
                <div className="panel-title">
                  <h2>Network interfaces</h2>
                  <span className="muted">
                    Counters since boot / interface reset
                  </span>
                </div>
                <div className="table-wrap">
                  <table>
                    <thead>
                      <tr>
                        <th>Interface</th>
                        <th>Receive</th>
                        <th>Send</th>
                        <th>Total received / sent</th>
                        <th>Errors / drops</th>
                      </tr>
                    </thead>
                    <tbody>
                      {s.interfaces.map((i) => (
                        <tr key={i.name}>
                          <td>
                            <strong>{i.name}</strong>
                          </td>
                          <td>{bytes(i.receiveRate)}/s</td>
                          <td>{bytes(i.sendRate)}/s</td>
                          <td>
                            {bytes(i.received)} / {bytes(i.sent)}
                          </td>
                          <td>
                            {i.errors} / {i.drops}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </section>
              <CheckList servers={[server]} networkOnly select={() => {}} />
            </>
          )}
          {tab === "Services" && (
            <>
              <CheckList servers={[server]} select={() => {}} />
              {s.checks
                .filter((c) => c.metrics && Object.keys(c.metrics).length)
                .map((c, i) => (
                  <section className="panel" key={i}>
                    <div className="panel-title">
                      <h2>{c.name} metrics</h2>
                      <span className="muted">Latest counters</span>
                    </div>
                    <dl className="facts metric-facts">
                      {Object.entries(c.metrics!).map(([k, v]) => (
                        <div key={k}>
                          <dt>{k}</dt>
                          <dd>{v.toLocaleString()}</dd>
                        </div>
                      ))}
                    </dl>
                  </section>
                ))}
            </>
          )}
        </>
      )}
      {s && (tab === "Network" || tab === "Services") && (
        <CheckHistory server={server} networkOnly={tab === "Network"} />
      )}
      {edit && (
        <Modal title="Edit server" onClose={() => setEdit(false)}>
          <form onSubmit={save}>
            <label>
              Name
              <input
                name="name"
                defaultValue={server.name}
                required
                maxLength={100}
              />
            </label>
            <label>
              Tags
              <input name="tags" defaultValue={server.tags} maxLength={500} />
            </label>
            <ErrorBox message={error} />
            <button className="button primary full" disabled={busy}>
              Save changes
            </button>
          </form>
          {user.role === "admin" && !server.revoked && (
            <div className="danger-zone">
              <h3>Agent access</h3>
              <p>
                Revoking the credential stops this agent from sending data.
                Existing history is retained.
              </p>
              <button
                className="button danger"
                onClick={() => {
                  void revoke();
                }}
              >
                Revoke agent
              </button>
            </div>
          )}
        </Modal>
      )}
    </>
  );
}

function SettingsPage({
  user,
  onUser,
  notify,
}: {
  user: User;
  onUser: (u: User) => void;
  notify: (s: string, error?: boolean) => void;
}) {
  const [tab, setTab] = useState("Account");
  const users = useResource<User[]>(
    user.role === "admin" && tab === "Team" ? "/users" : null,
  );
  const audit = useResource<Audit[]>(
    user.role === "admin" && tab === "Activity" ? "/audit" : null,
  );
  const [invite, setInvite] = useState(false);
  const [inviteURL, setInviteURL] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [secret, setSecret] = useState("");
  const [editUser, setEditUser] = useState<User>();
  async function invitation(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setBusy(true);
    const f = new FormData(e.currentTarget);
    try {
      const res = await api<{ url: string }>("/invites", "POST", {
        email: f.get("email"),
        role: f.get("role"),
      });
      setInviteURL(
        res.url.startsWith("/") ? location.origin + res.url : res.url,
      );
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  async function security(e: React.FormEvent<HTMLFormElement>, action: string) {
    e.preventDefault();
    const form = e.currentTarget,
      f = new FormData(form);
    setBusy(true);
    setError("");
    try {
      const res = await api<User & { secret?: string }>("/security", "POST", {
        action,
        password: f.get("password"),
        newPassword: f.get("newPassword") || "",
        code: f.get("code") || "",
      });
      if (res.secret) setSecret(res.secret);
      else {
        onUser(await api<User>("/me"));
        setSecret("");
        form.reset();
        notify("Account security updated");
      }
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  async function updateUser(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setBusy(true);
    const f = new FormData(e.currentTarget);
    try {
      await api(`/users/${editUser!.id}`, "PATCH", {
        role: f.get("role"),
        resetPassword: f.get("password") || "",
        resetTotp: f.get("resetTotp") === "on",
      });
      setEditUser(undefined);
      users.refresh();
      notify("Account updated and sessions revoked");
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <div className="tabs">
        {[
          "Account",
          ...(user.role === "admin" ? ["Team", "Activity"] : []),
          "About",
        ].map((t) => (
          <button
            className={t === tab ? "active" : ""}
            key={t}
            onClick={() => {
              setTab(t);
              setError("");
            }}
          >
            {t}
          </button>
        ))}
      </div>
      <ErrorBox message={error} />
      {tab === "Account" && (
        <div className="two-col">
          <section className="panel">
            <div className="panel-title">
              <div>
                <h2>Your account</h2>
                <p>
                  {user.email} · {user.role}
                </p>
              </div>
              <Shield size={20} className="muted" />
            </div>
            <form
              className="panel-form"
              onSubmit={(e) => void security(e, "password")}
            >
              <label>
                Current password
                <input
                  name="password"
                  type="password"
                  autoComplete="current-password"
                  required
                />
              </label>
              <label>
                New password
                <input
                  name="newPassword"
                  type="password"
                  autoComplete="new-password"
                  minLength={12}
                  required
                />
                <small>At least 12 characters; maximum 72 bytes.</small>
              </label>
              {user.totpEnabled && (
                <label>
                  Authenticator code
                  <input
                    name="code"
                    inputMode="numeric"
                    maxLength={6}
                    required
                  />
                </label>
              )}
              <button className="button primary" disabled={busy}>
                Change password
              </button>
            </form>
          </section>
          <section className="panel">
            <div className="panel-title">
              <div>
                <h2>Two-factor authentication</h2>
                <p>
                  {user.totpEnabled
                    ? "An authenticator code is required at sign-in."
                    : "Add an authenticator app to protect your account."}
                </p>
              </div>
            </div>
            <form
              className="panel-form"
              onSubmit={(e) =>
                void security(
                  e,
                  user.totpEnabled
                    ? "disable-totp"
                    : secret
                      ? "enable-totp"
                      : "setup-totp",
                )
              }
            >
              <label>
                Current password
                <input
                  name="password"
                  type="password"
                  autoComplete="current-password"
                  required
                />
              </label>
              {secret && (
                <div className="notice">
                  <div>
                    Enter this setup key in your authenticator app as a
                    time-based account:<code className="secret">{secret}</code>
                  </div>
                </div>
              )}
              {(secret || user.totpEnabled) && (
                <label>
                  Authenticator code
                  <input
                    name="code"
                    inputMode="numeric"
                    maxLength={6}
                    required
                    autoComplete="one-time-code"
                  />
                </label>
              )}
              <button
                className={`button ${user.totpEnabled ? "danger" : "primary"}`}
                disabled={busy}
              >
                {user.totpEnabled
                  ? "Disable two-factor authentication"
                  : secret
                    ? "Verify and enable"
                    : "Set up authenticator"}
              </button>
              <p className="muted">
                If you lose your authenticator, another administrator can reset
                it. A sole administrator should keep a protected copy of the
                setup key.
              </p>
            </form>
          </section>
        </div>
      )}
      {tab === "Team" && (
        <section className="panel">
          <div className="panel-title">
            <div>
              <h2>Team members</h2>
              <p>All members share access to this fleet.</p>
            </div>
            <button
              className="button primary"
              onClick={() => {
                setInvite(true);
                setInviteURL("");
                setError("");
              }}
            >
              <Plus size={16} />
              Invite member
            </button>
          </div>
          <ErrorBox message={users.error} />
          {users.loading ? (
            <Spinner />
          ) : (
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Member</th>
                    <th>Role</th>
                    <th>Two-factor authentication</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {users.data?.map((u) => (
                    <tr key={u.id}>
                      <td>
                        <strong>
                          {u.name}
                          {u.id === user.id ? " (you)" : ""}
                        </strong>
                        <small>{u.email}</small>
                      </td>
                      <td>
                        <span className="role">{u.role}</span>
                      </td>
                      <td>{u.totpEnabled ? "Enabled" : "Not enabled"}</td>
                      <td>
                        {u.id !== user.id && (
                          <button
                            className="button small"
                            onClick={() => {
                              setEditUser(u);
                              setError("");
                            }}
                          >
                            Manage
                          </button>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <div className="panel-note">
            Administrators manage accounts and access. Operators enroll servers
            and edit metadata. Viewers have read-only monitoring access.
          </div>
        </section>
      )}
      {tab === "Activity" && (
        <section className="panel">
          <div className="panel-title">
            <h2>Recent administrative activity</h2>
            <span className="muted">Latest 100 events</span>
          </div>
          <ErrorBox message={audit.error} />
          {audit.loading ? (
            <Spinner />
          ) : (
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>When</th>
                    <th>Member</th>
                    <th>Action</th>
                    <th>Target</th>
                  </tr>
                </thead>
                <tbody>
                  {audit.data?.map((a, i) => (
                    <tr key={i}>
                      <td>{date(a.time)}</td>
                      <td>{a.actor}</td>
                      <td>{a.action}</td>
                      <td className="truncate">{a.target}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}
      {tab === "About" && (
        <section className="panel about">
          <div className="brand-mark">
            <Activity />
          </div>
          <h2>
            InfMonitor <span className="muted">0.1.0</span>
          </h2>
          <p>A lightweight home for your infrastructure metrics.</p>
          <dl className="facts">
            <div>
              <dt>Storage</dt>
              <dd>Embedded SQLite</dd>
            </div>
            <div>
              <dt>Raw metrics / disk history</dt>
              <dd>7 days</dd>
            </div>
            <div>
              <dt>Minute summaries</dt>
              <dd>90 days</dd>
            </div>
            <div>
              <dt>Hourly summaries</dt>
              <dd>1 year</dd>
            </div>
            <div>
              <dt>Dashboard refresh</dt>
              <dd>30 seconds while visible</dd>
            </div>
            <div>
              <dt>Offline detection</dt>
              <dd>90 seconds without a heartbeat</dd>
            </div>
          </dl>
          <p className="muted">
            Service and connectivity checks are configured locally in
            agent.json. All times use your browser’s local timezone. Alerts and
            notifications are outside this release.
          </p>
        </section>
      )}
      {invite && (
        <Modal title="Invite a team member" onClose={() => setInvite(false)}>
          {inviteURL ? (
            <>
              <div className="notice">
                <CheckIcon size={18} />
                <span>
                  Invitation ready. Share this link privately; it expires in 48
                  hours.
                </span>
              </div>
              <textarea
                readOnly
                value={inviteURL}
                rows={4}
                aria-label="Invitation link"
              />
              <button
                className="button primary"
                onClick={() =>
                  void navigator.clipboard.writeText(inviteURL).then(
                    () => notify("Invitation link copied"),
                    () => notify("Clipboard unavailable", true),
                  )
                }
              >
                <Copy size={15} />
                Copy invitation link
              </button>
            </>
          ) : (
            <form onSubmit={invitation}>
              <label>
                Email address
                <input name="email" type="email" required />
              </label>
              <label>
                Role
                <select name="role" defaultValue="viewer">
                  <option value="viewer">Viewer</option>
                  <option value="operator">Operator</option>
                  <option value="admin">Administrator</option>
                </select>
              </label>
              <ErrorBox message={error} />
              <button className="button primary full" disabled={busy}>
                Create invitation
              </button>
            </form>
          )}
        </Modal>
      )}
      {editUser && (
        <Modal
          title={`Manage ${editUser.name}`}
          onClose={() => setEditUser(undefined)}
        >
          <form onSubmit={updateUser}>
            <label>
              Role
              <select name="role" defaultValue={editUser.role}>
                <option value="viewer">Viewer</option>
                <option value="operator">Operator</option>
                <option value="admin">Administrator</option>
              </select>
            </label>
            <label>
              Reset password <span className="muted">optional</span>
              <input
                name="password"
                type="password"
                minLength={12}
                autoComplete="new-password"
              />
            </label>
            <label className="checkbox">
              <input type="checkbox" name="resetTotp" />
              Reset two-factor authentication
            </label>
            <p className="muted">
              Saving revokes this member’s current sessions.
            </p>
            <ErrorBox message={error} />
            <button className="button primary full" disabled={busy}>
              Save account changes
            </button>
          </form>
        </Modal>
      )}
    </>
  );
}

function Workspace({
  user,
  onUser,
  logout,
}: {
  user: User;
  onUser: (u: User) => void;
  logout: () => void;
}) {
  const [page, setPage] = useState<Page>("overview");
  const [selected, setSelected] = useState<string>();
  const servers = useResource<Server[]>("/servers");
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState("all");
  const [enroll, setEnroll] = useState(false);
  const [toast, setToast] = useState<Toast>();
  const [mobile, setMobile] = useState(false);
  const [dark, setDark] = useState(
    () => localStorage.getItem("infmonitor-theme") === "dark",
  );
  useEffect(() => {
    document.documentElement.dataset.theme = dark ? "dark" : "light";
    localStorage.setItem("infmonitor-theme", dark ? "dark" : "light");
  }, [dark]);
  useEffect(() => {
    if (toast) {
      const timer = setTimeout(() => setToast(undefined), 5000);
      return () => clearTimeout(timer);
    }
  }, [toast]);
  function notify(message: string, error = false) {
    setToast({ message, error });
  }
  function navigate(p: Page) {
    setPage(p);
    setSelected(undefined);
    setMobile(false);
  }
  function select(id: string) {
    setSelected(id);
    setPage("servers");
  }
  const list = servers.data || [];
  const current = list.find((s) => s.id === selected);
  const visible = list.filter(
    (s) =>
      `${s.name} ${s.tags} ${s.latest?.hostname || ""} ${s.latest?.os || ""}`
        .toLowerCase()
        .includes(query.toLowerCase()) &&
      (filter === "all" || s.status === filter),
  );
  return (
    <div className="app-shell">
      <aside className={`sidebar ${mobile ? "open" : ""}`}>
        <a
          className="brand"
          href="#"
          onClick={(e) => {
            e.preventDefault();
            navigate("overview");
          }}
        >
          <span className="brand-mark">
            <Activity size={22} />
          </span>
          InfMonitor<span className="brand-dot">.</span>
        </a>
        <div className="workspace-label">WORKSPACE</div>
        <nav>
          {nav.map(([id, label, Icon]) => (
            <button
              key={id}
              className={page === id ? "active" : ""}
              onClick={() => navigate(id)}
            >
              <Icon size={19} />
              <span>{label}</span>
              {id === "servers" && (
                <span className="nav-count">{list.length}</span>
              )}
            </button>
          ))}
        </nav>
        <div className="sidebar-bottom">
          <div className="private-note">
            <Shield size={18} />
            <div>
              Self-hosted workspace<small>Your metrics stay with you.</small>
            </div>
          </div>
          <button
            className={`settings-nav ${page === "settings" ? "active" : ""}`}
            onClick={() => navigate("settings")}
          >
            <Settings size={18} />
            Settings
          </button>
          <div className="profile">
            <div className="avatar">{user.name.charAt(0).toUpperCase()}</div>
            <div>
              <strong>{user.name}</strong>
              <small>{user.role}</small>
            </div>
            <button
              className="icon-button"
              onClick={logout}
              aria-label="Sign out"
            >
              <LogOut size={17} />
            </button>
          </div>
        </div>
      </aside>
      {mobile && (
        <div className="sidebar-scrim" onClick={() => setMobile(false)} />
      )}
      <div className="main-shell">
        <header className="topbar">
          <button
            className="icon-button mobile-menu"
            onClick={() => setMobile(!mobile)}
            aria-label="Toggle navigation"
          >
            <Menu size={21} />
          </button>
          <div className="breadcrumb">
            Workspace <ChevronRight size={14} />
            <button onClick={() => navigate(page)}>{pageInfo[page][0]}</button>
            {current && (
              <>
                <ChevronRight size={14} />
                <span>{current.name}</span>
              </>
            )}
          </div>
          <div className="topbar-right">
            <span className="private-pill">
              <Shield size={13} />
              Private workspace
            </span>
            <button
              className="icon-button"
              onClick={() => setDark(!dark)}
              aria-label={
                dark ? "Switch to light theme" : "Switch to dark theme"
              }
            >
              {dark ? <Sun size={18} /> : <Moon size={18} />}
            </button>
            <div className="avatar small-avatar">
              {user.name.charAt(0).toUpperCase()}
            </div>
          </div>
        </header>
        <main>
          <div className="page-heading">
            <div>
              <div className="eyebrow">INFRASTRUCTURE MONITORING</div>
              <h1>{current ? current.name : pageInfo[page][0]}</h1>
              <p>
                {current
                  ? "Metrics and health from this server."
                  : pageInfo[page][1]}
              </p>
            </div>
            <div className="heading-actions">
              {page !== "settings" && (
                <button
                  className="button"
                  onClick={servers.refresh}
                  aria-label="Refresh server metrics"
                >
                  <RefreshCw size={15} />
                  <span>Refresh</span>
                </button>
              )}
              {user.role !== "viewer" &&
                (page === "overview" || page === "servers") && (
                  <button
                    className="button primary"
                    onClick={() => setEnroll(true)}
                  >
                    <Plus size={16} />
                    Add server
                  </button>
                )}
            </div>
          </div>
          <ErrorBox
            message={
              servers.error
                ? `Metrics could not be refreshed: ${servers.error}`
                : ""
            }
          />
          {servers.loading ? (
            <Spinner />
          ) : current ? (
            <ServerDetail
              key={current.id}
              server={current}
              user={user}
              refresh={servers.refresh}
              notify={notify}
            />
          ) : page === "overview" ? (
            <Overview
              servers={list}
              select={select}
              enroll={() => setEnroll(true)}
              canEdit={user.role !== "viewer"}
            />
          ) : page === "servers" ? (
            <section className="panel">
              <div className="panel-title">
                <div className="search">
                  <Search size={17} />
                  <input
                    placeholder="Search servers, tags, or OS…"
                    aria-label="Search servers"
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                  />
                </div>
                <select
                  aria-label="Filter server status"
                  value={filter}
                  onChange={(e) => setFilter(e.target.value)}
                >
                  <option value="all">All statuses</option>
                  {["online", "offline", "stale", "pending", "revoked"].map(
                    (s) => (
                      <option key={s} value={s}>
                        {s[0].toUpperCase() + s.slice(1)}
                      </option>
                    ),
                  )}
                </select>
              </div>
              {visible.length ? (
                <ServerTable servers={visible} select={select} />
              ) : (
                <Empty
                  title={
                    list.length ? "No matching servers" : "No servers connected"
                  }
                  detail={
                    list.length
                      ? "Try another search or status filter."
                      : "Add a server and enroll its agent to begin monitoring."
                  }
                />
              )}
            </section>
          ) : page === "services" ? (
            <CheckList servers={list} select={select} />
          ) : page === "network" ? (
            <NetworkPage servers={list} select={select} />
          ) : (
            <SettingsPage user={user} onUser={onUser} notify={notify} />
          )}
          <footer>
            <span>
              InfMonitor <span className="muted">/</span> Your infrastructure,
              in focus.
            </span>
            <span>
              All times shown in{" "}
              {Intl.DateTimeFormat().resolvedOptions().timeZone}
            </span>
          </footer>
        </main>
      </div>
      {enroll && (
        <Enrollment
          onClose={() => {
            setEnroll(false);
            servers.refresh();
          }}
          notify={notify}
        />
      )}
      {toast && (
        <div className={`toast ${toast.error ? "error" : ""}`} role="status">
          {toast.error ? <CircleHelp size={18} /> : <CheckIcon size={18} />}
          {toast.message}
          <button
            className="icon-button"
            aria-label="Dismiss notification"
            onClick={() => setToast(undefined)}
          >
            <X size={16} />
          </button>
        </div>
      )}
    </div>
  );
}

function App() {
  const [user, setUser] = useState<User>();
  const [loading, setLoading] = useState(true);
  useEffect(() => {
    void api<User>("/me")
      .then(setUser)
      .catch(() => {})
      .finally(() => setLoading(false));
    const expired = () => setUser(undefined);
    window.addEventListener("session-expired", expired);
    return () => window.removeEventListener("session-expired", expired);
  }, []);
  async function logout() {
    try {
      await api("/logout", "POST");
      setUser(undefined);
    } catch {
      /* The session-expired event handles expired cookies. */
    }
  }
  if (loading) return <Spinner />;
  return user ? (
    <Workspace user={user} onUser={setUser} logout={() => void logout()} />
  ) : (
    <Auth onUser={setUser} />
  );
}

createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
