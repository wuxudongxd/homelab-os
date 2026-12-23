import test from "node:test";
import assert from "node:assert/strict";

import {
  alertCategoryLabel,
  attentionChips,
  mergeStatusBarChips,
  sortAttentionItems,
} from "../src/components/control/controlModel.ts";
import {
  certStatusMeta,
  hasGatewaySecurityContent,
  peerLinkMeta,
  sortTailscalePeers,
} from "../src/components/gateway/gatewaySecurityModel.ts";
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

function emptyGatewaySecurity() {
  return {
    ok: true,
    updatedAt: 1_700_000_000_000,
    certs: [],
    authelia: {
      configured: false,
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
    tailscale: {
      online: false,
      directPeers: 0,
      relayPeers: 0,
      peers: [],
    },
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

test("Gateway Security model: suppresses empty shell and enables on any configured signal", () => {
  assert.equal(hasGatewaySecurityContent(null), false);
  assert.equal(hasGatewaySecurityContent(emptyGatewaySecurity()), false);

  const withCert = emptyGatewaySecurity();
  withCert.certs = [
    {
      domain: "gw.example.test",
      issuer: "Example CA",
      notBefore: 1_700_000_000,
      notAfter: 1_705_000_000,
      daysLeft: 58,
      status: "ok",
    },
  ];
  assert.equal(hasGatewaySecurityContent(withCert), true);

  const withAuthelia = emptyGatewaySecurity();
  withAuthelia.authelia.configured = true;
  assert.equal(hasGatewaySecurityContent(withAuthelia), true);

  const withDns = emptyGatewaySecurity();
  withDns.dns.configured = true;
  assert.equal(hasGatewaySecurityContent(withDns), true);

  const withTs = emptyGatewaySecurity();
  withTs.tailscale.online = true;
  assert.equal(hasGatewaySecurityContent(withTs), true);
});

test("Gateway Security model: cert status tones and Tailscale peer sorting", () => {
  assert.equal(
    certStatusMeta({
      domain: "ok.example.test",
      issuer: "CA",
      notBefore: 0,
      notAfter: 1,
      daysLeft: 60,
      status: "ok",
    }).tone,
    "ok",
  );
  assert.equal(
    certStatusMeta({
      domain: "warn.example.test",
      issuer: "CA",
      notBefore: 0,
      notAfter: 1,
      daysLeft: 9,
      status: "warn",
    }).tone,
    "warn",
  );
  assert.equal(
    certStatusMeta({
      domain: "exp.example.test",
      issuer: "CA",
      notBefore: 0,
      notAfter: 1,
      daysLeft: 0,
      status: "expired",
    }).tone,
    "bad",
  );

  const sorted = sortTailscalePeers([
    { hostName: "offline-box", ip: "100.64.0.4", online: false, direct: false },
    { hostName: "relay-phone", ip: "100.64.0.3", online: true, direct: false, relay: "hkg" },
    { hostName: "direct-mac", ip: "100.64.0.2", online: true, direct: true },
  ]);
  assert.deepEqual(
    sorted.map((p) => p.hostName),
    ["direct-mac", "relay-phone", "offline-box"],
  );
  assert.equal(peerLinkMeta(sorted[0]).tone, "ok");
  assert.equal(peerLinkMeta(sorted[1]).tone, "warn");
  assert.ok(peerLinkMeta(sorted[1]).label.includes("HKG"));
  assert.equal(peerLinkMeta(sorted[2]).tone, "muted");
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
