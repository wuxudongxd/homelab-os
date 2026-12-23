import { tr } from "../../i18n/index.ts";
import React from "react";
import { inferBluetoothKind } from "../../engine/liveAdapter";
import { HardwareGlyph } from "../../components/HardwareGlyph";
import { SignalBars } from "../../components/v5/UniFiPrimitives";
import { IconChevronRight as ChevronRight } from "../../components/v5/KubaiIcons";
import { bleSignalTextClass } from "../../lib/signalTone";

export type BluetoothReading = {
  siid: number;
  piid: number;
  value: string | number | boolean | null;
  at?: string;
};

/** Names from Home Assistant's registry. Display only; the manual alias stays separate. */
export type BluetoothIdentity = { name?: string; room?: string; model?: string };

export type BluetoothDevice = BluetoothIdentity & {
  did: string;
  alias?: string;
  gateway?: string;
  type?: "ble" | "mesh";
  rssi?: number;
  hops?: number;
  heartbeat?: string;
  lastSeen?: string;
  mac?: string;
  product?: number;
  properties?: BluetoothReading[];
};

export type BluetoothSnapshot = {
  available: boolean;
  reason?: string;
  readAt: string;
  gateways: (BluetoothIdentity & { did: string; firmware?: string })[] | null;
  devices: BluetoothDevice[] | null;
};

export type BtFilter = "all" | "mesh" | "ble" | "weak";
export type BtSort = "active" | "signal" | "name";

/** Manual alias first, then the registry name, then the DID. The room leads unless the name already says it. */
export function bluetoothLabel(d: BluetoothIdentity & { did: string; alias?: string }): string {
  const alias = d.alias?.trim();
  if (alias) return alias;
  const name = d.name?.trim();
  if (!name) return d.did;
  const room = d.room?.trim();
  return room && !name.includes(room) ? `${room} ${name}` : name;
}

export function dateLabel(v?: string): string {
  return v
    ? new Date(v).toLocaleString("zh-CN", {
        month: "numeric",
        day: "numeric",
        hour: "2-digit",
        minute: "2-digit",
        hour12: false,
      })
    : "—";
}

export function rssiTone(rssi?: number): string {
  return bleSignalTextClass(rssi);
}

export function fmtPropVal(v: BluetoothReading["value"]): string {
  if (v === true) return tr("开");
  if (v === false) return tr("关");
  if (v == null) return "—";
  return String(v);
}

export interface FormattedBleProperty {
  label: string;
  value: string;
  summary: string;
  raw: string;
  recognized: boolean;
  tone?: "warn";
}

function isPresenceDevice(device?: BluetoothDevice): boolean {
  if (!device) return false;
  if (inferBluetoothKind(device) === "presence-sensor") return true;
  const hay = `${device.name ?? ""} ${device.alias ?? ""} ${device.model ?? ""}`.toLowerCase();
  return /人在|人体|感应|occupy|presence|motion/.test(hay);
}

function isPresenceActiveValue(val: BluetoothReading["value"]): boolean {
  if (val === true) return true;
  if (val === false || val == null) return false;
  if (typeof val === "number") return Number.isFinite(val) && val > 0;
  const s = String(val).trim().toLowerCase();
  if (s === "true" || s === "on" || s === "active" || s === "occupied" || s === "detected") return true;
  if (s === "false" || s === "off" || s === "idle" || s === "unoccupied" || s === "none") return false;
  const n = Number(s);
  return Number.isFinite(n) && n > 0;
}

function parseEpochMs(v?: string): number {
  if (!v) return Number.NEGATIVE_INFINITY;
  const ms = Date.parse(v);
  return Number.isFinite(ms) ? ms : Number.NEGATIVE_INFINITY;
}

export function formatBleProperty(p: BluetoothReading, device?: BluetoothDevice): FormattedBleProperty {
  const rawVal = fmtPropVal(p.value);
  const raw = `${p.siid}.${p.piid} = ${rawVal}`;
  const numVal = typeof p.value === "number" ? p.value : Number(p.value);
  const isNum = p.value !== null && p.value !== "" && typeof p.value !== "boolean" && Number.isFinite(numVal);
  const isOn = p.value === true || p.value === 1 || p.value === "1" || p.value === "true";

  switch (p.piid) {
    case 1001: {
      const v = isNum ? `${numVal}°C` : rawVal;
      return { label: tr("温度"), value: v, summary: tr("温度 {0}", v), raw, recognized: true };
    }
    case 1002: {
      const v = isNum ? `${numVal}%` : rawVal;
      return { label: tr("湿度"), value: v, summary: tr("湿度 {0}", v), raw, recognized: true };
    }
    case 1003: {
      const v = isNum ? `${numVal}%` : rawVal;
      const tone = isNum && numVal <= 20 ? "warn" : undefined;
      return { label: tr("电量"), value: v, summary: tr("电量 {0}", v), raw, recognized: true, tone };
    }
    case 1004: {
      const v = isNum ? `${numVal}°C` : rawVal;
      return { label: tr("温度"), value: v, summary: tr("温度 {0}", v), raw, recognized: true };
    }
    case 1005:
    case 1006:
    case 1007: {
      const v = isNum ? `${numVal} lx` : rawVal;
      return { label: tr("光照"), value: v, summary: tr("光照 {0}", v), raw, recognized: true };
    }
    case 1008:
    case 1078: {
      const v = isPresenceActiveValue(p.value) ? tr("有人") : tr("无人");
      return { label: p.piid === 1078 ? tr("人在感应") : tr("人体感应"), value: v, summary: v, raw, recognized: true };
    }
    case 1009:
    case 1019: {
      const v = isOn ? tr("开##门") : tr("关##门");
      return { label: tr("门窗"), value: v, summary: tr("门窗 {0}", v), raw, recognized: true };
    }
    case 1010: {
      const v = isOn ? tr("开") : tr("关");
      return { label: tr("开关"), value: v, summary: tr("开关 {0}", v), raw, recognized: true };
    }
    case 1012: {
      const v = isOn ? tr("开##门") : tr("关##门");
      return { label: tr("门锁"), value: v, summary: tr("门锁 {0}", v), raw, recognized: true };
    }
    case 1013: {
      const v = isNum ? `${numVal}%` : rawVal;
      return { label: tr("耗材"), value: v, summary: tr("耗材 {0}", v), raw, recognized: true };
    }
    case 1014: {
      const v = isOn ? tr("浸水") : tr("正常");
      return { label: tr("水浸"), value: v, summary: tr("水浸 {0}", v), raw, recognized: true };
    }
    case 1015: {
      const v = isOn ? tr("告警") : tr("正常");
      return { label: tr("烟雾"), value: v, summary: tr("烟雾 {0}", v), raw, recognized: true };
    }
    case 1017: {
      const v = isNum ? `${numVal}s` : rawVal;
      return { label: tr("无人时长"), value: v, summary: tr("无人 {0}", v), raw, recognized: true };
    }
    case 1018: {
      const v = isOn ? tr("有光") : tr("无光");
      return { label: tr("光照感应"), value: v, summary: v, raw, recognized: true };
    }
    case 1020: {
      const v = isNum ? `${numVal}%` : rawVal;
      return { label: tr("亮度"), value: v, summary: tr("亮度 {0}", v), raw, recognized: true };
    }
    case 1021: {
      const v = isNum ? `${numVal}K` : rawVal;
      return { label: tr("色温"), value: v, summary: tr("色温 {0}", v), raw, recognized: true };
    }
    default: {
      if (isPresenceDevice(device) && p.siid === 2 && (p.piid === 1 || typeof p.value === "boolean")) {
        const v = isPresenceActiveValue(p.value) ? tr("有人") : tr("无人");
        return { label: tr("人在感应"), value: v, summary: v, raw, recognized: true };
      }
      return {
        label: tr("原始上报 ({0}.{1})", p.siid, p.piid),
        value: rawVal,
        summary: tr("已上报"),
        raw,
        recognized: false,
      };
    }
  }
}

function summarizeBleProperties(
  props?: BluetoothReading[],
  device?: BluetoothDevice,
): { text: string; title: string; tone?: "warn" } | null {
  if (!props || props.length === 0) return null;
  const formatted = props.map((p) => formatBleProperty(p, device));
  const reversed = [...formatted].reverse();
  const primary =
    (isPresenceDevice(device)
      ? reversed.find((item) => item.label === tr("人在感应") || item.label === tr("人体感应"))
      : undefined) ??
    reversed.find((item) => item.recognized) ??
    formatted[formatted.length - 1];
  const title = formatted.map((item) => item.raw).join(" / ");
  return { text: primary.summary, title, tone: primary.tone };
}

export function computeBluetoothCounts(allDevices: BluetoothDevice[]) {
  let mesh = 0;
  let ble = 0;
  let weak = 0;
  const byGw: Record<string, number> = {};
  for (const d of allDevices) {
    if (d.type === "mesh") mesh++;
    else if (d.type === "ble") ble++;
    if (typeof d.rssi === "number" && d.rssi < -65) weak++;
    if (d.gateway) byGw[d.gateway] = (byGw[d.gateway] ?? 0) + 1;
  }
  return { total: allDevices.length, mesh, ble, weak, byGw };
}

export function filterBluetoothDevices(
  allDevices: BluetoothDevice[],
  filter: BtFilter,
  gatewayFilter: string,
  search: string,
  sortBy: BtSort,
  gatewayName: (did?: string) => string,
): BluetoothDevice[] {
  const q = search.trim().toLowerCase();
  const list = allDevices.filter((d) => {
    if (filter === "mesh" && d.type !== "mesh") return false;
    if (filter === "ble" && d.type !== "ble") return false;
    if (filter === "weak" && !(typeof d.rssi === "number" && d.rssi < -65)) return false;
    if (gatewayFilter !== "all" && d.gateway !== gatewayFilter) return false;
    if (q) {
      const hay = `${bluetoothLabel(d)} ${d.model ?? ""} ${d.did} ${d.mac ?? ""} ${gatewayName(d.gateway)}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });

  list.sort((a, b) => {
    if (sortBy === "signal") {
      const ra = typeof a.rssi === "number" ? a.rssi : -999;
      const rb = typeof b.rssi === "number" ? b.rssi : -999;
      if (ra !== rb) return ra - rb;
    } else if (sortBy === "name") {
      return bluetoothLabel(a).localeCompare(bluetoothLabel(b), "zh-CN");
    }
    const ta = parseEpochMs(a.lastSeen);
    const tb = parseEpochMs(b.lastSeen);
    if (ta !== tb) return tb - ta;
    return bluetoothLabel(a).localeCompare(bluetoothLabel(b), "zh-CN");
  });
  return list;
}

interface BluetoothRowProps {
  device: BluetoothDevice;
  open: boolean;
  gatewayLabel: string;
  showRssi?: boolean;
  onToggle: () => void;
  aliasSlot: React.ReactNode;
}

export function BluetoothDesktopRow({
  device: d,
  open,
  gatewayLabel,
  showRssi = true,
  onToggle,
  aliasSlot,
}: BluetoothRowProps) {
  const propCount = d.properties?.length ?? 0;
  const propSummary = summarizeBleProperties(d.properties, d);

  return (
    <>
      <tr onClick={onToggle} className={`clickable ${open ? "bg-[var(--u5-selected)]/60" : ""}`}>
        <td>
          <div className="flex min-w-0 items-center gap-2.5">
            <HardwareGlyph kind={inferBluetoothKind(d)} size="sm" />
            <div className="min-w-0 flex-1">
              <div className="truncate font-medium text-[var(--u5-ink)]">{bluetoothLabel(d)}</div>
              <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{d.model || d.did}</div>
            </div>
          </div>
        </td>
        <td>
          <div className="flex items-center gap-1.5">
            <span
              className={`u5-badge ${
                d.type === "mesh"
                  ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                  : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
              }`}
            >
              {d.type === "mesh" ? "Mesh" : d.type === "ble" ? "BLE" : "—"}
            </span>
            {d.type === "mesh" && d.hops != null && (
              <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {d.hops === 0 ? tr("直连") : tr("{0} 跳", d.hops)}
              </span>
            )}
          </div>
        </td>
        <td>
          <div className="truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{gatewayLabel}</div>
        </td>
        {showRssi && (
          <td className="u5-mono">
            {typeof d.rssi === "number" ? (
              <span className={`inline-flex items-center font-medium ${bleSignalTextClass(d.rssi)}`}>
                <SignalBars dbm={d.rssi} />
                {d.rssi} dBm
              </span>
            ) : (
              <span className="text-[var(--u5-ink-3)]">—</span>
            )}
          </td>
        )}
        <td className="text-[length:var(--u5-fs-sm)]">
          {propSummary ? (
            <span
              className={`u5-mono block truncate ${
                propSummary.tone === "warn" ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-2)]"
              }`}
              title={propSummary.title}
            >
              {propSummary.text}
            </span>
          ) : (
            <span className="text-[var(--u5-ink-3)]">{tr("心跳正常")}</span>
          )}
        </td>
        <td className="u5-mono text-right text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{dateLabel(d.lastSeen)}</td>
      </tr>
      {open && (
        <tr className="bg-[var(--u5-subtle)]/45">
          <td colSpan={showRssi ? 6 : 5} className="!py-3.5">
            <div className="grid grid-cols-1 gap-4 px-2 lg:grid-cols-2">
              <div className="flex flex-col gap-2.5 text-[length:var(--u5-fs-sm)]">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-medium text-[var(--u5-ink)]">{tr("设备标识与别名")}</span>
                  {aliasSlot}
                </div>
                <div className="grid grid-cols-2 gap-x-6 gap-y-1.5 border-t border-[var(--u5-hairline)] pt-2">
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--u5-ink-3)]">{tr("设备号")}</span>
                    <span className="u5-mono truncate text-[var(--u5-ink)]">{d.did}</span>
                  </div>
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--u5-ink-3)]">{tr("型号")}</span>
                    <span className="u5-mono truncate text-[var(--u5-ink)]">{d.model || "—"}</span>
                  </div>
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--u5-ink-3)]">{tr("心跳")}</span>
                    <span className="u5-mono text-[var(--u5-ink-2)]">{dateLabel(d.heartbeat)}</span>
                  </div>
                  {d.mac && (
                    <div className="flex justify-between gap-2">
                      <span className="text-[var(--u5-ink-3)]">MAC</span>
                      <span className="u5-mono text-[var(--u5-ink)]">{d.mac}</span>
                    </div>
                  )}
                </div>
              </div>

              <div className="flex flex-col gap-2 text-[length:var(--u5-fs-sm)] lg:border-l lg:border-[var(--u5-hairline)] lg:pl-5">
                <span className="font-medium text-[var(--u5-ink)]">{tr("最近属性上报")}</span>
                {propCount === 0 ? (
                  <span className="text-[var(--u5-ink-3)]">{tr("暂无近期属性变更记录")}</span>
                ) : (
                  <div className="divide-y divide-[var(--u5-hairline)]">
                    {d.properties!.slice().reverse().map((p, idx) => {
                      const info = formatBleProperty(p, d);
                      return (
                        <div key={idx} className="flex items-center justify-between gap-2 py-1" title={info.raw}>
                          <span className="text-[var(--u5-ink-3)]">{info.label}</span>
                          <span
                            className={`u5-mono ${
                              info.tone === "warn" ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink)]"
                            }`}
                          >
                            {info.value}
                            <span className="ml-2.5 font-normal text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{dateLabel(p.at)}</span>
                          </span>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            </div>
          </td>
        </tr>
      )}
    </>
  );
}

export function BluetoothDesktopTable({
  devices,
  openId,
  gatewayName,
  showRssi = true,
  onToggleId,
  renderAlias,
}: {
  devices: BluetoothDevice[];
  openId?: string;
  gatewayName: (did?: string) => string;
  showRssi?: boolean;
  onToggleId: (did: string) => void;
  renderAlias: (device: BluetoothDevice) => React.ReactNode;
}) {
  return (
    <div className="overflow-x-auto">
      <table className="u5-tbl w-full table-fixed">
        <colgroup>
          <col style={{ width: showRssi ? "28%" : "32%" }} />
          <col style={{ width: showRssi ? "14%" : "16%" }} />
          <col style={{ width: showRssi ? "18%" : "22%" }} />
          {showRssi && <col style={{ width: "12%" }} />}
          <col style={{ width: showRssi ? "14%" : "16%" }} />
          <col style={{ width: "14%" }} />
        </colgroup>
        <thead>
          <tr>
            <th>{tr("蓝牙设备")}</th>
            <th>{showRssi ? tr("协议 / 跳数") : tr("协议")}</th>
            <th>{tr("接入蓝牙网关")}</th>
            {showRssi && <th>{tr("信号强度")}</th>}
            <th>{tr("近期上报")}</th>
            <th className="text-right">{tr("最近活跃")}</th>
          </tr>
        </thead>
        <tbody>
          {devices.map((d) => (
            <BluetoothDesktopRow
              key={d.did}
              device={d}
              open={openId === d.did}
              gatewayLabel={gatewayName(d.gateway)}
              showRssi={showRssi}
              onToggle={() => onToggleId(d.did)}
              aliasSlot={renderAlias(d)}
            />
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function BluetoothMobileRow({
  device: d,
  open,
  gatewayLabel,
  showRssi = true,
  onToggle,
  aliasSlot,
}: BluetoothRowProps) {
  const protoLabel = d.type === "mesh" ? "Mesh" : d.type === "ble" ? "BLE" : "";
  const hasGateway = Boolean(gatewayLabel && gatewayLabel !== "—");
  const mobileSub = [protoLabel, hasGateway ? gatewayLabel : ""].filter(Boolean).join(" / ");

  return (
    <div className="min-w-0">
      <button
        type="button"
        aria-expanded={open}
        onClick={onToggle}
        className="flex min-h-[58px] w-full items-center gap-3 px-4 py-2.5 text-left active:bg-[var(--u5-hover)]"
      >
        <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)]">
          <HardwareGlyph kind={inferBluetoothKind(d)} size="sm" />
        </div>
        <div className="min-w-0 flex-1">
          <div className="truncate text-[length:var(--u5-fs-md)] font-medium text-[var(--u5-ink)]">{bluetoothLabel(d)}</div>
          <div className="mt-0.5 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
            {mobileSub || d.model || d.did}
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          {showRssi && (
            <span className={`u5-mono text-[length:var(--u5-fs-base)] font-medium ${bleSignalTextClass(d.rssi)}`}>
              {typeof d.rssi === "number" ? `${d.rssi} dBm` : "—"}
            </span>
          )}
          <ChevronRight
            size={14}
            className={`text-[var(--u5-ink-3)] transition-transform ${open ? "rotate-90" : ""}`}
          />
        </div>
      </button>
      {open && (
        <div className="grid gap-2 border-t border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-4 py-3 text-[length:var(--u5-fs-sm)]">
          {aliasSlot}
          <dl className="divide-y divide-[var(--u5-hairline)]">
            <div className="flex justify-between gap-2 py-1.5">
              <dt className="text-[var(--u5-ink-3)]">{tr("设备号")}</dt>
              <dd className="u5-mono break-all text-[var(--u5-ink)]">{d.did}</dd>
            </div>
            {d.model && (
              <div className="flex justify-between gap-2 py-1.5">
                <dt className="text-[var(--u5-ink-3)]">{tr("型号")}</dt>
                <dd className="u5-mono break-all text-[var(--u5-ink)]">{d.model}</dd>
              </div>
            )}
            {d.mac && (
              <div className="flex justify-between gap-2 py-1.5">
                <dt className="text-[var(--u5-ink-3)]">MAC</dt>
                <dd className="u5-mono text-[var(--u5-ink)]">{d.mac}</dd>
              </div>
            )}
            <div className="flex justify-between gap-2 py-1.5">
              <dt className="text-[var(--u5-ink-3)]">{tr("协议")}</dt>
              <dd className="text-[var(--u5-ink)]">
                {d.type === "mesh"
                  ? tr("蓝牙 Mesh{0}", d.hops != null ? (d.hops === 0 ? tr(" / 直连") : tr(" / {0} 跳", d.hops)) : "")
                  : d.type === "ble"
                    ? tr("低功耗蓝牙 BLE")
                    : "—"}
              </dd>
            </div>
            <div className="flex justify-between gap-2 py-1.5">
              <dt className="text-[var(--u5-ink-3)]">{tr("最近活跃")}</dt>
              <dd className="u5-mono text-[var(--u5-ink-2)]">{dateLabel(d.lastSeen)}</dd>
            </div>
            {d.properties?.slice().reverse().map((p, i) => {
              const info = formatBleProperty(p, d);
              return (
                <div key={i} className="flex justify-between gap-2 py-1.5" title={info.raw}>
                  <dt className="text-[var(--u5-ink-3)]">{info.label}</dt>
                  <dd
                    className={`u5-mono text-right ${
                      info.tone === "warn" ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink)]"
                    }`}
                  >
                    {info.value}
                    <span className="ml-2 font-normal text-[var(--u5-ink-3)]">{dateLabel(p.at)}</span>
                  </dd>
                </div>
              );
            })}
          </dl>
        </div>
      )}
    </div>
  );
}
