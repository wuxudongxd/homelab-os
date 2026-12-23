import { tr } from "../../i18n/index.ts";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { useCallback, useEffect, useState } from "react";
import {
  IconLock as Lock,
  IconPlus as Plus,
  IconRefresh as RefreshCw,
  IconTrash as Trash2,
} from "../v5/KubaiIcons";
import { Button, IconButton, ToggleSwitch } from "../ui/Primitives";
import { errorText, getJSON, postJSON, useGuardedAction } from "./toolsApi";

export interface CronJobItem {
  id: string;
  lineNo: number;
  schedule: string;
  command: string;
  comment?: string;
  enabled: boolean;
  system: boolean;
}

const PRESETS = [
  { label: tr("每 5 分钟"), expr: "*/5 * * * *" },
  { label: tr("每小时"), expr: "0 * * * *" },
  { label: tr("每日 03:00"), expr: "0 3 * * *" },
  { label: tr("每周日 04:00"), expr: "0 4 * * 0" },
] as const;

export function CrontabPanel({ writable = true }: { writable?: boolean } = {}) {
  const [jobs, setJobs] = useState<CronJobItem[] | null>(null);
  const [loading, setLoading] = useState(false);
  const [openForm, setOpenForm] = useState(false);
  useDeferPageUpdate(openForm);
  const [schedule, setSchedule] = useState("0 3 * * *");
  const [command, setCommand] = useState("");
  const [comment, setComment] = useState("");
  const [msg, setMsg] = useState<{ tone: "ok" | "err"; text: string } | null>(null);
  const { armed, running, press, disarm } = useGuardedAction("crontab");

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    try {
      const res = await getJSON<{ jobs: CronJobItem[] }>("/api/v1/system/crontab", signal);
      if (!signal?.aborted) setJobs(res.jobs ?? []);
    } catch (e) {
      if (!signal?.aborted) setMsg({ tone: "err", text: errorText(e) });
    } finally {
      if (!signal?.aborted) setLoading(false);
    }
  }, []);

  useEffect(() => {
    const ctrl = new AbortController();
    void load(ctrl.signal);
    return () => ctrl.abort();
  }, [load]);

  const submitCreate = () => {
    const sched = schedule.trim();
    const cmd = command.trim();
    if (!sched || !cmd) return;
    press(
      "create",
      "cron.write",
      "create",
      async (token, signal) => {
        setMsg(null);
        const res = await postJSON<{ ok: boolean; jobs: CronJobItem[] }>(
          "/api/v1/system/crontab",
          { action: "create", schedule: sched, command: cmd, comment: comment.trim() },
          token,
          signal,
        );
        setJobs(res.jobs ?? []);
        setCommand("");
        setComment("");
        setOpenForm(false);
        setMsg({ tone: "ok", text: tr("计划任务已添加") });
      },
      (e) => setMsg({ tone: "err", text: errorText(e) }),
      { schedule: sched, command: cmd },
    );
  };

  const toggleJob = (job: CronJobItem) => {
    press(
      `toggle:${job.id}`,
      "cron.write",
      `toggle:${job.id}`,
      async (token, signal) => {
        setMsg(null);
        const res = await postJSON<{ ok: boolean; jobs: CronJobItem[] }>(
          "/api/v1/system/crontab",
          { action: "toggle", id: job.id },
          token,
          signal,
        );
        setJobs(res.jobs ?? []);
        setMsg({ tone: "ok", text: job.enabled ? tr("计划任务已停用") : tr("计划任务已启用") });
      },
      (e) => setMsg({ tone: "err", text: errorText(e) }),
    );
  };

  const deleteJob = (job: CronJobItem) => {
    press(
      `delete:${job.id}`,
      "cron.write",
      `delete:${job.id}`,
      async (token, signal) => {
        setMsg(null);
        const res = await postJSON<{ ok: boolean; jobs: CronJobItem[] }>(
          "/api/v1/system/crontab",
          { action: "delete", id: job.id },
          token,
          signal,
        );
        setJobs(res.jobs ?? []);
        setMsg({ tone: "ok", text: tr("计划任务已删除") });
      },
      (e) => setMsg({ tone: "err", text: errorText(e) }),
    );
  };

  return (
    <section className="ui-panel overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-3 ui-hairline-b">
        <div className="flex items-center gap-2">
          <h3 className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("计划任务")}</h3>
          {jobs && <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("{0} 项", jobs.length)}</span>}
          {!writable && <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{tr("只读")}</span>}
        </div>
        <div className="flex items-center gap-1.5">
          {writable && (
            <Button
              variant={openForm ? "secondary" : "secondary"}
              disabled={running !== null}
              onClick={() => {
                disarm();
                setOpenForm((v) => !v);
                setMsg(null);
              }}
            >
              <Plus size={12} />
              <span>{openForm ? tr("收起") : tr("新增")}</span>
            </Button>
          )}
          <IconButton aria-label={tr("刷新计划任务")} disabled={loading || running !== null} onClick={() => void load()}>
            <RefreshCw size={13} className={loading ? "animate-spin" : ""} />
          </IconButton>
        </div>
      </div>

      {msg && (
        <div
          role="status"
          className={`px-4 py-2 text-[length:var(--u5-fs-sm)] ui-hairline-b ${
            msg.tone === "err" ? "text-[var(--u5-bad)]" : "text-[var(--u5-blue)]"
          }`}
        >
          {msg.text}
        </div>
      )}

      {writable && openForm && (
        <div className="space-y-2.5 bg-[var(--u5-subtle)]/40 p-4 ui-hairline-b">
          <div className="flex flex-wrap gap-1.5">
            {PRESETS.map((p) => (
              <button
                key={p.expr}
                type="button"
                onClick={() => {
                  disarm();
                  setSchedule(p.expr);
                }}
                aria-pressed={schedule === p.expr}
                className="u5-btn u5-btn-secondary"
              >
                {p.label}
              </button>
            ))}
          </div>
          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
            <div>
              <label htmlFor="cron-sched" className="mb-1 block text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("Cron 表达式")}</label>
              <input
                id="cron-sched"
                value={schedule}
                onChange={(e) => {
                  disarm();
                  setSchedule(e.target.value);
                }}
                placeholder="0 3 * * *"
                className="u5-input font-code"
              />
            </div>
            <div className="sm:col-span-2">
              <label htmlFor="cron-cmd" className="mb-1 block text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("执行命令")}</label>
              <input
                id="cron-cmd"
                value={command}
                onChange={(e) => {
                  disarm();
                  setCommand(e.target.value);
                }}
                placeholder="/etc/init.d/..."
                className="u5-input font-code"
              />
            </div>
            <div className="sm:col-span-3">
              <label htmlFor="cron-note" className="mb-1 block text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("备注（可选）")}</label>
              <input
                id="cron-note"
                maxLength={64}
                value={comment}
                onChange={(e) => {
                  disarm();
                  setComment(e.target.value);
                }}
                placeholder={tr("简短描述用途")}
                className="u5-input"
              />
            </div>
          </div>
          <div className="flex items-center justify-end">
            <Button
              variant={armed === "create" ? "danger-solid" : "primary"}
              disabled={running !== null || !schedule.trim() || !command.trim()}
              onClick={submitCreate}
            >
              {running === "create" ? tr("保存中…") : armed === "create" ? tr("确认写入定时任务") : tr("添加任务")}
            </Button>
          </div>
        </div>
      )}

      {jobs && jobs.length === 0 ? (
        <div className="px-4 py-6 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">{tr("暂无计划任务")}</div>
      ) : jobs ? (
        <div className="divide-y divide-[var(--u5-hairline)]">
          {jobs.map((job) => (
            <div key={job.id} className="flex flex-wrap items-center justify-between gap-2 px-4 py-3 text-[length:var(--u5-fs-base)]">
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="u5-badge bg-[var(--u5-subtle)] font-code text-[var(--u5-ink)]">
                    {job.schedule}
                  </span>
                  {job.comment && <span className="truncate text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">{job.comment}</span>}
                  {job.system && (
                    <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                      <Lock size={10} />{" "}{tr("系统保护")}
                    </span>
                  )}
                  {!job.enabled && (
                    <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{tr("已停用")}</span>
                  )}
                </div>
                <details className="group mt-1 font-code text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                  <summary className="flex cursor-pointer items-start gap-1">
                    <span aria-hidden="true" className="shrink-0 group-open:rotate-90">›</span>
                    <code className="truncate group-open:whitespace-pre-wrap group-open:[overflow-wrap:anywhere]">{job.command}</code>
                  </summary>
                </details>
              </div>
              {writable && !job.system && (
                <div className="flex shrink-0 items-center gap-2">
                  {armed === `toggle:${job.id}` ? (
                    <Button
                      variant="primary"
                      disabled={running !== null}
                      onClick={() => toggleJob(job)}
                    >
                      {job.enabled ? tr("确认停用") : tr("确认启用")}
                    </Button>
                  ) : (
                    <ToggleSwitch
                      checked={job.enabled}
                      disabled={running !== null}
                      onChange={() => toggleJob(job)}
                      ariaLabel={job.enabled ? tr("停用") : tr("启用")}
                    />
                  )}
                  <Button
                    variant={armed === `delete:${job.id}` ? "danger-solid" : "ghost"}
                    disabled={running !== null}
                    onClick={() => deleteJob(job)}
                  >
                    <Trash2 size={12} />
                    {armed === `delete:${job.id}` && <span>{tr("确认删除")}</span>}
                  </Button>
                </div>
              )}
            </div>
          ))}
        </div>
      ) : null}
    </section>
  );
}
