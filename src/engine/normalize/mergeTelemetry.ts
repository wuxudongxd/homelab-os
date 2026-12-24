import { tr, trServer } from "../../i18n/index.ts";
import { formatClock } from "../../lib/format.ts";
import { mainPath, mergeRates, observedHours, subscriptionOrder } from "../monitor.ts";
import { setPrivateDomains } from "../appCategory.ts";
import { setProxyView } from "../siteHints.ts";
import { normalizeCapabilities } from "../capabilities.ts";
import type {
  DockerContainer,
  DomainStat,
  GatewayRouterPort,
  GatewayRouterTelemetry,
  LiveFlow,
  MihomoMode,
  NetworkSnapshot,
  ProxyGroup,
  RegionPool,
  RuleProvider,
  StorageDrive,
  SystemPlugin,
  ThermalSensor,
  UsNode,
} from "../../types/network.ts";
import {
  canCloseFlow,
  cleanStr,
  createLiveBaseSnapshot,
  finiteNum,
  inferContainerRole,
  inferCountryCode,
  inferGatewayIp,
  reuseArrayIfEqual,
  reuseObjectIfEqual,
  sanitizeActiveApps,
  type LiveTelemetryPayload,
} from "./baseSnapshot.ts";
import { buildDynamicApNodes, normalizeClients, normalizePorts } from "./clientsAndPorts.ts";

const BYTES_PER_MIB = 1024 * 1024;
const flowListSampledAt = new WeakMap<LiveFlow[], number>();
const flowBytesByList = new WeakMap<LiveFlow[], Map<string, number>>();

function positiveNum(v: unknown): number | undefined {
  const n = finiteNum(v);
  return n !== undefined && n > 0 ? n : undefined;
}

function normalizeThermalSensors(raw: unknown): ThermalSensor[] | undefined {
  if (!Array.isArray(raw)) return undefined;
  const out: ThermalSensor[] = [];
  for (const item of raw) {
    if (!item || typeof item !== "object") continue;
    const rec = item as Partial<ThermalSensor>;
    const id = cleanStr(rec.id);
    const tempC = positiveNum(rec.tempC);
    if (!id || tempC === undefined) continue;
    const subTemps = Array.isArray(rec.subTemps)
      ? rec.subTemps.filter((t): t is number => typeof t === "number" && Number.isFinite(t) && t > 0)
      : undefined;
    out.push({
      id,
      label: cleanStr(rec.label) || id,
      driver: cleanStr(rec.driver),
      tempC,
      ...(positiveNum(rec.maxC) !== undefined ? { maxC: positiveNum(rec.maxC) } : {}),
      ...(positiveNum(rec.critC) !== undefined ? { critC: positiveNum(rec.critC) } : {}),
      ...(subTemps && subTemps.length > 0 ? { subTemps } : {}),
    });
  }
  return out.length > 0 ? out : undefined;
}

function normalizeGatewayRouter(raw: unknown): GatewayRouterTelemetry | undefined {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return undefined;
  const r = raw as Partial<GatewayRouterTelemetry>;
  const ip = cleanStr(r.ip);
  if (!ip) return undefined;
  const authState =
    r.authState === "ok" ||
    r.authState === "unconfigured" ||
    r.authState === "auth_failed" ||
    r.authState === "unreachable"
      ? r.authState
      : r.authenticated
        ? "ok"
        : "unreachable";
  const wanProto =
    r.wanProto === "dhcp" || r.wanProto === "pppoe" || r.wanProto === "static"
      ? r.wanProto
      : undefined;
  const ports: GatewayRouterPort[] | undefined = Array.isArray(r.ports)
    ? r.ports
        .filter((p): p is GatewayRouterPort => Boolean(p && typeof p === "object" && typeof p.index === "number" && Number.isFinite(p.index)))
        .map((p) => {
          const speed = positiveNum(p.speedMbps);
          const maxSpeed = positiveNum(p.maxSpeedMbps) ?? 1000;
          const peerName = cleanStr(p.peerName) || undefined;
          return {
            index: p.index,
            label: cleanStr(p.label) || String(p.index),
            role: p.role === "wan" ? "wan" : "lan",
            maxSpeedMbps: maxSpeed,
            ...(speed !== undefined ? { speedMbps: speed } : {}),
            linkUp: Boolean(p.linkUp),
            ...(peerName ? { peerName } : {}),
          };
        })
    : undefined;
  return {
    provider: cleanStr(r.provider) || "gateway",
    model: cleanStr(r.model) || cleanStr(r.name) || ip,
    ...(cleanStr(r.hardware) ? { hardware: cleanStr(r.hardware) } : {}),
    ...(cleanStr(r.romVersion) ? { romVersion: cleanStr(r.romVersion) } : {}),
    ...(cleanStr(r.name) ? { name: cleanStr(r.name) } : {}),
    ...(cleanStr(r.locale) ? { locale: cleanStr(r.locale) } : {}),
    ip,
    ...(cleanStr(r.mac) ? { mac: cleanStr(r.mac).toUpperCase() } : {}),
    ...(cleanStr(r.wanMac) ? { wanMac: cleanStr(r.wanMac).toUpperCase() } : {}),
    online: Boolean(r.online),
    authenticated: Boolean(r.authenticated),
    authState,
    ...(typeof r.degraded === "boolean" ? { degraded: r.degraded } : {}),
    ...(cleanStr(r.lastError) ? { lastError: cleanStr(r.lastError) } : {}),
    ...(positiveNum(r.uptimeSec) !== undefined ? { uptimeSec: positiveNum(r.uptimeSec) } : {}),
    ...(positiveNum(r.cpuCores) !== undefined ? { cpuCores: positiveNum(r.cpuCores) } : {}),
    ...(cleanStr(r.cpuHz) ? { cpuHz: cleanStr(r.cpuHz) } : {}),
    ...(finiteNum(r.cpuLoadPct) !== undefined ? { cpuLoadPct: finiteNum(r.cpuLoadPct) } : {}),
    ...(finiteNum(r.memUsedPct) !== undefined ? { memUsedPct: finiteNum(r.memUsedPct) } : {}),
    ...(positiveNum(r.memTotalMb) !== undefined ? { memTotalMb: positiveNum(r.memTotalMb) } : {}),
    ...(positiveNum(r.tempC) !== undefined ? { tempC: positiveNum(r.tempC) } : {}),
    ...(finiteNum(r.onlineClients) !== undefined ? { onlineClients: finiteNum(r.onlineClients) } : {}),
    ...(finiteNum(r.totalClients) !== undefined ? { totalClients: finiteNum(r.totalClients) } : {}),
    ...(finiteNum(r.wifiClients) !== undefined ? { wifiClients: finiteNum(r.wifiClients) } : {}),
    ...(finiteNum(r.wiredClients) !== undefined ? { wiredClients: finiteNum(r.wiredClients) } : {}),
    ...(wanProto ? { wanProto } : {}),
    ...(cleanStr(r.wanIp) ? { wanIp: cleanStr(r.wanIp) } : {}),
    ...(cleanStr(r.wanGateway) ? { wanGateway: cleanStr(r.wanGateway) } : {}),
    ...(cleanStr(r.wanIpv6) ? { wanIpv6: cleanStr(r.wanIpv6) } : {}),
    ...(positiveNum(r.wanUptimeSec) !== undefined ? { wanUptimeSec: positiveNum(r.wanUptimeSec) } : {}),
    ...(finiteNum(r.wanDownMbps) !== undefined ? { wanDownMbps: finiteNum(r.wanDownMbps) } : {}),
    ...(finiteNum(r.wanUpMbps) !== undefined ? { wanUpMbps: finiteNum(r.wanUpMbps) } : {}),
    ...(finiteNum(r.wanDownTotalBytes) !== undefined ? { wanDownTotalBytes: finiteNum(r.wanDownTotalBytes) } : {}),
    ...(finiteNum(r.wanUpTotalBytes) !== undefined ? { wanUpTotalBytes: finiteNum(r.wanUpTotalBytes) } : {}),
    ipv6Enabled: Boolean(r.ipv6Enabled),
    ...(typeof r.mloSupport === "boolean" ? { mloSupport: r.mloSupport } : {}),
    ...(typeof r.mloEnabled === "boolean" ? { mloEnabled: r.mloEnabled } : {}),
    ...(ports && ports.length > 0 ? { ports } : {}),
    ...(finiteNum(r.portForwards) !== undefined ? { portForwards: finiteNum(r.portForwards) } : {}),
    ...(typeof r.dmzEnabled === "boolean" ? { dmzEnabled: r.dmzEnabled } : {}),
    ...(typeof r.upnpEnabled === "boolean" ? { upnpEnabled: r.upnpEnabled } : {}),
    ...(typeof r.qosEnabled === "boolean" ? { qosEnabled: r.qosEnabled } : {}),
    ...(typeof r.wanIsPrivate === "boolean" ? { wanIsPrivate: r.wanIsPrivate } : {}),
    ...(typeof r.ledOn === "boolean" ? { ledOn: r.ledOn } : {}),
    ...(typeof r.guestWifiEnabled === "boolean" ? { guestWifiEnabled: r.guestWifiEnabled } : {}),
    ...(cleanStr(r.guestWifiSsid) ? { guestWifiSsid: cleanStr(r.guestWifiSsid) } : {}),
  };
}

export function mergeLiveTelemetry(
  prev: NetworkSnapshot,
  live: LiveTelemetryPayload,
  resetFromMock = false
): NetworkSnapshot {
  const base = resetFromMock ? createLiveBaseSnapshot() : prev;
  const sys =
    live && typeof live.system === "object" && live.system !== null
      ? live.system
      : ({} as LiveTelemetryPayload["system"]);
  const sampledAt = finiteNum(live?.timestamp) ?? Date.now();
  const normalizedCapabilities = normalizeCapabilities(
    live?.capabilities,
    live?.platformMode ?? base.platformMode,
  );
  const nextCapabilities =
    reuseObjectIfEqual(base.capabilities, normalizedCapabilities, 2) ?? normalizedCapabilities;
  const platformMode = nextCapabilities.platformMode;
  const isFnos = platformMode === "fnos-linux";
  const nextGatewayRouter = reuseObjectIfEqual(
    base.gatewayRouter,
    normalizeGatewayRouter(live?.gatewayRouter),
    3,
  );
  const rawPorts = Array.isArray(live?.ports) ? live.ports : [];
  const wanPort = rawPorts.find(
    (p) => p && typeof p === "object" && typeof p.id === "string" && p.id.toLowerCase() === "eth0"
  );
  const downMbps =
    finiteNum(sys.wanDownMbps) ??
    finiteNum(nextGatewayRouter?.wanDownMbps) ??
    (wanPort && wanPort.ratesValid !== false ? finiteNum(wanPort.rxMbps) : undefined);
  const upMbps =
    finiteNum(sys.wanUpMbps) ??
    finiteNum(nextGatewayRouter?.wanUpMbps) ??
    (wanPort && wanPort.ratesValid !== false ? finiteNum(wanPort.txMbps) : undefined);
  const latMs = finiteNum(sys.wanLatencyMs);

  const cpu = finiteNum(sys.cpuPct);
  const cores: [number, number, number, number] | undefined =
    Array.isArray(sys.cpuCores) &&
    sys.cpuCores.length === 4 &&
    sys.cpuCores.every((n) => typeof n === "number" && Number.isFinite(n))
      ? (sys.cpuCores as [number, number, number, number])
      : undefined;

  const wanOnline = sys.wanOnline === true;
  const wanProto = sys.wanProto ?? nextGatewayRouter?.wanProto ?? (isFnos ? "dhcp" : "pppoe");
  const wanIpStr = cleanStr(sys.wanIp) || cleanStr(nextGatewayRouter?.wanIp) || undefined;
  const wanGateway = cleanStr(sys.wanGateway) || cleanStr(nextGatewayRouter?.wanGateway) || undefined;
  const wanLabel =
    wanProto === "dhcp"
      ? wanIpStr
        ? `WAN (DHCP) / ${wanIpStr}`
        : wanOnline
          ? tr("WAN (DHCP) (在线)")
          : tr("WAN 离线")
      : wanProto === "static"
        ? wanIpStr
          ? `WAN (Static) / ${wanIpStr}`
          : wanOnline
            ? tr("WAN (静态) (在线)")
            : tr("WAN 离线")
        : wanIpStr
          ? `WAN (PPPoE) / ${wanIpStr}`
          : wanOnline
            ? tr("WAN (PPPoE) (在线)")
            : tr("WAN 未拨号");
  const publicState =
    wanProto === "dhcp"
      ? wanOnline
        ? tr("光猫路由 / DHCP 在线")
        : tr("WAN 离线")
      : wanProto === "static"
        ? wanOnline
          ? tr("静态 IP 在线")
          : tr("WAN 离线")
        : wanIpStr
          ? tr("PPPoE 已拨号 / 桥接直通")
          : tr("WAN 未拨号");

  const tailscaleRaw =
    live?.tailscale && typeof live.tailscale === "object" && !Array.isArray(live.tailscale)
      ? live.tailscale
      : undefined;

  const nextRouterRaw = {
    ...base.router,
    model: cleanStr(sys.model) || (isFnos ? cleanStr(sys.host) : "") || base.router.model,
    cpuModel: cleanStr(sys.cpuModel) || base.router.cpuModel,
    osVersion: (typeof sys.osVersion === "string" && sys.osVersion) || base.router.osVersion,
    kernelVersion:
      typeof sys.kernelVersion === "string" && sys.kernelVersion
        ? `Linux ${sys.kernelVersion}`
        : base.router.kernelVersion,
    gatewayIp:
      cleanStr(nextGatewayRouter?.ip) ||
      inferGatewayIp(
        sys.lanIp,
        typeof tailscaleRaw?.subnet === "string" ? tailscaleRaw.subnet : undefined
      ) ||
      base.router.gatewayIp,
    hostIp: cleanStr(sys.hostIp) || undefined,
    uptimeSec: typeof sys.uptimeSec === "number" && Number.isFinite(sys.uptimeSec) && sys.uptimeSec > 0 ? sys.uptimeSec : undefined,
    cpuLoadPct: cpu,
    cpuCores: cores,
    load1: finiteNum(sys.load1),
    conntrackCount: nextCapabilities.conntrackScope === "none" ? undefined : finiteNum(sys.conntrackCount),
    memUsedGb: finiteNum(sys.memUsedGb),
    memTotalGb: typeof sys.memTotalGb === "number" && Number.isFinite(sys.memTotalGb) && sys.memTotalGb > 0 ? sys.memTotalGb : undefined,
    tempC: typeof sys.tempC === "number" && Number.isFinite(sys.tempC) && sys.tempC > 0 ? sys.tempC : undefined,
    thermalSensors: normalizeThermalSensors(sys.thermalSensors),
    fanRpm: sys.fan?.available === false ? undefined : finiteNum(sys.fanRpm) ?? finiteNum(sys.fan?.rpm),
    fan: sys.fan,
    hardwareIo: sys.hardwareIo,
    cpuPowerW: finiteNum(sys.cpuPowerW),
    powerWatts: finiteNum(sys.cpuPowerW),
    wanProto,
    wanGateway,
    wan1DownMbps: downMbps,
    wan1UpMbps: upMbps,
    wan1LatencyMs: latMs,
    carrierHopMs: finiteNum(sys.wanHopMs),
    wanIp: wanIpStr,
    wanAddress: wanIpStr ? sys.wanAddress : undefined,
    ispName: wanLabel,
    ispDisplay: typeof sys.wanIsp === "string" && sys.wanIsp ? sys.wanIsp : undefined,
    modemLabel: cleanStr(sys.modemLabel) || undefined,
    ispAsn: typeof sys.wanAsn === "string" && sys.wanAsn ? sys.wanAsn : undefined,
    ispCarrierId: sys.wanCarrierId || undefined,
    publicState,
  };
  const nextRouter = reuseObjectIfEqual(base.router, nextRouterRaw, 4);

  const lanPortsMap =
    sys.hardwareIo && typeof sys.hardwareIo === "object" && sys.hardwareIo.lanPorts && typeof sys.hardwareIo.lanPorts === "object"
      ? sys.hardwareIo.lanPorts
      : {};
  const nextClients = normalizeClients(base, live, isFnos);
  const nextPorts = reuseArrayIfEqual(base.ports, normalizePorts(live, nextClients, lanPortsMap), (p) => p.id);
  const nextApNodes = reuseArrayIfEqual(base.apNodes, buildDynamicApNodes(live, nextClients, lanPortsMap), (n) => n.id);

  // Real disks — never fabricate SMART health or zero I/O rates when backend omits them
  const rawDisks = Array.isArray(live?.disks) ? live.disks : [];
  const nextStorageRaw: StorageDrive[] = [];
  for (let idx = 0; idx < rawDisks.length; idx++) {
    const d = rawDisks[idx];
    if (!d || typeof d !== "object") continue;
    const mount = typeof d.mount === "string" ? d.mount : "";
    const device = typeof d.device === "string" ? d.device : "";
    const idStr = cleanStr(d.id);
    if (!mount && !device && !idStr) continue;
    const driveBus =
      d.driveBus === "nvme" || d.driveBus === "sata" || d.driveBus === "usb"
        ? d.driveBus
        : undefined;
    const isSata = driveBus ? driveBus === "sata" : mount.includes("sata") || device.includes("sda");
    const iface: StorageDrive["interface"] =
      driveBus === "usb"
        ? "USB 3.0 (nofail)"
        : isSata
          ? "Internal SATA 3.0"
          : "M.2 NVMe";
    const backingChain = Array.isArray(d.backingChain)
      ? d.backingChain.filter((item): item is string => typeof item === "string" && item.trim().length > 0)
      : undefined;
    const sensorTemps = Array.isArray(d.sensorTemps)
      ? d.sensorTemps.filter((t): t is number => typeof t === "number" && Number.isFinite(t) && t > 0)
      : undefined;
    const healthPct = finiteNum(d.healthPct);
    const powerOnHours = finiteNum(d.powerOnHours);
    const tbwTb = finiteNum(d.tbwTb);
    const totalGb = finiteNum(d.totalGb);
    const usedGb = finiteNum(d.usedGb);
    const tempC = finiteNum(d.tempC);
    nextStorageRaw.push({
      id: idStr || `disk-${idx}`,
      name: (typeof d.name === "string" && d.name) || mount || device || idStr,
      model: (typeof d.model === "string" && d.model) || device,
      busType: driveBus === "usb" ? "External" : "Built-in",
      interface: iface,
      ...(cleanStr(d.smartId) ? { smartId: cleanStr(d.smartId) } : {}),
      ...(cleanStr(d.physicalDev) ? { physicalDev: cleanStr(d.physicalDev) } : {}),
      ...(driveBus ? { driveBus } : {}),
      ...(backingChain && backingChain.length > 0 ? { backingChain } : {}),
      ...(typeof d.system === "boolean" ? { system: d.system } : {}),
      mountPoint: mount,
      filesystem: (typeof d.filesystem === "string" && d.filesystem) || "ext4",
      role: (typeof d.role === "string" && d.role) || device,
      totalGb: totalGb !== undefined ? totalGb : 0,
      usedGb: usedGb !== undefined ? usedGb : 0,
      tempC: tempC !== undefined && tempC > 0 ? tempC : undefined,
      ...(sensorTemps && sensorTemps.length > 0 ? { sensorTemps } : {}),
      healthPct: healthPct != null && healthPct >= 0 ? healthPct : undefined,
      powerOnHours: powerOnHours != null && powerOnHours >= 0 ? powerOnHours : undefined,
      tbwTb: tbwTb != null && tbwTb >= 0 ? tbwTb : undefined,
      readMBs: finiteNum(d.readMBs),
      writeMBs: finiteNum(d.writeMBs),
      state: d.state === "standby" ? "standby" : d.state === "unknown" ? "unknown" : "active",
    });
  }
  const nextStorage = reuseArrayIfEqual(base.storage, nextStorageRaw, (d) => d.id);

  // Real Docker containers (missing cpu/mem stats stay undefined, never fabricated 0)
  setPrivateDomains(live?.privateDomains);
  setProxyView(live?.proxyView);
  const rawDocker = Array.isArray(live?.docker) ? live.docker : [];
  const nextDockerRaw: DockerContainer[] = [];
  for (const d of rawDocker) {
    if (!d || typeof d !== "object" || typeof d.id !== "string" || !d.id.trim() || typeof d.name !== "string" || !d.name.trim()) {
      continue;
    }
    const status = d.status === "running" || d.status === "stopped" ? d.status : "stopped";
    const network = typeof d.network === "string" && d.network ? d.network : "bridge";
    const volumes = Array.isArray(d.volumes)
      ? d.volumes.filter((v): v is string => typeof v === "string")
      : [];
    nextDockerRaw.push({
      id: d.id,
      name: d.name,
      image: typeof d.image === "string" ? d.image : "",
      stack: typeof d.stack === "string" ? d.stack : "",
      role: (typeof d.role === "string" && d.role) || inferContainerRole(d.name),
      status,
      cpuPct: finiteNum(d.cpuPct),
      memMb: finiteNum(d.memMb),
      memLimitMb: finiteNum(d.memLimitMb),
      ports: (typeof d.ports === "string" && d.ports) || (network === "host" ? "host" : "--"),
      webUrl: typeof d.webUrl === "string" && /^https?:\/\//i.test(d.webUrl) ? d.webUrl : undefined,
      network,
      volumes,
      uptime: (typeof d.uptime === "string" && d.uptime) || (status === "running" ? "Running" : "Stopped"),
      ...(d.protection === "locked" || d.protection === "guarded" || d.protection === ""
        ? { protection: d.protection }
        : {}),
      logs: [tr("实时连接 /var/run/docker.sock ({0})", status)],
    });
  }
  const nextDocker = reuseArrayIfEqual(base.docker, nextDockerRaw, (d) => d.id);

  // Real Mihomo groups, leaf nodes, region pools, flows, domain stats, rule providers
  const mihomoRaw =
    live?.mihomo && typeof live.mihomo === "object" && !Array.isArray(live.mihomo) ? live.mihomo : undefined;
  const proxiesMap =
    mihomoRaw?.proxies && typeof mihomoRaw.proxies === "object" && !Array.isArray(mihomoRaw.proxies)
      ? mihomoRaw.proxies
      : undefined;

  const mMode = (
    mihomoRaw?.mode === "global" || mihomoRaw?.mode === "direct" ? mihomoRaw.mode : "rule"
  ) as MihomoMode;

  const getRawLastDelay = (name: string, depth = 0): number | undefined => {
    const p = proxiesMap?.[name];
    if (!p || typeof p !== "object") return undefined;
    if (Array.isArray(p.history) && p.history.length > 0) {
      const last = p.history[p.history.length - 1]?.delay;
      if (typeof last === "number" && Number.isFinite(last)) return last;
    }
    if (typeof p.now === "string" && p.now && depth < 3) {
      return getRawLastDelay(p.now, depth + 1);
    }
    return undefined;
  };

  const getLastDelay = (name: string, depth = 0): number | undefined => {
    const raw = getRawLastDelay(name, depth);
    return typeof raw === "number" && raw > 0 ? raw : undefined;
  };

  const nextProxyGroupsRaw: ProxyGroup[] = [];
  const nextUsNodesRaw: UsNode[] = [];
  const nextRegionPoolsRaw: RegionPool[] = [];

  if (mihomoRaw?.online && proxiesMap) {
    for (const name of subscriptionOrder(proxiesMap)) {
      const info = proxiesMap[name];
      if (!info || typeof info !== "object" || name === "GLOBAL") continue;
      const t = typeof info.type === "string" ? info.type.toLowerCase() : "";
      const allOptions = Array.isArray(info.all)
        ? info.all.filter((opt): opt is string => typeof opt === "string")
        : [];
      const isGroup =
        (t === "selector" || t === "urltest" || t === "fallback" || t === "loadbalance") &&
        allOptions.length > 0;
      const code = inferCountryCode(name);

      if (isGroup) {
        if (info.hidden || /^Probe-/i.test(name)) continue;
        const selected = typeof info.now === "string" ? info.now : "";
        nextProxyGroupsRaw.push({
          id: name,
          name,
          icon: t === "selector" ? "globe" : "zap",
          selected,
          options: allOptions,
          mode:
            t === "urltest"
              ? "url-test"
              : t === "fallback"
                ? "fallback"
                : t === "loadbalance"
                  ? "load-balance"
                  : "select",
        });

        const best = selected || allOptions[0];
        const bestRaw = getRawLastDelay(best);
        const delay = typeof bestRaw === "number" && bestRaw > 0 ? bestRaw : undefined;
        const aliveCount = allOptions.filter((opt) => {
          const raw = getRawLastDelay(opt);
          return raw === undefined || raw > 0;
        }).length;
        nextRegionPoolsRaw.push({
          id: name,
          name,
          code,
          mode:
            t === "urltest"
              ? "url-test"
              : t === "fallback"
                ? "fallback"
                : t === "loadbalance"
                  ? "load-balance"
                  : "select",
          availableCount: aliveCount,
          totalCount: allOptions.length,
          bestNode: best,
          latencyMs: delay,
          status: bestRaw === 0 || aliveCount === 0 ? "degraded" : delay == null ? "unknown" : "healthy",
        });
      } else if (t !== "direct" && t !== "reject" && t !== "rejectdrop" && t !== "pass" && t !== "compatible") {
        const delay = getLastDelay(name);
        const hasHistory = Array.isArray(info.history) && info.history.length > 0;
        const lastRaw = hasHistory ? info.history![info.history!.length - 1]?.delay : undefined;
        const tripped = hasHistory && lastRaw === 0;
        const provider = typeof info.type === "string" && info.type ? info.type : "Proxy";
        nextUsNodesRaw.push({
          id: name,
          name,
          provider,
          region: code,
          countryCode: code,
          asn: provider,
          latencyMs: delay,
          lossPct: tripped ? 100 : undefined,
          status: tripped ? "tripped" : delay == null ? "unknown" : "healthy",
          role: provider,
          probeMode: "generate_204",
          uptimePct: tripped ? 0 : undefined,
          trafficGb: 0,
          connections: 0,
        });
      }
    }
  }

  // Real live flows from Mihomo /connections (mapped to real client names + real byte-delta Mbps)
  const clientByIP = new Map(nextClients.map((c) => [c.ip, c]));
  const prevFlowById = new Map(base.flows.map((flow) => [flow.id, flow]));
  const prevBytesById = flowBytesByList.get(base.flows);
  const nextBytesById = new Map<string, number>();
  const prevFlowsAt = flowListSampledAt.get(base.flows) ?? base.sampledAt;
  const flowElapsedSec =
    !resetFromMock && prevFlowsAt > 0 && sampledAt > prevFlowsAt ? (sampledAt - prevFlowsAt) / 1000 : 0;
  const sameFlowsSample = !resetFromMock && prevFlowsAt > 0 && sampledAt === prevFlowsAt;

  const rawFlows = Array.isArray(mihomoRaw?.flows) ? mihomoRaw.flows : [];
  const nextFlowsRaw: LiveFlow[] = [];
  for (const f of rawFlows) {
    if (!f || typeof f !== "object" || typeof f.id !== "string" || !f.id) continue;
    const sourceIp = typeof f.sourceIp === "string" ? f.sourceIp : "";
    const cli = sourceIp ? clientByIP.get(sourceIp) : undefined;
    const fExtra = f as { dest?: unknown; chain?: unknown };
    const host = typeof f.host === "string" ? f.host : typeof fExtra.dest === "string" ? fExtra.dest : "";
    const egress =
      typeof f.egress === "string" ? f.egress : typeof fExtra.chain === "string" ? fExtra.chain : "";
    const rule = typeof f.rule === "string" ? f.rule : "";
    const rulePayload = typeof f.rulePayload === "string" ? f.rulePayload : "";
    const portNum = finiteNum(f.port);
    const dlMb = finiteNum(f.downloadMb);
    const ulMb = finiteNum(f.uploadMb);
    const hasValidBytes = dlMb !== undefined && dlMb >= 0 && ulMb !== undefined && ulMb >= 0;
    const totalMbRaw = hasValidBytes ? dlMb + ulMb : undefined;
    const totalMb = totalMbRaw !== undefined ? Number(totalMbRaw.toFixed(2)) : 0;
    const currBytes = totalMbRaw !== undefined ? totalMbRaw * BYTES_PER_MIB : undefined;

    const prevFlow = prevFlowById.get(f.id);
    const prevBytes = prevBytesById?.get(f.id);
    let rateMbps = 0;
    if (currBytes !== undefined) {
      nextBytesById.set(f.id, currBytes);
      if (prevFlow) {
        if (sameFlowsSample) {
          rateMbps = prevFlow.rateMbps;
        } else if (flowElapsedSec > 0 && prevBytes !== undefined && currBytes >= prevBytes) {
          rateMbps = Number((((currBytes - prevBytes) * 8) / (flowElapsedSec * 1_000_000)).toFixed(2));
        }
      }
    }

    const nextFlow: LiveFlow = {
      id: f.id,
      source: f.source === "gateway" || f.source === "mihomo" ? f.source : undefined,
      controllable: canCloseFlow(f),
      time: typeof f.time === "string" ? f.time : "",
      clientId: cli?.id || sourceIp,
      clientName: cli ? cli.alias || cli.name : sourceIp,
      clientIp: sourceIp,
      destination: host,
      port: portNum !== undefined ? portNum : 0,
      protocol: typeof f.network === "string" && f.network.toUpperCase() === "UDP" ? "QUIC/UDP" : "TCP/TLS",
      appId: "globe",
      ruleMatched: rulePayload ? `${rule}(${rulePayload})` : rule,
      action: egress === "REJECT" ? "block" : f.isProxy ? "proxy" : "allow",
      egress,
      rateMbps,
      totalMb,
    };
    nextFlowsRaw.push(nextFlow);
  }

  // Real live domain stats from Mihomo /connections
  const rawDomainStats = Array.isArray(mihomoRaw?.domainStats) ? mihomoRaw.domainStats : [];
  const nextDomainStatsRaw: DomainStat[] = [];
  for (let idx = 0; idx < rawDomainStats.length; idx++) {
    const ds = rawDomainStats[idx];
    if (!ds || typeof ds !== "object" || typeof ds.domain !== "string" || !ds.domain) continue;
    const downGb = finiteNum(ds.downGb);
    const upGb = finiteNum(ds.upGb);
    const connections = finiteNum(ds.connections);
    nextDomainStatsRaw.push({
      id: `dom-${idx}-${ds.domain}`,
      domain: ds.domain,
      appId: "globe",
      country: "—",
      countryCode: "—",
      asn: "—",
      rule: typeof ds.rule === "string" ? ds.rule : "",
      egress: typeof ds.egress === "string" ? ds.egress : "",
      isProxy: Boolean(ds.isProxy),
      downGb: downGb !== undefined ? downGb : 0,
      upGb: upGb !== undefined ? upGb : 0,
      connections: connections !== undefined ? connections : 0,
      durationMin: 0,
      lastSeen: formatClock(sampledAt),
    });
  }

  // Real rule providers from Mihomo /providers/rules
  const rawRuleProviders = Array.isArray(mihomoRaw?.ruleProviders) ? mihomoRaw.ruleProviders : [];
  const nextRuleProvidersRaw: RuleProvider[] = [];
  for (const rp of rawRuleProviders) {
    if (!rp || typeof rp !== "object" || typeof rp.name !== "string" || !rp.name) continue;
    const ruleCount = finiteNum(rp.ruleCount);
    nextRuleProvidersRaw.push({
      id: rp.name,
      name: rp.name,
      behavior: rp.behavior === "ipcidr" || rp.behavior === "classical" ? rp.behavior : "domain",
      target: isFnos ? "Mihomo" : "Nikki",
      ruleCount: ruleCount !== undefined ? ruleCount : 0,
      hits: 0,
      trafficGb: 0,
      updatedAt: (typeof rp.updatedAt === "string" && rp.updatedAt) || "--",
      enabled: true,
    });
  }

  const selections =
    mihomoRaw?.selections && typeof mihomoRaw.selections === "object" && !Array.isArray(mihomoRaw.selections)
      ? new Map(
          Object.entries(mihomoRaw.selections).filter(
            (entry): entry is [string, string] => typeof entry[1] === "string"
          )
        )
      : new Map(
          Object.entries(proxiesMap ?? {})
            .filter(([, p]) => p && typeof p === "object" && typeof p.now === "string" && p.now)
            .map(([k, p]) => [k, p.now!])
        );
  const nextMihomoRaw = mihomoRaw?.online
    ? {
        online: true,
        version: typeof mihomoRaw.version === "string" ? mihomoRaw.version : "",
        path: mainPath(mMode, selections),
        rates: mergeRates(base.mihomo.rates, mihomoRaw.rates),
        proxyRates: mergeRates(base.mihomo.proxyRates, mihomoRaw.proxyRates),
        proxyRatePending: mihomoRaw.proxyRatePending,
        memorySource: typeof mihomoRaw.memorySource === "string" ? mihomoRaw.memorySource : undefined,
        mode: mMode,
        tunStack: isFnos ? "Mihomo (Docker)" : "Nikki / tproxy",
        memoryMb: finiteNum(mihomoRaw.memoryMb),
        activeConnections: finiteNum(mihomoRaw.connections),
        proxyTrafficGb: finiteNum(mihomoRaw.proxyTrafficGb),
        directTrafficGb: finiteNum(mihomoRaw.directTrafficGb),
        proxyRateMbps: finiteNum(mihomoRaw.proxyRateMbps),
        directRateMbps: finiteNum(mihomoRaw.directRateMbps),
      }
    : {
        online: false,
        version: isFnos ? tr("未连接 (Mihomo)") : tr("未启动 (Nikki 已停止)"),
        path: base.mihomo.path.length === 0 ? base.mihomo.path : [],
        proxyRates: base.mihomo.proxyRates.length === 0 ? base.mihomo.proxyRates : [],
        rates: mergeRates(base.mihomo.rates, mihomoRaw?.rates),
        mode: "direct" as MihomoMode,
        tunStack: isFnos ? tr("直连") : tr("底座直连"),
        memoryMb: undefined,
        activeConnections: finiteNum(mihomoRaw?.connections),
        proxyTrafficGb: undefined,
        directTrafficGb: finiteNum(mihomoRaw?.directTrafficGb),
        proxyRateMbps: undefined,
        directRateMbps: finiteNum(mihomoRaw?.directRateMbps),
      };
  const nextMihomo = reuseObjectIfEqual(base.mihomo, nextMihomoRaw, 3);

  const cleanTailscaleVersion =
    typeof tailscaleRaw?.version === "string" && tailscaleRaw.version
      ? `v${tailscaleRaw.version.replace(/^v/i, "").split("-")[0]}`
      : "";
  const tailscaleExt = tailscaleRaw as
    | (NonNullable<typeof tailscaleRaw> & { ipv6?: string; magicDnsSuffix?: string })
    | undefined;
  const rawTailscalePeers = Array.isArray(tailscaleRaw?.peers)
    ? tailscaleRaw.peers
        .filter((p) => p && typeof p === "object" && typeof p.hostName === "string" && p.hostName.trim().length > 0)
        .map((p) => ({
          hostName: p.hostName.trim(),
          ...(cleanStr(p.os) ? { os: cleanStr(p.os) } : {}),
          ...(cleanStr(p.ip) ? { ip: cleanStr(p.ip) } : {}),
          online: Boolean(p.online),
          ...(typeof p.active === "boolean" ? { active: p.active } : {}),
          direct: Boolean(p.direct),
          ...(cleanStr(p.relay) ? { relay: cleanStr(p.relay) } : {}),
          ...(cleanStr(p.homeRelay) ? { homeRelay: cleanStr(p.homeRelay) } : {}),
          ...(cleanStr(p.curAddr) ? { curAddr: cleanStr(p.curAddr) } : {}),
          ...(p.linkType === "lan-direct" ||
          p.linkType === "wan-direct" ||
          p.linkType === "derp" ||
          p.linkType === "offline"
            ? { linkType: p.linkType }
            : {}),
          ...(typeof p.isDerpNode === "boolean" ? { isDerpNode: p.isDerpNode } : {}),
          ...(finiteNum(p.rxBytes) !== undefined ? { rxBytes: finiteNum(p.rxBytes) } : {}),
          ...(finiteNum(p.txBytes) !== undefined ? { txBytes: finiteNum(p.txBytes) } : {}),
          ...(cleanStr(p.lastSeen) ? { lastSeen: cleanStr(p.lastSeen) } : {}),
        }))
    : undefined;
  const nextTailscale = reuseObjectIfEqual(
    base.tailscale,
    {
      online: Boolean(tailscaleRaw?.online),
      version: cleanTailscaleVersion,
      subnet: typeof tailscaleRaw?.subnet === "string" ? tailscaleRaw.subnet : "",
      ...(cleanStr(tailscaleRaw?.ip) ? { ip: cleanStr(tailscaleRaw?.ip) } : {}),
      ...(cleanStr(tailscaleExt?.ipv6) ? { ipv6: cleanStr(tailscaleExt?.ipv6) } : {}),
      ...(cleanStr(tailscaleExt?.magicDnsSuffix) ? { magicDnsSuffix: cleanStr(tailscaleExt?.magicDnsSuffix) } : {}),
      ...(cleanStr(tailscaleRaw?.selfHostName) ? { selfHostName: cleanStr(tailscaleRaw?.selfHostName) } : {}),
      ...(cleanStr(tailscaleRaw?.selfRelay) ? { selfRelay: cleanStr(tailscaleRaw?.selfRelay) } : {}),
      peersOnline: finiteNum(tailscaleRaw?.peersOnline),
      directPeers: finiteNum(tailscaleRaw?.directPeers),
      relayPeers: finiteNum(tailscaleRaw?.relayPeers),
      ...(rawTailscalePeers && rawTailscalePeers.length > 0 ? { peers: rawTailscalePeers } : {}),
      rxMbps: finiteNum(tailscaleRaw?.rxMbps),
      txMbps: finiteNum(tailscaleRaw?.txMbps),
    },
    3,
  );

  const rawSpecialNodes = Array.isArray(live?.specialNodes)
    ? live.specialNodes
        .filter((n) => n && typeof n === "object" && typeof n.id === "string" && n.id.trim().length > 0 && typeof n.ip === "string" && n.ip.trim().length > 0)
        .map((n) => ({
          id: n.id.trim(),
          name: cleanStr(n.name) || n.id.trim(),
          role: (n.role === "game-accelerator" || n.role === "bridge" || n.role === "nas" ? n.role : "bridge") as "game-accelerator" | "bridge" | "nas",
          ...(cleanStr(n.label) ? { label: cleanStr(n.label) } : {}),
          ip: n.ip.trim(),
          ...(cleanStr(n.mac) ? { mac: cleanStr(n.mac).toUpperCase() } : {}),
          online: Boolean(n.online),
          ...(finiteNum(n.latencyMs) !== undefined ? { latencyMs: finiteNum(n.latencyMs) } : {}),
        }))
    : [];
  const nextSpecialNodes = reuseArrayIfEqual(base.specialNodes ?? [], rawSpecialNodes, (n) => n.id);

  const rawServices = Array.isArray(live?.services) ? live.services : [];
  const nextPluginsRaw: SystemPlugin[] = [];
  for (const s of rawServices) {
    if (!s || typeof s !== "object" || typeof s.id !== "string" || !s.id || typeof s.name !== "string") continue;
    nextPluginsRaw.push({
      id: s.id,
      name: trServer(s.name),
      pkg: s.id,
      version: isFnos ? "fnOS" : "OpenWrt",
      category: s.id === "nikki" ? "Proxy" : s.id === "tailscale" ? "VPN" : s.id === "dockerd" ? "Storage" : "Routing",
      summary: s.running ? tr("宿主机实时运行中") : s.enabled ? tr("已开机自启，当前停止") : tr("已关闭"),
      enabled: Boolean(s.enabled),
      status: s.running ? "running" : "stopped",
    });
  }
  const nextPlugins = reuseArrayIfEqual(base.plugins, nextPluginsRaw, (p) => p.id);

  const prevHistory = base.throughputHistory;
  const sameSample = !resetFromMock && sampledAt === base.sampledAt;
  let nextHistory = prevHistory;
  if (downMbps !== undefined && upMbps !== undefined) {
    const entry = {
      time: formatClock(sampledAt),
      downMbps,
      upMbps,
      latencyMs: latMs,
      proxyMbps: nextMihomo.proxyRateMbps,
      directMbps: nextMihomo.directRateMbps,
    };
    const lastEntry = prevHistory.length > 0 ? prevHistory[prevHistory.length - 1] : undefined;
    if (sameSample && lastEntry && reuseObjectIfEqual(lastEntry, entry, 1) === lastEntry) {
      nextHistory = prevHistory;
    } else {
      nextHistory = [...prevHistory, entry].slice(-60);
    }
  }

  const rawHours = Array.isArray(live?.wanHours)
    ? live.wanHours.filter(
        (h) =>
          h &&
          typeof h === "object" &&
          typeof h.hour === "number" &&
          Number.isFinite(h.hour) &&
          typeof h.samples === "number" &&
          Number.isFinite(h.samples) &&
          typeof h.online === "number" &&
          Number.isFinite(h.online)
      )
    : [];
  const total = rawHours.reduce((sum, h) => sum + h.samples, 0);
  const online = rawHours.reduce((sum, h) => sum + h.online, 0);
  const nextIspTimeline = reuseArrayIfEqual(
    base.ispTimeline,
    observedHours(sampledAt, rawHours),
    (slot) => slot.hourLabel,
  );

  const sqmRaw = live?.sqm && typeof live.sqm === "object" && !Array.isArray(live.sqm) ? live.sqm : undefined;
  const sqmDownKbps = finiteNum(sqmRaw?.downKbps);
  const sqmUpKbps = finiteNum(sqmRaw?.upKbps);
  const nextSqm = reuseObjectIfEqual(
    base.sqm,
    {
      ...base.sqm,
      enabled: Boolean(sqmRaw?.enabled),
      downLimitMbps: sqmDownKbps !== undefined ? Math.round(sqmDownKbps / 1000) : base.sqm.downLimitMbps,
      upLimitMbps: sqmUpKbps ? Math.round(sqmUpKbps / 1000) : base.sqm.upLimitMbps,
    },
    2,
  );

  const preserveCompactMihomo = live?.compact === true && !!mihomoRaw?.online;
  const hasLiveFlows = Array.isArray(mihomoRaw?.flows);
  const keepPrevFlows = preserveCompactMihomo && !hasLiveFlows;
  const flowsFreshness: "live" | "stale" = keepPrevFlows ? "stale" : "live";

  const finalFlows = keepPrevFlows
    ? base.flows
    : reuseArrayIfEqual(base.flows, nextFlowsRaw, (f) => f.id);
  if (!keepPrevFlows) {
    flowListSampledAt.set(finalFlows, sampledAt);
    flowBytesByList.set(finalFlows, nextBytesById);
  }

  const nextWanRates = reuseArrayIfEqual(
    base.wanRates,
    mergeRates(base.wanRates, live?.wanRates),
    (r) => r.at,
  );
  const rawTraffic24h =
    live?.traffic24h &&
    typeof live.traffic24h === "object" &&
    Number.isFinite(live.traffic24h.total) &&
    Number.isFinite(live.traffic24h.proxy)
      ? live.traffic24h
      : undefined;
  const rawActiveApps = sanitizeActiveApps(live?.activeApps);
  const nextTraffic24h = reuseObjectIfEqual(base.traffic24h, rawTraffic24h, 2);
  const nextActiveApps = reuseObjectIfEqual(base.activeApps, rawActiveApps, 3);

  return {
    ...base,
    freshness: "live",
    flowsFreshness,
    platformMode,
    capabilities: nextCapabilities,
    gatewayRouter: nextGatewayRouter,
    activeApps: nextActiveApps,
    tick: base.tick + 1,
    sampledAt,
    wanRates: nextWanRates,
    traffic24h: nextTraffic24h,
    wanOnline,
    wanUptime: total ? (online / total) * 100 : null,
    router: nextRouter,
    apNodes: nextApNodes,
    ...(nextSpecialNodes.length > 0 ? { specialNodes: nextSpecialNodes } : { specialNodes: undefined }),
    ports: nextPorts,
    clients: nextClients,
    storage: nextStorage,
    docker: nextDocker,
    mihomo: nextMihomo,
    proxyGroups: preserveCompactMihomo
      ? base.proxyGroups
      : reuseArrayIfEqual(base.proxyGroups, nextProxyGroupsRaw, (g) => g.id),
    usNodes: preserveCompactMihomo
      ? base.usNodes
      : reuseArrayIfEqual(base.usNodes, nextUsNodesRaw, (n) => n.id),
    regionPools: preserveCompactMihomo
      ? base.regionPools
      : reuseArrayIfEqual(base.regionPools, nextRegionPoolsRaw, (p) => p.id),
    flows: finalFlows,
    domainStats: preserveCompactMihomo
      ? base.domainStats
      : reuseArrayIfEqual(base.domainStats, nextDomainStatsRaw, (d) => d.id),
    ruleProviders: preserveCompactMihomo
      ? base.ruleProviders
      : reuseArrayIfEqual(base.ruleProviders, nextRuleProvidersRaw, (r) => r.id),
    tailscale: nextTailscale,
    plugins: nextPlugins,
    sqm: nextSqm,
    ispTimeline: nextIspTimeline,
    throughputHistory: nextHistory,
  };
}
