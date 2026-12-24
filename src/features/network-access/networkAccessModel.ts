import { tr } from "../../i18n/index.ts";
import { isValidNum } from "../../lib/format.ts";
import { isRouterOrApClient } from "../../lib/clientGuards.ts";
import type { GlyphKind } from "../../components/HardwareGlyph";
import type {
  CaddyAccessRoute,
  GatewayRouterPort,
  NetworkAccessInspectTarget,
  NetworkAccessPayload,
  NetworkSnapshot,
  SpecialNodeTelemetry,
  TailscalePeerInfo,
  TlsCertInfo,
} from "../../types/network";

export type NetworkAccessSpotlight = "all" | "lan" | "tailscale" | "outbound";

export type NetworkAccessNodeId =
  | "modem"
  | "lan"
  | "router"
  | "special"
  | "eq13-mihomo"
  | "eq13-caddy"
  | "eq13-apps"
  | "eq13-ts"
  | "eq13-serve"
  | "derp"
  | "peer-0"
  | "peer-1";

export type CaddyRouteFilter = "all" | "sso" | "exception";
export type ResolvedPeerLinkType = "lan-direct" | "wan-direct" | "derp" | "offline";

export const DEFAULT_NODE_FOR_INSPECT: Readonly<Record<NetworkAccessInspectTarget, NetworkAccessNodeId>> = {
  tailscale: "eq13-ts",
  derp: "derp",
  gateway: "eq13-caddy",
  router: "router",
  mihomo: "eq13-mihomo",
};

export const NODE_TO_INSPECT: Readonly<Record<NetworkAccessNodeId, NetworkAccessInspectTarget>> = {
  modem: "router",
  lan: "router",
  router: "router",
  special: "router",
  "eq13-mihomo": "mihomo",
  "eq13-caddy": "gateway",
  "eq13-apps": "gateway",
  "eq13-ts": "tailscale",
  "eq13-serve": "tailscale",
  derp: "derp",
  "peer-0": "tailscale",
  "peer-1": "tailscale",
};

const SPOTLIGHT_NODES: Readonly<Record<Exclude<NetworkAccessSpotlight, "all">, ReadonlySet<NetworkAccessNodeId>>> = {
  lan: new Set(["modem", "lan", "router", "special", "eq13-caddy", "eq13-apps"]),
  tailscale: new Set(["peer-0", "peer-1", "derp", "eq13-ts", "eq13-caddy", "eq13-apps", "eq13-serve"]),
  outbound: new Set(["modem", "router", "eq13-mihomo"]),
};

export function isNodeActiveForSpotlight(
  nodeId: NetworkAccessNodeId,
  spotlight: NetworkAccessSpotlight,
): boolean {
  if (spotlight === "all") return true;
  return SPOTLIGHT_NODES[spotlight].has(nodeId);
}

export function isEdgeActiveForSpotlight(
  groups: readonly Exclude<NetworkAccessSpotlight, "all">[],
  spotlight: NetworkAccessSpotlight,
): boolean {
  if (spotlight === "all") return true;
  return groups.includes(spotlight);
}

export function getNonDerpPeers(peers: readonly TailscalePeerInfo[]): TailscalePeerInfo[] {
  return peers
    .filter((p) => !p.isDerpNode)
    .slice()
    .sort((a, b) => {
      if (a.online !== b.online) return a.online ? -1 : 1;
      if (Boolean(a.active) !== Boolean(b.active)) return a.active ? -1 : 1;
      if (a.direct !== b.direct) return a.direct ? -1 : 1;
      const bytesA = (a.txBytes ?? 0) + (a.rxBytes ?? 0);
      const bytesB = (b.txBytes ?? 0) + (b.rxBytes ?? 0);
      if (bytesA !== bytesB) return bytesB - bytesA;
      return a.hostName.localeCompare(b.hostName);
    });
}

export function resolvePeerLinkType(peer: TailscalePeerInfo | undefined): ResolvedPeerLinkType {
  if (!peer || !peer.online || peer.linkType === "offline") return "offline";
  if (peer.linkType === "lan-direct") return "lan-direct";
  if (peer.linkType === "wan-direct") return "wan-direct";
  if (peer.linkType === "derp") return "derp";
  return peer.direct ? "wan-direct" : "derp";
}

export function isDirectPeerLink(linkType: ResolvedPeerLinkType): boolean {
  return linkType === "lan-direct" || linkType === "wan-direct";
}

export function inferPeerGlyphKind(peer: Pick<TailscalePeerInfo, "hostName" | "os">): GlyphKind {
  const os = (peer.os ?? "").toLowerCase();
  const host = peer.hostName.toLowerCase();
  if (os === "ios" || host.includes("iphone")) return "iphone";
  if (os === "ipados" || host.includes("ipad")) return "ipad";
  if (os === "macos" || os === "darwin" || host.includes("macbook")) return "macbook";
  if (host.includes("mac-mini") || host.includes("macmini")) return "mac-mini";
  if (os === "android") return "phone";
  if (os === "linux") return host.includes("nas") || host.includes("gateway") ? "homelab-eq13" : "pc-tower";
  if (os === "windows") return host.includes("desktop") || host.includes("pc") ? "pc-tower" : "laptop";
  return "laptop";
}

export function inferRouterGlyphKind(snap: NetworkSnapshot): GlyphKind {
  if (snap.gatewayRouter) return "router-be3600";
  return snap.capabilities?.chassisProfile === "beelink-eq13" ? "homelab-eq13" : "gateway";
}

export function inferSpecialGlyphKind(node: SpecialNodeTelemetry): GlyphKind {
  if (node.role === "game-accelerator") return "game-accelerator";
  if (node.role === "nas") return "homelab-eq13";
  return "ap";
}

export function sanitizeCanvasLabel(raw: string): string {
  return raw.replace(/\u00b7/g, " ").replace(/\s+/g, " ").trim();
}

export function shortIpSuffix(ip: string | undefined): string {
  if (!ip) return "—";
  const trimmed = ip.trim();
  if (!trimmed) return "—";
  const parts = trimmed.split(".");
  if (parts.length === 4 && parts[3]) return `.${parts[3]}`;
  return trimmed;
}

export function activeCerts(certs: readonly TlsCertInfo[]): TlsCertInfo[] {
  return certs.filter((c) => !c.orphaned);
}

export function extractWildcardDomain(access: NetworkAccessPayload): string | null {
  const liveCerts = activeCerts(access.certs);
  const candidates = [
    access.architecture.publicDnsDomain,
    access.dns.domain,
    liveCerts[0]?.domain ?? access.certs[0]?.domain,
  ];
  for (const raw of candidates) {
    if (!raw) continue;
    const cleaned = raw.trim().replace(/^\*\./, "");
    if (cleaned) return cleaned;
  }
  const firstRouteHost = access.caddy.routes[0]?.host;
  if (firstRouteHost) {
    const parts = firstRouteHost.trim().split(".");
    if (parts.length >= 3) return parts.slice(1).join(".");
  }
  return null;
}

export function minCertDaysLeft(access: NetworkAccessPayload): number | null {
  const list = activeCerts(access.certs);
  let minDays: number | null = null;
  for (const cert of list) {
    if (!isValidNum(cert.daysLeft)) continue;
    if (minDays === null || cert.daysLeft < minDays) minDays = cert.daysLeft;
  }
  return minDays;
}

export function pickBestDerp(access: NetworkAccessPayload): {
  id?: number;
  name: string;
  latencyMs?: number;
  custom?: boolean;
} {
  const regions = access.netcheck.regions;
  const preferred =
    regions.find((r) => r.preferred) ??
    (isValidNum(access.netcheck.preferredDerp)
      ? regions.find((r) => r.id === access.netcheck.preferredDerp)
      : undefined) ??
    regions[0];

  if (preferred) {
    return {
      id: preferred.id,
      name: preferred.name,
      latencyMs: preferred.latencyMs,
      custom: preferred.custom,
    };
  }
  return {
    id: access.netcheck.preferredDerp,
    name: access.netcheck.preferredDerpName || access.tailscale.selfRelay || tr("中继节点"),
    latencyMs: access.netcheck.preferredLatencyMs,
  };
}

export function filterCaddyRoutes(
  routes: readonly CaddyAccessRoute[],
  filter: CaddyRouteFilter,
  query: string,
): CaddyAccessRoute[] {
  const q = query.trim().toLowerCase();
  return routes.filter((r) => {
    if (filter === "sso" && r.auth !== "sso") return false;
    if (filter === "exception" && r.auth === "sso") return false;
    if (!q) return true;
    const hay = `${r.host} ${r.label ?? ""} ${r.upstream} ${r.scope ?? ""}`.toLowerCase();
    return hay.includes(q);
  });
}

export function countCaddyAuthBreakdown(routes: readonly CaddyAccessRoute[]): {
  total: number;
  sso: number;
  exception: number;
} {
  let sso = 0;
  for (const r of routes) {
    if (r.auth === "sso") sso += 1;
  }
  return {
    total: routes.length,
    sso,
    exception: routes.length - sso,
  };
}

export function derpBarPct(latencyMs: number, maxMs: number): number {
  if (!isValidNum(latencyMs) || latencyMs <= 0 || !isValidNum(maxMs) || maxMs <= 0) return 12;
  return Math.max(10, Math.min(100, Math.round((latencyMs / maxMs) * 100)));
}

export function peerLinkLabel(peer: TailscalePeerInfo): string {
  const link = resolvePeerLinkType(peer);
  if (link === "offline") return tr("离线");
  if (link === "lan-direct") return tr("LAN 直连");
  if (link === "wan-direct") return tr("WAN 直连");
  return tr("DERP 中继");
}

export function peerLinkTone(peer: TailscalePeerInfo): "ok" | "blue" | "warn" | "muted" {
  const link = resolvePeerLinkType(peer);
  if (link === "offline") return "muted";
  if (isDirectPeerLink(link)) return "ok";
  return "blue";
}

export function caddyAuthLabel(auth: CaddyAccessRoute["auth"]): string {
  if (auth === "sso") return "SSO";
  if (auth === "sso-portal") return tr("认证入口");
  if (auth === "app-auth") return tr("应用认证");
  if (auth === "mixed") return tr("混合");
  if (auth === "public") return tr("公开");
  return tr("仅 Tailnet");
}

export function caddyAuthTone(auth: CaddyAccessRoute["auth"]): "ok" | "blue" | "warn" | "muted" {
  if (auth === "sso") return "ok";
  if (auth === "sso-portal" || auth === "tailnet") return "blue";
  if (auth === "app-auth") return "muted";
  return "warn";
}

export function formatRouterPortStatus(p: GatewayRouterPort): string {
  if (!p.linkUp) return tr("未连接");
  const spd = isValidNum(p.speedMbps) && p.speedMbps > 0 ? p.speedMbps : p.maxSpeedMbps;
  if (spd >= 2500) return "2.5G";
  if (spd >= 1000) return "1G";
  return `${spd}M`;
}

export function safeHttpsHref(host: string): string | null {
  const trimmed = host.trim();
  if (!trimmed || /[\s/\\@?]/.test(trimmed) || trimmed.startsWith("*")) return null;
  return `https://${trimmed}`;
}

export function formatRelativeSeen(lastSeen: string | undefined): string {
  if (!lastSeen) return "";
  const ms = Date.parse(lastSeen);
  if (!Number.isFinite(ms)) return "";
  const diffSec = Math.max(0, Math.floor((Date.now() - ms) / 1000));
  if (diffSec < 60) return tr("刚刚");
  if (diffSec < 3600) return tr("{0} 分钟前", Math.floor(diffSec / 60));
  if (diffSec < 86400) return tr("{0} 小时前", Math.floor(diffSec / 3600));
  return tr("{0} 天前", Math.floor(diffSec / 86400));
}

export function computeProxySharePct(snap: NetworkSnapshot): number | null {
  const total = snap.traffic24h?.total;
  const proxy = snap.traffic24h?.proxy;
  if (isValidNum(total) && total > 0 && isValidNum(proxy) && proxy >= 0) {
    return Math.min(100, Math.round((proxy / total) * 100));
  }
  const pg = snap.mihomo.proxyTrafficGb;
  const dg = snap.mihomo.directTrafficGb;
  if (isValidNum(pg) && isValidNum(dg) && pg + dg > 0) {
    return Math.min(100, Math.round((pg / (pg + dg)) * 100));
  }
  return null;
}

export function summarizeRouterBandCounts(snap: NetworkSnapshot): {
  total: number;
  wired: number;
  g5: number;
  g24: number;
  iot: number;
} {
  const onlineClients = snap.clients.filter(
    (c) => c.online && c.band !== "vpn" && !isRouterOrApClient(c, snap),
  );
  if (onlineClients.length > 0) {
    return {
      total: onlineClients.length,
      wired: onlineClients.filter((c) => c.band === "wired").length,
      g5: onlineClients.filter((c) => c.band === "5g").length,
      g24: onlineClients.filter((c) => c.band === "2.4g").length,
      iot: onlineClients.filter((c) => c.band === "iot").length,
    };
  }
  const gw = snap.gatewayRouter;
  return {
    total: gw?.onlineClients ?? 0,
    wired: gw?.wiredClients ?? 0,
    g5: gw?.wifiClients ?? 0,
    g24: 0,
    iot: 0,
  };
}

export function resolveExposureSummary(snap: NetworkSnapshot, access: NetworkAccessPayload): {
  wanIsPrivate?: boolean;
  portForwards?: number;
  publicExposed: number;
} {
  const gw = snap.gatewayRouter;
  const wanIsPrivate = access.architecture.wanIsPrivate ?? gw?.wanIsPrivate;
  const portForwards = isValidNum(access.architecture.routerPortForwards)
    ? access.architecture.routerPortForwards
    : isValidNum(gw?.portForwards)
      ? gw.portForwards
      : undefined;
  const publicExposed = wanIsPrivate
    ? 0
    : isValidNum(access.architecture.publicExposedPorts)
      ? access.architecture.publicExposedPorts
      : (portForwards ?? 0);
  return { wanIsPrivate, portForwards, publicExposed };
}

export function buildFallbackAccess(snap: NetworkSnapshot): NetworkAccessPayload {
  const peers = snap.tailscale.peers ?? [];
  return {
    ok: false,
    updatedAt: Math.floor((snap.sampledAt || Date.now()) / 1000),
    visitor: { via: "unknown" },
    architecture: {
      subnetRouting: false,
      publicExposedPorts: 0,
      tailnetLock: false,
    },
    tailscale: {
      online: snap.tailscale.online,
      version: snap.tailscale.version || undefined,
      selfHostName: snap.tailscale.selfHostName,
      selfRelay: snap.tailscale.selfRelay,
      directPeers: snap.tailscale.directPeers ?? 0,
      relayPeers: snap.tailscale.relayPeers ?? 0,
      peers,
      serves: [],
    },
    netcheck: {
      available: false,
      udp: false,
      ipv4: false,
      ipv6: false,
      natType: "unknown",
      regions: [],
    },
    caddy: {
      configured: Boolean(snap.capabilities?.caddyRoutes),
      running: false,
      totalRoutes: 0,
      routes: [],
    },
    certs: [],
    authelia: {
      configured: snap.capabilities?.authMode === "authelia" || snap.capabilities?.authMode === "hybrid",
      running: false,
      loginSuccess24h: 0,
      loginFailed24h: 0,
      blocked24h: 0,
      updatedAt: 0,
    },
    dns: {
      configured: false,
      running: false,
    },
  };
}

export function visitorPathText(via: NetworkAccessPayload["visitor"]["via"]): string {
  if (via === "lan") return tr("经由局域网直连");
  if (via === "tailscale") return tr("经由 Tailscale 访问");
  if (via === "local") return tr("本机访问");
  return tr("接入路径未知");
}

export function spotlightSummaryText(spotlight: NetworkAccessSpotlight): string {
  if (spotlight === "lan") return tr("家庭内网直连: 终端 → 主路由 → 网关反代 → 内网服务");
  if (spotlight === "tailscale") return tr("异地远程访问: 远端设备 → DERP / 打洞 → 远程网关 → 反代或 Serve");
  if (spotlight === "outbound") return tr("NAS 代理出站: 代理内核 → 主路由 → 光猫出口");
  return tr("全局接入拓扑: 内网直连、异地 Tailscale 远程与代理出站统一视图");
}

export function mihomoModeLabel(mode: NetworkSnapshot["mihomo"]["mode"]): string {
  if (mode === "global") return tr("全局代理");
  if (mode === "direct") return tr("全局直连");
  return tr("规则分流");
}

export function natTypeLabel(natType: NetworkAccessPayload["netcheck"]["natType"]): string {
  if (natType === "cone") return tr("锥形 NAT");
  if (natType === "symmetric") return tr("对称 NAT");
  return tr("未探测");
}
