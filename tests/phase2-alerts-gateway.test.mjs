import test from "node:test";
import assert from "node:assert/strict";

import {
  alertCategoryLabel,
  attentionChips,
  mergeStatusBarChips,
  sortAttentionItems,
} from "../src/components/control/controlModel.ts";
import {
  isInfrastructureClient,
  isRouterOrApClient,
} from "../src/lib/clientGuards.ts";
import {
  clientSortLabel,
  formatCompactClientUptime,
  nextClientSort,
  sortClientsList,
} from "../src/features/clients/clientSort.ts";

function emptyControlStatus() {
  return {
    available: true,
    armed: false,
    devices: [],
    newDevices: [],
    roles: {},
    operator: {},
  };
}

function makeClient(overrides = {}) {
  return {
    id: "client-1",
    name: "Test Client",
    hostname: "test-client",
    ip: "192.0.2.10",
    mac: "02:00:00:00:00:10",
    vendor: "Example",
    kind: "laptop",
    band: "5g",
    online: true,
    historyRx: [],
    policy: "rule",
    topApps: [],
    blockedAdsToday: 0,
    ...overrides,
  };
}

test("Quiet Attention Strip: renders zero chips when healthy and no controls active", () => {
  assert.deepEqual(mergeStatusBarChips(null, []), []);
  assert.deepEqual(mergeStatusBarChips(emptyControlStatus(), []), []);
  assert.deepEqual(attentionChips([]), []);
  assert.deepEqual(attentionChips(null), []);
});

test("Quiet Attention Strip: surfaces alert chips even when control status is null", () => {
  const alerts = [
    {
      id: "batt-1",
      category: "battery",
      severity: "warn",
      title: "Sensor A",
      detail: "12%",
      targetTab: "topology",
      targetSubTab: "floorplan",
    },
    {
      id: "batt-2",
      category: "battery",
      severity: "warn",
      title: "Sensor B",
      detail: "15%",
      targetTab: "topology",
      targetSubTab: "floorplan",
    },
    {
      id: "therm-1",
      category: "thermal",
      severity: "bad",
      title: "CPU Overheat",
      detail: "84 C",
      targetTab: "hardware",
      targetSubTab: "ports",
    },
  ];

  const chips = mergeStatusBarChips(null, alerts);
  assert.equal(chips.length, 2);
  // Critical ("bad") thermal chip sorts ahead of warning battery chip.
  assert.equal(chips[0].key, "alert-thermal");
  assert.equal(chips[0].tone, "bad");
  assert.equal(chips[0].text, alertCategoryLabel("thermal"));
  assert.equal(chips[1].key, "alert-battery");
  assert.equal(chips[1].tone, "warn");
  assert.equal(chips[1].text, `${alertCategoryLabel("battery")} 2`);

  const sorted = sortAttentionItems(alerts);
  assert.equal(sorted[0].id, "therm-1");
  assert.equal(sorted[1].id, "batt-1");
});

test("Quiet Attention Strip: safeOpsRecovery=false hides pending chip while keeping alerts", () => {
  const status = {
    ...emptyControlStatus(),
    pending: { name: "dhcp", remaining: 20 },
  };
  const alerts = [
    {
      id: "cert-1",
      category: "cert",
      severity: "warn",
      title: "TLS cert expiring",
      detail: "10d left",
      targetTab: "policy",
    },
  ];

  const openwrtChips = mergeStatusBarChips(status, alerts, true);
  assert.ok(openwrtChips.some((c) => c.key === "pending"));
  assert.ok(openwrtChips.some((c) => c.key === "alert-cert"));

  const fnosChips = mergeStatusBarChips(status, alerts, false);
  assert.ok(!fnosChips.some((c) => c.key === "pending"));
  assert.equal(fnosChips.length, 1);
  assert.equal(fnosChips[0].key, "alert-cert");
});

test("Client guards: separates router/AP and host/special infrastructure nodes from user clients", () => {
  const snap = {
    gatewayRouter: {
      ip: "192.0.2.1",
      mac: "02:00:00:00:00:01",
      wanMac: "02:00:00:00:00:FF",
    },
    router: {
      gatewayIp: "192.0.2.1",
      hostIp: "192.0.2.10",
    },
    apNodes: [
      { ip: "192.0.2.2", mac: "02:00:00:00:00:02" },
    ],
    specialNodes: [
      { ip: "192.0.2.3", mac: "02:00:00:00:00:03" },
    ],
  };

  const routerByIp = makeClient({ id: "r1", ip: "192.0.2.1", mac: "02:00:00:00:00:99", kind: "iot" });
  const routerByWanMac = makeClient({ id: "r2", ip: "192.0.2.55", mac: "02:00:00:00:00:ff", kind: "other" });
  const apByMac = makeClient({ id: "ap1", ip: "192.0.2.88", mac: "02:00:00:00:00:02", kind: "other" });
  const apByKind = makeClient({ id: "ap2", ip: "192.0.2.89", mac: "02:00:00:00:00:89", kind: "ap" });
  const nasHost = makeClient({ id: "nas", ip: "192.0.2.10", mac: "02:00:00:00:00:10", kind: "nas" });
  const specialAccel = makeClient({ id: "sp1", ip: "192.0.2.3", mac: "02:00:00:00:00:03", kind: "console" });
  const laptop = makeClient({ id: "c1", ip: "192.0.2.40", mac: "02:00:00:00:00:40", kind: "laptop" });

  for (const node of [routerByIp, routerByWanMac, apByMac, apByKind]) {
    assert.equal(isRouterOrApClient(node, snap), true);
    assert.equal(isInfrastructureClient(node, snap), true);
  }

  assert.equal(isRouterOrApClient(nasHost, snap), false);
  assert.equal(isInfrastructureClient(nasHost, snap), true);

  assert.equal(isRouterOrApClient(specialAccel, snap), false);
  assert.equal(isInfrastructureClient(specialAccel, snap), true);

  assert.equal(isRouterOrApClient(laptop, snap), false);
  assert.equal(isInfrastructureClient(laptop, snap), false);
});

test("Client Uptime formatting: compact units and zero-fabrication invariant", () => {
  assert.equal(formatCompactClientUptime(undefined), "");
  assert.equal(formatCompactClientUptime(0), "");
  assert.equal(formatCompactClientUptime(-120), "");
  assert.equal(formatCompactClientUptime(Number.NaN), "");
  assert.equal(formatCompactClientUptime(42), "<1分");
  assert.equal(formatCompactClientUptime(18 * 60), "18分");
  assert.equal(formatCompactClientUptime(5 * 3600 + 400), "5小时");
  assert.equal(formatCompactClientUptime(29 * 86400 + 3600), "29天");
});

test("Client Uptime sorting: cycles cleanly and orders online long-lived clients first", () => {
  assert.equal(nextClientSort("traffic"), "rate");
  assert.equal(nextClientSort("rate"), "uptime");
  assert.equal(nextClientSort("uptime"), "name");
  assert.equal(nextClientSort("name"), "traffic");
  assert.ok(clientSortLabel("uptime").includes("在线时长"));

  const clients = [
    makeClient({ id: "offline-stale", name: "Offline Stale", online: false, uptimeSec: 99 * 86400 }),
    makeClient({ id: "online-no-uptime", name: "No Uptime", online: true, uptimeSec: undefined }),
    makeClient({ id: "online-short", name: "Phone", online: true, uptimeSec: 18 * 60 }),
    makeClient({ id: "online-long", name: "IoT Bridge", online: true, uptimeSec: 29 * 86400 }),
  ];

  const sorted = sortClientsList(clients, "uptime");
  assert.deepEqual(
    sorted.map((c) => c.id),
    ["online-long", "online-short", "online-no-uptime", "offline-stale"],
  );
});
