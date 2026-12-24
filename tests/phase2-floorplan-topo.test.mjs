import test from "node:test";
import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";
import { createLiveBaseSnapshot } from "../src/engine/liveAdapter.ts";

function makeSampleLayout() {
  return {
    version: 1,
    widthMm: 8000,
    heightMm: 6000,
    outline: [
      [0, 0],
      [8000, 0],
      [8000, 6000],
      [0, 6000],
    ],
    rooms: [
      {
        id: "room-a",
        name: "Zone A",
        poly: [
          [0, 0],
          [4000, 0],
          [4000, 6000],
          [0, 6000],
        ],
        labelPos: [2000, 3000],
        probePos: [2000, 3000],
        tint: "living",
      },
      {
        id: "room-b",
        name: "Zone B",
        poly: [
          [4000, 0],
          [8000, 0],
          [8000, 6000],
          [4000, 6000],
        ],
        labelPos: [6000, 3000],
        probePos: [6000, 3000],
        tint: "bedroom",
      },
    ],
    walls: [{ x1: 4000, y1: 0, x2: 4000, y2: 6000, kind: "partition" }],
    defaultApPins: { "ap-main": { x: 5800, y: 2800 } },
    hostPin: { x: 5200, y: 2600, label: "EQ13" },
    modemPin: { x: 4600, y: 2400, label: "ONT" },
  };
}

function makeSpatialPayload() {
  return {
    ok: true,
    source: "ha-recorder",
    updatedAt: 1700000000,
    haUrl: "https://ha.example.invalid",
    routerLedOn: true,
    devices: [
      {
        id: "door-entry",
        name: "Entry Door",
        kind: "door",
        roomId: "room-a",
        xMm: 400,
        yMm: 5400,
        state: "on",
        active: true,
        illumination: "Dark",
      },
      {
        id: "light-a",
        name: "Ceiling Lamp",
        kind: "light",
        roomId: "room-a",
        state: "on",
        active: true,
      },
      {
        id: "light-b",
        name: "Desk Lamp",
        kind: "light",
        roomId: "room-b",
        state: "off",
        active: false,
      },
      {
        id: "plug-heater",
        name: "Space Heater",
        kind: "power-plug",
        roomId: "room-b",
        xMm: 6200,
        yMm: 4200,
        state: "on",
        active: true,
        powerW: 1650,
        tempC: 42.5,
        energyKwh: 3.4,
        warnPower: true,
      },
      {
        id: "kettle-active",
        name: "Smart Kettle",
        kind: "appliance",
        roomId: "room-a",
        xMm: 1400,
        yMm: 1200,
        state: "heating",
        active: true,
        leftTime: "08m",
      },
      {
        id: "cooker-idle",
        name: "Idle Cooker",
        kind: "appliance",
        roomId: "room-a",
        xMm: 1800,
        yMm: 1200,
        state: "idle",
        active: false,
      },
      {
        id: "speaker-playing",
        name: "Smart Speaker",
        kind: "speaker",
        roomId: "room-b",
        xMm: 6800,
        yMm: 1400,
        state: "playing",
        active: true,
      },
    ],
    batteries: [
      { id: "bat-1", entityId: "sensor.door_bat", name: "Door Sensor", batteryPct: 14, low: true },
      { id: "bat-2", entityId: "sensor.temp_bat", name: "Temp Sensor", batteryPct: 86, low: false },
    ],
  };
}

test("Phase 2 floorplan spatial layer, special topology nodes, EQ13 24h trends, and router badges", async (t) => {
  const vite = await createServer({
    configFile: false,
    appType: "custom",
    optimizeDeps: { noDiscovery: true },
    esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
  t.after(() => vite.close());

  const fpCalc = await vite.ssrLoadModule("/src/features/topology/floorplan/floorplanCalc.ts");
  const fpControls = await vite.ssrLoadModule("/src/features/topology/floorplan/FloorplanControls.tsx");
  const fpCanvas = await vite.ssrLoadModule("/src/features/topology/floorplan/FloorplanSvgCanvas.tsx");
  const fpPanel = await vite.ssrLoadModule("/src/features/topology/floorplan/FloorplanSpatialPanel.tsx");
  const rfCal = await vite.ssrLoadModule("/src/engine/rfCalibration.ts");
  const topoTypes = await vite.ssrLoadModule("/src/features/topology/topologyTypes.ts");
  const topoBuild = await vite.ssrLoadModule("/src/features/topology/topologyBuilders.ts");
  const topoOverlay = await vite.ssrLoadModule("/src/features/topology/TopologyNodeOverlay.tsx");
  const mobileTopo = await vite.ssrLoadModule("/src/components/observe/MobileTopologyTree.tsx");
  const trendMod = await vite.ssrLoadModule("/src/components/eq13/EQ13TrendStrip.tsx");
  const gwCardMod = await vite.ssrLoadModule("/src/components/eq13/GatewayRouterCard.tsx");
  const glyphMod = await vite.ssrLoadModule("/src/components/HardwareGlyph.tsx");

  await t.test("floorplan layout parses optional hostPin & modemPin and spatial helpers resolve coords", () => {
    const raw = makeSampleLayout();
    const parsed = fpCalc.parseFloorplanLayout(raw);
    assert.ok(parsed);
    assert.deepEqual(parsed.hostPin, { x: 5200, y: 2600, label: "EQ13" });
    assert.deepEqual(parsed.modemPin, { x: 4600, y: 2400, label: "ONT" });

    // Invalid optional pins are safely ignored without rejecting the layout.
    const parsedBadPins = fpCalc.parseFloorplanLayout({ ...raw, hostPin: { x: "bad" }, modemPin: null });
    assert.ok(parsedBadPins);
    assert.equal(parsedBadPins.hostPin, undefined);
    assert.equal(parsedBadPins.modemPin, undefined);

    const spatial = makeSpatialPayload();
    const grouped = fpCalc.groupSpatialDevices(spatial.devices);
    assert.equal(grouped.doors.length, 1);
    assert.equal(grouped.lights.length, 2);
    assert.equal(grouped.powerClimates.length, 1);
    assert.equal(grouped.appliances.length, 2);
    assert.equal(grouped.speakers.length, 1);
    assert.equal(grouped.litRoomIds.has("room-a"), true);
    assert.equal(grouped.litRoomIds.has("room-b"), false);

    // Explicit xMm/yMm takes precedence; roomId falls back to room.probePos.
    assert.deepEqual(fpCalc.resolveSpatialDevicePos(spatial.devices[0], parsed), { x: 400, y: 5400 });
    assert.deepEqual(fpCalc.resolveSpatialDevicePos(spatial.devices[1], parsed), { x: 2000, y: 3000 });
  });

  await t.test("floorplan controls, SVG spatial overlay, BE3600 primary glyph, host/modem pins, and spatial panel", () => {
    const rfCtrlHtml = renderToStaticMarkup(
      createElement(fpControls.FloorplanControls, {
        viewMode: "browse",
        layerMode: "rf",
        onLayerModeChange: () => {},
        walkTestEnabled: false,
        heatBand: "5g",
        onHeatBandChange: () => {},
        isMoved: false,
        onResetPins: () => {},
        onSwitchViewMode: () => {},
        capturing: false,
        surveyFeedback: null,
        surveyCount: 0,
        onClearSurveys: () => {},
        needManualClient: false,
        surveyClientMac: "",
        onSelectSurveyClient: () => {},
        surveyClientOptions: [],
      }),
    );
    assert.match(rfCtrlHtml, /信号热力/);
    assert.match(rfCtrlHtml, /空间实景/);
    assert.match(rfCtrlHtml, /2\.4G/);

    const spatialCtrlHtml = renderToStaticMarkup(
      createElement(fpControls.FloorplanControls, {
        viewMode: "browse",
        layerMode: "spatial",
        onLayerModeChange: () => {},
        walkTestEnabled: false,
        heatBand: "5g",
        onHeatBandChange: () => {},
        isMoved: false,
        onResetPins: () => {},
        onSwitchViewMode: () => {},
        capturing: false,
        surveyFeedback: null,
        surveyCount: 0,
        onClearSurveys: () => {},
        needManualClient: false,
        surveyClientMac: "",
        onSelectSurveyClient: () => {},
        surveyClientOptions: [],
      }),
    );
    assert.match(spatialCtrlHtml, /空间实景/);
    assert.doesNotMatch(spatialCtrlHtml, /2\.4G/);

    const layout = fpCalc.parseFloorplanLayout(makeSampleLayout());
    const metrics = fpCalc.computeStageMetrics(layout);
    const apNodes = [
      {
        id: "ap-main",
        name: "Main Wi-Fi 7",
        model: "Wi-Fi 7 2.5G",
        location: "Zone B",
        ip: "192.0.2.1",
        mac: "02:00:00:00:00:01",
        backhaul: "wired",
        channel5g: "40",
        channel24g: "6",
        clients5g: 4,
        clients24g: 5,
        clientsIot: 0,
        clientsWired: 2,
        online: true,
      },
    ];
    const apPins = [{ id: "ap-main", x: 5800, y: 2800, txBoost: 2 }];
    const field5g = rfCal.buildCalibratedBandField("5g", apPins, layout.walls, layout.rooms, [], 31, "ap-main", {
      widthMm: layout.widthMm,
      heightMm: layout.heightMm,
    });
    const field24g = rfCal.buildCalibratedBandField("2.4g", apPins, layout.walls, layout.rooms, [], 28, "ap-main", {
      widthMm: layout.widthMm,
      heightMm: layout.heightMm,
    });

    const spatial = makeSpatialPayload();
    const canvasHtml = renderToStaticMarkup(
      createElement(fpCanvas.FloorplanSvgCanvas, {
        layout,
        metrics,
        ports: [],
        apNodes,
        primaryApId: "ap-main",
        primaryApIsBe3600: true,
        pins: { "ap-main": { x: 5800, y: 2800 } },
        layerMode: "spatial",
        spatial,
        heatBand: "5g",
        viewMode: "browse",
        field5g,
        field24g,
        presenceByRoom: {},
        activeSurveys: [],
        capturingAt: null,
        savedNotice: null,
        onPinsChange: () => {},
        onPinsCommit: () => {},
        onCapturePoint: () => {},
        onRemoveSurvey: () => {},
      }),
    );

    // Primary AP renders white 4-antenna BE3600 vector instead of black vertical tower.
    assert.match(canvasHtml, /id="[^"]*hgBe3600Front"/);
    assert.doesNotMatch(canvasHtml, /id="[^"]*hgBe6500Front"/);
    // Optional hostPin (EQ13) & modemPin (ONT) render cleanly.
    assert.match(canvasHtml, /eq13-mini/);
    assert.match(canvasHtml, /id="[^"]*hgOntTop"/);
    // Heatmap canvas fades out in spatial layer.
    assert.match(canvasHtml, /opacity-0/);
    // Active room receives warm amber wash; open door shows warning pill; power plug shows metrics; idle appliance stays hidden!
    assert.match(canvasHtml, /rgba\(251, 191, 36, 0\.16\)/);
    assert.match(canvasHtml, /门未关/);
    assert.match(canvasHtml, /1650W \/ 43°C \/ 3\.4kWh/);
    assert.match(canvasHtml, /Smart Kettle/);
    assert.match(canvasHtml, /Smart Speaker/);
    assert.doesNotMatch(canvasHtml, /Idle Cooker/);
    assert.doesNotMatch(canvasHtml, /Desk Lamp/);

    const panelHtml = renderToStaticMarkup(createElement(fpPanel.FloorplanSpatialPanel, { spatial, layout }));
    assert.match(panelHtml, /https:\/\/ha\.example\.invalid/);
    assert.match(panelHtml, /Home Assistant/);
    assert.match(panelHtml, /Entry Door/);
    assert.match(panelHtml, /Ceiling Lamp/);
    assert.match(panelHtml, /Space Heater/);
    assert.match(panelHtml, /1650 W/);
    assert.match(panelHtml, /Door Sensor/);
    assert.match(panelHtml, /14%/);
  });

  await t.test("special topology role nodes render dedicated branch & deduplicate from regular clients on desktop and mobile", () => {
    const accelGlyph = renderToStaticMarkup(
      createElement(glyphMod.HardwareGlyph, { kind: "game-accelerator", size: "md" }),
    );
    assert.match(accelGlyph, /id="[^"]*hgAccelTop"/);

    const base = createLiveBaseSnapshot();
    const specialNodes = [
      {
        id: "accel-box",
        name: "Game Side-Router",
        role: "game-accelerator",
        label: "Console Accelerator",
        ip: "192.0.2.2",
        mac: "02:00:00:00:00:02",
        online: true,
        latencyMs: 2.3,
      },
    ];
    const clients = [
      {
        id: "c-accel",
        name: "Game Side-Router",
        hostname: "accel",
        model: "SideRouter",
        mac: "02:00:00:00:00:02",
        ip: "192.0.2.2",
        fixedIp: true,
        localDns: "",
        zone: "internal",
        band: "wired",
        kind: "router-ap",
        online: true,
        historyRx: [],
        policy: "direct",
        topApps: [],
        blockedAdsToday: 0,
      },
      {
        id: "c-laptop",
        name: "Work Laptop",
        hostname: "laptop",
        model: "Laptop",
        mac: "02:00:00:00:00:09",
        ip: "192.0.2.9",
        fixedIp: false,
        localDns: "",
        zone: "internal",
        band: "wired",
        kind: "laptop",
        online: true,
        historyRx: [],
        policy: "rule",
        topApps: [],
        blockedAdsToday: 0,
      },
    ];

    const deduped = topoTypes.dedupeSpecialNodeClients(clients, specialNodes);
    assert.deepEqual(
      deduped.map((c) => c.id),
      ["c-laptop"],
    );

    const snap = {
      ...base,
      platformMode: "fnos-linux",
      capabilities: {
        ...base.capabilities,
        platformMode: "fnos-linux",
        chassisProfile: "beelink-eq13",
        topologyMode: "dual-node",
        gatewayRouter: true,
      },
      router: { ...base.router, hostIp: "192.0.2.201" },
      gatewayRouter: {
        provider: "miwifi",
        model: "Wi-Fi 7 2.5G",
        ip: "192.0.2.1",
        online: true,
        authenticated: true,
        authState: "ok",
        ipv6Enabled: true,
      },
      clients,
      specialNodes,
    };

    const grouped = topoTypes.groupTopologyClients(clients, "type");
    const graph = topoBuild.buildHorizontalGraph({
      snap,
      groupBy: "type",
      livingGroups: grouped.livingGroups,
      wiredDirect: grouped.wiredDirect,
      bedroomClients: grouped.bedroomClients,
      onlineCount: clients.length,
      collapsed: { gateway: false, "router-wired": false },
      narrow: false,
      orientation: "horizontal",
    });

    const specialTopoNode = graph.nodes.find((n) => n.id === "special-accel-box");
    assert.ok(specialTopoNode, "special node must be mounted as dedicated topology node");
    assert.equal(specialTopoNode.kind, "game-accelerator");
    assert.equal(specialTopoNode.latencyMs, 2.3);
    // Regular client matching special node IP/MAC must NOT also be emitted as a leaf.
    assert.equal(graph.nodes.some((n) => n.id === "c-accel"), false);
    assert.equal(graph.nodes.some((n) => n.id === "c-laptop"), true);
    assert.equal(graph.edges.some((e) => e.id === "e-gw-special-accel-box"), true);

    const overlayHtml = renderToStaticMarkup(
      createElement(topoOverlay.TopologyNodeOverlay, {
        nodes: graph.nodes,
        ports: [],
        collapsed: {},
        forceExpandSsids: false,
        narrow: false,
        orientation: "horizontal",
        zoom: 1,
        spot: null,
        onToggleCollapse: () => {},
        onSelectClient: () => {},
      }),
    );
    assert.match(overlayHtml, /Game Side-Router/);
    assert.match(overlayHtml, /Console Accelerator/);
    assert.match(overlayHtml, /2 ms/);

    const mobileHtml = renderToStaticMarkup(
      createElement(mobileTopo.MobileTopologyTree, {
        snap,
        groupBy: "type",
        bandFilter: "all",
        query: "",
        onSelectClient: () => {},
      }),
    );
    assert.match(mobileHtml, /Game Side-Router/);
    assert.match(mobileHtml, /Console Accelerator/);
    assert.match(mobileHtml, /2 ms/);
    assert.match(mobileHtml, /id="[^"]*hgAccelTop"/);
  });

  await t.test("EQ13TrendStrip sparkline math & rendering and GatewayRouterCard read-only LED/Guest badges", () => {
    // 1-point bootstrap ring produces valid horizontal SVG path; empty produces empty strings.
    assert.deepEqual(trendMod.buildSparklinePath([], 136, 38), { line: "", area: "" });
    const single = trendMod.buildSparklinePath([48], 136, 38, 25, 70);
    assert.match(single.line, /^M 0 \d+\.\d L 136 \d+\.\d$/);
    assert.doesNotMatch(single.line, /NaN|Infinity/);

    const emptyHtml = renderToStaticMarkup(createElement(trendMod.EQ13TrendStrip, { initialPoints: [] }));
    assert.equal(emptyHtml, "");

    const points = [
      { ts: 1700000000, cpuTempC: 46, nvme1TempC: 35, nvme2TempC: 37, cpuPct: 14, memPct: 42, diskReadMBs: 1.2, diskWriteMBs: 0.4 },
      { ts: 1700000120, cpuTempC: 54, nvme1TempC: 39, nvme2TempC: 41, cpuPct: 28, memPct: 44, diskReadMBs: 12.5, diskWriteMBs: 3.8 },
      { ts: 1700000240, cpuTempC: 50, nvme1TempC: 38, nvme2TempC: 40, cpuPct: 19, memPct: 43, diskReadMBs: 4.1, diskWriteMBs: 1.1 },
    ];
    const trendHtml = renderToStaticMarkup(createElement(trendMod.EQ13TrendStrip, { initialPoints: points }));
    assert.match(trendHtml, /CPU 温度/);
    assert.match(trendHtml, /NVMe 温度/);
    assert.match(trendHtml, /CPU \/ 内存/);
    assert.match(trendHtml, /磁盘 I\/O/);
    assert.match(trendHtml, /50°C/);
    assert.match(trendHtml, /峰值 54°/);
    assert.match(trendHtml, /38 \/ 40°C/);
    assert.match(trendHtml, /19% \/ 43%/);
    assert.match(trendHtml, /R 4\.1 \/ W 1\.1/);

    const baseRouter = {
      provider: "miwifi",
      model: "Wi-Fi 7 2.5G Router",
      ip: "192.0.2.1",
      online: true,
      authenticated: true,
      authState: "ok",
      ipv6Enabled: true,
    };

    const plainGw = renderToStaticMarkup(createElement(gwCardMod.GatewayRouterCard, { router: baseRouter }));
    assert.doesNotMatch(plainGw, /指示灯|访客 Wi-Fi/);

    const enrichedGw = renderToStaticMarkup(
      createElement(gwCardMod.GatewayRouterCard, {
        router: { ...baseRouter, ledOn: false, guestWifiEnabled: true, guestWifiSsid: "Guest_Net" },
      }),
    );
    assert.match(enrichedGw, /指示灯/);
    assert.match(enrichedGw, /关闭/);
    assert.match(enrichedGw, /访客 Wi-Fi/);
    assert.match(enrichedGw, /开启 \(Guest_Net\)/);
  });
});
