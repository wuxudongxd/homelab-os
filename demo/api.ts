import * as analytics from "./analytics.ts";
import { toast } from "./badge.ts";
import * as floorplan from "./floorplan.ts";
import * as history from "./history.ts";
import { APS, OPERATOR, byMac, devices, online, setMode, state, type Policy } from "./home.ts";
import { LANES, closeFlows, leafOf, measure, proxies, regionName, select } from "./proxy.ts";
import { addSpeedRun, clearSpeedRuns, lastSpeedRun, speedRuns } from "./speed.ts";
import { containers, fan, fanState, radioRows, telemetry } from "./telemetry.ts";
import * as tools from "./tools.ts";
import { DAY, T0, clock, dateOf, noise, rnd, round, sec, seedOf, stamp, t, wait } from "./util.ts";

interface Call { q: URLSearchParams; body: Record<string, any>; signal?: AbortSignal | null }
type Handler = (call: Call) => unknown;

const reply = (body: unknown, status = 200): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
/** Says no instead of pretending that something on a router changed. */
export function refuse(): Response {
  const error = t("演示站不支持这个操作", "Not available in the demo");
  toast(error);
  return reply({ ok: false, error }, 403);
}

// ---- device controls ----

function controlStatus(): Record<string, unknown> {
  const now = Date.now();
  for (const [mac, p] of state.paused) if (p.until <= now) state.paused.delete(mac);
  const visitor = devices.find((d) => d.ip === "10.0.0.30")!;
  return {
    available: true, armed: true, roles: state.roles, operator: { ip: OPERATOR.ip, mac: OPERATOR.mac },
    devices: [...state.paused].map(([mac, p]) => ({
      mac, name: byMac(mac)!.name, ip: byMac(mac)!.ip, mode: "pause", since: sec(p.since), ...(Number.isFinite(p.until) ? { remainingSec: sec(p.until - now) } : {}),
      ...((state.lifted.get(mac) ?? 0) > now ? { emergencySec: sec(state.lifted.get(mac)! - now) } : {}),
    })),
    newDevices: state.trusted || !online(visitor, now) ? [] : [{ mac: visitor.mac, ip: visitor.ip, name: visitor.name, ssid: "HomeLab (5G)", randomMac: true, firstSeen: sec(now) - 120 }],
  };
}
function pauseDevice({ body }: Call): unknown {
  const d = byMac(body.mac);
  if (!d) return refuse();
  if (body.action === "release") {
    state.paused.delete(d.mac);
    state.lifted.delete(d.mac);
    history.record(t(`恢复 ${d.name} 上网`, `${d.name} may use the internet again`), { target: d.mac });
  } else {
    const minutes = body.duration === "15m" ? 15 : body.duration === "1h" ? 60 : Infinity;
    state.paused.set(d.mac, { since: Date.now(), until: Date.now() + minutes * 60e3 });
    history.record(t(`暂停 ${d.name} 上网`, `${d.name} paused`), { target: d.mac });
  }
  return { status: controlStatus() };
}
function policies(): Record<string, unknown> {
  return {
    antiRandomMac: false, armed: true, checkedAt: sec(Date.now()), devices: state.policies, error: "", operatorMac: OPERATOR.mac, policyVersion: 1,
    runtime: Object.fromEntries(state.policies.map((p) => [p.mac, { state: p.enabled ? "ready" : "off", downMbps: p.downMbps, upMbps: p.upMbps, usedBytes: Math.round((1.2 + 5 * rnd(seedOf(p.mac))) * 1e9) }])),
  };
}
function savePolicy({ body }: Call): unknown {
  if (body.action === "prepare") return { ticket: "demo" };
  const mac = String(body.device?.mac ?? body.mac ?? "").toUpperCase(), d = byMac(mac);
  if (!d) return refuse();
  state.policySince.set(mac, Date.now());
  const i = state.policies.findIndex((p) => p.mac === mac);
  if (!body.device) {
    if (i >= 0) state.policies.splice(i, 1);
    return { ok: true, kernelApplied: true };
  }
  const next = { ...body.device, mac, name: d.name, ip: d.ip, policyVersion: (state.policies[i]?.policyVersion ?? 0) + 1, updatedAt: Date.now() } as Policy;
  if (i >= 0) state.policies[i] = next;
  else state.policies.unshift(next);
  history.record(t(`修改 ${d.name} 的管控`, `Limits for ${d.name} changed`), { target: mac });
  return { ok: true, device: next, kernelApplied: true };
}

// ---- proxy autopilot ----

const pilot = { mode: "active", locked: new Set<string>(), probed: Date.now() - 40e3 };
function autopilot(): Record<string, unknown> {
  const at = sec(pilot.probed);
  const host = (place: "jp" | "sg" | "us", tier: string): Record<string, unknown> => {
    const group = regionName(place);
    const members = proxies[group].all!.slice(0, 2);
    const delay = (name: string): number => proxies[name].history.at(-1)?.delay ?? 0;
    return {
      id: place, groupName: group, label: group, tier, status: "healthy", activeProtocol: members[0] === leafOf(group) ? "a" : "b", activeNode: leafOf(group), reachable: true, coreEligible: true, bulkEligible: true, monthlyBytes: Math.round(9e7 * (1 + rnd(seedOf(place)))),
      protocols: Object.fromEntries(members.map((nodeName, i) => ["ab"[i], {
        id: "ab"[i], label: ["Reality", "AnyTLS"][i], nodeName, port: 443, status: "healthy", probeGroupOk: true, hasLiveness: true, reachable: true, hardDownConfirmed: false, livenessMs: delay(nodeName), livenessAt: at,
        warmValid: true, warmTarget: "Cloudflare", warmTtfbMs: delay(nodeName) + 30, warmBodyMbps: Math.round(180 + 200 * rnd(seedOf(nodeName))), warmTotalMs: 640, warmAt: at, coreEligible: true, bulkEligible: true, coreFailStreak: 0, corePassStreak: 12, bulkFailStreak: 0, bulkPassStreak: 12,
      }])),
    };
  };
  const events = [[3.2, LANES.VIDEO], [21, LANES.DEV]] as const;
  return {
    ok: true, mode: pilot.mode, frozen: false, monthKey: dateOf(T0).slice(0, 7), totalMonthlyMb: 420, totalCapMb: 4000, perHostCapMb: 1500, budgetExhausted: false, busyWindow: false, probing: false, lastLivenessAt: at, lastWarmAt: at,
    hosts: [host("jp", "core"), host("sg", "bulk"), host("us", "core")],
    lanes: Object.entries(LANES).map(([id, group]) => ({ id: id.toLowerCase(), groupName: group, label: group.replace(/^\S+\s/, ""), liveNow: proxies[group].now, recommended: proxies[group].now, wouldSwitch: false, locked: pilot.locked.has(id.toLowerCase()), externalOverride: false })),
    events: events.map(([hours, target]) => ({ ts: sec(T0 - hours * 3600e3), time: stamp(T0 - hours * 3600e3), kind: "lane_switch", target, from: t("新加坡 03", "Singapore 03"), to: t("东京 01", "Tokyo 01"), reason: t("节点连续超时", "Node timed out repeatedly"), applied: true, closedConns: 6 })),
  };
}

// ---- speed test inside the home ----

const MB = new Uint8Array(1024 * 1024);
function lanDownload(signal?: AbortSignal | null): Response {
  let timer = 0;
  // Counts the same megabyte again and again. Nothing leaves the browser.
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      const began = performance.now();
      let sent = 0;
      timer = window.setInterval(() => {
        const due = ((performance.now() - began) / 1000) * 142 * (0.94 + 0.1 * noise(400, performance.now() / 300));
        while (sent < due) { controller.enqueue(MB); sent++; }
      }, 20);
      signal?.addEventListener("abort", () => {
        clearInterval(timer);
        controller.error(new DOMException("Aborted", "AbortError"));
      }, { once: true });
    },
    cancel() { clearInterval(timer); },
  });
  return new Response(body, { headers: { "content-type": "application/octet-stream" } });
}

// ---- diagnosis ----

function diagnose({ q }: Call): unknown {
  const d = byMac(q.get("mac")) ?? devices.find((x) => x.ip === q.get("ip"));
  const paused = !!d && state.paused.has(d.mac);
  const step = (id: string, title: string, summary: string, status = "ok"): Record<string, unknown> => ({ id, title, status, summary });
  return {
    level: paused ? "bad" : "ok",
    conclusion: paused ? t("这台设备被暂停上网", "This device is paused") : t("各项检查正常", "All checks passed"),
    steps: [
      step("link", t("连接", "Connection"), d ? t(`${d.name} 在线`, `${d.name} is online`) : t("目标可达", "Target reachable")),
      step("policy", t("管控", "Controls"), paused ? t("已暂停上网", "Paused") : t("没有限制", "No restrictions"), paused ? "bad" : "ok"),
      step("dns", "DNS", t("解析正常，3 ms", "Resolved in 3 ms")),
      step("wan", t("外网", "Internet"), t("线路在线，4 ms", "Online, 4 ms")),
    ],
  };
}

const sleepThen = async (ms: number, value: unknown): Promise<unknown> => { await wait(ms); return value; };
const cpufreq = { available: true, governor: "schedutil", governors: ["powersave", "schedutil", "performance"], minMhz: 800, maxMhz: 3600 };
const frequency = (): Record<string, unknown> => ({ ...cpufreq, curMhz: cpufreq.governor === "performance" ? 3400 : cpufreq.governor === "powersave" ? 800 : Math.round(900 + 1500 * noise(410, Date.now() / 3000)) });
const ota = { currentVersion: "OpenWrt 25.12.7", status: "idle" };
let pingCount = 0;

const GET: Record<string, Handler> = {
  "auth/status": () => ({ ok: true, authEnabled: true, authenticated: true, label: OPERATOR.name, method: "whitelist" }),
  telemetry: ({ q }) => telemetry(q),
  "analytics/traffic": ({ q }) => analytics.traffic(q),
  "clients/throughput": ({ q }) => analytics.throughput(q),
  "clients/audit": ({ q }) => history.clientAudit(q),
  "ports/history": analytics.portsHistory,
  timeline: ({ q }) => history.timeline(q),
  audit: ({ q }) => history.auditPage(q),
  health: () => ({ ok: true, host: "HomeLab Demo", mode: "live" }),
  recovery: () => ({ guardianAlive: true, pending: false }),
  radios: () => {
    const rows = radioRows(Date.now());
    return { ok: true, source: "Wi-Fi 7 AP / iwinfo", updatedAt: `${clock(Date.now())}:00`, radios: rows, history: tools.radioHistory({ n5: Number(rows[0].clientsCount), n24: Number(rows[1].clientsCount) + Number(rows[2].clientsCount) }) };
  },
  "observe/health": ({ q }) => analytics.health(q.get("window")),
  "observe/overview": () => ({
    ok: true, cake: { mode: "both" }, controls: { active: state.paused.size }, month: { since: sec(Date.now()) - 20 * 86400, complete: true, down: 7.25e12, up: 9.9e11, proxy: 3.63e12 }, pingIntervalSec: 30, pings: tools.pings(),
    wifi: [{ band: "5 GHz", channel: APS[0].ch5, widthMhz: 160 }, { band: "2.4 GHz", channel: APS[0].ch24, widthMhz: 20 }],
  }),
  "observe/topology/events": ({ q }) => {
    const hours = Number(q.get("hours")) || 24;
    return { ok: true, hours, truncated: false, events: history.clientEvents(Date.now() - (hours / 24) * DAY, Date.now()) };
  },
  "observe/dns/queries": ({ q }) => tools.dnsQueries(q),
  "control/status": controlStatus,
  "control/upnp": () => tools.upnp,
  "control/diagnose": (call) => sleepThen(700, diagnose(call)),
  "policy/device-control": policies,
  "policy/zones": () => tools.zones,
  "floorplan/config": floorplan.config,
  "floorplan/pins": floorplan.pinState,
  "floorplan/presence": floorplan.presence,
  "floorplan/spatial": () => ({ ok: true, source: "demo", updatedAt: sec(Date.now()), devices: [], batteries: [] }),
  alerts: () => ({ ok: true, updatedAt: sec(Date.now()), items: [] }),
  "gateway/security": () => ({
    ok: true,
    updatedAt: sec(Date.now()),
    certs: [
      {
        domain: "*.example.home.arpa",
        issuer: "Example ACME CA",
        notBefore: sec(Date.now()) - 35 * DAY / 1000,
        notAfter: sec(Date.now()) + 55 * DAY / 1000,
        daysLeft: 55,
        status: "ok",
        orphaned: false,
      },
    ],
    authelia: {
      configured: true,
      containerName: "authelia",
      running: true,
      health: "healthy",
      loginSuccess24h: 6,
      loginFailed24h: 0,
      blocked24h: 0,
      unauthRedirects24h: 14,
      lastLoginAt: sec(Date.now()) - 1800,
      source: "sqlite+logs",
      updatedAt: sec(Date.now()),
    },
    dns: {
      configured: true,
      containerName: "coredns",
      running: true,
      health: "healthy",
      domain: "example.home.arpa",
      targetIp: "192.0.2.10",
    },
    tailscale: {
      online: true,
      ip: "100.64.0.10",
      version: "1.82.0",
      selfHostName: "demo-gateway",
      selfRelay: "hkg",
      directPeers: 1,
      relayPeers: 1,
      peers: [
        {
          hostName: "workstation-mac",
          os: "macOS",
          ip: "100.64.0.21",
          online: true,
          active: true,
          direct: true,
          curAddr: "192.0.2.42:41641",
          linkType: "lan-direct",
          rxBytes: 185_000_000,
          txBytes: 42_000_000,
        },
        {
          hostName: "mobile-phone",
          os: "iOS",
          ip: "100.64.0.22",
          online: true,
          active: false,
          direct: false,
          relay: "hkg",
          linkType: "derp",
          rxBytes: 24_000_000,
          txBytes: 8_500_000,
        },
      ],
    },
  }),
  "network/access": () => {
    const nowSec = sec(Date.now());
    return {
      ok: true,
      updatedAt: nowSec,
      visitor: {
        via: "lan",
        clientIp: "192.0.2.42",
        targetHost: "console.example.home.arpa",
        user: "demo",
      },
      architecture: {
        subnetRouting: false,
        publicExposedPorts: 0,
        tailnetLock: true,
        tailnetLockSigned: true,
        tailnetLockTrustedKeys: 2,
        wanIsPrivate: true,
        routerPortForwards: 2,
        gatewayModeLabel: t("仅网关接入", "Gateway-only access"),
        publicDnsProvider: "Cloudflare",
        publicDnsDomain: "*.example.home.arpa",
        publicDnsTarget: "100.64.0.10",
        relayContainer: "proxy-relay",
        relayRunning: true,
        inboundRelayContainer: "inbound-relay",
        inboundRelayRunning: true,
        inboundRelayProto: "vless",
        mihomoScope: "nas-egress",
        mihomoProxy24hGb: 18.4,
        mihomoDirect24hGb: 42.6,
      },
      tailscale: {
        online: true,
        ip: "100.64.0.10",
        ipv6: "fd7a:115c:a1e0::10",
        version: "1.82.0",
        selfHostName: "demo-gateway",
        selfRelay: "custom-901",
        magicDnsSuffix: "demo.ts.net",
        directPeers: 1,
        relayPeers: 1,
        peers: [
          {
            hostName: "workstation-mac",
            os: "macOS",
            ip: "100.64.0.21",
            online: true,
            active: true,
            direct: true,
            homeRelay: "custom-901",
            curAddr: "192.0.2.42:41641",
            linkType: "lan-direct",
            rxBytes: 185_000_000,
            txBytes: 42_000_000,
          },
          {
            hostName: "mobile-phone",
            os: "iOS",
            ip: "100.64.0.22",
            online: true,
            active: false,
            direct: false,
            relay: "custom-901",
            homeRelay: "custom-901",
            linkType: "derp",
            rxBytes: 24_000_000,
            txBytes: 8_500_000,
          },
          {
            hostName: "edge-relay-01",
            os: "linux",
            ip: "100.64.0.99",
            online: true,
            active: false,
            direct: true,
            homeRelay: "hkg",
            curAddr: "198.51.100.20:41641",
            linkType: "wan-direct",
            isDerpNode: true,
            rxBytes: 640_000,
            txBytes: 510_000,
          },
        ],
        serves: [
          {
            proto: "tcp",
            listenPort: 2222,
            target: "127.0.0.1:22",
            tailnetOnly: true,
            label: t("远程 SSH", "Remote SSH"),
          },
        ],
      },
      netcheck: {
        available: true,
        udp: true,
        ipv4: true,
        ipv6: false,
        mappingVariesByDestIp: false,
        natType: "cone",
        preferredDerp: 901,
        preferredDerpName: t("私有 DERP", "Private DERP"),
        preferredLatencyMs: 28,
        publicEndpointMasked: "198.51.*.*:41641",
        publicEndpoint: "198.51.100.88:41641",
        regions: [
          { id: 901, name: t("私有 DERP", "Private DERP"), latencyMs: 28, preferred: true, custom: true },
          { id: 20, name: t("香港", "Hong Kong"), latencyMs: 52 },
          { id: 26, name: t("东京", "Tokyo"), latencyMs: 79 },
          { id: 13, name: t("新加坡", "Singapore"), latencyMs: 112 },
        ],
        updatedAt: nowSec,
      },
      caddy: {
        configured: true,
        running: true,
        totalRoutes: 5,
        routes: [
          { host: "console.example.home.arpa", label: "HomeLab Console", upstream: "127.0.0.1:8088", auth: "sso" },
          { host: "auth.example.home.arpa", label: "Authelia SSO", upstream: "127.0.0.1:9091", auth: "sso-portal" },
          { host: "home.example.home.arpa", label: "Home Assistant", upstream: "127.0.0.1:8123", auth: "app-auth" },
          { host: "media.example.home.arpa", label: "Media Hub", upstream: "127.0.0.1:8096", auth: "mixed" },
          { host: "files.example.home.arpa", label: "Files", upstream: "127.0.0.1:8090", auth: "tailnet" },
        ],
      },
      certs: [
        {
          domain: "*.example.home.arpa",
          issuer: "Example ACME CA",
          notBefore: nowSec - 35 * 86400,
          notAfter: nowSec + 55 * 86400,
          daysLeft: 55,
          status: "ok",
          orphaned: false,
        },
      ],
      authelia: {
        configured: true,
        containerName: "authelia",
        running: true,
        health: "healthy",
        loginSuccess24h: 6,
        loginFailed24h: 0,
        blocked24h: 0,
        unauthRedirects24h: 14,
        lastLoginAt: nowSec - 1800,
        source: "sqlite+logs",
        updatedAt: nowSec,
      },
      dns: {
        configured: true,
        containerName: "coredns",
        running: true,
        health: "healthy",
        domain: "example.home.arpa",
        targetIp: "192.0.2.10",
      },
    };
  },
  "hardware/history": () => ({ ok: true, stepSec: 120, points: [] }),
  "autopilot/status": autopilot,
  "nikki/rules": () => ({ ok: true, version: "demo", rules: ["DOMAIN-SUFFIX,home.example,DIRECT", "IP-CIDR,10.0.0.0/24,DIRECT,no-resolve"] }),
  "bluetooth/devices": tools.bluetooth,
  "gateway/wan-events": tools.wanEvents,
  "gateway/exposure": () => tools.exposure,
  notify: () => tools.notify,
  "dhcp/ledger": tools.dhcpLedger,
  "dns/lookup": ({ q }) => sleepThen(120, { ok: true, domain: q.get("domain"), ips: ["203.0.113.80"], isFakeIp: false, elapsedMs: 3 }),
  "security/radar": ({ q }) => tools.radar(q.get("window")),
  "speed-history": speedRuns,
  speedtest: lastSpeedRun,
  "lan-speed/ping": () => sleepThen(2, { ok: true }),
  "lan-speed/down": ({ signal }) => lanDownload(signal),
  "files/roots": () => tools.fileRoots,
  "files/list": ({ q }) => tools.fileList(q),
  "system/ota": () => ota,
  "system/cpufreq": frequency,
  "system/hd-idle": () => tools.hdIdle,
  "system/samba-shares": () => tools.sambaShares,
  "system/sqm-mode": () => tools.sqm,
  "system/crontab": () => tools.crontab,
  "system/port-forwards": () => tools.portForwards,
  "system/dns-rewrites": () => tools.dnsRewrites,
  "tools/caddy/routes": () => tools.caddyRoutes,
  "tools/docker/history": ({ q }) => tools.containerHistory(q.get("name")),
  "tools/docker/inspect": ({ q }) => tools.containerInfo(q.get("id")),
  "tools/snapshots": ({ q }) => tools.snapshots(q),
  "tools/storage/samba": () => tools.sambaSessions,
  "tools/storage/smart": ({ q }) => tools.smart(q.get("disk")),
  "tools/storage/usage": ({ q }) => ({ cached: true, result: tools.usage(q.get("root"), q.get("path")) }),
  "tools/storage/wake": () => tools.wakes,
};

// Only what is listed here works. Every other change is refused.
const POST: Record<string, Handler> = {
  "tools/confirm": () => ({ token: "demo", notBeforeMs: 0 }),
  "control/prepare": () => ({ ticket: "demo" }),
  "control/device": pauseDevice,
  "control/clear": () => { state.paused.clear(); state.lifted.clear(); return { status: controlStatus() }; },
  "control/emergency": ({ body }) => { const d = byMac(body.mac); if (d) state.lifted.set(d.mac, Date.now() + 3600e3); return { status: controlStatus() }; },
  "control/role": ({ body }) => { state.roles[String(body.mac).toUpperCase()] = String(body.role); return { status: controlStatus() }; },
  "control/trust": () => { state.trusted = true; return { status: controlStatus() }; },
  "policy/device-control": savePolicy,
  "clients/alias": ({ body }) => { const d = byMac(body.mac); if (d) d.name = String(body.alias || d.host); return { ok: !!d }; },
  "floorplan/pins": ({ body }) => { floorplan.savePins(body.pins ?? body); return floorplan.pinState(); },
  "mihomo/select": ({ body }) => {
    const from = proxies[String(body.group)]?.now ?? "", ok = select(body.group, body.name);
    if (ok) history.record(t(`切换代理分组 ${body.group} -> ${body.name}`, `Proxy group ${body.group} switched to ${body.name}`), { from, to: String(body.name) });
    return { ok };
  },
  "mihomo/delay": async ({ body }) => { await wait(900); measure(body.group); return { ok: true }; },
  "mihomo/mode": ({ body }) => { setMode(String(body.mode).toLowerCase()); return { ok: true }; },
  "mihomo/connections/close": ({ body }) => { closeFlows(body.id); return { ok: true }; },
  "mihomo/rules/update": () => sleepThen(900, { ok: true }),
  "autopilot/mode": ({ body }) => { pilot.mode = String(body.mode); return { ok: true }; },
  "autopilot/probe": async () => { await wait(800); measure(); pilot.probed = Date.now(); return { ok: true }; },
  "autopilot/lane-lock": ({ body }) => { const id = String(body.lane ?? body.id ?? body.laneId); if (body.locked) pilot.locked.add(id); else pilot.locked.delete(id); return { ok: true }; },
  ping: async () => { await wait(12); const k = pingCount++; return { ok: true, sent: 1, received: 1, lossPct: 0, samples: [round(2.1 + 2.6 * rnd(420, k) + (rnd(421, k) > 0.86 ? 4.2 : 0))] }; },
  "lan-speed/up": () => sleepThen(6, { ok: true }),
  "speed-history": ({ body }) => addSpeedRun(body),
  "system/ota": async () => { await wait(900); return Object.assign(ota, { status: "up_to_date", latestVersion: "25.12.7", checkedAt: Date.now() }); },
  "system/fan": ({ body }) => { for (const k of Object.keys(fan)) if (body[k] !== undefined) Object.assign(fan, { [k]: body[k] }); return { ok: true, fan: fanState(Date.now()) }; },
  "system/cpufreq": ({ body }) => { cpufreq.governor = String(body.governor); return { ok: true, cpufreq: frequency() }; },
  "tools/storage/usage": ({ body }) => sleepThen(1200, { result: { ...tools.usage(body.root, body.path), scannedAt: Date.now() } }),
};
const DELETE: Record<string, Handler> = { "speed-history": ({ q }) => clearSpeedRuns(q) };

function dockerCall(path: string, method: string): unknown {
  const [, id, action] = path.match(/^docker\/([^/]+)\/(\w+)$/) ?? [];
  const c = containers.find((x) => x.id === decodeURIComponent(id ?? ""));
  if (!c) return undefined;
  if (method === "GET" && action === "logs") return { ok: true, lines: Array.from({ length: 60 }, (_, i) => tools.logLine(c.name, i, Date.now() - (60 - i) * 2000)) };
  if (method !== "POST") return undefined;
  return sleepThen(700, { ok: true }).then((done) => {
    c.running = action !== "stop";
    c.since = Date.now();
    history.record(t(`容器 ${c.name} ${action === "stop" ? "已停止" : "开始运行"}`, `Container ${c.name} ${action === "stop" ? "stopped" : "started"}`));
    return done;
  });
}

export const routes = { GET, POST, DELETE };

export async function api(url: URL, init: RequestInit = {}): Promise<Response> {
  const path = url.pathname.replace(/^\/api\/v1\//, ""), method = (init.method ?? "GET").toUpperCase();
  let body: Record<string, any> = {};
  if (typeof init.body === "string" && init.body.startsWith("{")) body = JSON.parse(init.body);
  // These two measure the time a request takes.
  if (!path.startsWith("lan-speed/") && path !== "ping") await wait(15 + 45 * Math.random());
  if (init.signal?.aborted) throw new DOMException("Aborted", "AbortError");
  if (path.startsWith("docker/")) {
    const res = await dockerCall(path, method);
    if (res !== undefined) return reply(res);
  }
  const handler = (routes as Record<string, Record<string, Handler>>)[method]?.[path];
  if (!handler) {
    if (method !== "GET") return refuse();
    console.error(`[demo] no data for ${path}`);
    return reply({ ok: false, error: t("演示站没有这项数据", "The demo has no data for this") }, 404);
  }
  const res = await handler({ q: url.searchParams, body, signal: init.signal });
  if (init.signal?.aborted) throw new DOMException("Aborted", "AbortError");
  return res instanceof Response ? res : reply(res);
}
