import { tr } from "../../i18n/index.ts";
import { useCallback, useContext, useEffect, useRef, useState } from "react";
import {
  IconChevronRight as ChevronRight,
  IconRadar as Radar,
  IconShieldCheck as ShieldCheck,
} from "../../components/v5/KubaiIcons";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { LiveRefresh, pollVisible } from "../../engine/visiblePolling";
import { fmtBytes } from "../../lib/format";
import { httpGet, httpPost } from "../../lib/http";
import { CapsuleSeg } from "../../components/v5/UniFiPrimitives";
import {
  AutopilotBanners,
  AutopilotDecisionLog,
  AutopilotHostsGrid,
  AutopilotLanesGrid,
  fmtAgo,
  type AutopilotSnapshot,
  type LaneAutopilotState,
} from "./AutopilotSections";

const MODE_OPTIONS: Array<{ id: AutopilotSnapshot["mode"]; label: string }> = [
  { id: "dry_run", label: tr("观测") },
  { id: "active", label: tr("托管") },
  { id: "paused", label: tr("暂停") },
];

/**
 * Compact mobile Autopilot row folded directly as the first item inside the policy list card,
 * with right-aligned ChevronRight and canonical GB-threshold byte formatting (>= 1024 MB -> GB).
 */
export function ProxyMobileAutopilotRow() {
  const [data, setData] = useState<AutopilotSnapshot | null>(null);
  const [busy, setBusy] = useState(false);
  useDeferPageUpdate(busy);
  const [expanded, setExpanded] = useState(false);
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
        console.warn("[ProxyMobileAutopilotRow] poll failed:", err);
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

  const monthlyLabel = fmtBytes(data.totalMonthlyMb * 1024 * 1024);
  const capLabel = fmtBytes(data.totalCapMb * 1024 * 1024);
  const budgetPct = data.totalCapMb > 0 ? Math.min(100, (data.totalMonthlyMb / data.totalCapMb) * 100) : 0;
  const probeSummaryTitle = tr("本月探测 {0} / {1} ({2}%)，存活 {3}，热测 {4}", monthlyLabel, capLabel, budgetPct.toFixed(1), fmtAgo(data.lastLivenessAt), fmtAgo(data.lastWarmAt));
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
    <div className="flex min-w-0 flex-col">
      <button
        type="button"
        aria-expanded={expanded}
        onClick={() => setExpanded((v) => !v)}
        title={probeSummaryTitle}
        className="flex w-full min-w-0 items-center justify-between gap-2.5 px-4 py-3 text-left active:bg-[var(--u5-hover)]"
      >
        <div className="flex min-w-0 flex-1 items-center gap-2.5">
          <span
            aria-hidden="true"
            className={`inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-[var(--u5-r-sm)] ${
              data.frozen
                ? "bg-[var(--u5-warn-soft)]"
                : data.mode === "active"
                  ? "bg-[var(--u5-ok-soft)]"
                  : data.mode === "dry_run"
                    ? "bg-[var(--u5-blue-soft)]"
                    : "bg-[var(--u5-subtle)]"
            }`}
          >
            <ShieldCheck size={15} strokeWidth={1.85} className={shieldCls} />
          </span>
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2">
              <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{tr("智能选路")}</span>
              <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                {modeSummary}
              </span>
            </div>
            <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("{0}/{1} 线路可用 / 存活 {2}", healthyHosts, data.hosts.length, fmtAgo(data.lastLivenessAt))}
            </div>
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <span className="u5-mono whitespace-nowrap text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-2)]">
            {monthlyLabel}
          </span>
          <ChevronRight
            size={14}
            className={`shrink-0 text-[var(--u5-ink-3)] transition-transform ${
              expanded ? "rotate-90 text-[var(--u5-blue)]" : ""
            }`}
          />
        </div>
      </button>

      {expanded && (
        <div className="flex flex-col gap-3 border-t border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 px-4 py-3">
          <div className="flex items-center justify-between gap-2">
            <div className={busy ? "pointer-events-none opacity-60" : ""}>
              <CapsuleSeg<AutopilotSnapshot["mode"]>
                className="[&>button]:!px-3"
                value={data.mode}
                onChange={(mode) => void runMutation("/api/v1/autopilot/mode", { mode }, tr("切换托管模式失败"))}
                options={MODE_OPTIONS}
              />
            </div>
            <button
              type="button"
              disabled={busy || data.probing}
              onClick={() => void triggerProbe()}
              title={probeSummaryTitle}
              className="u5-btn u5-btn-secondary shrink-0"
            >
              <Radar size={12} className={data.probing ? "animate-spin text-[var(--u5-blue)]" : ""} />
              <span>{data.probing ? tr("巡检中") : tr("巡检")}</span>
            </button>
          </div>

          <AutopilotBanners
            frozen={data.frozen}
            freezeReason={data.freezeReason}
            actionErr={actionErr}
            isSidebar={false}
          />
          <AutopilotLanesGrid
            lanes={data.lanes}
            mode={data.mode}
            variant="flat"
            busy={busy}
            onToggleLock={toggleLock}
          />
          <AutopilotHostsGrid hosts={data.hosts} variant="flat" />
          <AutopilotDecisionLog
            events={data.events}
            variant="flat"
            showLogs={showLogs}
            onToggleLogs={() => setShowLogs((v) => !v)}
          />
        </div>
      )}
    </div>
  );
}
