import { useMemo, useState } from "react";
import { useResource } from "./api";
import { Chart } from "./Chart";
import type { Server } from "./types";

export function CheckHistory({
  server,
  networkOnly,
}: {
  server: Server;
  networkOnly: boolean;
}) {
  const checks = (server.latest?.checks || []).filter((c) =>
    networkOnly
      ? ["http", "tcp", "dns"].includes(c.kind)
      : !["http", "tcp", "dns"].includes(c.kind),
  );
  const [selected, setSelected] = useState("");
  const name = checks.some((c) => c.name === selected)
    ? selected
    : checks[0]?.name;
  const resource = useResource<
    { time: number; latency: number; success: number; count: number }[]
  >(
    name
      ? `/servers/${server.id}/checks?name=${encodeURIComponent(name)}&range=86400`
      : null,
  );
  const series = useMemo(
    () => [
      {
        name: "Check duration (ms)",
        values: (resource.data || []).map(
          (p) => [p.time * 1000, p.latency] as [number, number],
        ),
      },
    ],
    [resource.data],
  );
  const total = resource.data?.reduce((n, p) => n + p.count, 0) || 0;
  const successful =
    resource.data?.reduce((n, p) => n + p.success * p.count, 0) || 0;
  if (!checks.length) return null;
  return (
    <section className="panel">
      <div className="panel-title">
        <div>
          <h2>{networkOnly ? "Connectivity" : "Service"} history · 24 hours</h2>
          <p>
            {total
              ? `${((successful / total) * 100).toFixed(1)}% of ${total} recorded checks succeeded`
              : "Waiting for check history"}
            . Missing samples are excluded.
          </p>
        </div>
        <select
          aria-label="Select check history"
          value={name}
          onChange={(e) => setSelected(e.target.value)}
        >
          {checks.map((c) => (
            <option key={c.name} value={c.name}>
              {c.name}
            </option>
          ))}
        </select>
      </div>
      {resource.error ? (
        <div className="error-box">{resource.error}</div>
      ) : resource.data?.length ? (
        <Chart series={series} />
      ) : (
        <div className="compact-empty">Collecting check history…</div>
      )}
    </section>
  );
}
