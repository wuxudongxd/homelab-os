import { tr } from "../../i18n/index.ts";
import { useEffect, useState } from "react";
import type { DockerContainer } from "../../types/network";
import { ContainerLogo } from "../../components/ContainerLogo";
import {
  CaddyRoutesPanel,
  DockerEnvKeys,
  DockerLiveLogs,
  DockerTrend,
} from "../../components/tools/DockerDeep";
import { CapsuleSeg, CenteredModal, ModalHeader } from "../../components/v5/UniFiPrimitives";
import {
  IconExternalLink as ExternalLink,
  IconRefresh as RotateCw,
} from "../../components/v5/KubaiIcons";
import { formatDockerUptime } from "./DockerContainerList";

export interface DockerContainerDetailProps {
  active: DockerContainer | null;
  compact: boolean;
  busy: boolean;
  actionError: string;
  locked: (c: DockerContainer) => boolean;
  guarded?: (c: DockerContainer) => boolean;
  canStart: (c: DockerContainer) => boolean;
  pendingStop: (id: string) => boolean;
  pendingRestart: (id: string) => boolean;
  onAction: (c: DockerContainer, act: "start" | "stop" | "restart") => void;
  onClose: () => void;
}

export function DockerContainerDetail({
  active,
  compact,
  busy,
  actionError,
  locked,
  guarded,
  canStart,
  pendingStop,
  pendingRestart,
  onAction,
  onClose,
}: DockerContainerDetailProps) {
  const [modalTab, setModalTab] = useState<"trend" | "config" | "logs" | "routes">("trend");

  useEffect(() => {
    setModalTab("trend");
  }, [active?.id]);

  return (
    <CenteredModal open={Boolean(active)} onClose={onClose} maxWidth={780}>
      {active && (() => {
        const isCaddy = active.name.toLowerCase().includes("caddy");
        const memLabel =
          typeof active.memMb === "number"
            ? active.memMb >= 1024
              ? `${(active.memMb / 1024).toFixed(2)} GB`
              : `${Math.round(active.memMb)} MB`
            : "—";
        const memLimitLabel =
          typeof active.memLimitMb === "number" && active.memLimitMb > 0
            ? active.memLimitMb >= 1024
              ? `${(active.memLimitMb / 1024).toFixed(1)} GB`
              : `${Math.round(active.memLimitMb)} MB`
            : tr("无限制");
        const tabs: Array<{ id: "trend" | "config" | "logs" | "routes"; label: string }> = [
          { id: "trend", label: tr("资源趋势 (24h)") },
          { id: "config", label: tr("配置与挂载") },
          { id: "logs", label: tr("实时日志") },
          ...(isCaddy ? [{ id: "routes" as const, label: tr("反代路由") }] : []),
        ];
        return (
          <>
            <ModalHeader
              icon={<ContainerLogo name={active.name} image={active.image} size={34} />}
              title={active.name}
              subtitle={
                <span className="block whitespace-normal [overflow-wrap:anywhere]">
                  {active.image}  {active.ports || active.network || "host"}
                </span>
              }
              badge={
                <span
                  className={`u5-badge ${
                    active.status === "running"
                      ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                      : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                  }`}
                >
                  {active.status === "running" ? tr("运行中") : active.status === "restarting" ? tr("重启中") : tr("已停止")}
                </span>
              }
              actions={
                <div className="flex items-center gap-1.5">
                  {active.webUrl && (
                    <a
                      href={active.webUrl}
                      target="_blank"
                      rel="noreferrer"
                      className="u5-btn u5-btn-secondary"
                    >
                      <ExternalLink size={12} />
                      {tr("访问##打开")}
                    </a>
                  )}
                  <button
                    type="button"
                    title={locked(active) ? tr("管理入口受保护") : undefined}
                    disabled={busy || locked(active)}
                    onClick={() => onAction(active, "restart")}
                    className="u5-btn u5-btn-secondary"
                  >
                    <RotateCw size={12} />
                    {pendingRestart(active.id) ? tr("确认重启") : tr("重启")}
                  </button>
                  <button
                    type="button"
                    title={locked(active) && !canStart(active) ? tr("管理入口受保护") : undefined}
                    disabled={busy || (locked(active) && !canStart(active))}
                    onClick={() => onAction(active, active.status === "running" ? "stop" : "start")}
                    className={`u5-btn ${
                      active.status === "running" ? "u5-btn-danger" : "u5-btn-primary"
                    }`}
                  >
                    {active.status === "running" ? (pendingStop(active.id) ? tr("确认停止") : tr("停止")) : tr("启动")}
                  </button>
                </div>
              }
              onClose={onClose}
            />

            <div className="flex h-[min(560px,72vh)] flex-col overflow-hidden px-5 pb-5">
              <div className="flex shrink-0 flex-col gap-4">
                {actionError && (
                  <p role="alert" className="text-[var(--u5-bad)]">
                    {actionError}
                  </p>
                )}
                {locked(active) && !canStart(active) && (
                  <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{tr("管理入口受保护，停止和重启已禁用")}</p>
                )}
                {!locked(active) && guarded?.(active) && (
                  <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{tr("核心服务受保护，停止或重启需二次确认")}</p>
                )}
                <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
                  <div className="u5-tile-soft p-3">
                    <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("CPU 占用")}</div>
                    <div className="u5-mono mt-1 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                      {active.status === "running" && typeof active.cpuPct === "number" ? `${active.cpuPct.toFixed(1)}%` : "—"}
                    </div>
                  </div>
                  <div className="u5-tile-soft p-3">
                    <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("内存 / 上限")}</div>
                    <div className="u5-mono mt-1 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                      {active.status === "running" ? memLabel : "—"}
                    </div>
                    <div className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("上限 {0}", memLimitLabel)}</div>
                  </div>
                  <div className="u5-tile-soft p-3">
                    <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("网络 / 端口")}</div>
                    <div
                      className="u5-mono mt-1 truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]"
                      title={active.ports || active.network}
                    >
                      {active.network || "bridge"}
                    </div>
                    <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]" title={active.ports}>
                      {active.ports || tr("无端口映射")}
                    </div>
                  </div>
                  <div className="u5-tile-soft p-3">
                    <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("运行时长")}</div>
                    <div
                      className="u5-mono mt-1 truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]"
                      title={active.uptime}
                    >
                      {formatDockerUptime(active.uptime)}
                    </div>
                    <div className="u5-mono [overflow-wrap:anywhere] text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {active.role || active.stack || tr("Docker 容器")}
                    </div>
                  </div>
                </div>

                <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--u5-hairline)] pb-2.5">
                  <CapsuleSeg
                    ariaLabel={tr("容器详情视图")}
                    className="max-sm:w-full max-sm:[&>button]:flex-1"
                    value={modalTab}
                    onChange={setModalTab}
                    options={tabs.map((t) => ({
                      id: t.id,
                      label: compact ? { trend: tr("趋势"), config: tr("配置"), logs: tr("日志"), routes: tr("路由") }[t.id] : t.label,
                    }))}
                  />
                  <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">ID {active.id.slice(0, 12)}</span>
                </div>
              </div>

              <div role="tabpanel" className="min-h-0 flex-1 overflow-y-auto pt-4 [scrollbar-gutter:stable]">
                {modalTab === "trend" && (
                  <div className="flex flex-col gap-3">
                    <div className="flex items-center justify-between text-[length:var(--u5-fs-sm)]">
                      <span className="font-semibold text-[var(--u5-ink)]">{tr("24 小时资源占用历史")}</span>
                      <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("每 5 分钟采样")}</span>
                    </div>
                    <DockerTrend name={active.name} />
                  </div>
                )}

                {modalTab === "config" && (
                  <div className="flex flex-col gap-4">
                    <dl className="grid grid-cols-[88px_minmax(0,1fr)] gap-y-2 text-[length:var(--u5-fs-sm)]">
                      <dt className="text-[var(--u5-ink-3)]">{tr("镜像版本")}</dt>
                      <dd className="u5-mono break-all text-[var(--u5-ink)]">{active.image}</dd>
                      <dt className="text-[var(--u5-ink-3)]">{tr("网络模式")}</dt>
                      <dd className="u5-mono text-[var(--u5-ink)]">{active.network || "host"}</dd>
                      <dt className="text-[var(--u5-ink-3)]">{tr("端口映射")}</dt>
                      <dd className="u5-mono break-all text-[var(--u5-ink)]">{active.ports || tr("host 直通")}</dd>
                      <dt className="text-[var(--u5-ink-3)]">{tr("容器角色")}</dt>
                      <dd className="[overflow-wrap:anywhere] text-[var(--u5-ink)]">{active.role || active.stack || "—"}</dd>
                    </dl>

                    {active.volumes && active.volumes.length > 0 && (
                      <div className="border-t border-[var(--u5-hairline)] pt-3">
                        <div className="mb-1.5 text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink-2)]">
                          {tr("挂载卷 ({0})", active.volumes.length)}
                        </div>
                        <div className="flex flex-col gap-1">
                          {active.volumes.map((v) => (
                            <div
                              key={v}
                              className="u5-mono break-all rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2.5 py-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink)]"
                            >
                              {v}
                            </div>
                          ))}
                        </div>
                      </div>
                    )}

                    <div className="border-t border-[var(--u5-hairline)] pt-3">
                      <DockerEnvKeys id={active.id} />
                    </div>
                  </div>
                )}

                {modalTab === "logs" && (
                  <div className="rounded-[var(--u5-r-panel)] border border-[var(--u5-border)] p-3">
                    <DockerLiveLogs id={active.id} />
                  </div>
                )}

                {modalTab === "routes" && isCaddy && <CaddyRoutesPanel />}
              </div>
            </div>
          </>
        );
      })()}
    </CenteredModal>
  );
}
