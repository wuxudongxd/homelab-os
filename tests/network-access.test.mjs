import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import {
  DEFAULT_FNOS_CAPABILITIES,
  DEFAULT_OPENWRT_CAPABILITIES,
  getVisibleModuleTabs,
} from "../src/engine/capabilities.ts";
import {
  buildRouteUrl,
  normalizeTab,
  parseRouteFromUrl,
} from "../src/hooks/useRouter.ts";
import { api } from "../demo/api.ts";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");

globalThis.window ??= globalThis;
const noopEl = () => ({ setAttribute() {}, toggleAttribute() {}, append() {} });
globalThis.document ??= { querySelector: () => null, createElement: noopEl, body: noopEl() };

test("Network & Remote Access route and topology tab registration", () => {
  assert.equal(normalizeTab("topology", "access"), "access");
  assert.equal(normalizeTab("topology", "flow"), "flow");
  assert.equal(normalizeTab("topology", "floorplan"), "floorplan");
  assert.equal(normalizeTab("topology", "nonexistent"), "flow");

  const parsed = parseRouteFromUrl("/topology", "?tab=access", "");
  assert.deepEqual(parsed, {
    module: "topology",
    tab: "access",
    clientId: null,
    policyMac: "",
  });

  assert.equal(
    buildRouteUrl({ module: "topology", tab: "access", clientId: null, policyMac: "" }),
    "/topology?tab=access",
  );

  for (const caps of [DEFAULT_FNOS_CAPABILITIES, DEFAULT_OPENWRT_CAPABILITIES]) {
    const tabs = getVisibleModuleTabs("topology", caps);
    assert.deepEqual(
      tabs.map((t) => t.id),
      ["flow", "access", "floorplan"],
    );
    assert.equal(tabs[1].label, "网络与远程");
  }
});

test("Demo /api/v1/network/access returns full synthetic contract without personal data", async () => {
  const res = await api(new URL("network/access", "http://demo/api/v1/"));
  assert.equal(res.status, 200);
  const body = await res.json();

  assert.equal(body.ok, true);
  assert.equal(typeof body.updatedAt, "number");
  assert.equal(body.visitor.via, "lan");
  assert.equal(body.architecture.subnetRouting, false);
  assert.equal(body.architecture.publicExposedPorts, 0);
  assert.equal(body.architecture.tailnetLock, true);

  assert.equal(body.tailscale.online, true);
  assert.ok(Array.isArray(body.tailscale.peers) && body.tailscale.peers.length >= 2);
  assert.ok(body.tailscale.peers.some((p) => p.isDerpNode === true));
  assert.ok(body.tailscale.peers.some((p) => p.linkType === "lan-direct"));
  assert.ok(body.tailscale.peers.some((p) => p.linkType === "derp"));
  assert.ok(Array.isArray(body.tailscale.serves) && body.tailscale.serves.length >= 1);

  assert.equal(body.netcheck.available, true);
  assert.equal(body.netcheck.natType, "cone");
  assert.ok(Array.isArray(body.netcheck.regions) && body.netcheck.regions.length >= 3);
  assert.ok(body.netcheck.regions.some((r) => r.custom && r.preferred));

  assert.equal(body.caddy.configured, true);
  assert.ok(Array.isArray(body.caddy.routes) && body.caddy.routes.length >= 3);
  assert.ok(body.caddy.routes.some((r) => r.auth === "sso"));
  assert.ok(body.caddy.routes.some((r) => r.auth === "mixed"));
  assert.ok(Array.isArray(body.certs) && body.certs.length >= 1);
  assert.equal(body.authelia.configured, true);
  assert.equal(body.dns.configured, true);

  const raw = JSON.stringify(body);
  assert.doesNotMatch(raw, /192\.168\.31\./);
  assert.doesNotMatch(raw, /100\.86\./);
  assert.doesNotMatch(raw, /wuxd\.top/i);
  assert.doesNotMatch(raw, /derp-sh/i);
  assert.doesNotMatch(raw, /\u00b7/);
});

test("Overview, Settings, and Policy deduplication and honest gateway-mode invariants", () => {
  const overviewWan = readFileSync(join(root, "src/features/overview/OverviewWanSection.tsx"), "utf8");
  const overviewMobile = readFileSync(join(root, "src/features/overview/OverviewMobile.tsx"), "utf8");
  const settingsBody = readFileSync(join(root, "src/features/settings/SettingsSectionBody.tsx"), "utf8");
  const settingsV5 = readFileSync(join(root, "src/components/v5/SettingsV5.tsx"), "utf8");
  const policyV5 = readFileSync(join(root, "src/components/v5/PolicyV5.tsx"), "utf8");

  for (const [name, src] of [
    ["OverviewWanSection.tsx", overviewWan],
    ["OverviewMobile.tsx", overviewMobile],
    ["SettingsSectionBody.tsx", settingsBody],
    ["SettingsV5.tsx", settingsV5],
    ["PolicyV5.tsx", policyV5],
  ]) {
    assert.doesNotMatch(src, /\u00b7/, `${name} must not contain middle dot separators`);
  }

  assert.ok(overviewWan.includes("HTTPS 网关"), "Overview sidebar exposes deduplicated HTTPS gateway row");
  assert.ok(overviewWan.includes("首选 DERP"), "Overview Tailscale tab surfaces preferred DERP");
  assert.ok(overviewWan.includes("NAT 穿透"), "Overview Tailscale tab surfaces NAT traversal");

  assert.ok(!settingsV5.includes("GatewaySecurityCard"), "SettingsV5 does not duplicate GatewaySecurityCard wall");
  assert.ok(settingsBody.includes("仅网关接入"), "Settings VPN shows honest gateway-only mode");
  assert.ok(settingsBody.includes("子网路由已关闭"), "Settings VPN clarifies subnet routing is disabled");
  assert.ok(settingsBody.includes("前往网络与远程"), "Settings links into Network & Remote Access");

  assert.ok(policyV5.includes("onOpenNetworkAccess"), "PolicyV5 links into Network & Remote Access");
});
