import { tr } from "../../i18n/index.ts";
import type { DockerContainer } from "../../types/network";
import { ContainerLogo } from "../../components/ContainerLogo";
import {
  IconExternalLink as ExternalLink,
  IconPlay as Play,
  IconRefresh as RotateCw,
  IconSquare as Square,
} from "../../components/v5/KubaiIcons";

export function formatDockerUptime(raw?: string): string {
  if (!raw) return "—";
  const cleaned = raw
    .trim()
    .replace(/\s*\((?:healthy|unhealthy|health:\s*starting)\)\s*$/i, "")
    .trim();
  if (!cleaned) return "—";

  const upMatch = cleaned.match(/^Up\s+(?:About\s+)?(?:a|an|(\d+))\s+(second|minute|hour|day|week|month|year)s?$/i);
  if (upMatch) {
    const n = upMatch[1] ? Number(upMatch[1]) : 1;
    const unitMap: Record<string, string> = {
      second: tr("秒"),
      minute: tr("分钟"),
      hour: tr("小时"),
      day: tr("天"),
      week: tr("周"),
      month: tr("个月"),
      year: tr("年"),
    };
    const unit = unitMap[upMatch[2].toLowerCase()] ?? upMatch[2];
    return `${n} ${unit}`;
  }
  if (/^Up\s+Less than a second$/i.test(cleaned)) return tr("刚刚");

  const exitMatch = cleaned.match(/^Exited\s+\(\d+\)\s+(?:About\s+)?(?:a|an|(\d+))\s+(second|minute|hour|day|week|month|year)s?\s+ago$/i);
  if (exitMatch) {
    const n = exitMatch[1] ? Number(exitMatch[1]) : 1;
    const unitMap: Record<string, string> = {
      second: tr("秒"),
      minute: tr("分钟"),
      hour: tr("小时"),
      day: tr("天"),
      week: tr("周"),
      month: tr("个月"),
      year: tr("年"),
    };
    const unit = unitMap[exitMatch[2].toLowerCase()] ?? exitMatch[2];
    return tr("已退出 {0} {1}前", n, unit);
  }
  if (/^Restarting\b/i.test(cleaned)) return tr("重启中");
  if (/^Created$/i.test(cleaned)) return tr("未启动");
  return cleaned;
}

export interface DockerContainerListProps {
  compact: boolean;
  containers: DockerContainer[];
  busy: boolean;
  busyKey: string | null;
  locked: (c: DockerContainer) => boolean;
  guarded?: (c: DockerContainer) => boolean;
  canStart: (c: DockerContainer) => boolean;
  pendingStop: (id: string) => boolean;
  pendingRestart: (id: string) => boolean;
  onSelect: (id: string) => void;
  onAction: (c: DockerContainer, act: "start" | "stop" | "restart") => void;
}

export function DockerContainerList({
  compact,
  containers,
  busy,
  busyKey,
  locked,
  guarded,
  canStart,
  pendingStop,
  pendingRestart,
  onSelect,
  onAction,
}: DockerContainerListProps) {
  if (compact) {
    return (
      <section className="u5-m-card flex flex-col divide-y divide-[var(--u5-border)]">
        {containers.length === 0 ? (
          <div className="py-10 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">{tr("未找到匹配的容器")}</div>
        ) : (
          containers.map((c) => {
            const running = c.status === "running";
            const memText =
              running && typeof c.memMb === "number"
                ? c.memMb >= 1024
                  ? `${(c.memMb / 1024).toFixed(2)} GB`
                  : `${Math.round(c.memMb)} MB`
                : "—";
            return (
              <button
                key={c.id}
                type="button"
                onClick={() => onSelect(c.id)}
                className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left active:bg-[var(--u5-hover)]"
              >
                <div className="flex min-w-0 flex-1 items-center gap-3">
                  <div className="relative shrink-0">
                    <ContainerLogo name={c.name} image={c.image} size={32} />
                    <span
                      aria-label={running ? tr("运行中") : c.status === "restarting" ? tr("重启中") : tr("已停止")}
                      className={`absolute -right-0.5 -bottom-0.5 h-2.5 w-2.5 rounded-full border-2 border-[var(--u5-surface)] ${
                        running
                          ? "bg-[var(--u5-ok)]"
                          : c.status === "restarting"
                            ? "bg-[var(--u5-warn)]"
                            : "bg-[var(--u5-ink-3)]"
                      }`}
                    />
                  </div>
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-1.5">
                      <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{c.name}</span>
                      {locked(c) && (
                        <span className="u5-badge shrink-0 bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
                          {tr("受保护")}
                        </span>
                      )}
                      {!locked(c) && guarded?.(c) && (
                        <span className="u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                          {tr("需确认")}
                        </span>
                      )}
                      {!running && (
                        <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                          {c.status === "restarting" ? tr("重启中") : tr("已停止")}
                        </span>
                      )}
                    </div>
                    <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{c.image}</div>
                  </div>
                </div>
                <div className="u5-mono flex shrink-0 flex-col items-end gap-0.5 text-[length:var(--u5-fs-sm)]">
                  <span className="font-medium text-[var(--u5-ink)]">
                    {running && typeof c.cpuPct === "number" ? `${c.cpuPct.toFixed(1)}%` : "—"}
                  </span>
                  <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{memText}</span>
                </div>
              </button>
            );
          })
        )}
      </section>
    );
  }

  return (
    <div className="overflow-x-auto">
      <table className="u5-table w-full table-fixed">
        <colgroup>
          <col style={{ width: "32%" }} />
          <col style={{ width: "10%" }} />
          <col style={{ width: "8%" }} />
          <col style={{ width: "10%" }} />
          <col style={{ width: "13%" }} />
          <col style={{ width: "15%" }} />
          <col style={{ width: "12%" }} />
        </colgroup>
        <thead>
          <tr>
            <th>{tr("名称")}</th>
            <th>{tr("状态")}</th>
            <th className="text-right">CPU</th>
            <th className="pr-6 text-right">{tr("内存")}</th>
            <th className="pl-4">{tr("端口映射")}</th>
            <th>{tr("运行时间")}</th>
            <th className="text-right">{tr("操作")}</th>
          </tr>
        </thead>
        <tbody>
          {containers.length === 0 ? (
            <tr>
              <td colSpan={7} className="py-10 text-center text-[var(--u5-ink-3)]">
                {tr("未找到匹配的容器")}
              </td>
            </tr>
          ) : (
            containers.map((c) => {
              const running = c.status === "running";
              return (
                <tr key={c.id} onClick={() => onSelect(c.id)} className="cursor-pointer">
                  <td>
                    <div className="flex min-w-0 items-center gap-3">
                      <ContainerLogo name={c.name} image={c.image} size={30} />
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-1.5">
                          <span className="truncate font-medium text-[var(--u5-ink)]">{c.name}</span>
                          {locked(c) && (
                            <span className="u5-badge shrink-0 bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
                              {tr("受保护")}
                            </span>
                          )}
                          {!locked(c) && guarded?.(c) && (
                            <span className="u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                              {tr("需确认")}
                            </span>
                          )}
                        </div>
                        <div
                          className="u5-mono block max-w-[340px] truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]"
                          title={c.image}
                        >
                          {c.image}
                        </div>
                      </div>
                    </div>
                  </td>
                  <td>
                    <span
                      className={`u5-badge ${
                        running
                          ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                          : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                      }`}
                    >
                      {running ? tr("运行中") : c.status === "restarting" ? tr("重启中") : tr("已停止")}
                    </span>
                  </td>
                  <td className="u5-mono whitespace-nowrap text-right">
                    {running && typeof c.cpuPct === "number" ? `${c.cpuPct.toFixed(1)}%` : "—"}
                  </td>
                  <td className="u5-mono whitespace-nowrap pr-6 text-right">
                    {running && typeof c.memMb === "number"
                      ? c.memMb >= 1024
                        ? `${(c.memMb / 1024).toFixed(2)} GB`
                        : `${Math.round(c.memMb)} MB`
                      : "—"}
                  </td>
                  <td className="u5-mono truncate pl-4 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{c.ports || "host"}</td>
                  <td className="u5-mono whitespace-nowrap text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]" title={c.uptime}>
                    {formatDockerUptime(c.uptime)}
                  </td>
                  <td className="text-right">
                    <div className="inline-flex items-center justify-end gap-1" onClick={(e) => e.stopPropagation()}>
                      <button
                        type="button"
                        disabled={busy || locked(c)}
                        onClick={() => onAction(c, "restart")}
                        title={locked(c) ? tr("管理入口受保护") : pendingRestart(c.id) ? tr("确认重启") : tr("重启容器")}
                        className="inline-flex h-7 min-w-7 items-center justify-center rounded-[var(--u5-r-xs)] px-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] disabled:opacity-35"
                      >
                        {pendingRestart(c.id) ? (
                          tr("确认重启")
                        ) : (
                          <RotateCw size={13} className={busyKey === `${c.id}:restart` ? "animate-spin" : ""} />
                        )}
                      </button>
                      <button
                        type="button"
                        disabled={busy || (locked(c) && !canStart(c))}
                        onClick={() => onAction(c, running ? "stop" : "start")}
                        title={
                          locked(c) && !canStart(c)
                            ? tr("管理入口受保护")
                            : running
                              ? pendingStop(c.id)
                                ? tr("再次点击确认停止")
                                : tr("停止容器")
                              : tr("启动容器")
                        }
                        className={`inline-flex h-7 min-w-7 items-center justify-center rounded-[var(--u5-r-xs)] px-1.5 text-[length:var(--u5-fs-xs)] disabled:opacity-35 ${
                          running && pendingStop(c.id)
                            ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                            : "text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)]"
                        }`}
                      >
                        {running ? (
                          pendingStop(c.id) ? (
                            tr("确认停止")
                          ) : (
                            <Square size={12} variant="fill" />
                          )
                        ) : (
                          <Play size={12} variant="fill" />
                        )}
                      </button>
                      {c.webUrl ? (
                        <a
                          href={c.webUrl}
                          target="_blank"
                          rel="noreferrer"
                          title={tr("打开 Web 管理页")}
                          className="inline-flex h-7 w-7 items-center justify-center rounded-[var(--u5-r-xs)] text-[var(--u5-blue)] hover:bg-[var(--u5-blue-soft)]"
                        >
                          <ExternalLink size={13} />
                        </a>
                      ) : (
                        <span aria-hidden="true" className="inline-block h-7 w-7 shrink-0" />
                      )}
                    </div>
                  </td>
                </tr>
              );
            })
          )}
        </tbody>
      </table>
    </div>
  );
}
