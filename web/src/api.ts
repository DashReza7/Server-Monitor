import { useCallback, useEffect, useState } from "react";

export class APIError extends Error {
  constructor(
    message: string,
    public status: number,
  ) {
    super(message);
  }
}
export async function api<T>(
  path: string,
  method = "GET",
  body?: unknown,
): Promise<T> {
  const response = await fetch(`/api${path}`, {
    method,
    credentials: "same-origin",
    headers: body === undefined ? {} : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await response.json();
  if (!response.ok) {
    if (response.status === 401 && path !== "/login" && path !== "/security")
      window.dispatchEvent(new Event("session-expired"));
    throw new APIError(data.error || "Request failed", response.status);
  }
  return data as T;
}

export function useResource<T>(path: string | null, interval = 30000) {
  const [data, setData] = useState<T>();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [revision, setRevision] = useState(0);
  const refresh = useCallback(() => setRevision((n) => n + 1), []);
  useEffect(() => {
    let alive = true,
      running = false;
    setData(undefined);
    setLoading(true);
    setError("");
    if (!path) {
      setLoading(false);
      return;
    }
    const load = async () => {
      if (running) return;
      running = true;
      try {
        const result = await api<T>(path);
        if (alive) {
          setData(result);
          setError("");
        }
      } catch (e) {
        if (alive) setError((e as Error).message);
      } finally {
        running = false;
        if (alive) setLoading(false);
      }
    };
    void load();
    const timer = window.setInterval(() => {
      if (!document.hidden) void load();
    }, interval);
    const visible = () => {
      if (!document.hidden) void load();
    };
    document.addEventListener("visibilitychange", visible);
    return () => {
      alive = false;
      clearInterval(timer);
      document.removeEventListener("visibilitychange", visible);
    };
  }, [path, interval, revision]);
  return { data, error, loading, refresh };
}

export const bytes = (n?: number | null) => {
  if (n == null || !Number.isFinite(n)) return "—";
  if (n === 0) return "0 B";
  const i = Math.min(4, Math.max(0, Math.floor(Math.log(n) / Math.log(1024))));
  return `${(n / 1024 ** i).toFixed(i === 0 ? 0 : 1)} ${["B", "KiB", "MiB", "GiB", "TiB"][i]}`;
};
export const percent = (n?: number | null) =>
  n == null ? "—" : `${n.toFixed(1)}%`;
export const date = (seconds: number) =>
  seconds ? new Date(seconds * 1000).toLocaleString() : "Not received yet";
export function ago(seconds: number) {
  if (!seconds) return "Awaiting first sample";
  const d = Math.max(0, Math.floor(Date.now() / 1000 - seconds));
  return d < 60
    ? `${d}s ago`
    : d < 3600
      ? `${Math.floor(d / 60)}m ago`
      : d < 86400
        ? `${Math.floor(d / 3600)}h ago`
        : `${Math.floor(d / 86400)}d ago`;
}
export function uptime(seconds: number) {
  return seconds >= 86400
    ? `${Math.floor(seconds / 86400)}d ${Math.floor((seconds % 86400) / 3600)}h`
    : `${Math.floor(seconds / 3600)}h ${Math.floor((seconds % 3600) / 60)}m`;
}
