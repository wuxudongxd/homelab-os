import { tr } from "../../i18n/index.ts";
import { useContext, useEffect, useId, useState } from "react";
import { fetchHardwareHistory } from "../../engine/liveAdapter";
import { LiveRefresh, pollVisible } from "../../engine/visiblePolling";
import type { HardwareHistoryPoint } from "../../types/network";

export interface SeriesSummary {
  latest?: number;
  peak?: number;
  min?: number;
  count: number;
}

export function summarizeSeries(values: Array<number | undefined>): SeriesSummary {
  let latest: number | undefined;
  let peak: number | undefined;
  let min: number | undefined;
  let count = 0;
  for (const v of values) {
    if (typeof v !== "number" || !Number.isFinite(v)) continue;
    count++;
    latest = v;
    peak = peak === undefined ? v : Math.max(peak, v);
    min = min === undefined ? v : Math.min(min, v);
  }
  return { latest, peak, min, count };
}

/**
 * Build an SVG path string (line + optional area) for a sparse series.
 * Handles 1-point bootstrap rings cleanly by drawing a crisp horizontal trace.
 */
export function buildSparklinePath(
  values: Array<number | undefined>,
  width: number,
  height: number,
  fixedMin?: number,
  fixedMax?: number,
): { line: string; area: string } {
  const indexed: Array<{ idx: number; val: number }> = [];
  for (let i = 0; i < values.length; i++) {
    const v = values[i];
    if (typeof v === "number" && Number.isFinite(v)) indexed.push({ idx: i, val: v });
  }
  if (indexed.length === 0) return { line: "", area: "" };

  const padY = 4;
  const plotH = Math.max(4, height - padY * 2);
  let lo = fixedMin ?? Math.min(...indexed.map((p) => p.val));
  let hi = fixedMax ?? Math.max(...indexed.map((p) => p.val));
  if (hi - lo < 1e-3) {
    lo = Math.max(0, lo - 2);
    hi = hi + 2;
  }

  const toY = (v: number) => {
    const clamped = Math.max(lo, Math.min(hi, v));
    return padY + plotH - ((clamped - lo) / (hi - lo)) * plotH;
  };

  if (indexed.length === 1) {
    const y = toY(indexed[0].val).toFixed(1);
    return {
      line: `M 0 ${y} L ${width} ${y}`,
      area: `M 0 ${y} L ${width} ${y} L ${width} ${height} L 0 ${height} Z`,
    };
  }

  const denom = Math.max(1, values.length - 1);
  const coords = indexed.map((p) => ({
    x: Number(((p.idx / denom) * width).toFixed(1)),
    y: Number(toY(p.val).toFixed(1)),
  }));
  const line = coords.map((pt, i) => `${i === 0 ? "M" : "L"} ${pt.x} ${pt.y}`).join(" ");
  const first = coords[0];
  const last = coords[coords.length - 1];
  const area = `${line} L ${last.x} ${height} L ${first.x} ${height} Z`;
  return { line, area };
}

function fmtIo(v?: number): string {
  if (typeof v !== "number" || !Number.isFinite(v)) return "—";
  if (v === 0) return "0";
  return v < 1 ? v.toFixed(2) : v < 10 ? v.toFixed(1) : Math.round(v).toString();
}

function TrendMiniCard({
  title,
  current,
  peakLabel,
  primarySeries,
  secondarySeries,
  primaryColor,
  secondaryColor,
  fixedMin,
  fixedMax,
}: {
  title: string;
  current: string;
  peakLabel: string;
  primarySeries: Array<number | undefined>;
  secondarySeries?: Array<number | undefined>;
  primaryColor: string;
  secondaryColor?: string;
  fixedMin?: number;
  fixedMax?: number;
}) {
  const uid = useId().replace(/:/g, "");
  const W = 136;
  const H = 38;
  const allVals = [...primarySeries, ...(secondarySeries ?? [])].filter(
    (v): v is number => typeof v === "number" && Number.isFinite(v),
  );
  const autoMin = fixedMin ?? (allVals.length > 0 ? Math.min(...allVals) : 0);
  const autoMax = fixedMax ?? (allVals.length > 0 ? Math.max(...allVals) : 100);
  const primary = buildSparklinePath(primarySeries, W, H, autoMin, autoMax);
  const secondary = secondarySeries ? buildSparklinePath(secondarySeries, W, H, autoMin, autoMax) : null;

  return (
    <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-ctrl)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 px-2.5 py-2">
      <div className="flex items-baseline justify-between gap-1.5">
        <span className="truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{title}</span>
        <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{peakLabel}</span>
      </div>
      <div className="u5-mono truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
        {current}
      </div>
      <svg
        viewBox={`0 0 ${W} ${H}`}
        width="100%"
        height={H}
        preserveAspectRatio="none"
        className="block w-full overflow-visible"
        aria-hidden="true"
      >
        <defs>
          <linearGradient id={`eq13-tr-${uid}`} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor={primaryColor} stopOpacity="0.22" />
            <stop offset="100%" stopColor={primaryColor} stopOpacity="0.01" />
          </linearGradient>
        </defs>
        {primary.area && <path d={primary.area} fill={`url(#eq13-tr-${uid})`} />}
        {secondary?.line && secondaryColor && (
          <path
            d={secondary.line}
            fill="none"
            stroke={secondaryColor}
            strokeWidth="1.5"
            strokeLinecap="round"
            strokeLinejoin="round"
            opacity="0.88"
          />
        )}
        {primary.line && (
          <path
            d={primary.line}
            fill="none"
            stroke={primaryColor}
            strokeWidth="1.7"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        )}
      </svg>
    </div>
  );
}

/**
 * 24h mini hardware telemetry sparkline strip for Beelink EQ13.
 * Polls GET /api/v1/hardware/history every 60s and renders 4 adaptive SVG trend cards.
 */
export function EQ13TrendStrip({ initialPoints }: { initialPoints?: HardwareHistoryPoint[] }) {
  const live = useContext(LiveRefresh);
  const [points, setPoints] = useState<HardwareHistoryPoint[]>(() => initialPoints ?? []);

  useEffect(() => {
    if (initialPoints) {
      setPoints(initialPoints);
      return;
    }
    let activeCtrl: AbortController | null = null;
    return pollVisible(
      async () => {
        activeCtrl?.abort();
        const ctrl = new AbortController();
        activeCtrl = ctrl;
        const res = await fetchHardwareHistory(ctrl.signal);
        if (!ctrl.signal.aborted && res?.ok && Array.isArray(res.points)) {
          setPoints(res.points);
        }
      },
      () => {
        activeCtrl?.abort();
        activeCtrl = null;
      },
      60_000,
      live,
    );
  }, [live, initialPoints]);

  if (points.length === 0) return null;

  const cpuTempSeries = points.map((p) => p.cpuTempC);
  const nvme1Series = points.map((p) => p.nvme1TempC);
  const nvme2Series = points.map((p) => p.nvme2TempC);
  const cpuPctSeries = points.map((p) => p.cpuPct);
  const memPctSeries = points.map((p) => p.memPct);
  const diskWriteSeries = points.map((p) => p.diskWriteMBs);
  const diskReadSeries = points.map((p) => p.diskReadMBs);

  const cpuTemp = summarizeSeries(cpuTempSeries);
  const nvme1 = summarizeSeries(nvme1Series);
  const nvme2 = summarizeSeries(nvme2Series);
  const nvmePeak =
    nvme1.peak !== undefined && nvme2.peak !== undefined
      ? Math.max(nvme1.peak, nvme2.peak)
      : nvme1.peak ?? nvme2.peak;
  const cpuPct = summarizeSeries(cpuPctSeries);
  const memPct = summarizeSeries(memPctSeries);
  const diskW = summarizeSeries(diskWriteSeries);
  const diskR = summarizeSeries(diskReadSeries);
  const diskPeak =
    diskW.peak !== undefined && diskR.peak !== undefined
      ? Math.max(diskW.peak, diskR.peak)
      : diskW.peak ?? diskR.peak;

  return (
    <div
      className="grid grid-cols-2 gap-2.5 border-t border-[var(--u5-hairline)] pt-3 xl:grid-cols-4"
      aria-label={tr("24h 硬件趋势")}
    >
      <TrendMiniCard
        title={tr("CPU 温度")}
        current={cpuTemp.latest !== undefined ? `${Math.round(cpuTemp.latest)}°C` : "—"}
        peakLabel={cpuTemp.peak !== undefined ? `${tr("峰值")} ${Math.round(cpuTemp.peak)}°` : "24h"}
        primarySeries={cpuTempSeries}
        primaryColor={
          cpuTemp.latest !== undefined && cpuTemp.latest >= 75 ? "var(--u5-warn)" : "var(--u5-blue)"
        }
        fixedMin={25}
        fixedMax={Math.max(70, Math.ceil((cpuTemp.peak ?? 65) / 5) * 5)}
      />
      <TrendMiniCard
        title={tr("NVMe 温度")}
        current={
          nvme1.latest !== undefined || nvme2.latest !== undefined
            ? `${nvme1.latest !== undefined ? Math.round(nvme1.latest) : "—"} / ${nvme2.latest !== undefined ? Math.round(nvme2.latest) : "—"}°C`
            : "—"
        }
        peakLabel={nvmePeak !== undefined ? `${tr("峰值")} ${Math.round(nvmePeak)}°` : "24h"}
        primarySeries={nvme1Series}
        secondarySeries={nvme2Series}
        primaryColor="var(--u5-blue)"
        secondaryColor="var(--u5-ok)"
        fixedMin={20}
        fixedMax={Math.max(60, Math.ceil((nvmePeak ?? 55) / 5) * 5)}
      />
      <TrendMiniCard
        title={tr("CPU / 内存")}
        current={
          cpuPct.latest !== undefined || memPct.latest !== undefined
            ? `${cpuPct.latest !== undefined ? Math.round(cpuPct.latest) : "—"}% / ${memPct.latest !== undefined ? Math.round(memPct.latest) : "—"}%`
            : "—"
        }
        peakLabel={cpuPct.peak !== undefined ? `${tr("峰值")} ${Math.round(cpuPct.peak)}%` : "24h"}
        primarySeries={cpuPctSeries}
        secondarySeries={memPctSeries}
        primaryColor="var(--u5-blue)"
        secondaryColor="var(--u5-ok)"
        fixedMin={0}
        fixedMax={100}
      />
      <TrendMiniCard
        title={tr("磁盘 I/O")}
        current={
          diskR.latest !== undefined || diskW.latest !== undefined
            ? `R ${fmtIo(diskR.latest)} / W ${fmtIo(diskW.latest)} MB/s`
            : "—"
        }
        peakLabel={diskPeak !== undefined ? `${tr("峰值")} ${fmtIo(diskPeak)} MB/s` : "MB/s"}
        primarySeries={diskReadSeries}
        secondarySeries={diskWriteSeries}
        primaryColor="var(--rate-down)"
        secondaryColor="var(--rate-up)"
        fixedMin={0}
      />
    </div>
  );
}
