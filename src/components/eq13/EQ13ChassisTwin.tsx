import { tr } from "../../i18n/index.ts";
import { useEffect, useId, useState } from "react";
import {
  IconCube as Box,
  IconCpu as Cpu,
  IconLayers as Layers,
  IconRotateCcw as RotateCcw,
  IconZap as Zap,
} from "../v5/KubaiIcons";
import type { EthernetPort, HardwareIOTelemetry, NetworkSnapshot, ThermalSensor } from "../../types/network";
import { fmtUptimeZh } from "../v5/UniFiPrimitives";
import {
  EQ13Chassis,
  eq13FrontKeys,
  findEQ13Drives,
  findEQ13Port,
  type EQ13FrontKey,
} from "./EQ13Chassis";
import { EQ13ExplodedInspector, EQ13ExplodedView, type EQ13ExplodedLayer } from "./EQ13ExplodedView";
import type { Perspective } from "./useEQ13Orbit";
import "./eq13.css";

type TwinView = Perspective | "exploded";

const speedLabel = (v?: number) => (!v ? "—" : v >= 1000 ? `${v / 1000}G` : `${v}M`);
const usbSpeed = (v?: number) => (!v ? "—" : v >= 1000 ? `${v / 1000} Gbps` : `${v} Mbps`);
const rate = (v: number) => (v === 0 ? "0" : v < 0.01 ? "<0.01" : Number(v.toFixed(v < 10 ? 2 : 1)).toString());
const isUp = (p?: EthernetPort) => Boolean(p && p.status.startsWith("up"));

function eq13FrontBounds(id: EQ13FrontKey): string {
  switch (id) {
    case "USB3-F":
      return "-30 -15 60 30";
    case "AUDIO":
      return "-20 -20 40 40";
    case "CLR-CMOS":
      return "-14 -14 28 28";
    case "USB-C":
      return "-28 -14 56 28";
    case "POWER":
      return "-26 -24 52 58";
  }
}

function eq13FrontShortLabel(id: EQ13FrontKey): string {
  switch (id) {
    case "USB3-F":
      return "USB-A";
    case "AUDIO":
      return "3.5mm";
    case "CLR-CMOS":
      return "CMOS";
    case "USB-C":
      return "USB-C";
    case "POWER":
      return tr("电源");
  }
}

function eq13FrontValue(
  id: EQ13FrontKey,
  io?: HardwareIOTelemetry,
  router?: NetworkSnapshot["router"],
): string {
  switch (id) {
    case "AUDIO":
      return tr("不可检测");
    case "CLR-CMOS":
      return tr("复位针孔");
    case "POWER":
      return router?.uptimeSec ? fmtUptimeZh(router.uptimeSec) : tr("运行中");
    case "USB3-F":
    case "USB-C": {
      const dev = io?.usbDevices.find((d) => d.portLabel?.toUpperCase() === id);
      const slot = (io?.usbSlots ?? [...(io?.usb3Slots ?? []), ...(io?.usb2Slots ?? [])]).find(
        (s) => s.portLabel.toUpperCase() === id,
      );
      return dev ? usbSpeed(dev.speedMbps) : slot?.state === "empty" ? tr("空闲") : "—";
    }
  }
}

export function EQ13FrontPorts({
  active,
  select,
  io,
  router,
  artPrefix,
}: {
  active: EQ13FrontKey;
  select: (id: EQ13FrontKey) => void;
  io?: HardwareIOTelemetry;
  router?: NetworkSnapshot["router"];
  artPrefix: string;
}) {
  return (
    <div className="eq13-front-rail" role="group" aria-label={tr("正面接口")}>
      {eq13FrontKeys.map((id, i) => {
        const label = eq13FrontShortLabel(id);
        const val = eq13FrontValue(id, io, router);
        return (
          <button
            key={id}
            type="button"
            className="eq13-front-btn"
            aria-pressed={id === active}
            aria-label={`${id} / ${val}`}
            title={`${id} / ${val}`}
            onClick={() => select(id)}
          >
            <svg className="eq13-front-icon" viewBox={eq13FrontBounds(id)} aria-hidden="true">
              <use href={`#${artPrefix}-${i}`} />
            </svg>
            <strong>{label}</strong>
          </button>
        );
      })}
    </div>
  );
}

export function EQ13FrontInspector({
  id,
  io,
  router,
}: {
  id: EQ13FrontKey;
  io?: HardwareIOTelemetry;
  router?: NetworkSnapshot["router"];
}) {
  const titleMap: Record<EQ13FrontKey, string> = {
    "USB3-F": "USB-A 3.2 (10Gbps)",
    AUDIO: "3.5mm Audio",
    "CLR-CMOS": "CLR CMOS",
    "USB-C": "USB-C (10Gbps)",
    POWER: tr("电源"),
  };
  const powerW = router?.cpuPowerW ?? router?.powerWatts;
  const extraMap: Record<EQ13FrontKey, string> = {
    "USB3-F": tr("逻辑端口"),
    AUDIO: "TRS 3.5mm",
    "CLR-CMOS": tr("复位针孔"),
    "USB-C": tr("逻辑端口"),
    POWER:
      typeof powerW === "number"
        ? `RAPL ${powerW.toFixed(1)} W / ${router?.osVersion || "Linux"}`
        : router?.osVersion || "Linux",
  };
  const matchingDevices =
    id === "USB3-F" || id === "USB-C"
      ? (io?.usbDevices ?? []).filter((d) => d.portLabel?.toUpperCase() === id)
      : [];

  return (
    <div className="bk-inspector">
      <div className="bk-line bk-io-detail">
        <strong>{titleMap[id]}</strong>
        <span>{extraMap[id]}</span>
        <span>{eq13FrontValue(id, io, router)}</span>
      </div>
      {matchingDevices.map((d) => (
        <div className="bk-device" key={`${d.bus}-${d.devPath}`}>
          <strong>{d.name || `${d.vendorId}:${d.productId}`}</strong>
          <div className="bk-detail">
            {d.deviceClass} / {d.bus}-{d.devPath} / {d.vendorId}:{d.productId} / {usbSpeed(d.speedMbps)}
            {d.maxPowerMa != null && <span>{tr("声明上限 {0} mA", d.maxPowerMa)}</span>}
          </div>
          {d.blockDevice && (
            <div className="bk-detail">
              {d.blockDevice}
              <span className="bk-rx">{tr("读 {0}", d.readMBs == null ? "—" : rate(d.readMBs))}</span>
              <span className="bk-tx">{tr("写 {0}", d.writeMBs == null ? "—" : rate(d.writeMBs))}</span> MB/s
            </div>
          )}
        </div>
      ))}
    </div>
  );
}

function sensorTemp(sensors: ThermalSensor[] | undefined, keys: string[]): number | undefined {
  if (!sensors?.length) return undefined;
  const hit = sensors.find((s) => keys.some((k) => s.id.toLowerCase().includes(k) || s.driver.toLowerCase().includes(k)));
  return typeof hit?.tempC === "number" && Number.isFinite(hit.tempC) ? hit.tempC : undefined;
}

export interface EQ13ChassisTwinProps {
  snap: NetworkSnapshot;
  feed: "live" | "offline" | "paused";
  selectedPortId?: string;
  onSelectPort?: (id: string) => void;
}

export function EQ13ChassisTwin({ snap, feed, selectedPortId, onSelectPort }: EQ13ChassisTwinProps) {
  const [{ view, manual }, setCamera] = useState<{ view: TwinView; manual: boolean }>({ view: "rear", manual: false });
  const [rearSlot, setRearSlot] = useState<"LAN1" | "LAN2" | "AC-C8">("LAN2");
  const [frontKey, setFrontKey] = useState<EQ13FrontKey>("POWER");
  const [exploded, setExploded] = useState(true);
  const [layer, setLayer] = useState<EQ13ExplodedLayer>("board");
  const [expired, setExpired] = useState(false);
  const artPrefix = useId().replace(/:/g, "");

  const { router, sampledAt } = snap;
  useEffect(() => {
    setExpired(false);
    if (!sampledAt) return;
    const timeout = window.setTimeout(() => setExpired(true), 25_000);
    return () => window.clearTimeout(timeout);
  }, [sampledAt]);

  const status =
    feed === "paused"
      ? tr("已暂停")
      : feed === "offline" || expired
        ? tr("数据已过期")
        : !sampledAt
          ? tr("等待采样")
          : "";
  const online = !status;
  const ports = online ? snap.ports : [];
  const io = online ? router.hardwareIo : undefined;
  const powerW = online ? (router.cpuPowerW ?? router.powerWatts) : undefined;
  const watts = typeof powerW === "number" ? `${powerW.toFixed(1)} W` : null;

  const lan1 = findEQ13Port(ports, "LAN1");
  const lan2 = findEQ13Port(ports, "LAN2");
  const activeSlot: "LAN1" | "LAN2" | "AC-C8" =
    rearSlot === "AC-C8"
      ? "AC-C8"
      : selectedPortId && lan1 && selectedPortId.toLowerCase() === lan1.id.toLowerCase()
        ? "LAN1"
        : selectedPortId && lan2 && selectedPortId.toLowerCase() === lan2.id.toLowerCase()
          ? "LAN2"
          : isUp(lan1) && !isUp(lan2)
            ? "LAN1"
            : rearSlot;
  const activePort = activeSlot === "LAN1" ? lan1 : activeSlot === "LAN2" ? lan2 : undefined;

  function pickSocket(id: string) {
    if (eq13FrontKeys.includes(id as EQ13FrontKey)) {
      setCamera((c) => (c.view === "front" ? c : { view: "front", manual: true }));
      setFrontKey(id as EQ13FrontKey);
      return;
    }
    setCamera((c) => (c.view === "rear" ? c : { view: "rear", manual: true }));
    if (id === "LAN1" || id === "LAN2" || id === "AC-C8") {
      setRearSlot(id);
      const matched = id === "LAN1" ? lan1 : id === "LAN2" ? lan2 : undefined;
      if (matched && onSelectPort) onSelectPort(matched.id);
    }
  }

  const { nvme0, nvme1 } = findEQ13Drives(online ? snap.storage : []);
  const cpuTemp = online ? (sensorTemp(router.thermalSensors, ["cpu", "coretemp"]) ?? router.tempC) : undefined;
  const upPortCount = [lan1, lan2].filter((p) => isUp(p)).length;

  const layerCards: Array<[EQ13ExplodedLayer, string, string]> = [
    [
      "unibody",
      tr("顶盖散热"),
      online && cpuTemp != null ? (watts ? `${Math.round(cpuTemp)}°C / ${watts}` : `${Math.round(cpuTemp)}°C`) : "—",
    ],
    [
      "board",
      tr("核心主板"),
      online && typeof router.memUsedGb === "number" ? `${router.memUsedGb.toFixed(1)}G` : "—",
    ],
    [
      "storage",
      tr("双盘存储"),
      online
        ? `${nvme0?.tempC ? `${Math.round(nvme0.tempC)}°C` : "—"} / ${nvme1?.tempC ? `${Math.round(nvme1.tempC)}°C` : "—"}`
        : "—",
    ],
    ["base", tr("底壳 I/O"), online ? `${upPortCount}/2` : "—"],
  ];

  return (
    <section className="ui-panel bk-model">
      <div className="bk-heading">
        <h3>
          <Cpu size={16} />
          {router.model || "Beelink EQ13"}
        </h3>
        <span className={status ? "" : "bk-wide"}>{status || "Intel I226-V × 2"}</span>
        {view === "rear" && online && (
          <button
            type="button"
            className="bk-power"
            aria-label={watts ? "AC-C8 85W / CPU RAPL" : "AC-C8 85W"}
            aria-pressed={activeSlot === "AC-C8"}
            onClick={() => setRearSlot("AC-C8")}
          >
            <Zap size={12} />
            {watts ? `CPU ${watts}` : "AC 85W"}
          </button>
        )}
        {view !== "exploded" && (view !== "rear" || manual) && (
          <button
            type="button"
            className="bk-restore"
            aria-label={tr("视角回正")}
            title={tr("视角回正")}
            onClick={() => setCamera({ view: "rear", manual: false })}
          >
            <RotateCcw size={14} />
          </button>
        )}
        <button
          type="button"
          className="bk-interior"
          title={view === "exploded" ? tr("返回整机") : tr("查看内部")}
          aria-label={view === "exploded" ? tr("返回整机") : tr("查看内部")}
          onClick={() => setCamera({ view: view === "exploded" ? "rear" : "exploded", manual: false })}
        >
          {view === "exploded" ? <Box size={14} /> : <Layers size={14} />}
          <span>{view === "exploded" ? tr("整机") : tr("内部")}</span>
        </button>
      </div>

      <div className={`bk-stage ${view === "exploded" ? "bk-stage-exploded" : ""}`}>
        {view === "exploded" ? (
          <>
            <button
              type="button"
              className="bk-explode-toggle"
              aria-pressed={exploded}
              onClick={() => setExploded((v) => !v)}
            >
              <Layers size={13} />
              {exploded ? tr("合拢整机") : tr("展开爆炸层")}
            </button>
            <EQ13ExplodedView
              router={router}
              storage={online ? snap.storage : []}
              ports={ports}
              io={io}
              online={online}
              exploded={exploded}
              selected={layer}
              onSelect={setLayer}
            />
          </>
        ) : (
          <div className="flex h-[210px] w-full items-center justify-center sm:h-[240px] lg:h-[252px]">
            <EQ13Chassis
              view={view}
              manual={manual}
              onCamera={(v, m) => setCamera({ view: v, manual: m })}
              select={pickSocket}
              ports={ports}
              io={io}
              router={router}
              storage={online ? snap.storage : []}
              online={online}
              artPrefix={artPrefix}
            />
          </div>
        )}
      </div>

      {view === "rear" ? (
        <>
          <div className="grid grid-cols-2 gap-2" role="group" aria-label={tr("以太网端口")}>
            {(["LAN1", "LAN2"] as const).map((slot) => {
              const p = slot === "LAN1" ? lan1 : lan2;
              const up = isUp(p);
              const measured = up && p?.ratesValid && p.rxMbps != null && p.txMbps != null;
              return (
                <button
                  key={slot}
                  type="button"
                  aria-pressed={activeSlot === slot}
                  onClick={() => {
                    setRearSlot(slot);
                    if (p && onSelectPort) onSelectPort(p.id);
                  }}
                  className={`flex items-center justify-between gap-2 rounded-[var(--u5-r-ctrl)] border px-3 py-2 text-left transition ${
                    activeSlot === slot
                      ? "border-[var(--u5-blue)] bg-[var(--u5-selected)]"
                      : "border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 hover:bg-[var(--u5-hover)]"
                  }`}
                >
                  <div className="min-w-0">
                    <div className="u5-mono text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                      {slot} <span className="font-normal text-[var(--u5-ink-3)]">{p?.nicName || p?.id || ""}</span>
                    </div>
                    <div className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {up ? speedLabel(p?.speedMbps) : p ? tr("未连接") : "—"}
                    </div>
                  </div>
                  <div className="u5-mono flex shrink-0 flex-col items-end text-[length:var(--u5-fs-xs)]">
                    {measured ? (
                      <>
                        <span className="text-[var(--rate-up)]">↑ {rate(p.txMbps!)}</span>
                        <span className="text-[var(--rate-down)]">↓ {rate(p.rxMbps!)}</span>
                      </>
                    ) : (
                      <span className="text-[var(--u5-ink-3)]">—</span>
                    )}
                  </div>
                </button>
              );
            })}
          </div>
          {activeSlot === "AC-C8" ? (
            <div className="bk-inspector">
              <div className="bk-line">
                <strong>AC-C8 85W</strong>
                <span>{watts ? `CPU RAPL ${watts}` : tr("内置电源")}</span>
              </div>
            </div>
          ) : activePort ? (
            <div className="bk-inspector">
              <div className="bk-line">
                <strong>
                  {activeSlot} ({activePort.nicName || activePort.id})
                </strong>
                <span>
                  {isUp(activePort) ? `${speedLabel(activePort.speedMbps)} ${activePort.duplex}` : tr("链路断开")} / CRC{" "}
                  {activePort.crcErrors}
                </span>
              </div>
            </div>
          ) : (
            <div className="bk-inspector">{status || tr("暂无端口数据")}</div>
          )}
        </>
      ) : view === "front" ? (
        <>
          <EQ13FrontPorts
            active={frontKey}
            select={setFrontKey}
            io={io}
            router={router}
            artPrefix={artPrefix}
          />
          <EQ13FrontInspector id={frontKey} io={io} router={router} />
        </>
      ) : view === "top" ? (
        <div className="bk-inspector">
          <div className="bk-line">
            <strong>Beelink MSC 2.0 / EC</strong>
            <span>
              CPU {cpuTemp != null ? `${Math.round(cpuTemp)}°C` : "—"}
              {watts ? ` / RAPL ${watts}` : ""}
            </span>
          </div>
          <div className="bk-detail">
            <span>{tr("暂无转速")} (EC Auto)</span>
            <span>
              NVMe {nvme0?.tempC ? `${Math.round(nvme0.tempC)}°C` : "—"} / {nvme1?.tempC ? `${Math.round(nvme1.tempC)}°C` : "—"}
            </span>
          </div>
        </div>
      ) : (
        <>
          <div className="bk-layers" role="group" aria-label={tr("内部硬件层级")}>
            {layerCards.map(([id, label, value]) => (
              <button key={id} type="button" aria-pressed={layer === id} onClick={() => setLayer(id)}>
                <strong>{label}</strong>
                <span>{value}</span>
              </button>
            ))}
          </div>
          <EQ13ExplodedInspector
            layer={layer}
            router={router}
            storage={online ? snap.storage : []}
            ports={ports}
            io={io}
            online={online}
            status={status}
          />
        </>
      )}
    </section>
  );
}
