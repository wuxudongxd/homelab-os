import { tr } from "../../i18n/index.ts";
import { useEffect, useState } from "react";
import {
  IconPlus as Plus,
  IconRefresh as RotateCw,
  IconTrash as Trash2,
} from "../../components/v5/KubaiIcons";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { Button, ToggleSwitch } from "../../components/ui/Primitives";
import {
  errorText,
  fmtBytes,
  getJSON,
  postJSON,
  useGuardedAction,
  type SambaSession,
} from "../../components/tools/toolsApi";

export interface SambaShareItem {
  id: string;
  name: string;
  path: string;
  users: string;
  readOnly: boolean;
  guestOk: boolean;
  browseable: boolean;
}

interface SambaShareDraft {
  name: string;
  path: string;
  users: string;
  readOnly: boolean;
  guestOk: boolean;
}

const INITIAL_DRAFT: SambaShareDraft = {
  name: "",
  path: "/mnt/",
  users: "",
  readOnly: false,
  guestOk: false,
};

export function SambaSection({
  sharesEndpoint = "/api/v1/system/samba-shares",
  canWriteShares = true,
}: {
  sharesEndpoint?: string;
  canWriteShares?: boolean;
}) {
  const [data, setData] = useState<{
    sessions: SambaSession[] | null;
    shares: SambaShareItem[] | null;
    partial: boolean;
  }>({ sessions: null, shares: null, partial: false });
  const [openForm, setOpenForm] = useState(false);
  useDeferPageUpdate(openForm);
  const [draft, setDraft] = useState<SambaShareDraft>(INITIAL_DRAFT);
  const [status, setStatus] = useState<{ notice: string; error: string; reload: number }>({
    notice: "",
    error: "",
    reload: 0,
  });
  const { armed, running, press, disarm } = useGuardedAction("samba-shares");

  useEffect(() => {
    const ctrl = new AbortController();
    setStatus((s) => ({ ...s, error: "" }));
    getJSON<{ sessions: SambaSession[]; partial?: boolean }>(
      "/api/v1/tools/storage/samba" + (status.reload ? "?fresh=1" : ""),
      ctrl.signal,
    )
      .then((res) => {
        if (!ctrl.signal.aborted) {
          setData((d) => ({ ...d, sessions: res.sessions, partial: Boolean(res.partial) }));
        }
      })
      .catch((e) => {
        if (!ctrl.signal.aborted) setStatus((s) => ({ ...s, error: errorText(e) }));
      });
    getJSON<{ shares: SambaShareItem[] }>(sharesEndpoint, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) setData((d) => ({ ...d, shares: res.shares ?? [] }));
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) console.warn("Failed to load Samba shares", err);
      });
    return () => ctrl.abort();
  }, [status.reload, sharesEndpoint]);

  const updateDraft = (patch: Partial<SambaShareDraft>) => {
    disarm();
    setDraft((prev) => ({ ...prev, ...patch }));
  };

  const createShare = () => {
    const cleanName = draft.name.trim();
    const cleanPath = draft.path.trim();
    if (!cleanName || !cleanPath) return;
    press(
      "create",
      "samba.write",
      `create:${cleanName}`,
      async (token, signal) => {
        setStatus((s) => ({ ...s, error: "", notice: "" }));
        const res = await postJSON<{ ok: boolean; shares: SambaShareItem[] }>(
          sharesEndpoint,
          {
            action: "create",
            name: cleanName,
            path: cleanPath,
            users: draft.users.trim(),
            readOnly: draft.readOnly,
            guestOk: draft.guestOk,
            browseable: true,
          },
          token,
          signal,
        );
        setData((d) => ({ ...d, shares: res.shares ?? [] }));
        setDraft((prev) => ({ ...prev, name: "", users: "" }));
        setOpenForm(false);
        setStatus((s) => ({ ...s, notice: tr("Samba 共享已保存并重载") }));
      },
      (e) => setStatus((s) => ({ ...s, error: errorText(e) })),
    );
  };

  const deleteShare = (sh: SambaShareItem) => {
    press(
      `del:${sh.id}`,
      "samba.write",
      `delete:${sh.id}`,
      async (token, signal) => {
        setStatus((s) => ({ ...s, error: "", notice: "" }));
        const res = await postJSON<{ ok: boolean; shares: SambaShareItem[] }>(
          sharesEndpoint,
          { action: "delete", id: sh.id },
          token,
          signal,
        );
        setData((d) => ({ ...d, shares: res.shares ?? [] }));
        setStatus((s) => ({ ...s, notice: tr("共享 {0} 已删除", sh.name) }));
      },
      (e) => setStatus((s) => ({ ...s, error: errorText(e) })),
    );
  };

  return (
    <div className="tool-stack">
      <div className="tool-bar">
        <span className="u5-mono text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">
          {data.shares ? tr("{0} 个共享目录", data.shares.length) : "—"} /{" "}
          {data.sessions ? tr("{0} 台已连接", data.sessions.length) : "—"}
        </span>
        <div className="ml-auto flex items-center gap-1.5">
          {canWriteShares && (
            <Button
              variant={openForm ? "secondary" : "secondary"}
              disabled={running !== null}
              onClick={() => {
                disarm();
                setOpenForm((v) => !v);
                setStatus((s) => ({ ...s, error: "" }));
              }}
            >
              <Plus size={12} />
              <span>{openForm ? tr("收起") : tr("新增共享")}</span>
            </Button>
          )}
          <Button
            variant="ghost"
            className="tool-touch"
            onClick={() => setStatus((s) => ({ ...s, reload: s.reload + 1 }))}
            aria-label={tr("刷新共享会话")}
          >
            <RotateCw size={13} />
          </Button>
        </div>
      </div>

      {canWriteShares && openForm && (
        <div className="space-y-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/40 p-3">
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <div>
              <label htmlFor="smb-name" className="mb-1 block text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                {tr("共享名称")}
              </label>
              <input
                id="smb-name"
                value={draft.name}
                onChange={(e) => updateDraft({ name: e.target.value })}
                placeholder={tr("例如 media")}
                className="u5-input"
              />
            </div>
            <div>
              <label htmlFor="smb-path" className="mb-1 block text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                {tr("数据目录路径")}
              </label>
              <input
                id="smb-path"
                value={draft.path}
                onChange={(e) => updateDraft({ path: e.target.value })}
                placeholder="/mnt/data/media"
                className="u5-input font-code"
              />
            </div>
            <div className="sm:col-span-2">
              <label htmlFor="smb-users" className="mb-1 block text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                {tr("允许用户（逗号或空格分隔）")}
              </label>
              <input
                id="smb-users"
                value={draft.users}
                onChange={(e) => updateDraft({ users: e.target.value })}
                placeholder="xiaomi"
                className="u5-input font-code"
              />
            </div>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2 text-[length:var(--u5-fs-sm)]">
            <div className="flex items-center gap-4">
              <label className="inline-flex items-center gap-1.5 text-[var(--u5-ink-2)]">
                <ToggleSwitch
                  checked={draft.readOnly}
                  onChange={() => updateDraft({ readOnly: !draft.readOnly })}
                  ariaLabel={tr("只读共享")}
                />
                <span>{tr("只读")}</span>
              </label>
              <label className="inline-flex items-center gap-1.5 text-[var(--u5-ink-2)]">
                <ToggleSwitch
                  checked={draft.guestOk}
                  onChange={() => updateDraft({ guestOk: !draft.guestOk })}
                  ariaLabel={tr("允许访客")}
                />
                <span>{tr("允许访客")}</span>
              </label>
            </div>
            <Button
              variant={armed === "create" ? "danger-solid" : "primary"}
              disabled={running !== null || !draft.name.trim() || !draft.path.trim()}
              onClick={createShare}
            >
              {running === "create" ? tr("保存中…") : armed === "create" ? tr("确认保存共享") : tr("保存共享")}
            </Button>
          </div>
        </div>
      )}

      {status.notice && (
        <div className="tool-note" role="status">
          {status.notice}
        </div>
      )}
      {status.error && (
        <div className="tool-note" data-tone="err" role="alert">
          {status.error}
        </div>
      )}
      {data.partial && (
        <div className="tool-note" data-tone="warn" role="status">
          {tr("共享会话超出读取上限，只显示部分结果")}
        </div>
      )}

      {data.shares && data.shares.length > 0 && (
        <div className="tool-list">
          {data.shares.map((sh) => (
            <div key={sh.id} className="tool-row">
              <div className="main">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="truncate text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">{sh.name || sh.id}</span>
                  <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                    {sh.readOnly ? tr("只读") : tr("读写")}
                  </span>
                  {sh.guestOk && (
                    <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                      {tr("访客")}
                    </span>
                  )}
                </div>
                <div className="meta tool-mono [overflow-wrap:anywhere]" title={sh.path}>
                  {sh.path}
                  {sh.users ? ` (${sh.users})` : ""}
                </div>
              </div>
              {canWriteShares && (
                <Button
                  variant={armed === `del:${sh.id}` ? "danger-solid" : "ghost"}
                  disabled={running !== null}
                  onClick={() => deleteShare(sh)}
                >
                  <Trash2 size={12} />
                  {armed === `del:${sh.id}` && <span>{tr("确认删除")}</span>}
                </Button>
              )}
            </div>
          ))}
        </div>
      )}

      {data.sessions && data.sessions.length > 0 && (
        <div className="tool-list">
          {data.sessions.map((s) => (
            <div key={s.ip} className="tool-row">
              <div className="main">
                <div className="truncate text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">{s.name || s.ip}</div>
                <div className="meta tool-mono">
                  {tr("{0} / {1} 条连接", s.ip, s.conns)}
                </div>
              </div>
              <div className="shrink-0 text-right u5-mono text-[length:var(--u5-fs-sm)]">
                <div className="text-[var(--rate-up)]">↑ {fmtBytes(s.inBytes)}</div>
                <div className="text-[var(--u5-blue)]">↓ {fmtBytes(s.outBytes)}</div>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
