import { tr } from "../../i18n/index.ts";
import { useLayoutEffect, useRef, useState } from "react";
import type { LiveRadioStat } from "../../engine/liveAdapter";

export function fmtFreqGhz(freq?: string | number): string {
  const s = String(freq ?? "").trim();
  if (!s) return "—";
  return /ghz/i.test(s) ? s : `${s} GHz`;
}

export function GaussianSpectrumSvg({
  band,
  radios,
  compact = false,
}: {
  band: "5g" | "2.4g";
  radios: LiveRadioStat[];
  compact?: boolean;
}) {
  const wrapRef = useRef<HTMLDivElement>(null);
  const [measuredW, setMeasuredW] = useState(compact ? 340 : 680);

  useLayoutEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    const sync = () => {
      const w = Math.round(el.getBoundingClientRect().width);
      if (w > 120) setMeasuredW(w);
    };
    sync();
    const ro = new ResizeObserver(sync);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const active = radios.find((r) => (band === "5g" ? r.band === "5 GHz" : r.band === "2.4 GHz"));
  if (!active) {
    return (
      <div className="flex h-[176px] items-center justify-center rounded-[var(--u5-r-panel)] bg-[var(--u5-subtle)] text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
        {tr("暂无 {0} 实测射频扫描数据", band === "5g" ? "5 GHz" : "2.4 GHz")}
      </div>
    );
  }

  const W = measuredW;
  const H = 176;
  const padL = compact ? 6 : 36;
  const padR = compact ? 6 : 12;
  const padT = 22;
  const padB = 26;
  const plotW = Math.max(80, W - padL - padR);
  const plotH = H - padT - padB;
  const baseY = padT + plotH;

  const hasNoise = typeof active.noiseFloorDbm === "number" && active.noiseFloorDbm < 0;
  const noiseFloor = hasNoise ? active.noiseFloorDbm : null;
  const nfY = noiseFloor != null ? padT + ((noiseFloor - -30) / (-100 - -30)) * plotH : null;

  const allTickChs = band === "5g" ? [36, 44, 52, 64, 149, 161] : [1, 3, 6, 9, 11, 13];
  const displayTickChs = compact
    ? band === "5g"
      ? [36, 52, 149, 161]
      : [1, 6, 11, 13]
    : allTickChs;

  const chToFrac = (ch: number) => {
    if (ch <= allTickChs[0]) return 0;
    if (ch >= allTickChs[allTickChs.length - 1]) return 1;
    for (let i = 0; i < allTickChs.length - 1; i++) {
      if (ch >= allTickChs[i] && ch <= allTickChs[i + 1]) {
        const seg = (ch - allTickChs[i]) / Math.max(1, allTickChs[i + 1] - allTickChs[i]);
        return (i + seg) / (allTickChs.length - 1);
      }
    }
    return 0.5;
  };

  const rawFrac = chToFrac(Number(active.channel) || allTickChs[0]);
  const channelFrac = Math.min(0.92, Math.max(0.08, rawFrac));

  const ourHalf = band === "5g" ? plotW * 0.14 : plotW * 0.13;
  const ourCenter = Math.min(W - padR - ourHalf * 0.7, Math.max(padL + ourHalf * 0.7, padL + plotW * channelFrac));
  const ourPeakY = padT + plotH * 0.14;
  const ourPath = `M ${ourCenter - ourHalf} ${baseY} C ${ourCenter - ourHalf * 0.62} ${baseY}, ${ourCenter - ourHalf * 0.56} ${ourPeakY}, ${ourCenter - ourHalf * 0.34} ${ourPeakY} L ${ourCenter + ourHalf * 0.34} ${ourPeakY} C ${ourCenter + ourHalf * 0.56} ${ourPeakY}, ${ourCenter + ourHalf * 0.62} ${baseY}, ${ourCenter + ourHalf} ${baseY}`;

  const scanOk = active.scanAvailable !== false;
  const nbrCount = scanOk ? Math.max(active.coChannelExternal, active.strongNeighbors) : 0;
  const hasNbrDbm = scanOk && typeof active.strongestDbm === "number" && active.strongestDbm < 0;
  const nbrDbm = hasNbrDbm ? active.strongestDbm : -75;
  const nbrPeakFrac = Math.max(0.26, Math.min(0.74, (-nbrDbm - 30) / 70));
  const nbrPeakY = padT + plotH * nbrPeakFrac;
  const nbrHalf = plotW * 0.15;
  const nbrCenter = ourCenter > padL + plotW * 0.5 ? padL + plotW * 0.28 : padL + plotW * 0.74;
  const nbrPath = `M ${nbrCenter - nbrHalf} ${baseY} C ${nbrCenter - nbrHalf * 0.58} ${baseY}, ${nbrCenter - nbrHalf * 0.45} ${nbrPeakY}, ${nbrCenter} ${nbrPeakY} C ${nbrCenter + nbrHalf * 0.45} ${nbrPeakY}, ${nbrCenter + nbrHalf * 0.58} ${baseY}, ${nbrCenter + nbrHalf} ${baseY}`;

  const ourLabel = compact
    ? `CH ${active.channel} (${active.widthMhz ? `${active.widthMhz}M` : fmtFreqGhz(active.freqGhz)})`
    : `${active.ssid || active.iface} CH ${active.channel} (${fmtFreqGhz(active.freqGhz)})`;
  const nbrLabel = compact
    ? tr("邻居 {0} 个 ({1} dBm)", nbrCount, nbrDbm)
    : tr("邻居 AP ({0} 个 / {1} dBm)", nbrCount, nbrDbm);

  const clampLabelX = (cx: number, halfSpan: number) =>
    Math.min(W - padR - halfSpan, Math.max(padL + halfSpan, cx));

  return (
    <div ref={wrapRef} className="w-full">
      <svg viewBox={`0 0 ${W} ${H}`} width="100%" height={H} preserveAspectRatio="xMidYMid meet" className="block w-full">
        <defs>
          <linearGradient id="u5-rf-blue" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="var(--u5-blue)" stopOpacity="0.22" />
            <stop offset="100%" stopColor="var(--u5-blue)" stopOpacity="0.02" />
          </linearGradient>
          <linearGradient id="u5-rf-amber" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="var(--u5-warn)" stopOpacity="0.20" />
            <stop offset="100%" stopColor="var(--u5-warn)" stopOpacity="0.02" />
          </linearGradient>
        </defs>

        {[-30, -55, -75, -95].map((dbm) => {
          const yy = padT + ((dbm - -30) / (-100 - -30)) * plotH;
          return (
            <g key={dbm}>
              <line x1={padL} y1={yy} x2={W - padR} y2={yy} stroke="var(--u5-border)" strokeDasharray="2 3" />
              {!compact && (
                <text x={padL - 6} y={yy + 4} textAnchor="end" fontSize="11" fill="var(--u5-ink-3)" fontFamily="ui-monospace, monospace">
                  {dbm}
                </text>
              )}
            </g>
          );
        })}

        {nbrCount > 0 && hasNbrDbm && (
          <>
            <path d={`${nbrPath} Z`} fill="url(#u5-rf-amber)" />
            <path d={nbrPath} fill="none" stroke="var(--u5-warn)" strokeWidth="1.8" />
            <text
              x={clampLabelX(nbrCenter, compact ? 66 : 86)}
              y={Math.max(14, nbrPeakY - 7)}
              textAnchor="middle"
              fontSize="11"
              fontWeight="600"
              fill="var(--u5-warn)"
            >
              {nbrLabel}
            </text>
          </>
        )}

        <path d={`${ourPath} Z`} fill="url(#u5-rf-blue)" />
        <path d={ourPath} fill="none" stroke="var(--u5-blue)" strokeWidth="2.2" />
        <text
          x={clampLabelX(ourCenter, compact ? 58 : 96)}
          y={Math.max(14, ourPeakY - 7)}
          textAnchor="middle"
          fontSize="11"
          fontWeight="600"
          fill="var(--u5-blue)"
        >
          {ourLabel}
        </text>

        {nfY != null && noiseFloor != null && (() => {
          const leftBlocked =
            ourCenter - ourHalf < padL + plotW * 0.24 ||
            (nbrCount > 0 && hasNbrDbm && nbrCenter - nbrHalf < padL + plotW * 0.24);
          const nfOnLeft = !leftBlocked || ourCenter > padL + plotW * 0.5;
          return (
            <>
              <line x1={padL} y1={nfY} x2={W - padR} y2={nfY} stroke="var(--u5-ok)" strokeWidth="1.2" strokeDasharray="4 4" />
              <text
                x={nfOnLeft ? padL + 4 : W - padR - 4}
                y={nfY - 4}
                textAnchor={nfOnLeft ? "start" : "end"}
                fontSize="11"
                fill="var(--u5-ok)"
                fontFamily="ui-monospace, monospace"
              >
                {tr("底噪 {0} dBm", noiseFloor)}
              </text>
            </>
          );
        })()}

        {displayTickChs.map((ch, idx) => (
          <text
            key={ch}
            x={padL + chToFrac(ch) * plotW}
            y={H - 6}
            textAnchor={idx === 0 ? "start" : idx === displayTickChs.length - 1 ? "end" : "middle"}
            fontSize="11"
            fill="var(--u5-ink-3)"
            fontFamily="ui-monospace, monospace"
          >
            {`CH ${ch}`}
          </text>
        ))}
      </svg>
    </div>
  );
}

export function RadioInterferenceBarChart({
  values,
  xLabels,
  height = 112,
}: {
  values: number[];
  xLabels: string[];
  height?: number;
}) {
  const wrapRef = useRef<HTMLDivElement>(null);
  const [measuredW, setMeasuredW] = useState(340);

  useLayoutEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    const sync = () => {
      const w = Math.round(el.getBoundingClientRect().width);
      if (w > 80) setMeasuredW(w);
    };
    sync();
    const ro = new ResizeObserver(sync);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const clean = values.map((v) => (Number.isFinite(v) && v >= 0 ? Math.round(v) : 0));
  const rawMax = clean.length > 0 ? Math.max(...clean) : 0;
  const yMax = Math.max(2, rawMax % 2 === 0 ? rawMax : rawMax + 1);
  const yTicks = Array.from(new Set([0, Math.round(yMax / 2), yMax])).sort((a, b) => a - b);

  const W = measuredW;
  const svgH = Math.max(64, height - 18);
  const padL = 22;
  const padR = 4;
  const padT = 8;
  const padB = 4;
  const plotW = Math.max(40, W - padL - padR);
  const plotH = Math.max(24, svgH - padT - padB);
  const baseY = padT + plotH;

  const yPos = (v: number) => baseY - (Math.max(0, Math.min(yMax, v)) / yMax) * plotH;
  const count = Math.max(1, clean.length);
  const step = plotW / count;
  const barW = Math.max(2, Math.min(10, Math.floor(step * 0.68)));

  return (
    <div className="flex w-full select-none flex-col">
      <div ref={wrapRef} className="w-full" style={{ height: svgH }}>
        <svg viewBox={`0 0 ${W} ${svgH}`} width="100%" height={svgH} preserveAspectRatio="xMidYMid meet" className="block w-full">
          {yTicks.map((t) => {
            const yy = yPos(t);
            return (
              <g key={t}>
                <line
                  x1={padL}
                  y1={yy}
                  x2={W - padR}
                  y2={yy}
                  stroke={t === 0 ? "var(--u5-border)" : "var(--u5-hairline)"}
                  strokeDasharray={t === 0 ? undefined : "3 4"}
                />
                <text
                  x={padL - 5}
                  y={yy + 3.5}
                  textAnchor="end"
                  fontSize="11"
                  fill="var(--u5-ink-3)"
                  fontFamily="ui-monospace, monospace"
                >
                  {t}
                </text>
              </g>
            );
          })}

          {clean.map((val, idx) => {
            if (val <= 0) return null;
            const xCenter = padL + (idx + 0.5) * step;
            const h = Math.max(2, (val / yMax) * plotH);
            return (
              <rect
                key={idx}
                x={Number((xCenter - barW / 2).toFixed(1))}
                y={Number((baseY - h).toFixed(1))}
                width={barW}
                height={Number(h.toFixed(1))}
                rx={1}
                fill="var(--u5-warn)"
                fillOpacity="0.86"
              />
            );
          })}
        </svg>
      </div>

      {xLabels.length > 0 && (
        <div className="u5-mono mt-1 flex items-center justify-between gap-1 pl-[22px] text-[length:var(--u5-fs-xs)] leading-none text-[var(--u5-ink-3)]">
          {xLabels.map((lbl, i) => (
            <span key={i}>{lbl}</span>
          ))}
        </div>
      )}
    </div>
  );
}
