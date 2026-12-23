import { tr } from "../i18n/index.ts";
import { useCallback, useContext, useEffect, useRef, useState } from "react";
import {
  IconChevronDown as ChevronDown,
  IconRadar as Radar,
  IconShieldCheck as ShieldCheck,
} from "./v5/KubaiIcons";
import { useDeferPageUpdate } from "../engine/pageUpdate.ts";
import { LiveRefresh, pollVisible } from "../engine/visiblePolling";
import { httpGet, httpPost } from "../lib/http";
import { fmtBytes } from "../lib/format";
import { CapsuleSeg } from "./v5/UniFiPrimitives";
import {
  AutopilotBanners,
  AutopilotDecisionLog,
  AutopilotHostsGrid,
  AutopilotLanesGrid,
  fmtAgo,
  type AutopilotSnapshot,
  type LaneAutopilotState,
} from "../features/proxy/AutopilotSections";

const MODE_OPTIONS: Array<{ id: AutopilotSnapshot["mode"]; label: string }> = [
  { id: "dry_run", label: tr("观测") },
  { id: "active", label: tr("托管") },
  { id: "paused", label: tr("暂停") },
];

export function AutopilotCard({ variant = "default" }: { variant?: "default" | "sidebar" | "flat" }) {
  const isSidebar = variant === "sidebar";
  const isFlat = variant === "flat";
  const [data, setData] = useState<AutopilotSnapshot | null>(null);
  const [busy, setBusy] = useState(false);
  useDeferPageUpdate(busy);
  const [expanded, setExpanded] = useState(isSidebar);
  const [showLogs, setShowLogs] = useState(false);
  const [actionErr, setActionErr] = useState("");

  const liveRefresh = useContext(LiveRefresh);
  const mountedRef = useRef(true);
  const mutatingRef = useRef(false);
  const pollAbortRef = useRef<AbortController | null>(null);
  const timersRef = useRef<number[]>([]);

  const clearTimers = () => {
    for (const id of timersRef.current) window.clearTimeout(id);
    timersRef.current = [];
  };

  const fetchStatus = useCallback(async () => {
    if (mutatingRef.current || document.hidden) return;
    pollAbortRef.current?.abort();
    const ctrl = new AbortController();
    pollAbortRef.current = ctrl;
    try {
      const json = await httpGet<AutopilotSnapshot>("/api/v1/autopilot/status", {
        cache: "no-store",
        signal: ctrl.signal,
      });
      if (!ctrl.signal.aborted && mountedRef.current && !mutatingRef.current && json && json.ok) {
        setData(json);
      }
    } catch (err) {
      if (!ctrl.signal.aborted) {
        console.warn("[AutopilotCard] poll failed:", err);
      }
    }
  }, []);

  useEffect(() => {
    mountedRef.current = true;
    const stop = pollVisible(fetchStatus, () => pollAbortRef.current?.abort(), 15000, liveRefresh);
    return () => {
      mountedRef.current = false;
      stop();
      clearTimers();
    };
  }, [fetchStatus, liveRefresh]);

  const runMutation = async (url: string, body: Record<string, unknown>, failPrefix: string) => {
    if (busy) return;
    mutatingRef.current = true;
    pollAbortRef.current?.abort();
    setBusy(true);
    setActionErr("");
    try {
      const json = await httpPost<AutopilotSnapshot>(url, body);
      if (mountedRef.current) setData(json);
    } catch (e) {
      if (mountedRef.current) {
        setActionErr(`${failPrefix} (${e instanceof Error ? e.message : tr("网络异常")})`);
      }
    } finally {
      mutatingRef.current = false;
      if (mountedRef.current) setBusy(false);
    }
  };

  const triggerProbe = async () => {
    if (busy) return;
    setBusy(true);
    setActionErr("");
    try {
      await httpPost("/api/v1/autopilot/probe");
      if (!mountedRef.current) return;
      clearTimers();
      timersRef.current.push(window.setTimeout(() => void fetchStatus(), 1500));
      timersRef.current.push(window.setTimeout(() => void fetchStatus(), 6000));
    } catch (e) {
      if (mountedRef.current) {
        setActionErr(tr("触发巡检失败 ({0})", e instanceof Error ? e.message : tr("网络异常")));
      }
    } finally {
      if (mountedRef.current) setBusy(false);
    }
  };

  const toggleLock = (lane: LaneAutopilotState) =>
    void runMutation(
      "/api/v1/autopilot/lane-lock",
      { lane: lane.id, locked: !(lane.locked || lane.externalOverride) },
      tr("更新车道锁定失败"),
    );

  if (!data || !Array.isArray(data.lanes) || data.lanes.length === 0) return null;

  const budgetPct = data.totalCapMb > 0 ? Math.min(100, (data.totalMonthlyMb / data.totalCapMb) * 100) : 0;
  const probeSummaryTitle = tr("本月探测 {0} MB / {1} GB ({2}%)，存活 {3}，热测 {4}", data.totalMonthlyMb.toFixed(1), (data.totalCapMb / 1024).toFixed(1), budgetPct.toFixed(1), fmtAgo(data.lastLivenessAt), fmtAgo(data.lastWarmAt));
  const healthyHosts = data.hosts.filter((h) => !h.unknownLeaf && h.reachable && (h.coreEligible || h.bulkEligible)).length;
  const modeSummary = data.frozen ? tr("已冻结") : data.mode === "active" ? tr("托管") : data.mode === "dry_run" ? tr("观测") : tr("暂停");
  const shieldCls = data.frozen
    ? "shrink-0 text-[var(--u5-warn)]"
    : data.mode === "active"
      ? "shrink-0 text-[var(--u5-ok)]"
      : data.mode === "dry_run"
        ? "shrink-0 text-[var(--u5-blue)]"
        : "shrink-0 text-[var(--u5-ink-3)]";

  return (
    <section
      className={
        isSidebar
          ? "min-w-0"
          : isFlat
            ? "flex min-w-0 flex-col gap-3 border-b border-[var(--u5-hairline)] pb-5"
            : "ui-panel overflow-hidden"
      }
    >
      <div
        className={
          isSidebar
            ? "space-y-2 pb-3 ui-hairline-b"
            : isFlat
              ? "flex flex-wrap items-center justify-between gap-2.5"
              : `flex flex-col gap-2.5 px-3.5 py-2.5 sm:flex-row sm:items-center sm:justify-between sm:px-4 ${expanded ? "ui-hairline-b" : ""}`
        }
      >
        {isSidebar ? (
          <div className="flex min-w-0 items-center justify-between gap-2">
            <div className="flex min-w-0 items-center gap-1.5" title={probeSummaryTitle}>
              <ShieldCheck size={15} className={shieldCls} />
              <span className="truncate text-[length:var(--u5-fs-base)] font-semibold leading-none text-[var(--u5-ink)]">{tr("智能选路")}</span>
              <span className="shrink-0 u5-mono text-[length:var(--u5-fs-sm)] leading-none text-[var(--u5-ink-3)]">
                {fmtBytes(data.totalMonthlyMb * 1024 * 1024)}
              </span>
            </div>
            <button
              type="button"
              disabled={busy || data.probing}
              onClick={() => void triggerProbe()}
              title={probeSummaryTitle}
              className="u5-btn u5-btn-secondary shrink-0"
            >
              <Radar size={12} className={data.probing ? "animate-spin text-[var(--u5-blue)]" : ""} />
              {data.probing ? tr("巡检中") : tr("巡检")}
            </button>
          </div>
        ) : (
          <button
            type="button"
            aria-expanded={expanded}
            onClick={() => setExpanded((v) => !v)}
            title={probeSummaryTitle}
            className={
              isFlat
                ? "flex min-h-8 min-w-0 items-center gap-2 text-left"
                : "flex min-h-9 w-full min-w-0 items-center gap-2 text-left sm:min-h-7 sm:w-auto sm:flex-1"
            }
          >
            <ShieldCheck size={15} className={shieldCls} />
            <span className="shrink-0 whitespace-nowrap text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{tr("智能选路")}</span>
            <span className="shrink-0 whitespace-nowrap u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{modeSummary}</span>
            <span className="hidden shrink-0 whitespace-nowrap u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)] sm:inline">
              {tr("{0}/{1} 线路", healthyHosts, data.hosts.length)}
            </span>
            <span className="shrink-0 whitespace-nowrap u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {fmtBytes(data.totalMonthlyMb * 1024 * 1024)}
            </span>
            <ChevronDown
              size={14}
              className={`${isFlat ? "ml-0.5" : "ml-auto"} shrink-0 text-[var(--u5-ink-3)] transition-transform ${expanded ? "rotate-180" : ""}`}
            />
          </button>
        )}

        {(isSidebar || expanded) && (
          <div className={isSidebar ? "flex items-center" : "flex w-full items-center justify-between gap-2 sm:w-auto sm:justify-end"}>
            <div className={(busy ? "pointer-events-none opacity-60 " : "") + (isSidebar ? "w-full" : "")}>
              <CapsuleSeg<AutopilotSnapshot["mode"]>
                className={isSidebar ? "w-full [&>button]:flex-1" : "[&>button]:!px-3"}
                value={data.mode}
                onChange={(mode) => void runMutation("/api/v1/autopilot/mode", { mode }, tr("切换托管模式失败"))}
                options={MODE_OPTIONS}
              />
            </div>
            {!isSidebar && (
              <button
                type="button"
                disabled={busy || data.probing}
                onClick={() => void triggerProbe()}
                title={probeSummaryTitle}
                className="u5-btn u5-btn-secondary shrink-0"
              >
                <Radar size={13} className={data.probing ? "animate-spin text-[var(--u5-blue)]" : ""} />
                <span>{data.probing ? tr("巡检中") : tr("巡检")}</span>
              </button>
            )}
          </div>
        )}
      </div>

      <AutopilotBanners
        frozen={data.frozen}
        freezeReason={data.freezeReason}
        actionErr={actionErr}
        isSidebar={isSidebar}
      />

      {expanded && (
        <>
          <AutopilotLanesGrid
            lanes={data.lanes}
            mode={data.mode}
            variant={variant}
            busy={busy}
            onToggleLock={toggleLock}
          />
          <AutopilotHostsGrid hosts={data.hosts} variant={variant} />
          <AutopilotDecisionLog
            events={data.events}
            variant={variant}
            showLogs={showLogs}
            onToggleLogs={() => setShowLogs((v) => !v)}
          />
        </>
      )}
    </section>
  );
}
