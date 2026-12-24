import test from "node:test";
import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";
import { createLiveBaseSnapshot } from "../src/engine/liveAdapter.ts";

function makeEQ13Capabilities() {
  return {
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
}

function makeEQ13Snapshot() {
  const base = createLiveBaseSnapshot();
  return {
    ...base,
    freshness: "live",
    sampledAt: Date.now(),
    platformMode: "fnos-linux",
    capabilities: makeEQ13Capabilities(),
    router: {
      ...base.router,
      model: "Beelink EQ13",
      cpuModel: "Intel N100 (4C / 4T)",
      osVersion: "Debian 12 / fnOS",
      kernelVersion: "6.12.18",
      gatewayIp: "192.0.2.1",
      hostIp: "192.0.2.201",
      uptimeSec: 94200,
      cpuLoadPct: 18.4,
      cpuCores: [16, 22, 14, 21],
      memUsedGb: 6.4,
      memTotalGb: 16.0,
      tempC: 48,
      cpuPowerW: 5.8,
      fanRpm: undefined,
      fan: undefined,
      conntrackCount: undefined,
      thermalSensors: [
        { id: "cpu-pkg", label: "CPU Package", driver: "coretemp", tempC: 48, subTemps: [46, 48, 47, 45] },
        { id: "gpu-i915", label: "Intel UHD (i915)", driver: "i915", tempC: 46 },
        { id: "ram-spd5118", label: "DDR5 SO-DIMM", driver: "spd5118", tempC: 41, maxC: 55 },
        { id: "wifi-ax201", label: "Intel AX201", driver: "iwlwifi_1", tempC: 39 },
        { id: "nvme0", label: "NVMe 0 (/vol1)", driver: "nvme", tempC: 38, subTemps: [38, 41] },
        { id: "nvme1", label: "NVMe 1 (/vol2)", driver: "nvme", tempC: 36, subTemps: [36, 39] },
      ],
      hardwareIo: {
        usb2Slots: [
          { portLabel: "USB2-R", state: "empty" },
          { portLabel: "USB2-2", state: "empty" },
        ],
        usb3Slots: [
          { portLabel: "USB3-R1", state: "empty" },
          { portLabel: "USB3-R2", state: "empty" },
        ],
        usbSlots: [
          { portLabel: "USB3-F", state: "empty" },
          { portLabel: "USB-C", state: "empty" },
          { portLabel: "USB3-R1", state: "empty" },
          { portLabel: "USB3-R2", state: "empty" },
          { portLabel: "USB2-R", state: "empty" },
        ],
        usbDevices: [],
        hdmi: "disconnected",
        hdmi2: "disconnected",
        dp: "unknown",
        console: "",
        bluetooth: {
          present: true,
          hci: "hci0",
          vendorId: "8087",
          productId: "0026",
          name: "Intel AX201 Bluetooth",
          powered: true,
        },
        wifiAdapter: {
          iface: "wlo1",
          driver: "iwlwifi",
          operstate: "down",
          tempC: 39,
        },
      },
    },
    ports: [
      {
        id: "enp1s0",
        nicName: "enp1s0",
        role: "LAN",
        label: "LAN1 (enp1s0)",
        zone: "internal",
        vlanLabel: "2.5GbE",
        status: "down",
        speedMbps: 0,
        duplex: "--",
        crcErrors: 0,
        linkFlaps: 0,
      },
      {
        id: "enp2s0",
        nicName: "enp2s0",
        role: "UPLINK",
        label: "LAN2 (enp2s0)",
        connectedTo: "Main Router (192.0.2.1)",
        zone: "internal",
        vlanLabel: "enp2s0-ovs",
        status: "up-2.5g",
        speedMbps: 2500,
        duplex: "Full",
        ratesValid: true,
        rxMbps: 142.5,
        txMbps: 18.4,
        crcErrors: 0,
        linkFlaps: 0,
      },
    ],
    storage: [
      {
        id: "vol1",
        smartId: "vol1",
        physicalDev: "nvme0n1",
        driveBus: "nvme",
        backingChain: ["dm-0", "md0", "nvme0n1"],
        name: "NVMe Vol 1",
        model: "NVMe-512G",
        busType: "Built-in",
        interface: "M.2 NVMe",
        mountPoint: "/vol1",
        filesystem: "btrfs",
        role: "Data",
        totalGb: 413,
        usedGb: 120,
        tempC: 38,
        readMBs: 12.4,
        writeMBs: 4.1,
        state: "active",
      },
      {
        id: "vol2",
        smartId: "vol2",
        physicalDev: "nvme1n1",
        driveBus: "nvme",
        backingChain: ["dm-1", "md1", "nvme1n1"],
        name: "NVMe Vol 2",
        model: "NVMe-1TB",
        busType: "Built-in",
        interface: "M.2 NVMe",
        mountPoint: "/vol2",
        filesystem: "btrfs",
        role: "Media",
        totalGb: 932,
        usedGb: 310,
        tempC: 36,
        readMBs: 2.0,
        writeMBs: 0.5,
        state: "active",
      },
    ],
    gatewayRouter: {
      provider: "miwifi",
      model: "Wi-Fi 7 2.5G Router",
      romVersion: "1.0.87",
      ip: "192.0.2.1",
      mac: "02:00:00:00:01:01",
      online: true,
      authenticated: true,
      authState: "ok",
      uptimeSec: 186400,
      memUsedPct: 61,
      memTotalMb: 512,
      onlineClients: 13,
      totalClients: 34,
      wanProto: "dhcp",
      wanIp: "198.51.100.2",
      wanGateway: "198.51.100.1",
      wanUpMbps: 12.4,
      wanDownMbps: 148.2,
      ipv6Enabled: true,
      ports: [
        { index: 1, label: "1", role: "wan", maxSpeedMbps: 1000, speedMbps: 1000, linkUp: true, peerName: "Modem" },
        { index: 2, label: "2", role: "lan", maxSpeedMbps: 1000, linkUp: false },
        { index: 3, label: "3", role: "lan", maxSpeedMbps: 1000, linkUp: false },
        { index: 4, label: "4 (2.5G)", role: "lan", maxSpeedMbps: 2500, speedMbps: 2500, linkUp: true, peerName: "Beelink EQ13" },
      ],
    },
  };
}

test("Beelink EQ13 digital twin projection, honesty, and switching guarantees", async (t) => {
  const vite = await createServer({
    configFile: false,
    appType: "custom",
    optimizeDeps: { noDiscovery: true },
    esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
  t.after(() => vite.close());

  const orbit = await vite.ssrLoadModule("/src/components/eq13/useEQ13Orbit.ts");
  const eq13Chassis = await vite.ssrLoadModule("/src/components/eq13/EQ13Chassis.tsx");
  const eq13Defs = await vite.ssrLoadModule("/src/components/eq13/EQ13Defs.tsx");
  const eq13Exploded = await vite.ssrLoadModule("/src/components/eq13/EQ13ExplodedView.tsx");
  const eq13Twin = await vite.ssrLoadModule("/src/components/eq13/EQ13ChassisTwin.tsx");
  const eq13Router = await vite.ssrLoadModule("/src/components/eq13/GatewayRouterCard.tsx");
  const switcher = await vite.ssrLoadModule("/src/components/ChassisTwinSwitch.tsx");
  const glyphMod = await vite.ssrLoadModule("/src/components/HardwareGlyph.tsx");
  const leadMod = await vite.ssrLoadModule("/src/components/ChassisLead.tsx");
  const portsMod = await vite.ssrLoadModule("/src/features/hardware/HardwarePortsSection.tsx");
  const thermalMod = await vite.ssrLoadModule("/src/features/hardware/HardwareThermalSection.tsx");
  const specsMod = await vite.ssrLoadModule("/src/features/hardware/HardwareSpecsCard.tsx");

  await t.test("exact 126x126x39mm proportions and fixed orthographic pitch invariance (< 1e-6 drift, zero clipping)", () => {
    const { eq13Shell, stableEQ13OrbitScale, frameEQ13Pose, projectEQ13Cord } = orbit;
    assert.equal(eq13Shell.width, 630);
    assert.equal(eq13Shell.depth, 630);
    assert.equal(eq13Shell.height, 195);
    assert.ok(Math.abs(eq13Shell.height / eq13Shell.width - 39 / 126) < 1e-4);

    for (const [w, h] of [
      [260, 260],
      [342, 210],
      [460, 260],
    ]) {
      const locked = stableEQ13OrbitScale(w, h, true);
      const baseSpanRear =
        frameEQ13Pose({ yaw: 0, pitch: 0 }, w, h, { fixedScale: locked, orthographic: true }).project(
          eq13Shell.flatSpan / 2,
          0,
          eq13Shell.depth / 2,
        ).u -
        frameEQ13Pose({ yaw: 0, pitch: 0 }, w, h, { fixedScale: locked, orthographic: true }).project(
          -eq13Shell.flatSpan / 2,
          0,
          eq13Shell.depth / 2,
        ).u;

      for (const pitch of [0, 10, 20, 35, 60, 75, 90]) {
        const frame = frameEQ13Pose({ yaw: 0, pitch }, w, h, { fixedScale: locked, orthographic: true });
        assert.doesNotMatch(frame.transform, /perspective\(/, "interactive EQ13 orbit must be strictly orthographic");
        assert.equal(frame.x, 0);
        assert.equal(frame.y, 0);
        assert.equal(frame.scale, locked);

        const right = frame.project(eq13Shell.flatSpan / 2, 0, eq13Shell.depth / 2);
        const left = frame.project(-eq13Shell.flatSpan / 2, 0, eq13Shell.depth / 2);
        assert.equal(right.divisor, 1);
        assert.equal(left.divisor, 1);
        assert.ok(Math.abs(right.u - left.u - baseSpanRear) < 1e-6, `panel width drifted at pitch=${pitch}`);
      }

      // Verify zero clipping of body corners and AC-C8 / LAN cords at all yaw x pitch angles.
      for (let yaw = 0; yaw < 360; yaw += 15) {
        for (const pitch of [0, 20, 45, 60, 75, 90]) {
          const { project, x, y } = frameEQ13Pose({ yaw, pitch }, w, h, { fixedScale: locked, orthographic: true });
          const fits = (u, v) => {
            assert.ok(
              Math.abs(x + u * locked) <= w / 2 + 0.5 && Math.abs(y + v * locked) <= h / 2 + 0.5,
              `${w}x${h} yaw=${yaw} pitch=${pitch}: projected point (${u}, ${v}) clips stage`,
            );
          };
          for (const dx of [-eq13Shell.width / 2, eq13Shell.width / 2]) {
            for (const dy of [-eq13Shell.height / 2, eq13Shell.height / 2]) {
              for (const dz of [-eq13Shell.depth / 2, eq13Shell.depth / 2]) {
                const c = project(dx, dy, dz);
                fits(c.u, c.v);
              }
            }
          }
          const c8Base = [200, 34.5, eq13Shell.depth / 2 + 56];
          const start = project(...c8Base);
          const cord = projectEQ13Cord(project, ...c8Base, 1, 16);
          assert.match(cord.d, /^M0,0C/);
          assert.doesNotMatch(cord.d, /NaN|Infinity/);
          fits(start.u + cord.end[0], start.v + cord.end[1]);
        }
      }
    }

    // Static thumbnail keeps fitted perspective (lens = 2600px).
    const thumb = frameEQ13Pose({ yaw: -22, pitch: 21 }, 212, 124, { withLeads: true, orthographic: false });
    assert.match(thumb.transform, /perspective\(/);
  });

  await t.test("host-mode port direction & ChassisLead ac-c8 / hostMode flow semantics", () => {
    const { portDirections } = portsMod;
    // Legacy router mode (hostMode = false): LAN swaps RX/TX; WAN stays direct.
    assert.deepEqual(portDirections("LAN", 80, 12, false), { up: 80, down: 12 });
    assert.deepEqual(portDirections("WAN1", 80, 12, false), { up: 12, down: 80 });
    // Host mode (Beelink EQ13 dual-node) OR UPLINK role: NEVER swaps TX/RX.
    assert.deepEqual(portDirections("UPLINK", 142.5, 18.4, false), { up: 18.4, down: 142.5 });
    assert.deepEqual(portDirections("LAN", 142.5, 18.4, true), { up: 18.4, down: 142.5 });
    assert.deepEqual(portDirections("UPLINK", 142.5, 18.4, true), { up: 18.4, down: 142.5 });

    const c8Html = renderToStaticMarkup(
      createElement(leadMod.ChassisLead, {
        id: "AC-C8",
        kind: "ac-c8",
        x: 460,
        y: 132,
        spread: 16,
        plugged: true,
        hostMode: true,
        origin: orbit.EQ13_LEAD_ORIGIN,
      }),
    );
    assert.match(c8Html, /data-kind="ac-c8" data-plugged="true" data-port="AC-C8"/);

    const hostRj45 = renderToStaticMarkup(
      createElement(leadMod.ChassisLead, {
        id: "LAN2",
        kind: "rj45",
        x: 378,
        y: 132,
        spread: -4,
        plugged: true,
        hostMode: true,
        origin: orbit.EQ13_LEAD_ORIGIN,
        rxMbps: 142.5,
        txMbps: 18.4,
      }),
    );
    assert.match(hostRj45, /bk-cord-in" data-flow="down"/);
    assert.match(hostRj45, /bk-cord-out" data-flow="up"/);
  });

  await t.test("EQ13 chassis, defs, 4-layer exploded view, thermal honesty, and companion router card render cleanly", () => {
    const snap = makeEQ13Snapshot();
    const defsHtml = renderToStaticMarkup(createElement(eq13Defs.EQ13Defs));
    assert.match(defsHtml, /id="eq13-top"/);
    assert.match(defsHtml, /id="eq13-grain"/);

    const twinHtml = renderToStaticMarkup(createElement(eq13Twin.EQ13ChassisTwin, { snap, feed: "live" }));
    assert.match(twinHtml, /Beelink EQ13/);
    assert.match(twinHtml, /data-kind="ac-c8" data-plugged="true"/);
    assert.match(twinHtml, /data-port="LAN1"/);
    assert.match(twinHtml, /data-port="LAN2"/);
    assert.match(twinHtml, /class="bk-activity"/);
    assert.doesNotMatch(twinHtml, /0 RPM|FanControl|BKHD H31XF-N150/);

    const thumbHtml = renderToStaticMarkup(
      createElement(eq13Chassis.EQ13Chassis, { size: 212, leads: true, ports: snap.ports, router: snap.router }),
    );
    assert.match(thumbHtml, /eq13-mini/);
    assert.doesNotMatch(thumbHtml, /tabindex="0"|eq13-drawing/);

    const expHtml = renderToStaticMarkup(
      createElement(eq13Exploded.EQ13ExplodedView, {
        router: snap.router,
        storage: snap.storage,
        ports: snap.ports,
        io: snap.router.hardwareIo,
        online: true,
        exploded: true,
        selected: "storage",
        onSelect: () => {},
      }),
    );
    assert.match(expHtml, /eq13-layer-unibody/);
    assert.match(expHtml, /eq13-layer-board/);
    assert.match(expHtml, /eq13-layer-storage/);
    assert.match(expHtml, /eq13-layer-base/);
    assert.match(expHtml, /85W PSU/);
    assert.match(expHtml, /NVMe 0/);
    assert.match(expHtml, /NVMe 1/);
    assert.doesNotMatch(expHtml, /FanRotor|0 RPM/);

    const thermalHtml = renderToStaticMarkup(
      createElement(thermalMod.HardwareThermalSection, {
        snap,
        fan: undefined,
        nvmeDrive: snap.storage[0],
        compact: false,
      }),
    );
    assert.match(thermalHtml, /CPU Package/);
    assert.match(thermalHtml, /Intel UHD \(i915\)/);
    assert.match(thermalHtml, /DDR5 SO-DIMM/);
    assert.match(thermalHtml, /NVMe 1/);
    assert.match(thermalHtml, /NVMe 2/);
    assert.match(thermalHtml, /5\.8W/);
    assert.doesNotMatch(thermalHtml, /u5-pwm-grad|满速|0 RPM/);

    const specsHtml = renderToStaticMarkup(
      createElement(specsMod.HardwareSpecsCard, {
        snap,
        fan: undefined,
        nvmeDrive: snap.storage[0],
        compact: false,
      }),
    );
    assert.match(specsHtml, /Beelink MSC 2\.0 \(EC\)/);
    assert.match(specsHtml, /Intel I226-V × 2 \(2\.5GbE\)/);
    assert.match(specsHtml, /HDMI 2/);
    assert.doesNotMatch(specsHtml, /ITE IT8784E|Intel I226-V × 6|DisplayPort|ttyS0|Conntrack/);

    const gwHtml = renderToStaticMarkup(
      createElement(eq13Router.GatewayRouterCard, { router: snap.gatewayRouter }),
    );
    assert.match(gwHtml, /Wi-Fi 7 2\.5G Router/);
    assert.match(gwHtml, /198\.51\.100\.2/);
    assert.match(gwHtml, /P4 LAN/);
    assert.match(gwHtml, /2\.5G/);

    // Degraded gateway router state displays honest inline notice.
    const degradedGwHtml = renderToStaticMarkup(
      createElement(eq13Router.GatewayRouterCard, {
        router: { ...snap.gatewayRouter, authenticated: false, authState: "unconfigured", degraded: true },
      }),
    );
    assert.match(degradedGwHtml, /未配置/);
  });

  await t.test("ChassisTwinSwitch and ChassisThumbnailSwitch dispatch EQ13 vs legacy N150 cleanly", () => {
    const eq13Snap = makeEQ13Snapshot();
    const n150Snap = createLiveBaseSnapshot();

    const eq13Out = renderToStaticMarkup(createElement(switcher.ChassisTwinSwitch, { snap: eq13Snap, feed: "live" }));
    assert.match(eq13Out, /eq13-drawing/);
    assert.doesNotMatch(eq13Out, /BKHD H31XF-N150/);

    const n150Out = renderToStaticMarkup(createElement(switcher.ChassisTwinSwitch, { snap: n150Snap, feed: "live" }));
    assert.match(n150Out, /BKHD H31XF-N150/);
    assert.doesNotMatch(n150Out, /eq13-drawing/);

    const eq13Thumb = renderToStaticMarkup(
      createElement(switcher.ChassisThumbnailSwitch, { chassisProfile: "beelink-eq13", size: 212, leads: true }),
    );
    assert.match(eq13Thumb, /eq13-mini/);

    const n150Thumb = renderToStaticMarkup(
      createElement(switcher.ChassisThumbnailSwitch, { chassisProfile: "n150-6port", size: 212, leads: true }),
    );
    assert.match(n150Thumb, /bk-mini/);
    assert.doesNotMatch(n150Thumb, /eq13-mini/);

    // Bespoke 3D-projected 10G EPON optical modem glyph renders horizontal slab, 2 antennas, SC/APC green boot & 5 LEDs.
    const modemHtml = renderToStaticMarkup(
      createElement(glyphMod.HardwareGlyph, { kind: "modem-ont", size: "md" }),
    );
    assert.match(modemHtml, /id="[^"]*hgOntTop"/);
    assert.match(modemHtml, /fill="#16a34a"/);
    assert.match(modemHtml, /stroke="#eab308"/);
    assert.equal(modemHtml.match(/fill="url\(#[^"]*hgOntPaddle\)"/g)?.length, 2);
  });
});
