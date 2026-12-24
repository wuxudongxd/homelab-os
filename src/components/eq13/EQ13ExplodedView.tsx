import { tr } from "../../i18n/index.ts";
import { fmtGb } from "../../lib/format";
import type { EthernetPort, HardwareIOTelemetry, NetworkSnapshot, StorageDrive, ThermalSensor } from "../../types/network";
import { findEQ13Drives, findEQ13Port } from "./EQ13Chassis";
import {
  BaseIoLayer,
  MainboardLayer,
  StoragePsuLayer,
  UnibodyCoolingLayer,
  eq13Pt,
} from "./EQ13ExplodedLayers";

export type EQ13ExplodedLayer = "unibody" | "board" | "storage" | "base";

interface EQ13ExplodedProps {
  router: NetworkSnapshot["router"];
  storage: StorageDrive[];
  ports: EthernetPort[];
  io?: HardwareIOTelemetry;
  online: boolean;
  exploded: boolean;
  selected: EQ13ExplodedLayer;
  onSelect: (layer: EQ13ExplodedLayer) => void;
}

function sensorTemp(sensors: ThermalSensor[] | undefined, keys: string[]): number | undefined {
  if (!sensors?.length) return undefined;
  const hit = sensors.find((s) => keys.some((k) => s.id.toLowerCase().includes(k) || s.driver.toLowerCase().includes(k)));
  return typeof hit?.tempC === "number" && Number.isFinite(hit.tempC) ? hit.tempC : undefined;
}

function fmtTemp(c?: number): string {
  return typeof c === "number" && Number.isFinite(c) && c > 0 ? `${Math.round(c)}°C` : "—";
}

function fmtIoRate(v?: number): string {
  if (typeof v !== "number" || !Number.isFinite(v)) return "—";
  return v === 0 ? "0" : v < 0.1 ? "<0.1" : v.toFixed(1);
}

function CalloutTag({
  x,
  y,
  anchorX,
  anchorY,
  align,
  title,
  value,
  sub,
  selected,
}: {
  x: number;
  y: number;
  anchorX: number;
  anchorY: number;
  align: "left" | "right";
  title: string;
  value: string;
  sub: string;
  selected: boolean;
}) {
  const w = 188;
  const h = 50;
  const boxX = align === "right" ? x : x - w;
  const midX = align === "right" ? x : x;
  return (
    <g className="ex-callout">
      <line
        x1={anchorX}
        y1={anchorY}
        x2={midX}
        y2={y + h / 2}
        stroke={selected ? "var(--u5-blue)" : "var(--u5-border-strong)"}
        strokeWidth={selected ? 1.5 : 1}
        strokeDasharray={selected ? undefined : "3 3"}
      />
      <circle cx={anchorX} cy={anchorY} r="3" fill={selected ? "var(--u5-blue)" : "var(--u5-ink-3)"} />
      <rect x={boxX} y={y} width={w} height={h} rx="8" className={`ex-tag-bg ${selected ? "is-selected" : ""}`} />
      <text x={boxX + 10} y={y + 15} className="ex-tag-title">
        {title}
      </text>
      <text x={boxX + 10} y={y + 31} className="ex-tag-val">
        {value}
      </text>
      <text x={boxX + 10} y={y + 44} className="ex-tag-sub">
        {sub}
      </text>
    </g>
  );
}

export function EQ13ExplodedView({
  router,
  storage,
  ports,
  io,
  online,
  exploded,
  selected,
  onSelect,
}: EQ13ExplodedProps) {
  const { nvme0, nvme1 } = findEQ13Drives(storage);
  const sensors = router.thermalSensors;
  const cpuTemp = online ? (sensorTemp(sensors, ["cpu", "coretemp"]) ?? router.tempC) : undefined;
  const gpuTemp = online ? sensorTemp(sensors, ["i915", "gpu"]) : undefined;
  const ramTemp = online ? sensorTemp(sensors, ["spd5118", "ram", "ddr"]) : undefined;
  const wifiTemp = online ? (sensorTemp(sensors, ["iwlwifi", "wifi", "ax201"]) ?? io?.wifiAdapter?.tempC) : undefined;
  const powerW = online ? (router.cpuPowerW ?? router.powerWatts) : undefined;
  const raplW = typeof powerW === "number" ? `${powerW.toFixed(1)}W` : null;
  const lan1 = findEQ13Port(ports, "LAN1");
  const lan2 = findEQ13Port(ports, "LAN2");
  const lan1Up = online && Boolean(lan1?.status.startsWith("up"));
  const lan2Up = online && Boolean(lan2?.status.startsWith("up"));
  const upCount = (lan1Up ? 1 : 0) + (lan2Up ? 1 : 0);
  const usbCount = online ? (io?.usbDevices?.length ?? 0) : 0;

  const Y_UNIBODY = 178;
  const Y_BOARD = 190;
  const Y_STORAGE = 198;
  const Y_BASE = 206;

  const guideCorners: Array<[number, number]> = [
    [0, 0],
    [1, 0],
    [1, 1],
    [0, 1],
  ];

  const layerKeyDown = (layer: EQ13ExplodedLayer) => (e: React.KeyboardEvent<SVGGElement>) => {
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      onSelect(layer);
    }
  };

  return (
    <svg
      viewBox="0 0 760 480"
      className={`bk-exploded-svg eq13-exploded-svg w-full ${exploded ? "is-exploded" : "is-collapsed"}`}
      role="img"
      aria-label="Beelink EQ13"
    >
      <ellipse cx="380" cy="438" rx="190" ry="34" fill="#0b1220" opacity={exploded ? 0.14 : 0.22} className="ex-shadow" />

      {/* Vertical corner alignment guide rails visible when exploded */}
      <g className="ex-guides">
        {guideCorners.map(([u, v], idx) => {
          const topP = eq13Pt(u, v, Y_UNIBODY - 138);
          const botP = eq13Pt(u, v, Y_BASE + 108);
          return (
            <line
              key={idx}
              x1={topP[0]}
              y1={topP[1]}
              x2={botP[0]}
              y2={botP[1]}
              stroke="var(--u5-border-strong)"
              strokeWidth="1"
              strokeDasharray="3 4"
            />
          );
        })}
      </g>

      {/* Layer 4 (Bottom): Baseplate + I/O */}
      <g
        className="ex-layer eq13-layer-base"
        tabIndex={0}
        role="button"
        aria-label={tr("底壳 I/O")}
        aria-pressed={selected === "base"}
        onClick={() => onSelect("base")}
        onKeyDown={layerKeyDown("base")}
      >
        <BaseIoLayer y0={Y_BASE} ports={[lan1, lan2].filter(Boolean) as EthernetPort[]} io={io} online={online} selected={selected === "base"} />
        <CalloutTag
          x={204}
          y={Y_BASE + 24}
          anchorX={eq13Pt(0.08, 0.72, Y_BASE)[0]}
          anchorY={eq13Pt(0.08, 0.72, Y_BASE)[1]}
          align="left"
          title={tr("底壳 I/O")}
          value={`2.5G ${upCount}/2 / USB ${usbCount}`}
          sub={`HDMI1 ${io?.hdmi === "connected" ? tr("已连接") : tr("未连接")} / HDMI2 ${io?.hdmi2 === "connected" ? tr("已连接") : tr("未连接")}`}
          selected={selected === "base"}
        />
      </g>

      {/* Layer 3: Dual M.2 NVMe + Built-in 85W PSU */}
      <g
        className="ex-layer eq13-layer-storage"
        tabIndex={0}
        role="button"
        aria-label={tr("双盘存储")}
        aria-pressed={selected === "storage"}
        onClick={() => onSelect("storage")}
        onKeyDown={layerKeyDown("storage")}
      >
        <StoragePsuLayer y0={Y_STORAGE} nvme0={nvme0} nvme1={nvme1} online={online} selected={selected === "storage"} />
        <CalloutTag
          x={556}
          y={Y_STORAGE + 20}
          anchorX={eq13Pt(0.92, 0.56, Y_STORAGE)[0]}
          anchorY={eq13Pt(0.92, 0.56, Y_STORAGE)[1]}
          align="right"
          title={tr("双盘存储")}
          value={`NVMe0 ${fmtTemp(online ? nvme0?.tempC : undefined)} / NVMe1 ${fmtTemp(online ? nvme1?.tempC : undefined)}`}
          sub={`${nvme0 ? fmtGb(nvme0.usedGb) : "—"} / ${nvme1 ? fmtGb(nvme1.usedGb) : "—"}`}
          selected={selected === "storage"}
        />
      </g>

      {/* Layer 2: Core Mainboard & Chipset */}
      <g
        className="ex-layer eq13-layer-board"
        tabIndex={0}
        role="button"
        aria-label={tr("核心主板")}
        aria-pressed={selected === "board"}
        onClick={() => onSelect("board")}
        onKeyDown={layerKeyDown("board")}
      >
        <MainboardLayer
          y0={Y_BOARD}
          cpuTemp={cpuTemp}
          ramTemp={ramTemp}
          wifiTemp={wifiTemp}
          lan1Up={lan1Up}
          lan2Up={lan2Up}
          selected={selected === "board"}
        />
        <CalloutTag
          x={204}
          y={Y_BOARD + 18}
          anchorX={eq13Pt(0.08, 0.44, Y_BOARD)[0]}
          anchorY={eq13Pt(0.08, 0.44, Y_BOARD)[1]}
          align="left"
          title={tr("核心主板")}
          value={`N100 ${online && typeof router.cpuLoadPct === "number" ? `${router.cpuLoadPct.toFixed(0)}%` : "—"} / ${online && typeof router.memUsedGb === "number" ? `${router.memUsedGb.toFixed(1)}G` : "—"}`}
          sub={`DDR5 ${fmtTemp(ramTemp)} / i915 ${fmtTemp(gpuTemp)}`}
          selected={selected === "board"}
        />
      </g>

      {/* Layer 1 (Top): Unibody Shell & MSC 2.0 Cooling */}
      <g
        className="ex-layer eq13-layer-unibody"
        tabIndex={0}
        role="button"
        aria-label={tr("顶盖散热")}
        aria-pressed={selected === "unibody"}
        onClick={() => onSelect("unibody")}
        onKeyDown={layerKeyDown("unibody")}
      >
        <UnibodyCoolingLayer y0={Y_UNIBODY} cpuTemp={cpuTemp} selected={selected === "unibody"} />
        <CalloutTag
          x={556}
          y={Y_UNIBODY + 12}
          anchorX={eq13Pt(0.92, 0.36, Y_UNIBODY)[0]}
          anchorY={eq13Pt(0.92, 0.36, Y_UNIBODY)[1]}
          align="right"
          title={tr("顶盖散热")}
          value={raplW ? `CPU ${fmtTemp(cpuTemp)} / ${raplW}` : `CPU ${fmtTemp(cpuTemp)}`}
          sub={`MSC 2.0 EC (${tr("暂无转速")})`}
          selected={selected === "unibody"}
        />
      </g>
    </svg>
  );
}

export function EQ13ExplodedInspector({
  layer,
  router,
  storage,
  ports,
  io,
  online,
  status,
}: {
  layer: EQ13ExplodedLayer;
  router: NetworkSnapshot["router"];
  storage: StorageDrive[];
  ports: EthernetPort[];
  io?: HardwareIOTelemetry;
  online: boolean;
  status: string;
}) {
  if (!online && status) {
    return <div className="bk-inspector">{status}</div>;
  }

  const sensors = router.thermalSensors;
  const cpuTemp = sensorTemp(sensors, ["cpu", "coretemp"]) ?? router.tempC;
  const gpuTemp = sensorTemp(sensors, ["i915", "gpu"]);
  const ramTemp = sensorTemp(sensors, ["spd5118", "ram", "ddr"]);
  const wifiTemp = sensorTemp(sensors, ["iwlwifi", "wifi", "ax201"]) ?? io?.wifiAdapter?.tempC;
  const { nvme0, nvme1 } = findEQ13Drives(storage);

  if (layer === "unibody") {
    const powerW = router.cpuPowerW ?? router.powerWatts;
    return (
      <div className="bk-inspector">
        <div className="bk-line">
          <strong>Beelink MSC 2.0 / EC</strong>
          <span>
            {tr("CPU 封装")} {fmtTemp(cpuTemp)}
            {typeof powerW === "number" ? ` / RAPL ${powerW.toFixed(1)} W` : ""}
          </span>
        </div>
        <div className="bk-detail">
          <span>{tr("暂无转速")} (EC Auto)</span>
          {router.cpuModel && <span>{router.cpuModel}</span>}
        </div>
      </div>
    );
  }

  if (layer === "board") {
    const coreText = router.cpuCores?.length
      ? router.cpuCores.map((c, idx) => `C${idx} ${c.toFixed(0)}%`).join(" / ")
      : undefined;
    return (
      <div className="bk-inspector">
        <div className="bk-line">
          <strong>{router.cpuModel || "Intel N100"}</strong>
          <span>
            DDR5 {fmtTemp(ramTemp)} / i915 {fmtTemp(gpuTemp)}
          </span>
        </div>
        <div className="bk-detail">
          {coreText && <span>{coreText}</span>}
          <span>
            AX201 {fmtTemp(wifiTemp)} / BT {io?.bluetooth?.present ? `${io.bluetooth.hci} (${io.bluetooth.vendorId}:${io.bluetooth.productId})` : "—"}
          </span>
        </div>
      </div>
    );
  }

  if (layer === "storage") {
    const drives = [nvme0, nvme1].filter(Boolean) as StorageDrive[];
    return (
      <div className="bk-inspector bk-exploded-drives">
        {drives.length > 0 ? (
          drives.map((d) => (
            <div key={d.id} className="bk-device">
              <div className="bk-line">
                <strong>
                  {d.model || d.name} ({d.mountPoint})
                </strong>
                <span>{fmtTemp(d.tempC)}</span>
              </div>
              <div className="bk-detail">
                <span>
                  {d.filesystem} / {fmtGb(d.usedGb)} / {fmtGb(d.totalGb)}
                </span>
                <span>
                  {tr("读 {0}", fmtIoRate(d.readMBs))} / {tr("写 {0}", fmtIoRate(d.writeMBs))} MB/s
                </span>
                {d.backingChain && d.backingChain.length > 0 && <span>{d.backingChain.join(" -> ")}</span>}
              </div>
            </div>
          ))
        ) : (
          <div className="bk-line">
            <strong>M.2 NVMe × 2 / 85W AC PSU</strong>
            <span>—</span>
          </div>
        )}
      </div>
    );
  }

  const lan1 = findEQ13Port(ports, "LAN1");
  const lan2 = findEQ13Port(ports, "LAN2");
  return (
    <div className="bk-inspector">
      <div className="bk-line">
        <strong>{tr("底壳 I/O")}</strong>
        <span>
          LAN1 {lan1?.status.startsWith("up") ? `${lan1.speedMbps}M` : tr("未连接")} / LAN2{" "}
          {lan2?.status.startsWith("up") ? `${lan2.speedMbps}M` : tr("未连接")}
        </span>
      </div>
      <div className="bk-detail">
        <span>HDMI-1 {io?.hdmi === "connected" ? tr("已连接") : tr("未连接")}</span>
        <span>HDMI-2 {io?.hdmi2 === "connected" ? tr("已连接") : tr("未连接")}</span>
        <span>USB {io?.usbDevices?.length ?? 0}</span>
      </div>
    </div>
  );
}
