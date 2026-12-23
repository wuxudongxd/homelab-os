import type { EthernetPort, HardwareIOTelemetry, StorageDrive } from "../../types/network";

// Symmetric 1:1 isometric basis for square 126 x 126 mm Beelink EQ13 inside viewBox 0 0 760 480
export const EQ13_ISO_OX = 380;
export const EQ13_ISO_UX = 160;
export const EQ13_ISO_UY = 66;
export const EQ13_ISO_VX = -160;
export const EQ13_ISO_VY = 66;

export function eq13Pt(u: number, v: number, y0: number): [number, number] {
  return [EQ13_ISO_OX + u * EQ13_ISO_UX + v * EQ13_ISO_VX, y0 + u * EQ13_ISO_UY + v * EQ13_ISO_VY];
}

export function eq13Poly(pts: Array<[number, number]>): string {
  return pts.map(([x, y]) => `${x.toFixed(1)},${y.toFixed(1)}`).join(" ");
}

export function eq13IsoRect(u1: number, v1: number, u2: number, v2: number, y0: number): string {
  return eq13Poly([eq13Pt(u1, v1, y0), eq13Pt(u2, v1, y0), eq13Pt(u2, v2, y0), eq13Pt(u1, v2, y0)]);
}

export function eq13ThermalStroke(c?: number): string {
  if (typeof c !== "number" || !Number.isFinite(c) || c <= 0) return "var(--u5-ink-3)";
  if (c < 45) return "var(--u5-ok)";
  if (c < 58) return "var(--u5-blue)";
  if (c < 70) return "var(--u5-warn)";
  return "var(--u5-bad)";
}

function Eq13IsoSlab({
  u1,
  v1,
  u2,
  v2,
  y0,
  h,
  topFill,
  leftFill,
  rightFill,
  stroke = "#243449",
  strokeWidth = 0.9,
}: {
  u1: number;
  v1: number;
  u2: number;
  v2: number;
  y0: number;
  h: number;
  topFill: string;
  leftFill: string;
  rightFill: string;
  stroke?: string;
  strokeWidth?: number;
}) {
  const fl1 = eq13Pt(u1, v2, y0);
  const fl2 = eq13Pt(u2, v2, y0);
  const fr2 = eq13Pt(u2, v1, y0);
  return (
    <>
      <polygon
        points={eq13Poly([fl1, fl2, [fl2[0], fl2[1] + h], [fl1[0], fl1[1] + h]])}
        fill={leftFill}
        stroke={stroke}
        strokeWidth={strokeWidth}
        strokeLinejoin="round"
      />
      <polygon
        points={eq13Poly([fl2, fr2, [fr2[0], fr2[1] + h], [fl2[0], fl2[1] + h]])}
        fill={rightFill}
        stroke={stroke}
        strokeWidth={strokeWidth}
        strokeLinejoin="round"
      />
      <polygon
        points={eq13IsoRect(u1, v1, u2, v2, y0)}
        fill={topFill}
        stroke={stroke}
        strokeWidth={strokeWidth}
        strokeLinejoin="round"
      />
    </>
  );
}

/** Layer 1: Matte navy-slate unibody shell + MSC 2.0 copper heatpipe + stationary centrifugal blower. */
export function UnibodyCoolingLayer({
  y0,
  cpuTemp,
  selected,
}: {
  y0: number;
  cpuTemp?: number;
  selected: boolean;
}) {
  const blower = eq13Pt(0.42, 0.5, y0 - 1);
  const stroke = selected ? "var(--u5-blue)" : "#334763";

  return (
    <g>
      <Eq13IsoSlab
        u1={0}
        v1={0}
        u2={1}
        v2={1}
        y0={y0}
        h={16}
        topFill="#24354c"
        leftFill="#1a2739"
        rightFill="#141f2e"
        stroke={stroke}
        strokeWidth={selected ? 1.8 : 1}
      />
      {/* Inset top chamfer border */}
      <polygon
        points={eq13IsoRect(0.05, 0.05, 0.95, 0.95, y0 - 0.5)}
        fill="none"
        stroke="#627d9e"
        strokeOpacity="0.4"
        strokeWidth="1"
      />
      {/* Rear MSC 2.0 exhaust fin bank along v = 0.08..0.20 */}
      <Eq13IsoSlab
        u1={0.14}
        v1={0.08}
        u2={0.72}
        v2={0.22}
        y0={y0 - 2}
        h={6}
        topFill="#334155"
        leftFill="#1e293b"
        rightFill="#0f172a"
        stroke="#475569"
      />
      {/* Copper heatpipe routing from N100 thermal block to exhaust fins */}
      <path
        d={`M ${blower[0].toFixed(1)} ${blower[1].toFixed(1)} L ${eq13Pt(0.44, 0.16, y0 - 2)[0].toFixed(1)} ${eq13Pt(0.44, 0.16, y0 - 2)[1].toFixed(1)}`}
        stroke="#c97b4b"
        strokeWidth="7"
        strokeLinecap="round"
        opacity="0.92"
      />
      {/* Stationary MSC 2.0 centrifugal blower shroud (no fake rotation without RPM sensor) */}
      <g transform={`translate(${blower[0].toFixed(1)} ${blower[1].toFixed(1)}) scale(1 0.44)`}>
        <circle r="44" fill="#101824" stroke={eq13ThermalStroke(cpuTemp)} strokeWidth="3.2" />
        <circle r="35" fill="#172233" stroke="#334155" strokeWidth="1.4" />
        {Array.from({ length: 9 }, (_, i) => (
          <path
            key={i}
            transform={`rotate(${(i * 360) / 9})`}
            d="M8 -3 C20 -6 27 -1 32 5 L28 9 C21 4 14 2 7 4 Z"
            fill="#2b3a4f"
            stroke="#475569"
            strokeWidth="1"
          />
        ))}
        <circle r="11" fill="#1e293b" stroke="#64748b" strokeWidth="1.4" />
      </g>
      <text
        x={eq13Pt(0.76, 0.72, y0)[0]}
        y={eq13Pt(0.76, 0.72, y0)[1]}
        textAnchor="middle"
        className="ex-chip-label"
      >
        MSC 2.0
      </text>
    </g>
  );
}

/** Layer 2: Square PCB with Intel N100, Intel UHD i915, 16GB DDR5 SO-DIMM, AX201 Wi-Fi/BT, and Dual I226-V NICs. */
export function MainboardLayer({
  y0,
  cpuTemp,
  ramTemp,
  wifiTemp,
  lan1Up,
  lan2Up,
  selected,
}: {
  y0: number;
  cpuTemp?: number;
  ramTemp?: number;
  wifiTemp?: number;
  lan1Up: boolean;
  lan2Up: boolean;
  selected: boolean;
}) {
  const stroke = selected ? "var(--u5-blue)" : "#1e3a5f";
  return (
    <g>
      <Eq13IsoSlab
        u1={0.04}
        v1={0.04}
        u2={0.96}
        v2={0.96}
        y0={y0}
        h={8}
        topFill="#10253c"
        leftFill="#0b1a2b"
        rightFill="#081422"
        stroke={stroke}
        strokeWidth={selected ? 1.8 : 1}
      />
      {/* Intel N100 SoC metallic IHS */}
      <Eq13IsoSlab
        u1={0.28}
        v1={0.34}
        u2={0.54}
        v2={0.60}
        y0={y0 - 4}
        h={5}
        topFill="#475569"
        leftFill="#334155"
        rightFill="#1e293b"
        stroke={eq13ThermalStroke(cpuTemp)}
        strokeWidth={1.6}
      />
      <text x={eq13Pt(0.41, 0.47, y0 - 3)[0]} y={eq13Pt(0.41, 0.47, y0 - 3)[1]} textAnchor="middle" className="ex-chip-label">
        N100
      </text>
      {/* 16GB DDR5 SO-DIMM (spd5118) */}
      <Eq13IsoSlab
        u1={0.12}
        v1={0.24}
        u2={0.23}
        v2={0.82}
        y0={y0 - 4}
        h={5}
        topFill="#143a2e"
        leftFill="#0e2a21"
        rightFill="#091f18"
        stroke={eq13ThermalStroke(ramTemp)}
        strokeWidth={1.4}
      />
      <text x={eq13Pt(0.17, 0.54, y0 - 3)[0]} y={eq13Pt(0.17, 0.54, y0 - 3)[1]} textAnchor="middle" className="ex-chip-micro">
        DDR5
      </text>
      {/* Intel AX201 CNVi Wi-Fi 6 / BT 5.2 card */}
      <Eq13IsoSlab
        u1={0.62}
        v1={0.64}
        u2={0.86}
        v2={0.84}
        y0={y0 - 3}
        h={4}
        topFill="#1e2f46"
        leftFill="#162233"
        rightFill="#0f172a"
        stroke={eq13ThermalStroke(wifiTemp)}
        strokeWidth={1.3}
      />
      <text x={eq13Pt(0.74, 0.74, y0 - 2)[0]} y={eq13Pt(0.74, 0.74, y0 - 2)[1]} textAnchor="middle" className="ex-chip-micro">
        AX201
      </text>
      {/* Dual Intel I226-V 2.5GbE controller ICs along rear edge */}
      {[
        { u: 0.48, up: lan1Up, label: "I226-1" },
        { u: 0.64, up: lan2Up, label: "I226-2" },
      ].map((nic) => (
        <g key={nic.label}>
          <Eq13IsoSlab
            u1={nic.u}
            v1={0.11}
            u2={nic.u + 0.12}
            v2={0.23}
            y0={y0 - 3}
            h={4}
            topFill={nic.up ? "#1d4ed8" : "#243040"}
            leftFill={nic.up ? "#1e40af" : "#18212e"}
            rightFill={nic.up ? "#1e3a8a" : "#111824"}
            stroke={nic.up ? "#60a5fa" : "#475569"}
            strokeWidth={1.1}
          />
        </g>
      ))}
    </g>
  );
}

/** Layer 3: Dual parallel M.2 2280 NVMe SSD slots + built-in 85W AC-DC PSU shield. */
export function StoragePsuLayer({
  y0,
  nvme0,
  nvme1,
  online,
  selected,
}: {
  y0: number;
  nvme0?: StorageDrive;
  nvme1?: StorageDrive;
  online: boolean;
  selected: boolean;
}) {
  const stroke = selected ? "var(--u5-blue)" : "#334155";
  const t0 = online && nvme0?.tempC && nvme0.tempC > 0 ? nvme0.tempC : undefined;
  const t1 = online && nvme1?.tempC && nvme1.tempC > 0 ? nvme1.tempC : undefined;
  const io0 = online && ((nvme0?.readMBs ?? 0) > 0.1 || (nvme0?.writeMBs ?? 0) > 0.1);
  const io1 = online && ((nvme1?.readMBs ?? 0) > 0.1 || (nvme1?.writeMBs ?? 0) > 0.1);

  return (
    <g>
      {/* Sub-frame tray */}
      <polygon
        points={eq13IsoRect(0.06, 0.06, 0.94, 0.94, y0 + 2)}
        fill="#0d1522"
        fillOpacity="0.65"
        stroke={stroke}
        strokeWidth={selected ? 1.6 : 0.9}
        strokeDasharray={selected ? undefined : "4 4"}
      />
      {/* NVMe 0 (/vol1) */}
      <Eq13IsoSlab
        u1={0.14}
        v1={0.22}
        u2={0.34}
        v2={0.78}
        y0={y0 - 3}
        h={6}
        topFill="#182b40"
        leftFill="#112030"
        rightFill="#0b1622"
        stroke={eq13ThermalStroke(t0)}
        strokeWidth={1.6}
      />
      <text x={eq13Pt(0.24, 0.46, y0 - 2)[0]} y={eq13Pt(0.24, 0.46, y0 - 2)[1]} textAnchor="middle" className="ex-chip-label">
        NVMe 0
      </text>
      <text x={eq13Pt(0.24, 0.62, y0 - 2)[0]} y={eq13Pt(0.24, 0.62, y0 - 2)[1]} textAnchor="middle" className="ex-chip-sub">
        {t0 != null ? `${Math.round(t0)}°C` : "—"}
      </text>
      {io0 && (
        <circle cx={eq13Pt(0.24, 0.28, y0 - 3)[0]} cy={eq13Pt(0.24, 0.28, y0 - 3)[1]} r="3.2" fill="#38bdf8" />
      )}

      {/* NVMe 1 (/vol2) */}
      <Eq13IsoSlab
        u1={0.40}
        v1={0.22}
        u2={0.60}
        v2={0.78}
        y0={y0 - 3}
        h={6}
        topFill="#182b40"
        leftFill="#112030"
        rightFill="#0b1622"
        stroke={eq13ThermalStroke(t1)}
        strokeWidth={1.6}
      />
      <text x={eq13Pt(0.50, 0.46, y0 - 2)[0]} y={eq13Pt(0.50, 0.46, y0 - 2)[1]} textAnchor="middle" className="ex-chip-label">
        NVMe 1
      </text>
      <text x={eq13Pt(0.50, 0.62, y0 - 2)[0]} y={eq13Pt(0.50, 0.62, y0 - 2)[1]} textAnchor="middle" className="ex-chip-sub">
        {t1 != null ? `${Math.round(t1)}°C` : "—"}
      </text>
      {io1 && (
        <circle cx={eq13Pt(0.50, 0.28, y0 - 3)[0]} cy={eq13Pt(0.50, 0.28, y0 - 3)[1]} r="3.2" fill="#38bdf8" />
      )}

      {/* Integrated 85W AC-DC Shielded PSU module */}
      <Eq13IsoSlab
        u1={0.67}
        v1={0.14}
        u2={0.90}
        v2={0.82}
        y0={y0 - 6}
        h={12}
        topFill="#222a36"
        leftFill="#181e28"
        rightFill="#10151d"
        stroke="#64748b"
        strokeWidth={1.2}
      />
      <text x={eq13Pt(0.78, 0.44, y0 - 5)[0]} y={eq13Pt(0.78, 0.44, y0 - 5)[1]} textAnchor="middle" className="ex-chip-label">
        85W PSU
      </text>
      <text x={eq13Pt(0.78, 0.60, y0 - 5)[0]} y={eq13Pt(0.78, 0.60, y0 - 5)[1]} textAnchor="middle" className="ex-chip-micro">
        AC-C8
      </text>
    </g>
  );
}

/** Layer 4: Perforated MSC 2.0 bottom-intake baseplate + Rear 2x2.5G RJ45/HDMI/USB/AC & Front I/O. */
export function BaseIoLayer({
  y0,
  ports,
  io,
  online,
  selected,
}: {
  y0: number;
  ports: EthernetPort[];
  io?: HardwareIOTelemetry;
  online: boolean;
  selected: boolean;
}) {
  const stroke = selected ? "var(--u5-blue)" : "#334763";
  const lan1Up = online && Boolean(ports[0]?.status.startsWith("up"));
  const lan2Up = online && Boolean(ports[1]?.status.startsWith("up"));
  const hdmi1On = online && io?.hdmi === "connected";
  const hdmi2On = online && io?.hdmi2 === "connected";

  return (
    <g>
      <Eq13IsoSlab
        u1={0}
        v1={0}
        u2={1}
        v2={1}
        y0={y0}
        h={14}
        topFill="#1c293b"
        leftFill="#141e2c"
        rightFill="#0e1622"
        stroke={stroke}
        strokeWidth={selected ? 1.8 : 1}
      />
      {/* Perforated bottom intake vent array */}
      <polygon
        points={eq13IsoRect(0.14, 0.18, 0.86, 0.82, y0 - 0.4)}
        fill="url(#eq13-intake-mesh)"
        stroke="#2c3e55"
        strokeWidth="0.8"
      />
      {/* Rear 2.5G RJ45 status LED dots along rear edge */}
      <circle cx={eq13Pt(0.54, 0.06, y0)[0]} cy={eq13Pt(0.54, 0.06, y0)[1]} r="4" fill={lan1Up ? "#38bdf8" : "#334155"} />
      <circle cx={eq13Pt(0.68, 0.06, y0)[0]} cy={eq13Pt(0.68, 0.06, y0)[1]} r="4" fill={lan2Up ? "#22c55e" : "#334155"} />
      {/* HDMI 1 & 2 dots */}
      <circle cx={eq13Pt(0.32, 0.06, y0)[0]} cy={eq13Pt(0.32, 0.06, y0)[1]} r="3" fill={hdmi1On ? "#22c55e" : "#334155"} />
      <circle cx={eq13Pt(0.42, 0.06, y0)[0]} cy={eq13Pt(0.42, 0.06, y0)[1]} r="3" fill={hdmi2On ? "#22c55e" : "#334155"} />
      {/* Front power LED bar along front edge */}
      <circle cx={eq13Pt(0.76, 0.94, y0)[0]} cy={eq13Pt(0.76, 0.94, y0)[1]} r="3.6" fill={online ? "#d8f3ff" : "#334155"} />
    </g>
  );
}
