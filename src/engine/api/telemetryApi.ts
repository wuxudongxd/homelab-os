import { tr } from "../../i18n/index.ts";
import { expectObject, httpRaw, isRecord } from "../../lib/http.ts";
import type {
  AuthLogoutResponse,
  AuthMode,
  AuthSessionInfo,
  AuthStatus,
  RadioTelemetry,
} from "../../types/network.ts";
import type { LiveTelemetryPayload } from "../telemetryNormalize.ts";

function warnNonAbort(scope: string, err: unknown): void {
  if (err instanceof DOMException && err.name === "AbortError") return;
  if (err instanceof Error && err.name === "AbortError") return;
  console.warn(`[${scope}]`, err);
}

function filterRecords(value: unknown, predicate: (rec: Record<string, unknown>) => boolean): unknown[] {
  if (!Array.isArray(value)) return [];
  return value.filter((item): item is Record<string, unknown> => isRecord(item) && predicate(item));
}

function hasNonEmptyString(rec: Record<string, unknown>, key: string): boolean {
  const v = rec[key];
  return typeof v === "string" && v.trim().length > 0;
}

function sanitizeLiveTelemetryPayload(obj: Record<string, unknown>): LiveTelemetryPayload {
  const out: Record<string, unknown> = { ...obj };

  if (obj.clients !== undefined) {
    out.clients = filterRecords(obj.clients, (c) => hasNonEmptyString(c, "mac"));
  }
  if (obj.ports !== undefined) {
    out.ports = filterRecords(obj.ports, (p) => hasNonEmptyString(p, "id"));
  }
  if (obj.disks !== undefined) {
    out.disks = filterRecords(
      obj.disks,
      (d) => hasNonEmptyString(d, "mount") || hasNonEmptyString(d, "device") || hasNonEmptyString(d, "id"),
    );
  }
  if (obj.docker !== undefined) {
    out.docker = filterRecords(obj.docker, (d) => hasNonEmptyString(d, "id") && hasNonEmptyString(d, "name"));
  }
  if (obj.apNodes !== undefined) {
    out.apNodes = filterRecords(obj.apNodes, (n) => hasNonEmptyString(n, "id"));
  }
  if (obj.specialNodes !== undefined) {
    out.specialNodes = filterRecords(obj.specialNodes, (n) => hasNonEmptyString(n, "id") && hasNonEmptyString(n, "ip"));
  }
  if (obj.services !== undefined) {
    out.services = filterRecords(obj.services, (s) => hasNonEmptyString(s, "id") && typeof s.name === "string");
  }
  if (obj.wanRates !== undefined) {
    out.wanRates = filterRecords(obj.wanRates, (r) => typeof r.at === "number" && Number.isFinite(r.at));
  }
  if (obj.wanHours !== undefined) {
    out.wanHours = filterRecords(obj.wanHours, (h) => typeof h.hour === "number" && Number.isFinite(h.hour));
  }
  if (obj.mihomo !== undefined) {
    if (isRecord(obj.mihomo)) {
      const m: Record<string, unknown> = { ...obj.mihomo };
      if (m.flows !== undefined) {
        m.flows = filterRecords(m.flows, (f) => hasNonEmptyString(f, "id"));
      }
      if (m.domainStats !== undefined) {
        m.domainStats = filterRecords(m.domainStats, (d) => hasNonEmptyString(d, "domain"));
      }
      if (m.ruleProviders !== undefined) {
        m.ruleProviders = filterRecords(m.ruleProviders, (rp) => hasNonEmptyString(rp, "name"));
      }
      if (m.rates !== undefined) {
        m.rates = filterRecords(m.rates, (r) => typeof r.at === "number" && Number.isFinite(r.at));
      }
      if (m.proxyRates !== undefined) {
        m.proxyRates = filterRecords(m.proxyRates, (r) => typeof r.at === "number" && Number.isFinite(r.at));
      }
      if (m.proxies !== undefined) {
        if (isRecord(m.proxies)) {
          const cleanProxies: Record<string, unknown> = {};
          for (const [k, v] of Object.entries(m.proxies)) {
            if (isRecord(v)) cleanProxies[k] = v;
          }
          m.proxies = cleanProxies;
        } else {
          m.proxies = undefined;
        }
      }
      if (m.selections !== undefined && !isRecord(m.selections)) {
        m.selections = undefined;
      }
      out.mihomo = m;
    } else {
      out.mihomo = undefined;
    }
  }
  if (obj.tailscale !== undefined && !isRecord(obj.tailscale)) out.tailscale = undefined;
  if (obj.sqm !== undefined && !isRecord(obj.sqm)) out.sqm = undefined;
  if (obj.activeApps !== undefined) {
    if (
      !isRecord(obj.activeApps) ||
      typeof obj.activeApps.ts !== "number" ||
      !Number.isFinite(obj.activeApps.ts) ||
      !Array.isArray(obj.activeApps.apps)
    ) {
      out.activeApps = undefined;
    } else {
      const cleanApps = obj.activeApps.apps
        .filter(
          (item): item is Record<string, unknown> =>
            isRecord(item) &&
            hasNonEmptyString(item, "id") &&
            hasNonEmptyString(item, "label") &&
            typeof item.conns === "number" &&
            Number.isFinite(item.conns) &&
            item.conns >= 0 &&
            (item.bytes === undefined ||
              (typeof item.bytes === "number" && Number.isFinite(item.bytes) && item.bytes >= 0)),
        )
        .map((item) => ({
          id: String(item.id),
          label: String(item.label),
          color: typeof item.color === "string" ? item.color : "",
          conns: item.conns as number,
          ...(typeof item.bytes === "number" ? { bytes: item.bytes } : {}),
        }));
      out.activeApps = { ts: obj.activeApps.ts, apps: cleanApps };
    }
  }
  if (obj.traffic24h !== undefined && !isRecord(obj.traffic24h)) out.traffic24h = undefined;
  if (obj.platformMode !== undefined && obj.platformMode !== "openwrt" && obj.platformMode !== "fnos-linux") {
    out.platformMode = undefined;
  }
  if (obj.capabilities !== undefined && !isRecord(obj.capabilities)) {
    out.capabilities = undefined;
  }
  if (obj.gatewayRouter !== undefined) {
    if (isRecord(obj.gatewayRouter) && hasNonEmptyString(obj.gatewayRouter, "ip")) {
      const gw: Record<string, unknown> = { ...obj.gatewayRouter };
      if (gw.ports !== undefined) {
        gw.ports = filterRecords(
          gw.ports,
          (p) => typeof p.index === "number" && Number.isFinite(p.index) && hasNonEmptyString(p, "label"),
        );
      }
      out.gatewayRouter = gw;
    } else {
      out.gatewayRouter = undefined;
    }
  }
  if (isRecord(obj.system) && obj.system.thermalSensors !== undefined) {
    out.system = {
      ...obj.system,
      thermalSensors: filterRecords(
        obj.system.thermalSensors,
        (s) => hasNonEmptyString(s, "id") && typeof s.tempC === "number" && Number.isFinite(s.tempC),
      ),
    };
  }

  return out as unknown as LiveTelemetryPayload;
}

export async function fetchLiveTelemetry(
  compact = false,
  signal?: AbortSignal,
  history = false
): Promise<LiveTelemetryPayload | null> {
  try {
    const params = new URLSearchParams();
    if (compact) params.set("compact", "1");
    if (history) params.set("history", "1");
    const res = await httpRaw("/api/v1/telemetry" + (params.size ? "?" + params : ""), {
      signal,
      timeoutMs: 5000,
      cache: "no-store",
      credentials: "same-origin",
    });
    if (res.status === 401 || !res.ok) return null;
    const raw: unknown = await res.json();
    if (signal?.aborted) return null;
    const obj = expectObject(raw, tr("实时遥测"));
    if (!isRecord(obj.system)) return null;
    return sanitizeLiveTelemetryPayload(obj);
  } catch (err) {
    warnNonAbort("fetchLiveTelemetry", err);
    return null;
  }
}

export interface LiveTrafficRankRow {
  key: string;
  label?: string;
  mac?: string;
  down: number;
  up: number;
  total: number;
  conns: number;
  egress?: string;
  rule?: string;
  country?: string;
  isProxy: boolean;
  extra?: string;
  proxyBytes?: number;
}

export interface LiveTrafficTimelinePoint {
  label: string;
  ts: number;
  proxyDown: number;
  proxyUp: number;
  directDown: number;
  directUp: number;
  conns: number;
}

export interface LiveTrafficRatePoint {
  time: string;
  ts: number;
  proxyDownBps: number;
  proxyUpBps: number;
  directDownBps: number;
  directUpBps: number;
  activeConns: number;
}

export interface LiveAppCategorySummary {
  id: string;
  label: string;
  color: string;
  down: number;
  up: number;
  total: number;
  proxyBytes: number;
  directBytes: number;
  conns: number;
  topDomains: LiveTrafficRankRow[];
  topClients: LiveTrafficRankRow[];
}

export interface LiveAppTimelineSlot {
  label: string;
  ts: number;
  total: number;
  byCategory: Record<string, number>;
}

export interface LiveAppInsightsPayload {
  categories: LiveAppCategorySummary[];
  timeline: LiveAppTimelineSlot[];
}

export interface LiveCountryRate {
  downBps: number;
  upBps: number;
  activeConns: number;
}

export interface LiveTrafficAnalyticsResponse {
  countries?: Record<string, { direct: number; proxy: number; down?: number; up?: number; conns: number }> | null;
  countryRates?: Record<string, LiveCountryRate> | null;
  countryRatesAt?: number;
  appInsights?: LiveAppInsightsPayload | null;
  ok: boolean;
  window: TrafficAnalyticsWindow;
  clientFilter: string;
  macFilter?: string;
  matchedIps?: string[];
  proxyFilter: string;
  dataSince?: string;
  dataUntil?: string;
  bucketCount?: number;
  summary: {
    totalDown: number;
    totalUp: number;
    proxyDown: number;
    proxyUp: number;
    directDown: number;
    directUp: number;
    totalConns: number;
    tcpConns: number;
    udpConns: number;
    activeConns: number;
    uniqueDomains: number;
    uniqueClients: number;
    uniqueProxies: number;
    uniqueRules: number;
    proxyDownBps: number;
    proxyUpBps: number;
    directDownBps: number;
    directUpBps: number;
  };
  timeline: LiveTrafficTimelinePoint[];
  liveRates: LiveTrafficRatePoint[];
  topDomains: LiveTrafficRankRow[];
  topClients: LiveTrafficRankRow[];
  topProxies: LiveTrafficRankRow[];
  topRules: LiveTrafficRankRow[];
  topDstIps: LiveTrafficRankRow[];
}

export type TrafficAnalyticsWindow = "15m" | "1h" | "6h" | "24h" | "7d" | "30d" | "90d";

export interface LiveClientAuditEvent {
  ts: number;
  time: string;
  mac: string;
  ip?: string;
  name: string;
  kind: "online" | "offline" | "roam" | "ip_change";
  detail: string;
  uplink?: string;
  ssid?: string;
  band?: string;
  rssiDbm?: number;
  durationSec?: number;
}

export interface LiveClientAuditDomain {
  h: string;
  d: number;
  u: number;
  c: number;
  e?: string;
  r?: string;
  p?: boolean;
}

export interface LiveClientTimelineSlot {
  ts: number;
  label: string;
  granularity: "minute" | "hour";
  downBytes: number;
  upBytes: number;
  proxyBytes: number;
  directBytes: number;
  conns: number;
  domains: LiveClientAuditDomain[];
}

export interface LiveClientAuditResponse {
  ok: boolean;
  window: string;
  mac: string;
  ip: string;
  retentionDays: number;
  meta: {
    firstSeen: number;
    lastSeen: number;
    onlineSince: number;
  };
  events: LiveClientAuditEvent[];
  timeline: LiveClientTimelineSlot[];
  storage: {
    minuteBytes: number;
    hourlyBytes: number;
    eventBytes: number;
    totalBytes: number;
    hourlyDays: number;
    oldestDate: string;
    retentionDays: number;
  };
}

export interface LiveClientThroughputPoint {
  ts: number;
  label: string;
  downMbps: number;
  upMbps: number;
  peakDownMbps: number;
  peakUpMbps: number;
  downBytes: number;
  upBytes: number;
  proxyBytes: number;
  directBytes: number;
  conns: number;
}

export interface LiveClientThroughputResponse {
  ok: boolean;
  window: "1h" | "6h" | "24h" | "7d" | "30d" | "90d";
  stepSec: number;
  retentionDays: number;
  clientKey?: string;
  mac?: string;
  ip?: string;
  totalDownBytes: number;
  totalUpBytes: number;
  peakDownMbps: number;
  peakUpMbps: number;
  points: LiveClientThroughputPoint[];
}

export async function fetchLiveClientThroughput(
  mac: string,
  ip: string,
  window: "1h" | "6h" | "24h" | "7d" | "30d" | "90d" = "24h",
  signal?: AbortSignal
): Promise<LiveClientThroughputResponse | null> {
  try {
    const qs = new URLSearchParams({ window });
    if (mac) qs.set("mac", mac);
    if (ip) qs.set("ip", ip);
    const resp = await httpRaw(`/api/v1/clients/throughput?${qs.toString()}`, {
      cache: "no-store",
      signal,
    });
    if (!resp.ok) return null;
    const obj = expectObject(await resp.json(), tr("客户端吞吐"));
    return Array.isArray(obj.points) ? (obj as unknown as LiveClientThroughputResponse) : null;
  } catch (err) {
    warnNonAbort("fetchLiveClientThroughput", err);
    return null;
  }
}

export async function fetchLiveClientAudit(
  mac: string,
  ip: string,
  window: "1h" | "6h" | "24h" | "7d" | "30d" | "90d" = "24h",
  q = "",
  signal?: AbortSignal,
  fromTs?: number,
  toTs?: number
): Promise<LiveClientAuditResponse | null> {
  try {
    const qs = new URLSearchParams({ window });
    if (mac) qs.set("mac", mac);
    if (ip) qs.set("ip", ip);
    if (q.trim()) qs.set("q", q.trim());
    if (fromTs && toTs && toTs > fromTs) {
      qs.set("from", String(Math.floor(fromTs)));
      qs.set("to", String(Math.floor(toTs)));
    }
    const resp = await httpRaw(`/api/v1/clients/audit?${qs.toString()}`, {
      cache: "no-store",
      signal,
    });
    if (!resp.ok) return null;
    const obj = expectObject(await resp.json(), tr("客户端审计"));
    if (obj.events !== undefined && !Array.isArray(obj.events)) return null;
    if (obj.timeline !== undefined && !Array.isArray(obj.timeline)) return null;
    return obj as unknown as LiveClientAuditResponse;
  } catch (err) {
    warnNonAbort("fetchLiveClientAudit", err);
    return null;
  }
}

export async function fetchLiveTrafficAnalytics(
  window: TrafficAnalyticsWindow = "1h",
  clientFilter = "",
  proxyFilter = "",
  signal?: AbortSignal,
  macFilter = ""
): Promise<LiveTrafficAnalyticsResponse | null> {
  try {
    const qs = new URLSearchParams({ window });
    if (clientFilter) qs.set("client", clientFilter);
    if (macFilter) qs.set("mac", macFilter);
    if (clientFilter || macFilter) qs.set("scope", "device");
    if (proxyFilter) qs.set("proxy", proxyFilter);
    const res = await httpRaw(`/api/v1/analytics/traffic?${qs.toString()}`, { cache: "no-store", signal });
    if (!res.ok) return null;
    const obj = expectObject(await res.json(), tr("流量分析"));
    return obj.ok === true ? (obj as unknown as LiveTrafficAnalyticsResponse) : null;
  } catch (err) {
    warnNonAbort("fetchLiveTrafficAnalytics", err);
    return null;
  }
}

export type LiveRadioStat = RadioTelemetry;

export interface LiveRadioHistoryPoint {
  ts: number;
  label: string;
  noise5g: number;
  noise24g: number;
  coChan5g: number;
  coChan24g: number;
  neighbors5g: number;
  neighbors24g: number;
  clients5g: number;
  clients24g: number;
  avgSnr5g: number;
  avgSnr24g: number;
  weakClients: number;
}

export interface LiveRadiosResponse {
  ok: boolean;
  source: string;
  updatedAt: string;
  radios: LiveRadioStat[];
  history?: LiveRadioHistoryPoint[];
}

export async function fetchOverviewRadios(signal: AbortSignal): Promise<LiveRadioStat[] | undefined> {
  try {
    const res = await httpRaw("/api/v1/radios?cached=1", { cache: "no-store", signal });
    if (!res.ok) return;
    const body: unknown = await res.json();
    if (isRecord(body) && body.ok && Array.isArray(body.radios)) return body.radios as LiveRadioStat[];
  } catch (err) {
    warnNonAbort("fetchOverviewRadios", err);
  }
}

export async function fetchLiveRadios(refresh = false): Promise<LiveRadiosResponse | null> {
  try {
    const url = refresh ? "/api/v1/radios?refresh=1" : "/api/v1/radios";
    const res = await httpRaw(url, { cache: "no-store" });
    if (!res.ok) return null;
    const obj = expectObject(await res.json(), tr("射频统计"));
    return Array.isArray(obj.radios) ? (obj as unknown as LiveRadiosResponse) : null;
  } catch (err) {
    warnNonAbort("fetchLiveRadios", err);
    return null;
  }
}

export interface LivePortHistoryPoint {
  ts: number;
  label: string;
  rxBytes: number;
  txBytes: number;
  peakRxMbps: number;
  peakTxMbps: number;
  crcErrors: number;
  crcDelta: number;
}

export interface LivePortHistorySeries {
  id: string;
  totalRxBytes: number;
  totalTxBytes: number;
  peakRxMbps: number;
  peakTxMbps: number;
  latestCrc: number;
  crcDelta24h: number;
  points: LivePortHistoryPoint[];
}

export interface LivePortHistoryResponse {
  ok: boolean;
  stepSec: number;
  updatedAt: number;
  ports: LivePortHistorySeries[];
}

export async function fetchLivePortHistory(signal?: AbortSignal): Promise<LivePortHistoryResponse | null> {
  try {
    const res = await httpRaw("/api/v1/ports/history", { cache: "no-store", signal });
    if (!res.ok) return null;
    const obj = expectObject(await res.json(), tr("端口历史"));
    return Array.isArray(obj.ports) ? (obj as unknown as LivePortHistoryResponse) : null;
  } catch (err) {
    warnNonAbort("fetchLivePortHistory", err);
    return null;
  }
}

function optionalTrimmed(rec: Record<string, unknown>, key: string): string | undefined {
  const v = rec[key];
  if (typeof v !== "string") return undefined;
  const trimmed = v.trim();
  return trimmed.length > 0 ? trimmed : undefined;
}

function parseAuthMode(value: unknown): AuthMode {
  if (value === "authelia" || value === "hybrid" || value === "local") return value;
  return "local";
}

/** Parse /api/v1/auth/status JSON payloads across 200, 401, and 403 responses. */
export function parseAuthSessionInfo(raw: unknown): AuthSessionInfo | null {
  if (!isRecord(raw)) return null;
  const hasKnownShape =
    typeof raw.authenticated === "boolean" || raw.forbidden === true || typeof raw.authMode === "string";
  if (!hasKnownShape) return null;

  const authMode = parseAuthMode(raw.authMode);
  const groups = Array.isArray(raw.groups)
    ? raw.groups
        .filter((g): g is string => typeof g === "string")
        .map((g) => g.trim())
        .filter((g) => g.length > 0)
    : undefined;

  return {
    ...(typeof raw.ok === "boolean" ? { ok: raw.ok } : {}),
    authenticated: raw.authenticated === true,
    authEnabled: typeof raw.authEnabled === "boolean" ? raw.authEnabled : true,
    ...(raw.forbidden === true ? { forbidden: true } : {}),
    authMode,
    method: typeof raw.method === "string" && raw.method.trim() ? raw.method.trim() : "none",
    ...(optionalTrimmed(raw, "user") ? { user: optionalTrimmed(raw, "user") } : {}),
    ...(optionalTrimmed(raw, "displayName") ? { displayName: optionalTrimmed(raw, "displayName") } : {}),
    ...(optionalTrimmed(raw, "email") ? { email: optionalTrimmed(raw, "email") } : {}),
    ...(groups && groups.length > 0 ? { groups } : {}),
    ...(optionalTrimmed(raw, "logoutUrl") ? { logoutUrl: optionalTrimmed(raw, "logoutUrl") } : {}),
    ...(optionalTrimmed(raw, "loginUrl") ? { loginUrl: optionalTrimmed(raw, "loginUrl") } : {}),
    ...(optionalTrimmed(raw, "error") ? { error: optionalTrimmed(raw, "error") } : {}),
    passwordChangeSupported:
      typeof raw.passwordChangeSupported === "boolean" ? raw.passwordChangeSupported : authMode !== "authelia",
  };
}

export interface AuthStatusResult {
  status: number;
  state: Exclude<AuthStatus, "checking">;
  session: AuthSessionInfo | null;
}

async function safeReadJson(res: Response): Promise<unknown> {
  try {
    return await res.json();
  } catch (err) {
    warnNonAbort("safeReadJson", err);
    return null;
  }
}

/** Query GET /api/v1/auth/status and decode 200, 401, and 403 group-mismatch payloads. */
export async function fetchAuthStatus(signal?: AbortSignal): Promise<AuthStatusResult> {
  try {
    const res = await httpRaw("/api/v1/auth/status", {
      cache: "no-store",
      credentials: "same-origin",
      ignoreUnauthorized: true,
      signal,
    });
    const raw = await safeReadJson(res);
    const parsed = parseAuthSessionInfo(raw);

    if (res.ok) {
      if (!parsed || !isRecord(raw) || typeof raw.authenticated !== "boolean") {
        return { status: res.status, state: "offline", session: null };
      }
      if (parsed.forbidden) {
        return { status: res.status, state: "forbidden", session: { ...parsed, authenticated: false } };
      }
      return {
        status: res.status,
        state: parsed.authenticated ? "authenticated" : "locked",
        session: parsed,
      };
    }

    if (res.status === 403) {
      return {
        status: 403,
        state: "forbidden",
        session: parsed ? { ...parsed, authenticated: false, forbidden: true } : null,
      };
    }

    if (res.status === 401) {
      return {
        status: 401,
        state: "locked",
        session: parsed ? { ...parsed, authenticated: false } : null,
      };
    }

    return { status: res.status, state: "offline", session: null };
  } catch (err) {
    warnNonAbort("fetchAuthStatus", err);
    return { status: 0, state: "offline", session: null };
  }
}

/** Invoke POST /api/v1/auth/logout and return optional SSO redirectUrl. */
export async function postAuthLogout(signal?: AbortSignal): Promise<AuthLogoutResponse> {
  try {
    const res = await httpRaw("/api/v1/auth/logout", {
      method: "POST",
      cache: "no-store",
      credentials: "same-origin",
      ignoreUnauthorized: true,
      signal,
    });
    const raw = await safeReadJson(res);
    if (isRecord(raw)) {
      return {
        ok: raw.ok === true || res.ok,
        ...(optionalTrimmed(raw, "redirectUrl") ? { redirectUrl: optionalTrimmed(raw, "redirectUrl") } : {}),
        ...(optionalTrimmed(raw, "error") ? { error: optionalTrimmed(raw, "error") } : {}),
      };
    }
    return { ok: res.ok };
  } catch (err) {
    warnNonAbort("postAuthLogout", err);
    return { ok: false };
  }
}
