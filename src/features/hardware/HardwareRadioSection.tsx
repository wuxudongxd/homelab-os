import { tr } from "../../i18n/index.ts";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import {
  IconChevronRight as ChevronRight,
  IconRefresh as RefreshCw,
} from "../../components/v5/KubaiIcons";
import type { ClientDevice, NetworkSnapshot } from "../../types/network";
import {
  isFnosMode,
  resolveCapabilities,
  txPowerModeLabel,
} from "../../engine/capabilities";
import {
  fetchLiveRadios,
  type LiveRadioHistoryPoint,
  type LiveRadioStat,
} from "../../engine/liveAdapter";
import {
  classifyWifiRssi,
  isWeakWifiRssi,
  wifiSignalLabel,
  wifiSignalTextClass,
} from "../../lib/signalTone";
import { isRouterOrApClient } from "../../lib/clientGuards.ts";
import { HardwareGlyph } from "../../components/HardwareGlyph";
import {
  CapsuleSeg,
  DualAreaChart,
  OutlineSeg,
  SignalBars,
  fmtCompactRate,
} from "../../components/v5/UniFiPrimitives";
import {
  GaussianSpectrumSvg,
  RadioInterferenceBarChart,
  fmtFreqGhz,
} from "./RadioCharts";

function signalBadgeClass(dbm: number | null): string {
  const tier = classifyWifiRssi(dbm);
  if (tier === "excellent" || tier === "good") return "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]";
  if (tier === "fair") return "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]";
  if (tier === "poor") return "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]";
  return "text-[var(--u5-ink-3)]";
}

function formatTxPower(radio: LiveRadioStat): string {
  if (typeof radio.txPowerDbm === "number" && radio.txPowerDbm > 0) {
    return `${radio.txPowerDbm} dBm`;
  }
  return txPowerModeLabel(radio.txPowerMode) || "—";
}

function bandChannelSummary(
  radio: LiveRadioStat | undefined,
  fallbackCount: number,
  canNeighborScan: boolean,
) {
  if (!radio) {
    return {
      statusLabel: "—",
      statusTone: "text-[var(--u5-ink-3)]",
      channelTag: "",
      subText: tr("{0} 台在线", fallbackCount),
    };
  }
  const scanOk = canNeighborScan && radio.scanAvailable !== false;
  const crowded = scanOk && (radio.coChannelExternal >= 3 || radio.strongNeighbors >= 6);
  const highNoise = typeof radio.noiseFloorDbm === "number" && radio.noiseFloorDbm < 0 && radio.noiseFloorDbm >= -82;
  const busy = crowded || highNoise;
  const noisePart =
    typeof radio.noiseFloorDbm === "number" && radio.noiseFloorDbm < 0
      ? tr("底噪 {0} dBm", radio.noiseFloorDbm)
      : "";
  const widthPart = radio.widthMhz ? `${radio.widthMhz} MHz` : fmtFreqGhz(radio.freqGhz);
  const countPart = tr("{0} 台在线", radio.clientsCount || fallbackCount);
  return {
    statusLabel: !scanOk
      ? highNoise
        ? tr("底噪偏高")
        : tr("运行中")
      : busy
        ? tr("偏忙")
        : tr("洁净"),
    statusTone: busy ? "text-[var(--u5-warn)]" : "text-[var(--u5-ok)]",
    channelTag: `CH ${radio.channel}`,
    subText: noisePart ? `${noisePart} / ${widthPart}` : `${widthPart} / ${countPart}`,
  };
}

function RadioClientsList({
  wifiOnline,
  filteredWifiClients,
  wifiClientFilter,
  onFilterChange,
  count5g,
  sigWeak,
  hasClientRssi,
  compact,
  onSelectClient,
}: {
  wifiOnline: ClientDevice[];
  filteredWifiClients: ClientDevice[];
  wifiClientFilter: "all" | "5g" | "2.4g" | "iot" | "weak";
  onFilterChange: (next: "all" | "5g" | "2.4g" | "iot" | "weak") => void;
  count5g: number;
  sigWeak: number;
  hasClientRssi: boolean;
  compact: boolean;
  onSelectClient: (id: string) => void;
}) {
  const effectiveFilter = !hasClientRssi && wifiClientFilter === "weak" ? "all" : wifiClientFilter;
  const showLinkSpeed = wifiOnline.some((c) => typeof c.linkSpeedMbps === "number" && c.linkSpeedMbps > 0);
  const tableColSpan = 4 + (showLinkSpeed ? 1 : 0) + (hasClientRssi ? 1 : 0);
  const compactOptions: Array<{ id: "all" | "5g" | "2.4g" | "iot" | "weak"; label: string }> = [
    { id: "all", label: tr("全部") },
    { id: "5g", label: "5G" },
    { id: "2.4g", label: "2.4G" },
    { id: "iot", label: "IoT" },
    ...(hasClientRssi ? [{ id: "weak" as const, label: tr("弱信号") }] : []),
  ];
  const desktopOptions: Array<{ id: "all" | "5g" | "2.4g" | "iot" | "weak"; label: string }> = [
    { id: "all", label: tr("全部 {0}", wifiOnline.length) },
    { id: "5g", label: `5G ${count5g}` },
    { id: "2.4g", label: `2.4G ${wifiOnline.filter((c) => c.band === "2.4g").length}` },
    { id: "iot", label: `IoT ${wifiOnline.filter((c) => c.band === "iot").length}` },
    ...(hasClientRssi ? [{ id: "weak" as const, label: tr("弱信号 {0}", sigWeak) }] : []),
  ];
  return (
    <section className="u5-m-card lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:pt-5 lg:!shadow-none">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2.5 px-4 pt-4 lg:px-0 lg:pt-0">
        <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <span className="u5-sec-title">{tr("无线终端信号")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("{0} 台", filteredWifiClients.length)}</span>
        </div>
        {compact ? (
          <div className="w-full">
            <OutlineSeg
              ariaLabel={tr("无线终端频段筛选")}
              value={effectiveFilter}
              onChange={onFilterChange}
              options={compactOptions}
            />
          </div>
        ) : (
          <div>
            <CapsuleSeg
              value={effectiveFilter}
              onChange={onFilterChange}
              options={desktopOptions}
            />
          </div>
        )}
      </div>

      {compact ? (
        <div className="divide-y divide-[var(--u5-hairline)] px-4 pb-1">
          {!filteredWifiClients.length && <p className="py-5 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("无匹配终端")}</p>}
          {filteredWifiClients.map((c) => {
            const signal = typeof c.signalDbm === "number" && c.signalDbm < 0 ? c.signalDbm : null;
            return (
              <details key={c.id} className="group text-[length:var(--u5-fs-sm)]">
                <summary className="flex cursor-pointer list-none items-center gap-3 py-3">
                  <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)]">
                    <HardwareGlyph kind={c.kind} size="sm" />
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-[length:var(--u5-fs-md)] font-medium text-[var(--u5-ink)]">{c.alias || c.name}</div>
                    <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-sm)] uppercase text-[var(--u5-ink-3)]">{c.band}</div>
                  </div>
                  <div className="flex shrink-0 flex-col items-end gap-0.5">
                    <span className={`u5-mono inline-flex items-center gap-1.5 whitespace-nowrap text-[length:var(--u5-fs-sm)] font-medium ${wifiSignalTextClass(signal)}`}>
                      {signal != null ? (
                        <>
                          <SignalBars dbm={signal} />
                          {signal} dBm
                        </>
                      ) : (
                        "—"
                      )}
                    </span>
                    <span className="u5-mono whitespace-nowrap text-[length:var(--u5-fs-xs)]">
                      <span className="text-[var(--rate-up)]">↑ {fmtCompactRate(c.txMbps)}</span>{" "}
                      <span className="text-[var(--rate-down)]">↓ {fmtCompactRate(c.rxMbps)}</span>
                    </span>
                  </div>
                  <ChevronRight size={13} aria-hidden="true" className="shrink-0 text-[var(--u5-ink-3)] transition-transform group-open:rotate-90" />
                </summary>
                <div className="mb-3 ml-12 flex flex-col gap-1.5 rounded-[var(--u5-r-panel)] bg-[var(--u5-subtle)]/70 px-3 py-2.5 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)] [overflow-wrap:anywhere]">
                  <div className="flex items-center justify-between gap-2">
                    <span>{c.uplinkLabel || "—"} / {c.ssid || "—"}</span>
                    <span className="u5-mono shrink-0">
                      {tr("协商速率 {0}", typeof c.linkSpeedMbps === "number" && c.linkSpeedMbps > 0 ? `${c.linkSpeedMbps} Mbps` : "—")}
                    </span>
                  </div>
                  <button type="button" className="min-h-8 text-left font-medium text-[var(--u5-blue)]" onClick={() => onSelectClient(c.id)}>
                    {tr("查看终端详情 ({0}) →", c.ip)}
                  </button>
                </div>
              </details>
            );
          })}
        </div>
      ) : (
        <div className="overflow-x-auto px-3.5 pb-3.5 lg:px-0 lg:pb-0">
          <table className="u5-table w-full table-fixed">
            <colgroup>
              <col style={{ width: showLinkSpeed && hasClientRssi ? "25%" : "32%" }} />
              <col style={{ width: showLinkSpeed && hasClientRssi ? "24%" : "30%" }} />
              <col style={{ width: "10%" }} />
              {showLinkSpeed && <col style={{ width: "12%" }} />}
              {hasClientRssi && <col style={{ width: "17%" }} />}
              <col style={{ width: showLinkSpeed && hasClientRssi ? "14%" : "28%" }} />
            </colgroup>
            <thead>
              <tr>
                <th>{tr("无线终端")}</th>
                <th>{tr("接入节点与 SSID")}</th>
                <th>{tr("频段")}</th>
                {showLinkSpeed && <th>{tr("协商速率")}</th>}
                {hasClientRssi && <th>{tr("信号强度")}</th>}
                <th className="text-right">{tr("实时速率")}</th>
              </tr>
            </thead>
            <tbody>
              {filteredWifiClients.length === 0 ? (
                <tr>
                  <td colSpan={tableColSpan} className="py-6 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                    {tr("无匹配终端")}
                  </td>
                </tr>
              ) : (
                filteredWifiClients.map((c) => {
                  const dbm = typeof c.signalDbm === "number" && c.signalDbm < 0 ? c.signalDbm : null;
                  return (
                    <tr key={c.id} onClick={() => onSelectClient(c.id)} className="cursor-pointer">
                      <td>
                        <div className="flex items-center gap-2.5">
                          <HardwareGlyph kind={c.kind} size="xs" />
                          <div className="min-w-0">
                            <div className="truncate font-medium text-[var(--u5-ink)]">{c.alias || c.name}</div>
                            <div className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{c.ip}</div>
                          </div>
                        </div>
                      </td>
                      <td>
                        <div className="text-[var(--u5-ink)]">{c.uplinkLabel || "—"}</div>
                        <div className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{c.ssid || (c.band ? c.band.toUpperCase() : "—")}</div>
                      </td>
                      <td className="u5-mono whitespace-nowrap uppercase text-[var(--u5-ink-2)]">{c.band || "—"}</td>
                      {showLinkSpeed && (
                        <td className="u5-mono whitespace-nowrap text-[var(--u5-ink)]">
                          {typeof c.linkSpeedMbps === "number" && c.linkSpeedMbps > 0 ? `${c.linkSpeedMbps} Mbps` : "—"}
                        </td>
                      )}
                      {hasClientRssi && (
                        <td className="u5-mono whitespace-nowrap">
                          {dbm != null ? (
                            <span className="inline-flex items-center gap-2">
                              <span className={`inline-flex items-center ${wifiSignalTextClass(dbm)}`}>
                                <SignalBars dbm={dbm} />
                                {dbm} dBm
                              </span>
                              <span className={`rounded-full px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${signalBadgeClass(dbm)}`}>
                                {wifiSignalLabel(dbm)}
                              </span>
                            </span>
                          ) : (
                            <span className="text-[var(--u5-ink-3)]">—</span>
                          )}
                        </td>
                      )}
                      <td className="u5-mono whitespace-nowrap text-right text-[length:var(--u5-fs-sm)]">
                        <span className="text-[var(--rate-up)]">↑{fmtCompactRate(c.txMbps)}</span>{" "}
                        <span className="text-[var(--rate-down)]">↓{fmtCompactRate(c.rxMbps)}</span>
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

function RadioAirtimeTable({
  radios,
  radioLoading,
  canNeighborScan,
  compact,
  onRescan,
}: {
  radios: LiveRadioStat[];
  radioLoading: boolean;
  canNeighborScan: boolean;
  compact: boolean;
  onRescan: () => void;
}) {
  const showNoise = radios.some((r) => typeof r.noiseFloorDbm === "number" && r.noiseFloorDbm < 0);
  const showMaxRate = radios.some((r) => typeof r.maxRateMbps === "number" && r.maxRateMbps > 0);
  const showNeighbors = canNeighborScan && radios.some((r) => r.scanAvailable !== false);
  const colSpan = 5 + (showNoise ? 1 : 0) + (showMaxRate ? 1 : 0) + (showNeighbors ? 1 : 0);
  return (
    <section className="u5-m-card lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:!shadow-none">
      <div className="mb-2 flex items-center justify-between px-4 pt-4 lg:mb-3 lg:px-0 lg:pt-0">
        <span className="u5-sec-title">{tr("AP 射频与干扰")}</span>
        <button type="button" onClick={onRescan} disabled={radioLoading} className="u5-btn u5-btn-secondary">
          <RefreshCw size={13} className={radioLoading ? "animate-spin" : ""} />
          <span>
            {canNeighborScan
              ? radioLoading
                ? tr("扫描中…")
                : tr("重新扫描")
              : radioLoading
                ? tr("刷新中…")
                : tr("刷新")}
          </span>
        </button>
      </div>

      {compact ? (
        <div className="flex flex-col divide-y divide-[var(--u5-hairline)] px-4 pb-1">
          {radios.length === 0 ? (
            <div className="py-8 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {radioLoading ? tr("读取中…") : tr("暂无射频数据")}
            </div>
          ) : (
            radios.map((r) => {
              const scanOk = canNeighborScan && r.scanAvailable !== false;
              const crowded = scanOk && (r.coChannelExternal >= 3 || r.strongNeighbors >= 6);
              return (
                <details key={r.iface} className="group">
                  <summary className="flex cursor-pointer list-none flex-col gap-1 py-3">
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-2">
                        <span className="truncate text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{r.ssid || r.iface}</span>
                        <span className="u5-mono shrink-0 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{r.band}</span>
                      </div>
                      <span
                        className={`u5-badge ${
                          crowded
                            ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                            : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                        }`}
                      >
                        {!scanOk ? tr("在线") : crowded ? tr("信道拥挤") : tr("洁净良好")}
                      </span>
                    </div>
                    <div className="u5-mono flex items-center justify-between gap-2 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                      <span>CH {r.channel} / {r.widthMhz ? `${r.widthMhz} MHz` : fmtFreqGhz(r.freqGhz)}</span>
                      <span className="inline-flex items-center gap-1 text-[var(--u5-ink-3)]">
                        <span>{tr("{0} 台", r.clientsCount)}</span>
                        <ChevronRight size={12} className="transition-transform group-open:rotate-90" />
                      </span>
                    </div>
                  </summary>
                  <div className="u5-mono mb-3 grid grid-cols-2 gap-x-4 gap-y-1.5 rounded-[var(--u5-r-panel)] bg-[var(--u5-subtle)]/70 px-3 py-2.5 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                    <span>{tr("功率 {0}", formatTxPower(r))}</span>
                    <span>{tr("底噪 {0}", r.noiseFloorDbm ? `${r.noiseFloorDbm} dBm` : "—")}</span>
                    <span>{tr("峰值 {0}", r.maxRateMbps ? `${Math.round(r.maxRateMbps)} Mbps` : "—")}</span>
                    <span>
                      {scanOk
                        ? tr("邻居 {0} 个{1}", r.coChannelExternal, r.strongestDbm < 0 ? ` (${r.strongestDbm} dBm)` : "")
                        : tr("同频邻居 —")}
                    </span>
                  </div>
                </details>
              );
            })
          )}
        </div>
      ) : (
        <div className="overflow-x-auto px-4 pb-4 lg:px-0 lg:pb-0">
          <table className="u5-table w-full table-fixed">
            <thead>
              <tr>
                <th>{tr("AP 与接口")}</th>
                <th>{tr("频段")}</th>
                <th>{tr("信道 / 频宽")}</th>
                <th>{tr("发射功率")}</th>
                {showNoise && <th>{tr("底噪")}</th>}
                {showMaxRate && <th>{tr("协商峰值")}</th>}
                {showNeighbors && <th>{tr("同频邻居")}</th>}
                <th className="text-right">{tr("评估")}</th>
              </tr>
            </thead>
            <tbody>
              {radios.length === 0 ? (
                <tr>
                  <td colSpan={colSpan} className="py-8 text-center text-[var(--u5-ink-3)]">
                    {radioLoading ? tr("读取中…") : tr("暂无射频数据")}
                  </td>
                </tr>
              ) : (
                radios.map((r) => {
                  const scanOk = canNeighborScan && r.scanAvailable !== false;
                  const crowded = scanOk && (r.coChannelExternal >= 3 || r.strongNeighbors >= 6);
                  return (
                    <tr key={r.iface}>
                      <td>
                        <div className="font-medium text-[var(--u5-ink)]">{r.ssid || r.iface}</div>
                        <div className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          {tr("{0} / {1} 台终端", r.iface, r.clientsCount)}
                        </div>
                      </td>
                      <td className="u5-mono whitespace-nowrap">{r.band}</td>
                      <td className="u5-mono whitespace-nowrap font-medium">
                        CH {r.channel} / {r.widthMhz ? `${r.widthMhz} MHz` : fmtFreqGhz(r.freqGhz)}
                        <span className="ml-1.5 text-[length:var(--u5-fs-xs)] font-normal text-[var(--u5-ink-3)]">{fmtFreqGhz(r.freqGhz)}</span>
                      </td>
                      <td className="u5-mono whitespace-nowrap">{formatTxPower(r)}</td>
                      {showNoise && (
                        <td className="u5-mono whitespace-nowrap">{r.noiseFloorDbm ? `${r.noiseFloorDbm} dBm` : "—"}</td>
                      )}
                      {showMaxRate && (
                        <td className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)]">
                          {r.maxRateMbps ? `${Math.round(r.maxRateMbps).toLocaleString()} Mbps` : "—"}
                        </td>
                      )}
                      {showNeighbors && (
                        <td className={`u5-mono whitespace-nowrap ${scanOk && r.coChannelExternal >= 3 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-3)]"}`}>
                          {scanOk
                            ? tr("{0} 个{1}", r.coChannelExternal, r.strongestDbm < 0 ? ` (${r.strongestDbm} dBm)` : "")
                            : "—"}
                        </td>
                      )}
                      <td className="text-right">
                        <span
                          className={`u5-badge ${
                            crowded
                              ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                              : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                          }`}
                        >
                          {!scanOk ? tr("在线") : crowded ? tr("信道拥挤") : tr("洁净良好")}
                        </span>
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

function RadioHealthOrBandPanel({
  hasClientRssi,
  radios,
  wifiOnline,
  count5g,
  count24gOnly,
  countIot,
  bandDenominator,
  mloEnabled,
  crowdedCount,
  sigGreat,
  sigGood,
  sigFair,
  sigPoor,
  sigWeak,
  sigSampled,
  sigDenominator,
  weakClients,
  onSelectClient,
}: {
  hasClientRssi: boolean;
  radios: LiveRadioStat[];
  wifiOnline: ClientDevice[];
  count5g: number;
  count24gOnly: number;
  countIot: number;
  bandDenominator: number;
  mloEnabled: boolean;
  crowdedCount: number;
  sigGreat: number;
  sigGood: number;
  sigFair: number;
  sigPoor: number;
  sigWeak: number;
  sigSampled: number;
  sigDenominator: number;
  weakClients: ClientDevice[];
  onSelectClient: (id: string) => void;
}) {
  return (
    <section className="u5-m-card flex flex-col gap-3 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
      {!hasClientRssi ? (
        <>
          <div className="flex items-center justify-between">
            <span className="u5-sec-title">{tr("频段分布")}</span>
            <span className="u5-mono text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink-2)]">
              {tr("{0} 台在线", wifiOnline.length)}
            </span>
          </div>

          <div className="flex flex-col gap-1.5 py-1">
            <div className="flex h-2 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
              <div style={{ width: `${(count5g / bandDenominator) * 100}%` }} className="bg-[var(--u5-blue)]" />
              <div style={{ width: `${(count24gOnly / bandDenominator) * 100}%` }} className="bg-[var(--u5-ok)]" />
              <div style={{ width: `${(countIot / bandDenominator) * 100}%` }} className="bg-[var(--u5-warn)]" />
            </div>
            <div className="u5-mono flex flex-wrap items-center justify-between gap-x-2 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <span className="inline-flex items-center gap-1">
                <span className="h-2 w-2 rounded-full bg-[var(--u5-blue)]" />
                {`5G ${count5g}`}
              </span>
              <span className="inline-flex items-center gap-1">
                <span className="h-2 w-2 rounded-full bg-[var(--u5-ok)]" />
                {`2.4G ${count24gOnly}`}
              </span>
              {countIot > 0 && (
                <span className="inline-flex items-center gap-1">
                  <span className="h-2 w-2 rounded-full bg-[var(--u5-warn)]" />
                  {`IoT ${countIot}`}
                </span>
              )}
            </div>
          </div>

          <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-2.5 text-[length:var(--u5-fs-sm)]">
            {radios.map((r) => (
              <div key={r.iface} className="flex items-center justify-between gap-2 py-0.5">
                <span className="truncate font-medium text-[var(--u5-ink)]">
                  {r.ssid || r.band}
                </span>
                <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
                  {`CH ${r.channel} / ${r.widthMhz ? `${r.widthMhz}M` : fmtFreqGhz(r.freqGhz)} / ${formatTxPower(r)}`}
                </span>
              </div>
            ))}
            <div className="flex items-center justify-between gap-2 pt-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <span>{tr("多链路聚合 (MLO)")}</span>
              <span className="u5-mono">{mloEnabled ? tr("已启用") : tr("未启用")}</span>
            </div>
          </div>
        </>
      ) : (
        <>
          <div className="flex items-center justify-between">
            <span className="u5-sec-title">{tr("无线健康诊断")}</span>
            <span className={`u5-mono text-[length:var(--u5-fs-sm)] font-semibold ${crowdedCount === 0 && sigWeak === 0 ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
              {crowdedCount === 0 && sigWeak === 0 ? tr("优秀") : tr("需关注")}
            </span>
          </div>

          <div className="flex flex-col gap-1.5 py-1">
            <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-sm)]">
              <span className="font-medium text-[var(--u5-ink)]">{tr("信号分布")}</span>
              <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("在线 {0} 台 / RSSI 采样 {1} 台", wifiOnline.length, sigSampled)}
              </span>
            </div>
            <div className="flex h-2 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
              <div style={{ width: `${(sigGreat / sigDenominator) * 100}%` }} className="bg-[var(--u5-ok)]" />
              <div style={{ width: `${(sigGood / sigDenominator) * 100}%` }} className="bg-[var(--u5-ok)]/55" />
              <div style={{ width: `${(sigFair / sigDenominator) * 100}%` }} className="bg-[var(--u5-warn)]" />
              <div style={{ width: `${(sigPoor / sigDenominator) * 100}%` }} className="bg-[var(--u5-bad)]" />
            </div>
            <div className="u5-mono flex flex-wrap items-center justify-between gap-x-2 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <span className="inline-flex items-center gap-1">
                <span className="h-2 w-2 rounded-full bg-[var(--u5-ok)]" />
                {tr("极佳 {0}", sigGreat)}
              </span>
              <span className="inline-flex items-center gap-1">
                <span className="h-2 w-2 rounded-full bg-[var(--u5-ok)]/55" />
                {tr("良好 {0}", sigGood)}
              </span>
              <span className="inline-flex items-center gap-1">
                <span className="h-2 w-2 rounded-full bg-[var(--u5-warn)]" />
                {tr("偏弱 {0}", sigFair)}
              </span>
              {sigPoor > 0 && (
                <span className="inline-flex items-center gap-1">
                  <span className="h-2 w-2 rounded-full bg-[var(--u5-bad)]" />
                  {tr("临界 {0}", sigPoor)}
                </span>
              )}
            </div>
          </div>

          <div className="flex flex-col gap-1 border-t border-[var(--u5-hairline)] pt-2.5 text-[length:var(--u5-fs-sm)]">
            <div className="py-1">
              <div className="mb-1.5 flex items-center justify-between">
                <span className="font-medium text-[var(--u5-ink)]">{tr("弱信号终端 (<-65 dBm)")}</span>
                <span className={`u5-mono text-[length:var(--u5-fs-sm)] ${weakClients.length > 0 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ok)]"}`}>
                  {tr("{0} 台", weakClients.length)}
                </span>
              </div>
              {weakClients.length === 0 ? (
                <div className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                  {sigSampled > 0 ? tr("全部优于 -65 dBm") : tr("暂无 RSSI 采样")}
                </div>
              ) : (
                <div className="flex flex-col gap-1">
                  {weakClients.slice(0, 6).map((c) => (
                    <button
                      key={c.id}
                      type="button"
                      onClick={() => onSelectClient(c.id)}
                      className="flex items-center justify-between gap-2 rounded-[var(--u5-r-sm)] px-2 py-1.5 text-left hover:bg-[var(--u5-hover)]"
                    >
                      <span className="flex min-w-0 items-center gap-2.5">
                        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)]">
                          <HardwareGlyph kind={c.kind} size="xs" />
                        </span>
                        <span className="truncate text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">{c.alias || c.name}</span>
                      </span>
                      <span className={`u5-mono shrink-0 text-[length:var(--u5-fs-sm)] font-medium ${wifiSignalTextClass(c.signalDbm)}`}>
                        {c.signalDbm} dBm
                      </span>
                    </button>
                  ))}
                </div>
              )}
            </div>
          </div>
        </>
      )}
    </section>
  );
}

export function HardwareRadioSection({
  snap,
  compact,
  onSelectClient,
}: {
  snap: NetworkSnapshot;
  compact: boolean;
  onSelectClient: (id: string) => void;
}) {
  const [radios, setRadios] = useState<LiveRadioStat[]>([]);
  const [radioHistory, setRadioHistory] = useState<LiveRadioHistoryPoint[]>([]);
  const [radioLoading, setRadioLoading] = useState(false);
  const [radioBand, setRadioBand] = useState<"5g" | "2.4g">("5g");
  const [wifiClientFilter, setWifiClientFilter] = useState<"all" | "5g" | "2.4g" | "iot" | "weak">("all");
  const radioSeq = useRef(0);
  useDeferPageUpdate(radioLoading);

  const loadRadios = useCallback(async (force = false) => {
    const seq = ++radioSeq.current;
    setRadioLoading(true);
    let timedOut = false;
    const guard = window.setTimeout(() => {
      timedOut = true;
      if (seq === radioSeq.current) setRadioLoading(false);
    }, 6000);
    try {
      const res = await fetchLiveRadios(force);
      if (!timedOut && seq === radioSeq.current && res?.ok) {
        setRadios(res.radios ?? []);
        setRadioHistory(Array.isArray(res.history) ? res.history : []);
      }
    } finally {
      window.clearTimeout(guard);
      if (seq === radioSeq.current) setRadioLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadRadios(false);
    return () => {
      radioSeq.current += 1;
    };
  }, [loadRadios]);

  const caps = resolveCapabilities(snap);
  const canNeighborScan = caps.radioNeighborScan;
  const hasClientRssi = caps.radioPerClientRssi;
  const fnosMode = isFnosMode(caps);

  const wifiOnline = useMemo(
    () =>
      snap.clients
        .filter((c) => c.online && c.band !== "wired" && c.band !== "vpn" && !isRouterOrApClient(c, snap))
        .sort((a, b) => {
          const sa = typeof a.signalDbm === "number" && a.signalDbm < 0 ? a.signalDbm : Number.POSITIVE_INFINITY;
          const sb = typeof b.signalDbm === "number" && b.signalDbm < 0 ? b.signalDbm : Number.POSITIVE_INFINITY;
          return sa - sb;
        }),
    [snap],
  );
  const weakClients = useMemo(() => wifiOnline.filter((c) => isWeakWifiRssi(c.signalDbm)), [wifiOnline]);
  const count5g = wifiOnline.filter((c) => c.band === "5g").length;
  const count24gOnly = wifiOnline.filter((c) => c.band === "2.4g").length;
  const countIot = wifiOnline.filter((c) => c.band === "iot").length;
  const count24g = count24gOnly + countIot;
  const crowdedCount = radios.filter(
    (r) => canNeighborScan && r.scanAvailable !== false && (r.coChannelExternal >= 3 || r.strongNeighbors >= 6),
  ).length;

  const r5g = radios.find((r) => r.band === "5 GHz");
  const r24g = radios.find((r) => r.band === "2.4 GHz");
  const band5g = bandChannelSummary(r5g, count5g, canNeighborScan);
  const band24g = bandChannelSummary(r24g, count24g, canNeighborScan);

  const histLabels =
    radioHistory.length >= 3
      ? [
          radioHistory[0]?.label || "-24h",
          radioHistory[Math.floor(radioHistory.length / 2)]?.label || "-12h",
          tr("现在"),
        ]
      : ["-24h", "-12h", tr("现在")];
  const snrSeries = radioHistory.map((h) => (radioBand === "5g" ? h.avgSnr5g : h.avgSnr24g));
  const nbrSeries = radioHistory.map((h) => (radioBand === "5g" ? h.coChan5g : h.coChan24g));
  const latestNbr = nbrSeries[nbrSeries.length - 1];
  const showHistoryCharts = (canNeighborScan || hasClientRssi) && radioHistory.length >= 2;
  const primaryPowerMode = txPowerModeLabel(r5g?.txPowerMode ?? r24g?.txPowerMode) || "—";
  const mloEnabled = Boolean(r5g?.mloEnabled || r24g?.mloEnabled || snap.gatewayRouter?.mloEnabled);
  const showTotalClientsCard = !r5g?.maxRateMbps && (!hasClientRssi || fnosMode);

  const sigGreat = wifiOnline.filter((c) => classifyWifiRssi(c.signalDbm) === "excellent").length;
  const sigGood = wifiOnline.filter((c) => classifyWifiRssi(c.signalDbm) === "good").length;
  const sigFair = wifiOnline.filter((c) => classifyWifiRssi(c.signalDbm) === "fair").length;
  const sigPoor = wifiOnline.filter((c) => classifyWifiRssi(c.signalDbm) === "poor").length;
  const sigWeak = weakClients.length;
  const sigSampled = sigGreat + sigGood + sigWeak;
  const sigDenominator = Math.max(1, sigSampled);
  const bandDenominator = Math.max(1, wifiOnline.length);

  const filteredWifiClients = wifiOnline.filter((c) => {
    if (wifiClientFilter === "5g") return c.band === "5g";
    if (wifiClientFilter === "2.4g") return c.band === "2.4g";
    if (wifiClientFilter === "iot") return c.band === "iot";
    if (wifiClientFilter === "weak" && hasClientRssi) return isWeakWifiRssi(c.signalDbm);
    return true;
  });

  const bandCards = [
    { key: "5g", title: tr("5 GHz 信道"), info: band5g, padCls: "lg:pr-5" },
    { key: "24g", title: tr("2.4 GHz 信道"), info: band24g, padCls: "lg:px-5" },
  ] as const;

  return (
    <>
      <section className="u5-m-card grid grid-cols-2 gap-x-4 gap-y-3.5 p-4 lg:grid-cols-4 lg:gap-0 lg:divide-x lg:divide-[var(--u5-hairline)] lg:!rounded-none lg:!border-0 lg:!border-b lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-5 lg:pt-0 lg:!shadow-none">
        {bandCards.map(({ key, title, info, padCls }) => (
          <div key={key} className={`min-w-0 ${padCls}`}>
            <div className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{title}</div>
            <div className="mt-1 flex items-baseline gap-2">
              <span className={`text-[length:var(--u5-fs-lg)] font-semibold leading-tight ${info.statusTone}`}>
                {info.statusLabel}
              </span>
              {info.channelTag && (
                <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{info.channelTag}</span>
              )}
            </div>
            <div className="u5-mono mt-1 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]" title={info.subText}>
              {info.subText}
            </div>
          </div>
        ))}

        {showTotalClientsCard ? (
          <div className="min-w-0 border-t border-[var(--u5-hairline)] pt-3 lg:border-t-0 lg:px-5 lg:pt-0">
            <div className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("无线总终端")}</div>
            <div className="u5-mono mt-1 flex items-baseline gap-1">
              <span className="text-[length:var(--u5-fs-lg)] font-semibold leading-tight text-[var(--u5-ink)]">
                {tr("{0} 台", wifiOnline.length)}
              </span>
            </div>
            <div className="u5-mono mt-1 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {`5G ${count5g} / 2.4G ${count24g}`}
            </div>
          </div>
        ) : (
          <div className="min-w-0 border-t border-[var(--u5-hairline)] pt-3 lg:border-t-0 lg:px-5 lg:pt-0">
            <div className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("5G 峰值速率")}</div>
            <div className="u5-mono mt-1 flex items-baseline gap-1">
              <span className="text-[length:var(--u5-fs-lg)] font-semibold leading-tight text-[var(--u5-ink)]">
                {r5g?.maxRateMbps ? Math.round(r5g.maxRateMbps).toLocaleString() : "—"}
              </span>
              <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">Mbps</span>
            </div>
            <div className="u5-mono mt-1 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("{0} 台 5G 终端", count5g)}</div>
          </div>
        )}

        {!hasClientRssi ? (
          <div className="min-w-0 border-t border-[var(--u5-hairline)] pt-3 lg:border-t-0 lg:pl-5 lg:pt-0">
            <div className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("功率与 MLO")}</div>
            <div className="mt-1 flex items-baseline gap-1.5">
              <span className="text-[length:var(--u5-fs-lg)] font-semibold leading-tight text-[var(--u5-ink)]">
                {primaryPowerMode}
              </span>
            </div>
            <div className="u5-mono mt-1 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {mloEnabled ? tr("MLO 已启用") : tr("MLO 未启用")}
            </div>
          </div>
        ) : (
          <div className="min-w-0 border-t border-[var(--u5-hairline)] pt-3 lg:border-t-0 lg:pl-5 lg:pt-0">
            <div className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("弱信号终端")}</div>
            <div className="u5-mono mt-1 flex items-baseline gap-1.5">
              <span className={`text-[length:var(--u5-fs-lg)] font-semibold leading-tight ${sigWeak > 0 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ok)]"}`}>
                {tr("{0} 台", sigWeak)}
              </span>
            </div>
            <div className="u5-mono mt-1 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("已采 RSSI {0} / 在线 {1} 台", sigSampled, wifiOnline.length)}
            </div>
          </div>
        )}
      </section>

      <RadioAirtimeTable
        radios={radios}
        radioLoading={radioLoading}
        canNeighborScan={canNeighborScan}
        compact={compact}
        onRescan={() => void loadRadios(canNeighborScan)}
      />

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-3 lg:gap-6">
        <div className="flex flex-col gap-6 lg:col-span-2">
          <section className="u5-m-card p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
            <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <span className="u5-sec-title">{tr("频谱与信道")}</span>
              </div>
              {compact ? (
                <div className="w-[164px]">
                  <OutlineSeg
                    ariaLabel={tr("频谱频段切换")}
                    value={radioBand}
                    onChange={setRadioBand}
                    options={[
                      { id: "5g", label: "5 GHz" },
                      { id: "2.4g", label: "2.4 GHz" },
                    ]}
                  />
                </div>
              ) : (
                <CapsuleSeg
                  value={radioBand}
                  onChange={setRadioBand}
                  options={[
                    { id: "5g", label: "5 GHz" },
                    { id: "2.4g", label: "2.4 GHz" },
                  ]}
                />
              )}
            </div>
            <GaussianSpectrumSvg band={radioBand} radios={radios} compact={compact} />
          </section>

          {showHistoryCharts && (
            <section className="u5-m-card grid grid-cols-1 gap-5 p-4 md:grid-cols-2 lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-0 lg:pt-5 lg:!shadow-none">
              <div>
                <div className="mb-1.5 flex items-center justify-between text-[length:var(--u5-fs-sm)]">
                  <span className="font-semibold text-[var(--u5-ink)]">
                    {tr("24h {0} 平均信噪比 (SNR)", radioBand === "5g" ? "5 GHz" : "2.4 GHz")}
                  </span>
                  <span className="u5-mono text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ok)]">
                    {tr("当前 {0}", typeof snrSeries[snrSeries.length - 1] === "number" && Number.isFinite(snrSeries[snrSeries.length - 1])
                      ? `${snrSeries[snrSeries.length - 1]} dB`
                      : "—")}
                  </span>
                </div>
                <DualAreaChart downSeries={snrSeries} xLabels={histLabels} unit="dB" height={112} />
              </div>
              <div>
                <div className="mb-1.5 flex items-center justify-between text-[length:var(--u5-fs-sm)]">
                  <span className="font-semibold text-[var(--u5-ink)]">
                    {tr("24h {0} 同频邻居干扰数", radioBand === "5g" ? "5 GHz" : "2.4 GHz")}
                  </span>
                  <span
                    className={`u5-mono text-[length:var(--u5-fs-sm)] font-medium ${
                      typeof latestNbr !== "number" || !Number.isFinite(latestNbr)
                        ? "text-[var(--u5-ink-3)]"
                        : latestNbr > 0
                          ? "text-[var(--u5-warn)]"
                          : "text-[var(--u5-ok)]"
                    }`}
                  >
                    {tr("当前 {0}", typeof latestNbr === "number" && Number.isFinite(latestNbr) ? tr("{0} 个", latestNbr) : "—")}
                  </span>
                </div>
                <RadioInterferenceBarChart values={nbrSeries} xLabels={histLabels} height={112} />
              </div>
            </section>
          )}
        </div>

        <RadioHealthOrBandPanel
          hasClientRssi={hasClientRssi}
          radios={radios}
          wifiOnline={wifiOnline}
          count5g={count5g}
          count24gOnly={count24gOnly}
          countIot={countIot}
          bandDenominator={bandDenominator}
          mloEnabled={mloEnabled}
          crowdedCount={crowdedCount}
          sigGreat={sigGreat}
          sigGood={sigGood}
          sigFair={sigFair}
          sigPoor={sigPoor}
          sigWeak={sigWeak}
          sigSampled={sigSampled}
          sigDenominator={sigDenominator}
          weakClients={weakClients}
          onSelectClient={onSelectClient}
        />
      </div>

      <RadioClientsList
        wifiOnline={wifiOnline}
        filteredWifiClients={filteredWifiClients}
        wifiClientFilter={wifiClientFilter}
        onFilterChange={setWifiClientFilter}
        count5g={count5g}
        sigWeak={sigWeak}
        hasClientRssi={hasClientRssi}
        compact={compact}
        onSelectClient={onSelectClient}
      />
    </>
  );
}
