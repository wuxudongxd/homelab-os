import test from "node:test";
import assert from "node:assert/strict";
import {
  DEFAULT_FNOS_CAPABILITIES,
  DEFAULT_OPENWRT_CAPABILITIES,
  getVisibleModuleTabs,
  getVisiblePolicyTabs,
  hasDevicePolicyRules,
  isDriveSectionVisible,
  isDualNodeMode,
  isFnosMode,
  isSettingSectionVisible,
  normalizeCapabilities,
  resolveCapabilities,
  resolveDockerProtection,
  resolvePolicyTab,
  txPowerModeLabel,
} from "../src/engine/capabilities.ts";
import {
  fetchAuthStatus,
  parseAuthSessionInfo,
  postAuthLogout,
} from "../src/engine/api/telemetryApi.ts";
import {
  resolveAuthTransition,
  resolveMidSessionUnauthorized,
} from "../src/hooks/useAuth.ts";
import { subscribeUnauthorized } from "../src/lib/http.ts";
import {
  createLiveBaseSnapshot,
  dataVolumes,
  mergeLiveTelemetry,
} from "../src/engine/telemetryNormalize.ts";
import { buildTopologyGraph } from "../src/features/topology/topologyBuilders.ts";
import { groupTopologyClients } from "../src/features/topology/topologyTypes.ts";

test("Authelia SSO 200 / 401 / 403 state transitions and server-driven logoutUrl", async (t) => {
  let unauthorizedEvents = 0;
  const unsub = subscribeUnauthorized(() => {
    unauthorizedEvents += 1;
  });
  t.after(unsub);

  // 1. Authenticated 200 Authelia session
  t.mock.method(globalThis, "fetch", async () =>
    new Response(
      JSON.stringify({
        ok: true,
        authenticated: true,
        authEnabled: true,
        authMode: "authelia",
        method: "authelia",
        user: "alice",
        displayName: "Alice Admin",
        email: "alice@example.test",
        groups: ["admins", "homelab"],
        logoutUrl: "https://auth.example.test/logout?rd=https%3A%2F%2Fconsole.example.test%2F",
        passwordChangeSupported: false,
      }),
      { status: 200, headers: { "Content-Type": "application/json" } },
    ),
  );
  const okStatus = await fetchAuthStatus();
  assert.equal(okStatus.state, "authenticated");
  assert.equal(okStatus.session?.authMode, "authelia");
  assert.equal(okStatus.session?.user, "alice");
  assert.equal(okStatus.session?.displayName, "Alice Admin");
  assert.equal(okStatus.session?.passwordChangeSupported, false);
  assert.deepEqual(okStatus.session?.groups, ["admins", "homelab"]);
  const authed = resolveAuthTransition(null, okStatus);
  assert.equal(authed.authState, "authenticated");

  // 2. Mid-session 401 expiry MUST preserve authelia authMode & logoutUrl (never revert to dead password form)
  const expired = resolveMidSessionUnauthorized(authed.authInfo);
  assert.equal(expired.authState, "locked");
  assert.equal(expired.authInfo?.authenticated, false);
  assert.equal(expired.authInfo?.authMode, "authelia");
  assert.equal(
    expired.authInfo?.logoutUrl,
    "https://auth.example.test/logout?rd=https%3A%2F%2Fconsole.example.test%2F",
  );

  // Even if a subsequent 401 status probe lacks authMode JSON (e.g. proxy 401 HTML), keep authelia mode
  const html401 = resolveAuthTransition(authed.authInfo, { state: "locked", session: null });
  assert.equal(html401.authState, "locked");
  assert.equal(html401.authInfo?.authMode, "authelia");

  // 3. 403 group mismatch JSON -> forbidden state, preserves user & logoutUrl, NEVER emits 401 loop
  t.mock.method(globalThis, "fetch", async () =>
    new Response(
      JSON.stringify({
        ok: false,
        code: "forbidden",
        authenticated: false,
        forbidden: true,
        authEnabled: true,
        authMode: "authelia",
        method: "authelia",
        user: "guest-user",
        displayName: "Guest User",
        logoutUrl: "https://auth.example.test/logout",
        error: "Authelia group does not have access",
      }),
      { status: 403, headers: { "Content-Type": "application/json" } },
    ),
  );
  const forbiddenStatus = await fetchAuthStatus();
  assert.equal(forbiddenStatus.state, "forbidden");
  assert.equal(forbiddenStatus.session?.forbidden, true);
  assert.equal(forbiddenStatus.session?.user, "guest-user");
  assert.equal(forbiddenStatus.session?.logoutUrl, "https://auth.example.test/logout");
  assert.equal(forbiddenStatus.session?.error, "Authelia group does not have access");
  const forbiddenTransition = resolveAuthTransition(authed.authInfo, forbiddenStatus);
  assert.equal(forbiddenTransition.authState, "forbidden");
  assert.equal(forbiddenTransition.authInfo?.user, "guest-user");
  assert.equal(unauthorizedEvents, 0);

  // 4. Logout returns server-driven redirectUrl
  t.mock.method(globalThis, "fetch", async () =>
    new Response(
      JSON.stringify({ ok: true, redirectUrl: "https://auth.example.test/logout" }),
      { status: 200, headers: { "Content-Type": "application/json" } },
    ),
  );
  const logoutRes = await postAuthLogout();
  assert.equal(logoutRes.ok, true);
  assert.equal(logoutRes.redirectUrl, "https://auth.example.test/logout");

  // 5. Local mode parsing remains backwards-compatible
  const localParsed = parseAuthSessionInfo({ authenticated: false, authEnabled: true });
  assert.equal(localParsed?.authMode, "local");
  assert.equal(localParsed?.passwordChangeSupported, true);
});

test("PlatformCapabilities normalization and 12-module gating helpers", () => {
  // Missing capabilities safely fall back to OpenWrt all-in-one defaults
  const openwrtCaps = normalizeCapabilities(undefined);
  assert.deepEqual(openwrtCaps, DEFAULT_OPENWRT_CAPABILITIES);
  assert.equal(isFnosMode(openwrtCaps), false);
  assert.equal(isDualNodeMode(openwrtCaps), false);
  assert.equal(hasDevicePolicyRules(openwrtCaps), true);
  assert.deepEqual(
    getVisiblePolicyTabs(openwrtCaps).map((t) => t.id),
    ["zones", "unified", "device"],
  );
  assert.equal(resolvePolicyTab("zones", openwrtCaps), "zones");
  assert.equal(isSettingSectionVisible("firewall", openwrtCaps), true);
  assert.equal(isSettingSectionVisible("sqm", openwrtCaps), true);
  assert.equal(isDriveSectionVisible("wake", openwrtCaps), true);

  // fnOS dual-node capabilities gate OpenWrt-only controls cleanly
  const fnosCaps = normalizeCapabilities(
    {
      platformMode: "fnos-linux",
      chassisProfile: "beelink-eq13",
      topologyMode: "dual-node",
      authMode: "authelia",
      conntrackScope: "none",
      devicePause: true,
      deviceQos: false,
      deviceSchedules: false,
      deviceQuotas: false,
      zoneFirewall: false,
      sqm: false,
      wanReconnect: false,
      otaCheck: false,
      rescueEndpoint: false,
      safeOpsRecovery: false,
      hdIdle: false,
      diskWakeTrace: false,
      sambaSharesWrite: false,
      radioNeighborScan: false,
      radioPerClientRssi: false,
      wifiWalkTest: false,
      bluetoothRssi: false,
      fanControl: false,
      packetCapture: false,
      tailscale: false,
    },
    "fnos-linux",
  );
  assert.equal(isFnosMode(fnosCaps), true);
  assert.equal(isDualNodeMode(fnosCaps), true);
  assert.equal(fnosCaps.conntrackScope, "none");
  assert.equal(hasDevicePolicyRules(fnosCaps), false);
  assert.deepEqual(
    getVisiblePolicyTabs(fnosCaps).map((t) => t.id),
    ["device"],
  );
  assert.equal(resolvePolicyTab("zones", fnosCaps), "device");
  assert.equal(isSettingSectionVisible("firewall", fnosCaps), false);
  assert.equal(isSettingSectionVisible("dns", fnosCaps), false);
  assert.equal(isSettingSectionVisible("sqm", fnosCaps), false);
  assert.equal(isSettingSectionVisible("vpn", fnosCaps), false);
  assert.equal(isSettingSectionVisible("wan", fnosCaps), true);
  assert.equal(isSettingSectionVisible("lan", fnosCaps), true);
  assert.equal(isSettingSectionVisible("portforward", fnosCaps), true);
  assert.equal(isSettingSectionVisible("system", fnosCaps), true);
  assert.equal(isDriveSectionVisible("wake", fnosCaps), false);
  assert.equal(isDriveSectionVisible("usage", fnosCaps), true);
  assert.equal(isDriveSectionVisible("smart", fnosCaps), true);
  assert.equal(isDriveSectionVisible("samba", fnosCaps), true);

  // Module tabs respect capabilities (e.g. policy collapses to single tab on fnOS, hardware keeps ports+radio)
  assert.equal(getVisibleModuleTabs("policy", fnosCaps).length, 1);
  assert.deepEqual(
    getVisibleModuleTabs("hardware", fnosCaps).map((t) => t.id),
    ["ports", "radio"],
  );
  assert.equal(resolveCapabilities({ platformMode: "fnos-linux" }).chassisProfile, DEFAULT_FNOS_CAPABILITIES.chassisProfile);

  // TX power mode labels & server-driven Docker protection
  assert.equal(txPowerModeLabel("max"), "穿墙");
  assert.equal(txPowerModeLabel("mid"), "标准");
  assert.equal(txPowerModeLabel("min"), "节能");
  assert.equal(txPowerModeLabel(undefined), "");
  assert.equal(resolveDockerProtection({ name: "authelia", protection: "locked" }), "locked");
  assert.equal(resolveDockerProtection({ name: "caddy-tls", protection: "" }), "");
  assert.equal(resolveDockerProtection({ name: "caddy-tls" }), "locked");
  assert.equal(resolveDockerProtection({ name: "home-assistant" }), "guarded");
});

test("fnOS dual-node normalization preserves undefined metrics and wires new fields without fabricated zeros", () => {
  const base = createLiveBaseSnapshot();
  const merged = mergeLiveTelemetry(base, {
    timestamp: 1_700_000_000_000,
    platformMode: "fnos-linux",
    capabilities: DEFAULT_FNOS_CAPABILITIES,
    gatewayRouter: {
      available: true,
      vendor: "miwifi",
      model: "Dual-Band Main Router",
      name: "Main Router",
      ip: "192.0.2.1",
      mac: "02:00:00:00:00:01",
      wanProto: "dhcp",
      wanIp: "198.51.100.12",
      wanGateway: "198.51.100.1",
      wanDownMbps: 120.5,
      wanUpMbps: 18.2,
      cpuPct: 12,
      memPct: 44,
      tempC: 0, // zero sentinel from router MUST become undefined
      mloEnabled: true,
      ports: [
        { index: 1, name: "WAN", role: "wan", linkUp: true, speedMbps: 2500 },
        { index: 2, name: "LAN 1", role: "lan", linkUp: true, speedMbps: 2500, isHostUplink: true, peerName: "EQ13" },
        { index: 3, name: "LAN 2", role: "lan", linkUp: false, speedMbps: 0 },
      ],
    },
    system: {
      host: "home-nas",
      model: "Beelink EQ13",
      cpuModel: "Intel N100",
      hostIp: "192.0.2.20",
      lanIp: "192.0.2.1",
      wanOnline: true,
      wanProto: "dhcp",
      wanIp: "198.51.100.12",
      wanGateway: "198.51.100.1",
      cpuPct: 8.4,
      memUsedGb: 5.2,
      memTotalGb: 16,
      tempC: 44.5,
      conntrackCount: 999, // MUST be suppressed when conntrackScope === "none"
      fan: { available: false, mode: "auto", rpm: 0, tempC: 44.5, pwmPct: 0, targetPwmPct: 0 },
      thermalSensors: [
        { id: "coretemp", label: "CPU", driver: "coretemp", tempC: 44.5, subTemps: [43, 44, 45, 44] },
        { id: "i915", label: "iGPU", driver: "i915", tempC: 41.0 },
      ],
    },
    ports: [
      {
        id: "enp1s0",
        nicName: "enp1s0",
        label: "LAN 1 (2.5G)",
        role: "UPLINK",
        connectedTo: "Main Router 2.5G",
        status: "up-2.5g",
        speedMbps: 2500,
        duplex: "Full",
        rxMbps: 42.1,
        txMbps: 11.3,
        crcErrors: 0,
        ratesValid: true,
      },
      {
        id: "enp2s0",
        nicName: "enp2s0",
        label: "LAN 2 (2.5G)",
        role: "LAN",
        status: "down",
        speedMbps: 0,
        duplex: "--",
        rxMbps: 0,
        txMbps: 0,
        crcErrors: 0,
        ratesValid: false,
      },
    ],
    disks: [
      {
        id: "vol1",
        smartId: "vol1",
        physicalDev: "nvme0n1",
        driveBus: "nvme",
        backingChain: ["dm-0", "md0", "nvme0n1p3", "nvme0n1"],
        sensorTemps: [40, 42],
        name: "Vol 1",
        mount: "/vol1",
        totalGb: 1000,
        usedGb: 320,
        tempC: 41,
        healthPct: 99,
      },
      {
        id: "vol2",
        smartId: "vol2",
        physicalDev: "nvme1n1",
        driveBus: "nvme",
        name: "Vol 2",
        mount: "/vol2",
        totalGb: 2000,
        usedGb: 800,
        tempC: 39,
        healthPct: 100,
      },
      {
        id: "sys",
        smartId: "vol1",
        physicalDev: "nvme0n1",
        driveBus: "nvme",
        system: true,
        name: "System",
        mount: "/",
        totalGb: 64,
        usedGb: 18,
      },
    ],
    docker: [
      { id: "c1", name: "authelia", image: "authelia/authelia:latest", status: "running", protection: "locked" },
      { id: "c2", name: "mihomo", image: "metacubexd/mihomo:latest", status: "running", protection: "guarded" },
    ],
    clients: [
      {
        mac: "02:00:00:00:00:10",
        ip: "192.0.2.20",
        hostname: "home-nas",
        online: true,
        band: "wired",
        uplinkNode: "router",
      },
      {
        mac: "02:00:00:00:00:11",
        ip: "192.0.2.42",
        hostname: "smart-lamp",
        haName: "Desk Lamp",
        haRoom: "Zone A",
        online: true,
        band: "2.4g",
        internetPaused: true,
        familyProtected: true,
      },
    ],
  });

  assert.equal(merged.platformMode, "fnos-linux");
  assert.equal(merged.capabilities?.chassisProfile, "beelink-eq13");
  assert.equal(merged.router.hostIp, "192.0.2.20");
  assert.equal(merged.router.wanProto, "dhcp");
  assert.equal(merged.router.wanGateway, "198.51.100.1");
  assert.equal(merged.router.wan1DownMbps, 120.5);
  assert.equal(merged.router.wan1UpMbps, 18.2);
  assert.equal(merged.router.thermalSensors?.length, 2);

  // Missing / unsupported metrics strictly stay undefined (ZERO fabricated zeros!)
  assert.equal(merged.router.fanRpm, undefined);
  assert.equal(merged.router.conntrackCount, undefined);
  assert.equal(merged.gatewayRouter?.tempC, undefined);
  assert.equal(merged.gatewayRouter?.ports?.length, 3);
  assert.equal(merged.gatewayRouter?.ports?.[2]?.speedMbps, undefined);

  // Port UPLINK role & peer preserved
  assert.equal(merged.ports[0].role, "UPLINK");
  assert.equal(merged.ports[0].connectedTo, "Main Router 2.5G");

  // System volume filtered out of dataVolumes(), dual NVMe metadata preserved
  const vols = dataVolumes(merged.storage);
  assert.equal(vols.length, 2);
  assert.equal(vols[0].smartId, "vol1");
  assert.equal(vols[0].driveBus, "nvme");
  assert.deepEqual(vols[0].backingChain, ["dm-0", "md0", "nvme0n1p3", "nvme0n1"]);
  assert.deepEqual(vols[0].sensorTemps, [40, 42]);
  assert.equal(vols[1].driveBus, "nvme");

  // Docker server-driven protection preserved
  assert.equal(merged.docker[0].protection, "locked");
  assert.equal(merged.docker[1].protection, "guarded");

  // Client HA fusion, pause/familyProtected, and undefined Wi-Fi RSSI/PHY
  const lamp = merged.clients.find((c) => c.mac === "02:00:00:00:00:11");
  assert.ok(lamp);
  assert.equal(lamp.name, "Desk Lamp");
  assert.equal(lamp.haName, "Desk Lamp");
  assert.equal(lamp.haRoom, "Zone A");
  assert.equal(lamp.internetPaused, true);
  assert.equal(lamp.familyProtected, true);
  assert.equal(lamp.signalDbm, undefined);
  assert.equal(lamp.linkSpeedMbps, undefined);
});

test("Dual-node topology builder renders ISP -> Main Router -> EQ13 Host and deduplicates host & gateway AP", () => {
  const base = createLiveBaseSnapshot();
  const snap = mergeLiveTelemetry(base, {
    timestamp: 1_700_000_000_000,
    platformMode: "fnos-linux",
    capabilities: DEFAULT_FNOS_CAPABILITIES,
    gatewayRouter: {
      available: true,
      vendor: "miwifi",
      model: "Dual-Band Main Router",
      name: "Main Router",
      ip: "192.0.2.1",
      mac: "02:00:00:00:00:01",
      wanProto: "dhcp",
      wanDownMbps: 80,
      wanUpMbps: 12,
      ports: [{ index: 2, name: "LAN 1", role: "lan", linkUp: true, speedMbps: 2500, isHostUplink: true }],
    },
    system: {
      model: "Beelink EQ13",
      hostIp: "192.0.2.20",
      modemLabel: "Optical Modem",
      wanOnline: true,
      wanProto: "dhcp",
    },
    ports: [
      {
        id: "enp1s0",
        label: "LAN 1",
        role: "UPLINK",
        status: "up-2.5g",
        speedMbps: 2500,
        duplex: "Full",
        rxMbps: 25,
        txMbps: 5,
        crcErrors: 0,
        ratesValid: true,
      },
    ],
    apNodes: [
      {
        id: "ap-main",
        name: "Main Router",
        ip: "192.0.2.1",
        mac: "02:00:00:00:00:01",
        model: "Main Router",
        backhaul: "wired",
        online: true,
      },
      {
        id: "ap-mesh-2",
        name: "Mesh Node 2",
        ip: "192.0.2.2",
        mac: "02:00:00:00:00:02",
        model: "Mesh AP",
        backhaul: "5G Mesh",
        online: true,
      },
    ],
    clients: [
      { mac: "02:00:00:00:00:10", ip: "192.0.2.20", hostname: "home-nas", online: true, band: "wired", uplinkNode: "router" },
      { mac: "02:00:00:00:00:12", ip: "192.0.2.25", hostname: "workstation", online: true, band: "wired", uplinkNode: "router" },
      { mac: "02:00:00:00:00:13", ip: "192.0.2.30", hostname: "phone-1", online: true, band: "5g", uplinkNode: "ap-main" },
      { mac: "02:00:00:00:00:14", ip: "192.0.2.31", hostname: "tablet-1", online: true, band: "5g", uplinkNode: "ap-mesh-2" },
    ],
  });

  const grouped = groupTopologyClients(snap.clients, "link");
  const graph = buildTopologyGraph({
    snap,
    groupBy: "link",
    ...grouped,
    onlineCount: snap.clients.length,
    collapsed: { "router-wired": true },
    narrow: false,
    orientation: "horizontal",
  });

  const isp = graph.nodes.find((n) => n.id === "isp");
  const gw = graph.nodes.find((n) => n.id === "gateway");
  const host = graph.nodes.find((n) => n.id === "homelab-host");
  const mainApNode = graph.nodes.find((n) => n.id === "ap-main");
  const meshApNode = graph.nodes.find((n) => n.id === "ap-mesh-2");
  const wiredBucket = graph.nodes.find((n) => n.collapsibleKey === "router-wired");

  assert.ok(isp, "modem root node exists");
  assert.equal(isp.kind, "modem-ont");
  assert.equal(isp.title, "Optical Modem");
  assert.equal(snap.router.modemLabel, "Optical Modem");
  assert.ok(gw, "gateway node exists");
  assert.equal(gw.kind, "router-be3600");
  assert.ok(host, "always-visible EQ13 hero node exists");
  assert.equal(host.kind, "homelab-eq13");
  assert.equal(host.actionKind, "hardware");
  assert.equal(host.rxMbps, 25);
  assert.equal(host.txMbps, 5);
  assert.ok(graph.edges.some((e) => e.from === "isp" && e.to === "gateway"));
  assert.ok(graph.edges.some((e) => e.from === "gateway" && e.to === "homelab-host"));

  // Single matching gateway AP is folded into gateway node; extra Mesh AP remains visible
  assert.equal(mainApNode, undefined);
  assert.ok(meshApNode, "extra mesh AP remains a distinct branch");

  // Host IP (192.0.2.20) is deduplicated from wiredDirect so only workstation remains
  assert.ok(wiredBucket);
  assert.equal(wiredBucket.collapsedCount, 1);

  // Vertical layout also renders the dual-node hero cleanly
  const verticalGraph = buildTopologyGraph({
    snap,
    groupBy: "link",
    ...grouped,
    onlineCount: snap.clients.length,
    collapsed: { "router-wired": true },
    narrow: true,
    orientation: "vertical",
  });
  assert.equal(verticalGraph.nodes.find((n) => n.id === "homelab-host")?.kind, "homelab-eq13");

  // OpenWrt all-in-one topology stays single-node without synthetic homelab-host
  const openwrtSnap = mergeLiveTelemetry(createLiveBaseSnapshot(), { timestamp: 1000, system: { wanOnline: true } });
  const openwrtGraph = buildTopologyGraph({
    snap: openwrtSnap,
    groupBy: "link",
    livingGroups: [],
    wiredDirect: [],
    bedroomClients: [],
    onlineCount: 0,
    collapsed: {},
    narrow: false,
    orientation: "horizontal",
  });
  assert.equal(openwrtGraph.nodes.find((n) => n.id === "gateway")?.kind, "gateway");
  assert.equal(openwrtGraph.nodes.find((n) => n.id === "homelab-host"), undefined);
});
