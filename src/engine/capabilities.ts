import { tr } from "../i18n/index.ts";
import type {
  AuthMode,
  ChassisProfile,
  ConntrackScope,
  NetworkSnapshot,
  PlatformCapabilities,
  PlatformMode,
  TopologyMode,
} from "../types/network.ts";

/**
 * Safe legacy OpenWrt single-box capability defaults.
 * Used when an older OpenWrt agent omits `capabilities` in /api/v1/telemetry.
 */
export const DEFAULT_OPENWRT_CAPABILITIES: PlatformCapabilities = {
  platformMode: "openwrt",
  chassisProfile: "n150-6port",
  topologyMode: "all-in-one",
  authMode: "local",
  conntrackScope: "gateway",

  gatewayRouter: false,
  devicePause: true,
  deviceQos: true,
  deviceSchedules: true,
  deviceQuotas: true,
  zoneFirewall: true,
  sqm: true,
  wanReconnect: true,
  wanAddressHistory: true,
  staticDhcpRead: true,
  staticDhcpWrite: true,
  portForwardsRead: true,
  portForwardsWrite: true,
  upnpRead: true,
  upnpRevoke: true,
  gatewayExposure: true,
  dnsQueryStream: true,
  dnsRewrites: true,
  mihomoDnsSync: true,
  mihomoRuleProviders: true,
  nikkiRules: true,
  nikkiAction: true,
  rescueEndpoint: true,
  safeOpsRecovery: true,
  otaCheck: true,

  radioTelemetry: true,
  radioNeighborScan: true,
  radioPerClientRssi: true,
  wifiWalkTest: true,
  bluetoothGateway: true,
  bluetoothRssi: true,

  fanControl: true,
  cpuFreqControl: true,
  hdIdle: true,
  diskWakeTrace: true,
  sambaSharesRead: true,
  sambaSharesWrite: true,
  sambaSessions: true,
  crontabRead: true,
  crontabWrite: true,
  systemBackup: true,
  hostReboot: true,

  packetCapture: true,
  traceroute: true,
  mdns: true,
  caddyRoutes: true,
  docker: true,
  tailscale: true,
};

/** Default capability baseline for fnOS / Debian dual-node hosts when fields are partially omitted. */
export const DEFAULT_FNOS_CAPABILITIES: PlatformCapabilities = {
  platformMode: "fnos-linux",
  chassisProfile: "beelink-eq13",
  topologyMode: "dual-node",
  authMode: "authelia",
  conntrackScope: "none",

  gatewayRouter: true,
  devicePause: true,
  deviceQos: false,
  deviceSchedules: false,
  deviceQuotas: false,
  zoneFirewall: false,
  sqm: false,
  wanReconnect: false,
  wanAddressHistory: false,
  staticDhcpRead: true,
  staticDhcpWrite: false,
  portForwardsRead: true,
  portForwardsWrite: false,
  upnpRead: true,
  upnpRevoke: false,
  gatewayExposure: true,
  dnsQueryStream: false,
  dnsRewrites: false,
  mihomoDnsSync: false,
  mihomoRuleProviders: false,
  nikkiRules: false,
  nikkiAction: true,
  rescueEndpoint: false,
  safeOpsRecovery: false,
  otaCheck: false,

  radioTelemetry: true,
  radioNeighborScan: false,
  radioPerClientRssi: false,
  wifiWalkTest: false,
  bluetoothGateway: true,
  bluetoothRssi: false,

  fanControl: false,
  cpuFreqControl: true,
  hdIdle: false,
  diskWakeTrace: false,
  sambaSharesRead: true,
  sambaSharesWrite: false,
  sambaSessions: true,
  crontabRead: true,
  crontabWrite: false,
  systemBackup: true,
  hostReboot: true,

  packetCapture: false,
  traceroute: true,
  mdns: true,
  caddyRoutes: true,
  docker: true,
  tailscale: true,
};

const BOOLEAN_CAPABILITY_KEYS: ReadonlyArray<
  {
    [K in keyof PlatformCapabilities]: PlatformCapabilities[K] extends boolean ? K : never;
  }[keyof PlatformCapabilities]
> = [
  "gatewayRouter",
  "devicePause",
  "deviceQos",
  "deviceSchedules",
  "deviceQuotas",
  "zoneFirewall",
  "sqm",
  "wanReconnect",
  "wanAddressHistory",
  "staticDhcpRead",
  "staticDhcpWrite",
  "portForwardsRead",
  "portForwardsWrite",
  "upnpRead",
  "upnpRevoke",
  "gatewayExposure",
  "dnsQueryStream",
  "dnsRewrites",
  "mihomoDnsSync",
  "mihomoRuleProviders",
  "nikkiRules",
  "nikkiAction",
  "rescueEndpoint",
  "safeOpsRecovery",
  "otaCheck",
  "radioTelemetry",
  "radioNeighborScan",
  "radioPerClientRssi",
  "wifiWalkTest",
  "bluetoothGateway",
  "bluetoothRssi",
  "fanControl",
  "cpuFreqControl",
  "hdIdle",
  "diskWakeTrace",
  "sambaSharesRead",
  "sambaSharesWrite",
  "sambaSessions",
  "crontabRead",
  "crontabWrite",
  "systemBackup",
  "hostReboot",
  "packetCapture",
  "traceroute",
  "mdns",
  "caddyRoutes",
  "docker",
  "tailscale",
];

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function parsePlatformMode(v: unknown, fallback: PlatformMode): PlatformMode {
  return v === "fnos-linux" || v === "openwrt" ? v : fallback;
}

function parseChassisProfile(v: unknown, fallback: ChassisProfile): ChassisProfile {
  return v === "beelink-eq13" || v === "n150-6port" ? v : fallback;
}

function parseTopologyMode(v: unknown, fallback: TopologyMode): TopologyMode {
  return v === "dual-node" || v === "all-in-one" ? v : fallback;
}

function parseAuthMode(v: unknown, fallback: AuthMode): AuthMode {
  return v === "authelia" || v === "hybrid" || v === "local" ? v : fallback;
}

function parseConntrackScope(v: unknown, fallback: ConntrackScope): ConntrackScope {
  return v === "gateway" || v === "host" || v === "none" ? v : fallback;
}

/** Validate and normalize raw capabilities payload with safe platform defaults. */
export function normalizeCapabilities(
  raw: unknown,
  platformModeHint?: PlatformMode,
): PlatformCapabilities {
  const rec = isRecord(raw) ? raw : undefined;
  const resolvedMode = parsePlatformMode(
    rec?.platformMode ?? platformModeHint,
    "openwrt",
  );
  const base = resolvedMode === "fnos-linux" ? DEFAULT_FNOS_CAPABILITIES : DEFAULT_OPENWRT_CAPABILITIES;
  if (!rec) return base;

  const next: PlatformCapabilities = {
    ...base,
    platformMode: resolvedMode,
    chassisProfile: parseChassisProfile(rec.chassisProfile, base.chassisProfile),
    topologyMode: parseTopologyMode(rec.topologyMode, base.topologyMode),
    authMode: parseAuthMode(rec.authMode, base.authMode),
    conntrackScope: parseConntrackScope(rec.conntrackScope, base.conntrackScope),
  };

  for (const key of BOOLEAN_CAPABILITY_KEYS) {
    const val = rec[key];
    if (typeof val === "boolean") {
      next[key] = val;
    }
  }
  return next;
}

/** Extract resolved PlatformCapabilities from a snapshot or capability object. */
export function resolveCapabilities(
  source?: Pick<NetworkSnapshot, "capabilities" | "platformMode"> | PlatformCapabilities | null,
): PlatformCapabilities {
  if (!source) return DEFAULT_OPENWRT_CAPABILITIES;
  if ("chassisProfile" in source && "topologyMode" in source) {
    return source;
  }
  if (source.capabilities) {
    return source.capabilities;
  }
  return source.platformMode === "fnos-linux" ? DEFAULT_FNOS_CAPABILITIES : DEFAULT_OPENWRT_CAPABILITIES;
}

export function isFnosMode(caps: PlatformCapabilities): boolean {
  return caps.platformMode === "fnos-linux";
}

export function isDualNodeMode(caps: PlatformCapabilities): boolean {
  return caps.topologyMode === "dual-node";
}

export function hasDevicePolicyRules(caps: PlatformCapabilities): boolean {
  return caps.deviceQos || caps.deviceSchedules || caps.deviceQuotas;
}

export type PolicyTabId = "zones" | "unified" | "device";

export function getVisiblePolicyTabs(
  caps: PlatformCapabilities,
): Array<{ id: PolicyTabId; label: string }> {
  const tabs: Array<{ id: PolicyTabId; label: string }> = [];
  if (caps.zoneFirewall) {
    tabs.push({ id: "zones", label: tr("安全域矩阵") });
  }
  if (caps.zoneFirewall || hasDevicePolicyRules(caps)) {
    tabs.push({ id: "unified", label: tr("策略总表") });
    tabs.push({ id: "device", label: tr("设备限速") });
    return tabs;
  }
  return [{ id: "device", label: tr("设备上网管控") }];
}

export function resolvePolicyTab(
  requested: PolicyTabId,
  caps: PlatformCapabilities,
): PolicyTabId {
  const visible = getVisiblePolicyTabs(caps);
  if (visible.some((t) => t.id === requested)) return requested;
  return visible[0]?.id ?? "device";
}

export type CapabilitySettingKey =
  | "firewall"
  | "wan"
  | "lan"
  | "dns"
  | "portforward"
  | "ddns"
  | "vpn"
  | "sqm"
  | "crontab"
  | "system";

export function isSettingSectionVisible(
  key: CapabilitySettingKey,
  caps: PlatformCapabilities,
): boolean {
  switch (key) {
    case "firewall":
      return caps.zoneFirewall;
    case "dns":
      return caps.dnsQueryStream || caps.dnsRewrites;
    case "sqm":
      return caps.sqm;
    case "portforward":
      return caps.portForwardsRead || caps.portForwardsWrite || caps.upnpRead;
    case "vpn":
      return caps.tailscale;
    case "crontab":
      return caps.crontabRead || caps.crontabWrite;
    case "wan":
    case "lan":
    case "ddns":
    case "system":
      return true;
  }
}

export type CapabilityDriveSection = "usage" | "files" | "wake" | "smart" | "samba";

export function isDriveSectionVisible(
  section: CapabilityDriveSection,
  caps: PlatformCapabilities,
): boolean {
  switch (section) {
    case "wake":
      return caps.diskWakeTrace || caps.hdIdle;
    case "samba":
      return caps.sambaSharesRead || caps.sambaSharesWrite || caps.sambaSessions;
    case "usage":
    case "files":
    case "smart":
      return true;
  }
}

export type CapabilityModule =
  | "overview"
  | "topology"
  | "clients"
  | "hardware"
  | "timeline"
  | "proxy"
  | "policy"
  | "speed"
  | "docker"
  | "drive"
  | "settings"
  | "console";

export function getVisibleModuleTabs(
  mod: CapabilityModule,
  caps: PlatformCapabilities,
): Array<{ id: string; label: string }> {
  switch (mod) {
    case "overview":
      return [{ id: "dashboard", label: tr("网络概览") }];
    case "topology":
      return [
        { id: "flow", label: tr("拓扑图") },
        { id: "access", label: tr("网络与远程") },
        { id: "floorplan", label: tr("户型图") },
      ];
    case "clients":
      return caps.bluetoothGateway
        ? [
            { id: "list", label: tr("网络终端") },
            { id: "bluetooth", label: tr("蓝牙终端") },
          ]
        : [{ id: "list", label: tr("网络终端") }];
    case "hardware":
      return caps.radioTelemetry
        ? [
            { id: "ports", label: tr("端口与硬件") },
            { id: "radio", label: tr("射频与信道") },
          ]
        : [{ id: "ports", label: tr("端口与硬件") }];
    case "timeline":
      return [{ id: "main", label: tr("时光机") }];
    case "proxy":
      return [
        { id: "overview", label: tr("全球流向") },
        { id: "policy", label: tr("分流策略") },
        { id: "flows", label: tr("实时连接") },
      ];
    case "policy":
      return getVisiblePolicyTabs(caps);
    case "console":
      return [{ id: "main", label: tr("控制台") }];
    case "speed":
      return [{ id: "main", label: tr("即时测速") }];
    case "docker":
      return [{ id: "main", label: tr("容器服务") }];
    case "drive":
      return [{ id: "usage", label: tr("共享存储") }];
    case "settings":
      return [{ id: "main", label: isFnosMode(caps) ? tr("系统设置") : tr("网关设置") }];
  }
}

/** Prefer server-provided container protection level, falling back to legacy name heuristics only when omitted. */
export function resolveDockerProtection(container: {
  name: string;
  protection?: "" | "locked" | "guarded";
}): "" | "locked" | "guarded" {
  if (container.protection === "locked" || container.protection === "guarded" || container.protection === "") {
    return container.protection;
  }
  if (container.name === "caddy-tls") return "locked";
  if (container.name === "home-assistant" || container.name === "go2rtc") return "guarded";
  return "";
}

export function txPowerModeLabel(mode?: "max" | "mid" | "min"): string {
  if (mode === "max") return tr("穿墙");
  if (mode === "mid") return tr("标准");
  if (mode === "min") return tr("节能");
  return "";
}
