import { httpRaw, isRecord } from "../../lib/http.ts";
import type {
  AttentionAlertsPayload,
  FloorplanSpatialPayload,
  GatewaySecurityPayload,
  HardwareHistoryPayload,
  NetworkAccessPayload,
} from "../../types/network.ts";

function warnNonAbort(scope: string, err: unknown): void {
  if (err instanceof DOMException && err.name === "AbortError") return;
  if (err instanceof Error && err.name === "AbortError") return;
  console.warn(`[${scope}]`, err);
}

async function fetchJson<T>(url: string, scope: string, signal?: AbortSignal): Promise<T | null> {
  try {
    const res = await httpRaw(url, { signal });
    if (!res.ok) return null;
    const raw: unknown = await res.json();
    if (!isRecord(raw)) return null;
    return raw as unknown as T;
  } catch (err) {
    warnNonAbort(scope, err);
    return null;
  }
}

export async function fetchFloorplanSpatial(signal?: AbortSignal): Promise<FloorplanSpatialPayload | null> {
  const raw = await fetchJson<FloorplanSpatialPayload>("/api/v1/floorplan/spatial", "fetchFloorplanSpatial", signal);
  if (!raw || !Array.isArray(raw.devices)) return null;
  return {
    ok: Boolean(raw.ok),
    source: typeof raw.source === "string" ? raw.source : "ha-recorder",
    updatedAt: typeof raw.updatedAt === "number" ? raw.updatedAt : Math.floor(Date.now() / 1000),
    haUrl: typeof raw.haUrl === "string" && raw.haUrl.trim() ? raw.haUrl.trim() : undefined,
    devices: raw.devices,
    batteries: Array.isArray(raw.batteries) ? raw.batteries : [],
    ...(typeof raw.routerLedOn === "boolean" ? { routerLedOn: raw.routerLedOn } : {}),
  };
}

export async function fetchAttentionAlerts(signal?: AbortSignal): Promise<AttentionAlertsPayload | null> {
  const raw = await fetchJson<AttentionAlertsPayload>("/api/v1/alerts", "fetchAttentionAlerts", signal);
  if (!raw || !Array.isArray(raw.items)) return null;
  return {
    ok: Boolean(raw.ok),
    updatedAt: typeof raw.updatedAt === "number" ? raw.updatedAt : Math.floor(Date.now() / 1000),
    items: raw.items,
  };
}

export async function fetchGatewaySecurity(signal?: AbortSignal): Promise<GatewaySecurityPayload | null> {
  const raw = await fetchJson<GatewaySecurityPayload>("/api/v1/gateway/security", "fetchGatewaySecurity", signal);
  if (!raw || !raw.ok) return null;
  return {
    ok: true,
    updatedAt: typeof raw.updatedAt === "number" ? raw.updatedAt : Math.floor(Date.now() / 1000),
    certs: Array.isArray(raw.certs) ? raw.certs : [],
    authelia: raw.authelia ?? {
      configured: false,
      running: false,
      loginSuccess24h: 0,
      loginFailed24h: 0,
      blocked24h: 0,
      updatedAt: 0,
    },
    dns: raw.dns ?? { configured: false, running: false },
    tailscale: raw.tailscale ?? {
      online: false,
      directPeers: 0,
      relayPeers: 0,
      peers: [],
    },
  };
}

export async function fetchHardwareHistory(signal?: AbortSignal): Promise<HardwareHistoryPayload | null> {
  const raw = await fetchJson<HardwareHistoryPayload>("/api/v1/hardware/history", "fetchHardwareHistory", signal);
  if (!raw || !Array.isArray(raw.points)) return null;
  return {
    ok: Boolean(raw.ok),
    stepSec: typeof raw.stepSec === "number" && raw.stepSec > 0 ? raw.stepSec : 120,
    points: raw.points,
  };
}

export async function fetchNetworkAccess(signal?: AbortSignal): Promise<NetworkAccessPayload | null> {
  const raw = await fetchJson<NetworkAccessPayload>("/api/v1/network/access", "fetchNetworkAccess", signal);
  if (!raw || !raw.ok) return null;
  const ts = raw.tailscale;
  const nc = raw.netcheck;
  const caddy = raw.caddy;
  return {
    ok: true,
    updatedAt: typeof raw.updatedAt === "number" ? raw.updatedAt : Math.floor(Date.now() / 1000),
    visitor: raw.visitor ?? { via: "unknown" },
    architecture: raw.architecture ?? {
      subnetRouting: false,
      publicExposedPorts: 0,
      tailnetLock: false,
    },
    tailscale: {
      online: Boolean(ts?.online),
      ip: ts?.ip,
      ipv6: ts?.ipv6,
      version: ts?.version,
      selfHostName: ts?.selfHostName,
      selfRelay: ts?.selfRelay,
      magicDnsSuffix: ts?.magicDnsSuffix,
      directPeers: typeof ts?.directPeers === "number" ? ts.directPeers : 0,
      relayPeers: typeof ts?.relayPeers === "number" ? ts.relayPeers : 0,
      peers: Array.isArray(ts?.peers) ? ts.peers : [],
      serves: Array.isArray(ts?.serves) ? ts.serves : [],
    },
    netcheck: {
      available: Boolean(nc?.available),
      udp: Boolean(nc?.udp),
      ipv4: Boolean(nc?.ipv4),
      ipv6: Boolean(nc?.ipv6),
      mappingVariesByDestIp: nc?.mappingVariesByDestIp,
      natType: nc?.natType === "cone" || nc?.natType === "symmetric" ? nc.natType : "unknown",
      preferredDerp: nc?.preferredDerp,
      preferredDerpName: nc?.preferredDerpName,
      preferredLatencyMs: nc?.preferredLatencyMs,
      publicEndpointMasked: nc?.publicEndpointMasked,
      publicEndpoint: nc?.publicEndpoint,
      regions: Array.isArray(nc?.regions) ? nc.regions : [],
      updatedAt: nc?.updatedAt,
    },
    caddy: {
      configured: Boolean(caddy?.configured),
      running: Boolean(caddy?.running),
      totalRoutes: typeof caddy?.totalRoutes === "number" ? caddy.totalRoutes : Array.isArray(caddy?.routes) ? caddy.routes.length : 0,
      routes: Array.isArray(caddy?.routes) ? caddy.routes : [],
    },
    certs: Array.isArray(raw.certs) ? raw.certs : [],
    authelia: raw.authelia ?? {
      configured: false,
      running: false,
      loginSuccess24h: 0,
      loginFailed24h: 0,
      blocked24h: 0,
      updatedAt: 0,
    },
    dns: raw.dns ?? { configured: false, running: false },
  };
}
