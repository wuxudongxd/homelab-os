import { tr } from "../../i18n/index.ts";
import { useEffect, useMemo, useState } from "react";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { resolveDockerProtection, useGuardedAction } from "../../components/tools/toolsApi";
import type { DockerContainer, NetworkSnapshot } from "../../types/network";
import { useCompactLayout } from "../../hooks/useCompactLayout";
import { useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { IconSearch as Search } from "../../components/v5/KubaiIcons";
import { CapsuleSeg, MobileGlassHeader, OutlineSeg } from "../../components/v5/UniFiPrimitives";
import { DockerContainerList } from "./DockerContainerList";
import { DockerContainerDetail } from "./DockerContainerDetail";

const selectDocker = (s: TelemetryState) => s.snap.docker;

export interface DockerV5Props {
  snap?: NetworkSnapshot;
  onDockerAction: (id: string, action: "start" | "stop" | "restart", confirmToken?: string) => Promise<boolean>;
}

export function DockerV5({ snap, onDockerAction }: DockerV5Props) {
  const storeDocker = useTelemetrySlice(selectDocker);
  const docker = snap ? snap.docker : storeDocker;
  const compact = useCompactLayout();
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<"all" | "running" | "stopped">("all");
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [armedStopId, setArmedStopId] = useState<string | null>(null);
  const [actionError, setActionError] = useState("");
  const guard = useGuardedAction(selectedId ?? "list");

  const pendingStop = (id: string) => armedStopId === id || guard.armed === id + ":stop";
  const pendingRestart = (id: string) => guard.armed === id + ":restart";
  const busy = busyKey !== null || guard.running !== null;
  useDeferPageUpdate(busy || !!armedStopId);
  const locked = (c: DockerContainer) => resolveDockerProtection(c) === "locked";
  const guarded = (c: DockerContainer) => resolveDockerProtection(c) === "guarded";
  const canStart = (c: DockerContainer) => c.status === "stopped";

  useEffect(() => {
    setArmedStopId(null);
    setActionError("");
  }, [selectedId]);

  useEffect(() => {
    if (!armedStopId) return;
    const t = window.setTimeout(() => setArmedStopId(null), 5000);
    return () => window.clearTimeout(t);
  }, [armedStopId]);

  const running = docker.filter((c) => c.status === "running");
  const runningCount = running.length;
  const hasCpuStats = running.some((c) => typeof c.cpuPct === "number" && Number.isFinite(c.cpuPct));
  const hasMemStats = running.some((c) => typeof c.memMb === "number" && Number.isFinite(c.memMb) && c.memMb > 0);
  const totalCpu = running.reduce(
    (s, c) => s + (typeof c.cpuPct === "number" && Number.isFinite(c.cpuPct) ? c.cpuPct : 0),
    0,
  );
  const totalMemMb = running.reduce(
    (s, c) => s + (typeof c.memMb === "number" && Number.isFinite(c.memMb) ? c.memMb : 0),
    0,
  );

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return docker.filter((c) => {
      if (filter === "running" && c.status !== "running") return false;
      if (filter === "stopped" && c.status === "running") return false;
      if (q) {
        const hay = `${c.name} ${c.image} ${c.stack} ${c.role} ${c.ports}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [docker, query, filter]);

  const active = useMemo(
    () => (selectedId ? docker.find((c) => c.id === selectedId) ?? null : null),
    [selectedId, docker],
  );

  const runAction = async (c: DockerContainer, act: "start" | "stop" | "restart") => {
    const protection = resolveDockerProtection(c);
    if (busy || (protection === "locked" && (act !== "start" || !canStart(c)))) return;
    const key = `${c.id}:${act}`;
    const fail = () => setActionError(tr("{0} 操作未完成，请重试", c.name));
    const run = async (token?: string) => {
      setBusyKey(key);
      try {
        if (!(await onDockerAction(c.id, act, token))) fail();
      } catch (err) {
        console.warn("Docker container action failed", err);
        fail();
      } finally {
        setBusyKey(null);
      }
    };
    setActionError("");
    if (act !== "start" && protection === "guarded") {
      setArmedStopId(null);
      guard.press(key, `docker.${act}`, c.name, run, fail);
      return;
    }
    guard.disarm();
    if (act === "stop" && armedStopId !== c.id) {
      setArmedStopId(c.id);
      return;
    }
    setArmedStopId(null);
    await run();
  };

  return (
    <div className="mx-auto flex w-full max-w-[1440px] flex-col gap-3.5 px-4 py-3 lg:gap-6 lg:px-8 lg:py-6">
      {compact && (
        <MobileGlassHeader
          title={tr("容器服务")}
          right={
            <button
              type="button"
              onClick={() => window.dispatchEvent(new CustomEvent("homelab:open-search"))}
              aria-label={tr("全局搜索")}
              className="u5-glass-btn"
            >
              <Search size={17} strokeWidth={1.9} />
            </button>
          }
        />
      )}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-3 sm:gap-4">
          {!compact && <span className="u5-sec-title whitespace-nowrap">{tr("容器服务")}</span>}
          <span className="u5-mono whitespace-nowrap text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ok)]">
            {tr("{0}/{1} 运行中", runningCount, docker.length)}
          </span>
          <span className="u5-mono whitespace-nowrap text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
            CPU {hasCpuStats ? `${totalCpu.toFixed(1)}%` : "—"}
          </span>
          <span className="u5-mono whitespace-nowrap text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
            {tr(
              "内存 {0}",
              hasMemStats
                ? totalMemMb >= 1024
                  ? `${(totalMemMb / 1024).toFixed(2)} GB`
                  : `${Math.round(totalMemMb)} MB`
                : "—",
            )}
          </span>
        </div>

        <div className="flex w-full flex-col gap-2 sm:w-auto sm:flex-row sm:flex-wrap sm:items-center">
          {compact ? (
            <OutlineSeg
              ariaLabel={tr("容器状态筛选")}
              value={filter}
              onChange={setFilter}
              options={[
                { id: "all", label: tr("全部") },
                { id: "running", label: tr("运行中") },
                { id: "stopped", label: tr("已停止") },
              ]}
            />
          ) : (
            <CapsuleSeg
              value={filter}
              onChange={setFilter}
              options={[
                { id: "all", label: tr("全部") },
                { id: "running", label: tr("运行中") },
                { id: "stopped", label: tr("已停止") },
              ]}
            />
          )}
          <div
            className={
              compact
                ? "flex h-[var(--u5-ctrl-h)] w-full items-center gap-2 rounded-[var(--u5-r-ctrl)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-3 focus-within:border-[var(--u5-blue)]/50"
                : "u5-search w-full sm:w-[220px]"
            }
          >
            <Search size={compact ? 15 : 13.5} className="shrink-0 text-[var(--u5-ink-3)]" />
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={tr("搜索容器 / 镜像")}
              aria-label={tr("搜索容器")}
              className={
                compact
                  ? "w-full bg-transparent text-[length:var(--u5-fs-lg)] text-[var(--u5-ink)] outline-none placeholder:text-[var(--u5-ink-3)]"
                  : undefined
              }
            />
          </div>
        </div>
      </div>

      {actionError && !active && (
        <p role="alert" className="text-[var(--u5-bad)]">
          {actionError}
        </p>
      )}

      <DockerContainerList
        compact={compact}
        containers={filtered}
        busy={busy}
        busyKey={busyKey}
        locked={locked}
        guarded={guarded}
        canStart={canStart}
        pendingStop={pendingStop}
        pendingRestart={pendingRestart}
        onSelect={setSelectedId}
        onAction={(c, act) => void runAction(c, act)}
      />

      <DockerContainerDetail
        active={active}
        compact={compact}
        busy={busy}
        actionError={actionError}
        locked={locked}
        guarded={guarded}
        canStart={canStart}
        pendingStop={pendingStop}
        pendingRestart={pendingRestart}
        onAction={(c, act) => void runAction(c, act)}
        onClose={() => setSelectedId(null)}
      />
    </div>
  );
}
