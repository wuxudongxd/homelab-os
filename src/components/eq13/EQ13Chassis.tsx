import { tr } from "../../i18n/index.ts";
import { memo, useEffect, useState, type ReactNode } from "react";
import { ChassisLead } from "../ChassisLead";
import { activityInterval } from "../N150Chassis";
import type {
  EthernetPort,
  HardwareIOTelemetry,
  NetworkSnapshot,
  StorageDrive,
  ThermalSensor,
} from "../../types/network";
import { EQ13Defs } from "./EQ13Defs";
import {
  EQ13_LEAD_ORIGIN,
  eq13PresetPose,
  eq13Shell,
  frameEQ13Pose,
  useEQ13Orbit,
  type Perspective,
} from "./useEQ13Orbit";
import "./eq13.css";

export const eq13RearKeys = ["LAN1", "LAN2", "AC-C8"] as const;
export const eq13FrontKeys = ["USB3-F", "AUDIO", "CLR-CMOS", "USB-C", "POWER"] as const;
export const eq13RearAuxKeys = ["USB3-R1", "USB3-R2", "USB2-R", "HDMI-1", "HDMI-2"] as const;

export type EQ13FrontKey = (typeof eq13FrontKeys)[number];
export type EQ13RearKey = (typeof eq13RearKeys)[number] | (typeof eq13RearAuxKeys)[number];

const repeat = (n: number, draw: (i: number) => ReactNode) => Array.from({ length: n }, (_, i) => draw(i));

/** Resolve a physical EQ13 LAN slot ("LAN1" / "LAN2") from backend EthernetPort list. */
export function findEQ13Port(ports: EthernetPort[], slot: "LAN1" | "LAN2"): EthernetPort | undefined {
  const nic = slot === "LAN1" ? "enp1s0" : "enp2s0";
  const exact = ports.find((p) => {
    const idUp = p.id.toUpperCase();
    const idLo = p.id.toLowerCase();
    const nicLo = p.nicName?.toLowerCase();
    return idUp === slot || idLo === nic || nicLo === nic || p.label.toUpperCase().includes(slot);
  });
  if (exact) return exact;
  if (ports.length === 2) return slot === "LAN1" ? ports[0] : ports[1];
  return undefined;
}

export function findEQ13Drives(storage: StorageDrive[]): { nvme0?: StorageDrive; nvme1?: StorageDrive } {
  const nvmes = storage.filter(
    (d) =>
      d.driveBus === "nvme" ||
      d.interface === "M.2 NVMe" ||
      d.physicalDev?.startsWith("nvme") ||
      d.id.toLowerCase().includes("nvme") ||
      d.mountPoint === "/vol1" ||
      d.mountPoint === "/vol2",
  );
  const nvme0 =
    nvmes.find((d) => d.mountPoint === "/vol1" || d.physicalDev === "nvme0n1" || d.smartId === "vol1") ?? nvmes[0];
  const nvme1 =
    nvmes.find(
      (d) => d !== nvme0 && (d.mountPoint === "/vol2" || d.physicalDev === "nvme1n1" || d.smartId === "vol2"),
    ) ?? nvmes.find((d) => d !== nvme0);
  return { nvme0, nvme1 };
}

function linked(port?: EthernetPort): boolean {
  return Boolean(port && port.status.startsWith("up"));
}

function eq13ThermalColor(tempC?: number): string {
  if (typeof tempC !== "number" || !Number.isFinite(tempC) || tempC <= 0) return "#64748b";
  if (tempC >= 75) return "#ef4444";
  if (tempC >= 60) return "#f59e0b";
  if (tempC >= 46) return "#3b82f6";
  return "#10b981";
}

function exhaustInteriorFill(cpuTemp?: number): string {
  if (typeof cpuTemp !== "number" || !Number.isFinite(cpuTemp)) return "#0a0f18";
  if (cpuTemp >= 70) return "#2e1912";
  if (cpuTemp >= 55) return "#1c1a16";
  return "#0a0f18";
}

function findSensorTemp(sensors: ThermalSensor[] | undefined, matchers: string[]): number | undefined {
  if (!sensors?.length) return undefined;
  const hit = sensors.find((s) =>
    matchers.some((m) => s.id.toLowerCase().includes(m) || s.driver.toLowerCase().includes(m)),
  );
  return typeof hit?.tempC === "number" && Number.isFinite(hit.tempC) ? hit.tempC : undefined;
}

function usbSlotConnected(io: HardwareIOTelemetry | undefined, labels: string[]): boolean {
  if (!io) return false;
  const slots = io.usbSlots ?? [...io.usb3Slots, ...io.usb2Slots];
  return slots.some(
    (s) => s.state === "connected" && labels.some((l) => s.portLabel.toUpperCase() === l.toUpperCase()),
  );
}

/** 4 flat side walls + 4x6 studio-lit rounded vertical corner fillets (zero corner gaps). */
const EQ13SideWalls = memo(function EQ13SideWalls() {
  const { width, height, depth, planCorner, flatSpan } = eq13Shell;
  const half = width / 2;
  const cornerCenter = half - planCorner;
  const steps = 6;
  const arc = Math.PI / (2 * steps);
  const stripWidth = Number((2 * planCorner * Math.tan(arc / 2) + 1.8).toFixed(2));
  const quadrants: Array<[number, number, number]> = [
    [1, 1, 0],
    [1, -1, 90],
    [-1, -1, 180],
    [-1, 1, 270],
  ];

  return (
    <>
      {[-1, 1].map((sign) => (
        <div
          key={sign}
          className="eq13-flank"
          style={{
            width: flatSpan,
            height,
            transform: `translate(-50%, -50%) rotateY(${90 * sign}deg) translateZ(${half}px)`,
          }}
        />
      ))}
      <div
        className="eq13-underside"
        style={{
          width,
          height: depth,
          borderRadius: planCorner,
          transform: `translate(-50%, -50%) rotateX(-90deg) translateZ(${height / 2}px)`,
        }}
      />
      {quadrants.flatMap(([sx, sz, startDeg]) =>
        repeat(steps, (i) => {
          const thetaDeg = startDeg + (i + 0.5) * (90 / steps);
          const thetaRad = (thetaDeg * Math.PI) / 180;
          const nx = Math.sin(thetaRad);
          const nz = Math.cos(thetaRad);
          const x = sx * cornerCenter + planCorner * nx;
          const z = sz * cornerCenter + planCorner * nz;
          const light = 0.5 + 0.5 * (nx * -0.62 + nz * 0.78);
          const lTop = Math.round(18 + light * 15);
          const lBot = Math.max(10, lTop - 6);
          return (
            <div
              key={`${sx}/${sz}/${i}`}
              className="eq13-corner"
              style={{
                width: stripWidth,
                height,
                background: `linear-gradient(180deg, hsl(214 34% ${lTop}%) 0%, hsl(214 36% ${lBot}%) 100%)`,
                transform: `translate(-50%, -50%) translate3d(${x.toFixed(2)}px, 0px, ${z.toFixed(2)}px) rotateY(${thetaDeg.toFixed(2)}deg)`,
              }}
            />
          );
        }),
      )}
    </>
  );
});

function EQ13TopLid({
  router,
  storage,
  io,
  xray,
  online,
}: {
  router?: NetworkSnapshot["router"];
  storage?: StorageDrive[];
  io?: HardwareIOTelemetry;
  xray: boolean;
  online: boolean;
}) {
  const { width, depth, planCorner } = eq13Shell;
  const sensors = router?.thermalSensors;
  const cpuTemp = online ? (findSensorTemp(sensors, ["cpu", "coretemp"]) ?? router?.tempC) : undefined;
  const ramTemp = online ? findSensorTemp(sensors, ["spd5118", "ram", "ddr"]) : undefined;
  const wifiTemp = online ? (findSensorTemp(sensors, ["iwlwifi", "wifi", "ax201"]) ?? io?.wifiAdapter?.tempC) : undefined;
  const { nvme0, nvme1 } = findEQ13Drives(storage ?? []);
  const nvme0Temp = online && nvme0?.tempC && nvme0.tempC > 0 ? nvme0.tempC : undefined;
  const nvme1Temp = online && nvme1?.tempC && nvme1.tempC > 0 ? nvme1.tempC : undefined;
  const powerW = online ? (router?.cpuPowerW ?? router?.powerWatts) : undefined;
  const raplW = typeof powerW === "number" ? `${powerW.toFixed(1)}W` : null;
  const memPct =
    online && router?.memUsedGb != null && router?.memTotalGb
      ? Math.min(100, Math.round((router.memUsedGb / router.memTotalGb) * 100))
      : undefined;

  return (
    <svg
      viewBox={`0 0 ${width} ${depth}`}
      className="eq13-lid"
      data-face="top"
      style={{
        width,
        height: depth,
        transform: `translate(-50%, -50%) rotateX(90deg) translateZ(${eq13Shell.height / 2}px)`,
      }}
    >
      <rect width={width} height={depth} rx={planCorner} fill="url(#eq13-top)" stroke="#0d1522" strokeWidth="3" />
      <rect width={width} height={depth} rx={planCorner} fill="url(#eq13-grain)" />
      <rect
        x="7"
        y="7"
        width={width - 14}
        height={depth - 14}
        rx={planCorner - 5}
        fill="none"
        stroke="var(--eq13-rim-stroke, rgba(148,179,214,0.42))"
        strokeWidth="2.2"
      />
      {/* Subtle laser-etched brand mark near front edge */}
      <text
        x={width / 2}
        y="72"
        textAnchor="middle"
        fill="#cbd5e1"
        fillOpacity={xray ? 0.25 : 0.42}
        fontSize="24"
        fontWeight="600"
        letterSpacing="6"
        fontFamily="system-ui, -apple-system, sans-serif"
      >
        EQ13
      </text>

      {/* Architectural Thermal X-Ray Cutaway (visible when tilted overhead) */}
      <g className={`eq13-xray ${xray ? "is-open" : ""}`}>
        <rect
          x="36"
          y="40"
          width={width - 72}
          height={depth - 80}
          rx="34"
          fill="#0b1320"
          fillOpacity="0.86"
          stroke="var(--eq13-xray-grid, rgba(147,197,253,0.22))"
          strokeWidth="1.5"
        />
        {/* Subtle blueprint grid lines */}
        {repeat(5, (i) => (
          <line
            key={`gx-${i}`}
            x1={110 + i * 102}
            y1="52"
            x2={110 + i * 102}
            y2={depth - 52}
            stroke="var(--eq13-xray-grid, rgba(147,197,253,0.16))"
            strokeWidth="1"
            strokeDasharray="4 6"
          />
        ))}

        {/* Rear MSC 2.0 copper exhaust fin manifold */}
        <rect x="86" y="534" width="330" height="30" rx="5" fill="#182230" stroke="url(#eq13-copper)" strokeWidth="1.5" />
        {repeat(24, (i) => (
          <line key={`f-${i}`} x1={96 + i * 13.4} y1="538" x2={96 + i * 13.4} y2="560" stroke="#475569" strokeWidth="2" />
        ))}
        {/* Copper heatpipe from N100 die to rear fin array */}
        <path d="M236 335 C236 445 248 488 265 534" fill="none" stroke="url(#eq13-copper)" strokeWidth="16" strokeLinecap="round" />

        {/* Stationary MSC 2.0 centrifugal blower & Intel N100 die (never fabricated spinning) */}
        <g transform="translate(236 330)">
          <circle r="92" fill="#0f1826" stroke={eq13ThermalColor(cpuTemp)} strokeWidth="3" strokeOpacity="0.85" />
          <circle r="76" fill="#131e2e" stroke="#334155" strokeWidth="1.5" />
          {repeat(11, (i) => (
            <path
              key={`b-${i}`}
              transform={`rotate(${(i * 360) / 11})`}
              d="M16 -6 C42 -12 58 -2 70 10 L62 18 C48 8 34 4 14 8 Z"
              fill="#283548"
              stroke="#475569"
              strokeWidth="1"
            />
          ))}
          <circle r="24" fill="#1e293b" stroke="#64748b" strokeWidth="1.5" />
          <text y="-32" textAnchor="middle" fill="#e2e8f0" fontSize="15" fontWeight="700">
            N100 {cpuTemp != null ? `${Math.round(cpuTemp)}°C` : "—"}
          </text>
          {raplW && (
            <text y="46" textAnchor="middle" fill="#94a3b8" fontSize="13" fontWeight="600">
              RAPL {raplW}
            </text>
          )}
        </g>

        {/* Left vertical 16GB DDR5 SO-DIMM (spd5118) */}
        <g transform="translate(64 162)">
          <rect width="62" height="260" rx="8" fill="#112233" stroke={eq13ThermalColor(ramTemp)} strokeWidth="2.2" />
          {repeat(4, (i) => (
            <rect key={`ic-${i}`} x="12" y={20 + i * 58} width="38" height="42" rx="3" fill="#0b1220" stroke="#334155" />
          ))}
          <text x="31" y="284" textAnchor="middle" fill="#cbd5e1" fontSize="13" fontWeight="600">
            DDR5 {ramTemp != null ? `${Math.round(ramTemp)}°C` : "—"}
          </text>
          {memPct != null && (
            <text x="31" y="302" textAnchor="middle" fill="#94a3b8" fontSize="12">
              {memPct}%
            </text>
          )}
        </g>

        {/* Dual parallel M.2 2280 NVMe SSD slots */}
        <g transform="translate(358 174)">
          <rect width="84" height="224" rx="8" fill="#132234" stroke={eq13ThermalColor(nvme0Temp)} strokeWidth="2.4" />
          <rect x="14" y="20" width="56" height="44" rx="4" fill="#1e293b" />
          <rect x="14" y="76" width="56" height="54" rx="4" fill="#0f172a" />
          <rect x="14" y="142" width="56" height="54" rx="4" fill="#0f172a" />
          <text x="42" y="114" textAnchor="middle" fill="#e2e8f0" fontSize="14" fontWeight="700">
            NVMe 0
          </text>
          <text x="42" y="136" textAnchor="middle" fill="#93c5fd" fontSize="14" fontWeight="700">
            {nvme0Temp != null ? `${Math.round(nvme0Temp)}°C` : "—"}
          </text>
          <text x="42" y="176" textAnchor="middle" fill="#94a3b8" fontSize="12">
            {nvme0?.mountPoint || "/vol1"}
          </text>
        </g>
        <g transform="translate(462 174)">
          <rect width="84" height="224" rx="8" fill="#132234" stroke={eq13ThermalColor(nvme1Temp)} strokeWidth="2.4" />
          <rect x="14" y="20" width="56" height="44" rx="4" fill="#1e293b" />
          <rect x="14" y="76" width="56" height="54" rx="4" fill="#0f172a" />
          <rect x="14" y="142" width="56" height="54" rx="4" fill="#0f172a" />
          <text x="42" y="114" textAnchor="middle" fill="#e2e8f0" fontSize="14" fontWeight="700">
            NVMe 1
          </text>
          <text x="42" y="136" textAnchor="middle" fill="#93c5fd" fontSize="14" fontWeight="700">
            {nvme1Temp != null ? `${Math.round(nvme1Temp)}°C` : "—"}
          </text>
          <text x="42" y="176" textAnchor="middle" fill="#94a3b8" fontSize="12">
            {nvme1?.mountPoint || "/vol2"}
          </text>
        </g>

        {/* Intel AX201 M.2 2230 Wi-Fi 6 / BT module */}
        <g transform="translate(362 84)">
          <rect width="178" height="62" rx="7" fill="#132030" stroke={eq13ThermalColor(wifiTemp)} strokeWidth="1.8" />
          <text x="16" y="28" fill="#e2e8f0" fontSize="13" fontWeight="600">
            AX201 Wi-Fi / BT
          </text>
          <text x="16" y="48" fill="#94a3b8" fontSize="12">
            {wifiTemp != null ? `${Math.round(wifiTemp)}°C` : "—"}
            {io?.bluetooth?.present ? ` / ${io.bluetooth.hci}` : ""}
          </text>
        </g>

        {/* Built-in 85W AC-DC Shielded PSU aligned directly behind rear AC-C8 */}
        <g transform="translate(432 426)">
          <rect width="128" height="138" rx="10" fill="#161d28" stroke="#475569" strokeWidth="2" />
          <text x="64" y="64" textAnchor="middle" fill="#e2e8f0" fontSize="15" fontWeight="700">
            85W PSU
          </text>
          <text x="64" y="88" textAnchor="middle" fill="#94a3b8" fontSize="12">
            AC-C8
          </text>
        </g>
      </g>
    </svg>
  );
}

function EQ13PortLed({
  x,
  y,
  color,
  interval,
  delay,
}: {
  x: number;
  y: number;
  color?: string;
  interval?: number;
  delay?: number;
}) {
  return (
    <g transform={`translate(${x} ${y})`}>
      <rect x="-6.5" y="-4.5" width="13" height="9" rx="1.6" fill="#05080d" />
      <g
        className={interval ? "bk-activity" : undefined}
        style={interval ? { animationDuration: `${interval}ms`, animationDelay: `-${delay ?? 0}ms` } : undefined}
      >
        {color && <circle r="11" fill={color} opacity="0.24" />}
        <rect x="-5.2" y="-3.5" width="10.4" height="7" rx="1.4" fill={color || "#2e3540"} />
      </g>
    </g>
  );
}

function EQ13RJ45({ port, slotIndex, still }: { port?: EthernetPort; slotIndex: number; still: boolean }) {
  const up = linked(port);
  const fast = (port?.speedMbps ?? 0) >= 2500;
  const interval = still ? undefined : activityInterval(port);
  const actColor = fast ? "#5bf683" : "#ffbe46";
  const linkColor = fast ? "#46e3fc" : "#5bf683";

  return (
    <g>
      <rect x="-34" y="-26" width="68" height="52" rx="3" fill="#070a10" stroke="#0c1018" strokeWidth="2" />
      <rect x="-32" y="-24" width="64" height="48" rx="1.5" fill="url(#eq13-metal)" />
      <path
        d="M-26 -17H26V-8H23V5H18V12H12V20H-12V12H-18V5H-23V-8H-26Z"
        fill="url(#eq13-cavity)"
        stroke="#05070c"
        strokeWidth="1.5"
      />
      {repeat(8, (i) => (
        <rect key={i} x={-16.8 + i * 4.5} y="-15.5" width="1.9" height="9.5" rx="0.6" fill="url(#eq13-gold)" />
      ))}
      <EQ13PortLed x={-23} y={16} color={up ? actColor : undefined} interval={interval} delay={slotIndex * 137} />
      <EQ13PortLed x={23} y={16} color={up ? linkColor : undefined} />
    </g>
  );
}

function EQ13UsbA({ blue, active }: { blue: boolean; active: boolean }) {
  return (
    <g>
      <rect x="-27" y="-12" width="54" height="24" rx="3" fill="url(#eq13-metal)" stroke="#0b0f16" strokeWidth="1.6" />
      <rect x="-23" y="-8.5" width="46" height="17" rx="1.5" fill="url(#eq13-cavity)" />
      <rect
        x="-21"
        y="-7"
        width="42"
        height="8.5"
        rx="1"
        fill={blue ? "#0a74d8" : "#1d2229"}
        stroke={blue ? "#4bb8ff" : "#444b55"}
        strokeWidth="0.9"
      />
      {repeat(4, (i) => (
        <rect key={i} x={-15 + i * 8.8} y="-6" width="4.4" height="4.4" rx="0.8" fill="url(#eq13-gold)" opacity="0.85" />
      ))}
      {active && <rect x="-28" y="-13" width="56" height="26" rx="4" fill="none" stroke="#38bdf8" strokeWidth="2" />}
    </g>
  );
}

function EQ13Hdmi({ connected }: { connected: boolean }) {
  return (
    <g>
      <path
        d="M-27 -10H27V2L20 10H-20L-27 2Z"
        fill="url(#eq13-metal)"
        stroke="#0a0e14"
        strokeWidth="1.6"
        strokeLinejoin="round"
      />
      <path d="M-23 -6.5H23V0.5L17.5 6.5H-17.5L-23 0.5Z" fill="url(#eq13-cavity)" />
      <rect x="-17" y="-2" width="34" height="3.2" rx="1" fill="#2c3440" />
      {repeat(9, (i) => (
        <rect key={i} x={-14.5 + i * 3.5} y="-1.5" width="1.6" height="2.2" fill="url(#eq13-gold)" />
      ))}
      {connected && <circle cx="0" cy="-16" r="3" fill="#22c55e" />}
    </g>
  );
}

function EQ13RearFace({
  ports,
  io,
  cpuTemp,
  online,
  still,
}: {
  ports: EthernetPort[];
  io?: HardwareIOTelemetry;
  cpuTemp?: number;
  online: boolean;
  still: boolean;
}) {
  const lan1 = findEQ13Port(ports, "LAN1");
  const lan2 = findEQ13Port(ports, "LAN2");
  const hit = (id: string, x: number, y: number, w: number, h: number, body: ReactNode) => (
    <g transform={`translate(${x} ${y})`}>
      {body}
      {!still && <rect className="bk-hit" x={-w / 2} y={-h / 2} width={w} height={h} fill="transparent" data-port={id} />}
    </g>
  );

  return (
    <svg
      viewBox={`0 0 ${eq13Shell.flatSpan} ${eq13Shell.height}`}
      data-face="rear"
      className="eq13-panel"
      style={{
        width: eq13Shell.flatSpan,
        height: eq13Shell.height,
        transform: `translate(-50%, -50%) rotateY(0deg) translateZ(${eq13Shell.depth / 2}px)`,
      }}
    >
      <rect width="520" height="195" fill="url(#eq13-wall)" />
      <rect width="520" height="195" fill="url(#eq13-grain)" />
      <rect x="10" y="14" width="500" height="168" rx="10" fill="url(#eq13-face)" stroke="#090e17" strokeWidth="2" />

      {/* MSC 2.0 Rear Exhaust Grille (24 vertical louver fins) */}
      <g>
        <rect x="22" y="22" width="476" height="34" rx="6" fill={exhaustInteriorFill(online ? cpuTemp : undefined)} stroke="#070a10" strokeWidth="1.6" />
        {repeat(24, (i) => (
          <rect key={i} x={30 + i * 19.3} y="24" width="5.2" height="30" rx="1.5" fill="#233043" stroke="#0d131d" strokeWidth="0.7" />
        ))}
      </g>

      {/* Stacked USB 3.2 Rear #1 & #2 */}
      {hit("USB3-R1", 52, 108, 58, 28, <EQ13UsbA blue active={usbSlotConnected(io, ["USB3-R1", "USB 3.0 #1"])} />)}
      {hit("USB3-R2", 52, 144, 58, 28, <EQ13UsbA blue active={usbSlotConnected(io, ["USB3-R2", "USB 3.0 #2"])} />)}
      {/* USB 2.0 Rear */}
      {hit("USB2-R", 112, 138, 58, 28, <EQ13UsbA blue={false} active={usbSlotConnected(io, ["USB2-R", "USB 2.0 #1"])} />)}
      {/* Dual HDMI 2.0 */}
      {hit("HDMI-1", 172, 138, 58, 28, <EQ13Hdmi connected={io?.hdmi === "connected"} />)}
      {hit("HDMI-2", 232, 138, 58, 28, <EQ13Hdmi connected={io?.hdmi2 === "connected"} />)}

      {/* Dual Intel I226-V 2.5GbE RJ45 */}
      {hit(
        "LAN1",
        302,
        132,
        72,
        62,
        <>
          <text y="-32" className="eq13-silk">
            2.5G LAN1
          </text>
          <EQ13RJ45 port={lan1} slotIndex={1} still={still} />
        </>,
      )}
      {hit(
        "LAN2",
        378,
        132,
        72,
        62,
        <>
          <text y="-32" className="eq13-silk">
            2.5G LAN2
          </text>
          <EQ13RJ45 port={lan2} slotIndex={2} still={still} />
        </>,
      )}

      {/* IEC 60320 C8 Figure-8 AC Inlet (85W Built-in PSU) */}
      {hit(
        "AC-C8",
        460,
        132,
        80,
        52,
        <>
          <text y="-32" className="eq13-silk">
            AC-IN 85W
          </text>
          <rect x="-38" y="-22" width="76" height="44" rx="18" fill="#070a10" stroke="#2d394b" strokeWidth="1.8" />
          <path
            d="M-26 -14 C-12 -14 -7 -9 0 -9 C7 -9 12 -14 26 -14 C33 -14 35 -7 35 0 C35 7 33 14 26 14 C12 14 7 9 0 9 C-7 9 -12 14 -26 14 C-33 14 -35 7 -35 0 C-35 -7 -33 -14 -26 -14 Z"
            fill="#141a24"
            stroke="#364152"
            strokeWidth="1.2"
          />
          <circle cx="-16" cy="0" r="5.5" fill="url(#eq13-gold)" stroke="#291d0c" strokeWidth="1" />
          <circle cx="16" cy="0" r="5.5" fill="url(#eq13-gold)" stroke="#291d0c" strokeWidth="1" />
        </>,
      )}

      {/* Subtle port micro-labels */}
      <text x="52" y="88" className="eq13-silk">
        USB3
      </text>
      <text x="112" y="114" className="eq13-silk">
        USB2
      </text>
      <text x="172" y="114" className="eq13-silk">
        HDMI1
      </text>
      <text x="232" y="114" className="eq13-silk">
        HDMI2
      </text>
    </svg>
  );
}

function EQ13FrontFace({
  io,
  online,
  artPrefix,
  still,
}: {
  io?: HardwareIOTelemetry;
  online: boolean;
  artPrefix?: string;
  still: boolean;
}) {
  const usbFActive = usbSlotConnected(io, ["USB3-F", "Front USB-A", "USB 3.0 #1"]);
  const usbCActive = usbSlotConnected(io, ["USB-C", "Front USB-C", "USB-C 10G"]);

  const items: Array<{ id: EQ13FrontKey; x: number; y: number; w: number; h: number; label: string; art: ReactNode }> = [
    {
      id: "USB3-F",
      x: 88,
      y: 108,
      w: 66,
      h: 44,
      label: "10Gbps",
      art: <EQ13UsbA blue active={usbFActive} />,
    },
    {
      id: "AUDIO",
      x: 170,
      y: 108,
      w: 44,
      h: 44,
      label: "3.5mm",
      art: (
        <g>
          <circle r="16" fill="url(#eq13-metal)" stroke="#0a0e14" strokeWidth="1.5" />
          <circle r="11" fill="#131922" />
          <circle r="7.5" fill="#030508" stroke="#364152" strokeWidth="1.1" />
        </g>
      ),
    },
    {
      id: "CLR-CMOS",
      x: 232,
      y: 112,
      w: 36,
      h: 36,
      label: "CLR CMOS",
      art: (
        <g>
          <circle r="9" fill="#182230" stroke="#38475c" strokeWidth="1.2" />
          <circle r="4.5" fill="#030508" />
        </g>
      ),
    },
    {
      id: "USB-C",
      x: 304,
      y: 108,
      w: 62,
      h: 40,
      label: "10Gbps",
      art: (
        <g>
          <rect x="-25" y="-10" width="50" height="20" rx="10" fill="url(#eq13-metal)" stroke="#0a0e14" strokeWidth="1.6" />
          <rect x="-21" y="-6.8" width="42" height="13.6" rx="6.8" fill="url(#eq13-cavity)" />
          <rect x="-15" y="-2" width="30" height="4" rx="2" fill="#2c3747" stroke="url(#eq13-gold)" strokeWidth="0.7" />
          {usbCActive && <rect x="-26" y="-11" width="52" height="22" rx="11" fill="none" stroke="#38bdf8" strokeWidth="2" />}
        </g>
      ),
    },
    {
      id: "POWER",
      x: 416,
      y: 108,
      w: 66,
      h: 66,
      label: "PWR",
      art: (
        <g>
          <circle r="21" fill="url(#eq13-pwr-btn)" stroke="#4c6484" strokeWidth="1.5" />
          <path d="M0 -10v8M-6.5 -6a9 9 0 1 0 13 0" fill="none" stroke="#cbd5e1" strokeWidth="2.1" strokeLinecap="round" />
          {online && <ellipse cx="0" cy="30" rx="18" ry="7" fill="url(#eq13-pwr-glow)" />}
          <rect x="-12" y="28" width="24" height="3.6" rx="1.8" fill={online ? "#d8f3ff" : "#2b3442"} />
        </g>
      ),
    },
  ];

  return (
    <svg
      viewBox={`0 0 ${eq13Shell.flatSpan} ${eq13Shell.height}`}
      data-face="front"
      className="eq13-panel"
      style={{
        width: eq13Shell.flatSpan,
        height: eq13Shell.height,
        transform: `translate(-50%, -50%) rotateY(180deg) translateZ(${eq13Shell.depth / 2}px)`,
      }}
    >
      <rect width="520" height="195" fill="url(#eq13-wall)" />
      <rect width="520" height="195" fill="url(#eq13-grain)" />
      <rect x="14" y="20" width="492" height="155" rx="12" fill="url(#eq13-face)" stroke="#0a1019" strokeWidth="2" />
      <rect x="16" y="22" width="488" height="151" rx="10" fill="none" stroke="rgba(148,179,214,0.16)" strokeWidth="1.2" />

      {items.map((item, idx) => (
        <g key={item.id} transform={`translate(${item.x} ${item.y})`}>
          <text y="-26" className="eq13-silk">
            {item.label}
          </text>
          <g id={artPrefix ? `${artPrefix}-${idx}` : undefined}>{item.art}</g>
          {!still && (
            <rect
              className="bk-hit"
              x={-item.w / 2}
              y={-item.h / 2}
              width={item.w}
              height={item.h}
              fill="transparent"
              data-port={item.id}
            />
          )}
        </g>
      ))}
    </svg>
  );
}

const shadowStyle = {
  width: eq13Shell.width - 14,
  height: eq13Shell.depth - 14,
  borderRadius: eq13Shell.planCorner,
  transform: `translate(-50%, -50%) rotateX(90deg) translateZ(-${eq13Shell.height / 2 + 4}px)`,
};

export interface EQ13InteractiveProps {
  size?: undefined;
  view: Perspective;
  manual?: boolean;
  onCamera: (view: Perspective, manual: boolean) => void;
  select: (id: string) => void;
  ports: EthernetPort[];
  io?: HardwareIOTelemetry;
  router?: NetworkSnapshot["router"];
  storage?: StorageDrive[];
  online: boolean;
  artPrefix?: string;
}

export interface EQ13StaticProps {
  size: number;
  ports?: EthernetPort[];
  leads?: boolean;
  router?: NetworkSnapshot["router"];
}

export type EQ13ChassisProps = EQ13InteractiveProps | EQ13StaticProps;

function EQ13InteractiveChassis({
  view,
  manual = false,
  onCamera,
  select,
  ports,
  io,
  router,
  storage,
  online,
  artPrefix,
}: EQ13InteractiveProps) {
  const [pitch, setPitch] = useState(view === "top" ? 90 : 20);
  const { stage, body, controls } = useEQ13Orbit(view, manual, onCamera, select, setPitch);
  const [visible, setVisible] = useState(true);

  useEffect(() => {
    const el = stage.current;
    if (!el) return;
    let inView = true;
    const update = () => setVisible(inView && !document.hidden);
    const observer = new IntersectionObserver(([entry]) => {
      inView = entry.isIntersecting;
      update();
    });
    observer.observe(el);
    document.addEventListener("visibilitychange", update);
    update();
    return () => {
      document.removeEventListener("visibilitychange", update);
      observer.disconnect();
    };
  }, [stage]);

  const lan1 = findEQ13Port(ports, "LAN1");
  const lan2 = findEQ13Port(ports, "LAN2");
  const lan1Up = online && linked(lan1);
  const lan2Up = online && linked(lan2);
  const xray = view === "top" || pitch >= 60;

  return (
    <div
      className="bk-drawing eq13-drawing"
      data-visible={visible}
      role="group"
      tabIndex={0}
      ref={stage}
      {...controls}
      aria-label={tr("机箱，拖动或用方向键旋转，轻点顶盖俯视，回车切换正背面，Home 键回正")}
    >
      <EQ13Defs />
      <div className="bk-orbit eq13-orbit" ref={body} aria-hidden="true">
        <div className="eq13-shadow" style={shadowStyle} />
        <EQ13SideWalls />
        <ChassisLead
          id="LAN1"
          kind="rj45"
          x={302}
          y={132}
          spread={-18}
          plugged={lan1Up}
          hostMode
          origin={EQ13_LEAD_ORIGIN}
          rxMbps={lan1Up && lan1?.ratesValid ? lan1.rxMbps : undefined}
          txMbps={lan1Up && lan1?.ratesValid ? lan1.txMbps : undefined}
        />
        <ChassisLead
          id="LAN2"
          kind="rj45"
          x={378}
          y={132}
          spread={-4}
          plugged={lan2Up}
          hostMode
          origin={EQ13_LEAD_ORIGIN}
          rxMbps={lan2Up && lan2?.ratesValid ? lan2.rxMbps : undefined}
          txMbps={lan2Up && lan2?.ratesValid ? lan2.txMbps : undefined}
        />
        <ChassisLead
          id="AC-C8"
          kind="ac-c8"
          x={460}
          y={132}
          spread={16}
          plugged={online}
          hostMode
          origin={EQ13_LEAD_ORIGIN}
        />
        <EQ13TopLid router={router} storage={storage} io={io} xray={xray} online={online} />
        <EQ13RearFace ports={ports} io={io} cpuTemp={router?.tempC} online={online} still={false} />
        <EQ13FrontFace io={io} online={online} artPrefix={artPrefix} still={false} />
      </div>
    </div>
  );
}

/**
 * Beelink EQ13 3D Digital Twin (126 x 126 x 39 mm unibody).
 * Renders interactive fixed-orthographic rotatable chassis or static fitted-perspective thumbnail.
 */
export function EQ13Chassis(props: EQ13ChassisProps) {
  if (typeof props.size === "number") {
    const { size, ports = [], leads = false, router } = props;
    const pose = leads ? { yaw: -22, pitch: 21 } : eq13PresetPose("rear", 0);
    const boxH = leads ? Math.round(size * 0.58) : Math.round(size * 0.56);
    const { transform, project } = frameEQ13Pose(pose, size, boxH, { withLeads: leads, orthographic: false });
    const staticProject = leads ? { project, yaw: pose.yaw, pitch: pose.pitch } : undefined;
    const online = ports.length > 0;
    const lan1 = findEQ13Port(ports, "LAN1");
    const lan2 = findEQ13Port(ports, "LAN2");
    const lan1Up = online && linked(lan1);
    const lan2Up = online && linked(lan2);

    return (
      <div className="bk-mini eq13-mini" style={{ width: size, height: boxH }} aria-hidden="true">
        <EQ13Defs />
        <div className="bk-orbit eq13-orbit" style={{ transform }}>
          <div className="eq13-shadow" style={shadowStyle} />
          <EQ13SideWalls />
          {leads && (
            <>
              <ChassisLead
                id="LAN1"
                kind="rj45"
                x={302}
                y={132}
                spread={-18}
                plugged={lan1Up}
                hostMode
                origin={EQ13_LEAD_ORIGIN}
                rxMbps={lan1Up && lan1?.ratesValid ? lan1.rxMbps : undefined}
                txMbps={lan1Up && lan1?.ratesValid ? lan1.txMbps : undefined}
                staticProject={staticProject}
              />
              <ChassisLead
                id="LAN2"
                kind="rj45"
                x={378}
                y={132}
                spread={-4}
                plugged={lan2Up}
                hostMode
                origin={EQ13_LEAD_ORIGIN}
                rxMbps={lan2Up && lan2?.ratesValid ? lan2.rxMbps : undefined}
                txMbps={lan2Up && lan2?.ratesValid ? lan2.txMbps : undefined}
                staticProject={staticProject}
              />
              <ChassisLead
                id="AC-C8"
                kind="ac-c8"
                x={460}
                y={132}
                spread={16}
                plugged={online}
                hostMode
                origin={EQ13_LEAD_ORIGIN}
                staticProject={staticProject}
              />
            </>
          )}
          <EQ13TopLid router={router} xray={false} online={online} />
          <EQ13RearFace ports={ports} cpuTemp={router?.tempC} online={online} still />
        </div>
      </div>
    );
  }
  return <EQ13InteractiveChassis {...props} />;
}
