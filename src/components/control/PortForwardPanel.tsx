import { tr } from "../../i18n/index.ts";
import { DeviceIcon } from "../DeviceIcon";
import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react";
import {
  IconPlus as Plus,
  IconRefresh as RefreshCw,
  IconTrash as Trash2,
} from "../v5/KubaiIcons";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import type { ClientDevice } from "../../types/network";
import { networkChange } from "../../engine/networkChange";
import { confirmHeaders, requestToolsConfirm } from "../../lib/confirm.ts";
import { httpRaw, isRecord } from "../../lib/http.ts";
import { errorText, getJSON } from "../tools/toolsApi";
import { Button, IconButton, ToggleSwitch } from "../ui/Primitives";
import { CapsuleSeg, UniFiSelect } from "../v5/UniFiPrimitives";

export interface PortForwardRule {
  id: string;
  name: string;
  enabled: boolean;
  proto: string;
  src: string;
  srcDport: string;
  dest: string;
  destIp: string;
  destPort: string;
  reflection: boolean;
  managed: boolean;
}

const PROTOS = [
  { id: "tcp", label: "TCP" },
  { id: "udp", label: "UDP" },
  { id: "tcp udp", label: "TCP+UDP" },
] as const;

type ProtoChoice = (typeof PROTOS)[number]["id"];
interface PortForwardDraft { name: string; proto: ProtoChoice; srcDport: string; destIp: string; destPort: string; }
const EMPTY_DRAFT: PortForwardDraft = { name: "", proto: "tcp", srcDport: "", destIp: "", destPort: "" };

function isPrivateLanHostIp(ip: string): boolean {
  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(ip);
  if (!m) return false;
  const [a, b, c, d] = m.slice(1).map(Number);
  if (a > 255 || b > 255 || c > 255 || d < 2 || d > 254) return false;
  return a === 10 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168);
}

/** Firewall WAN-to-LAN port forwarding rules (UCI firewall.@redirect or companion router read-only view). */
export function PortForwardPanel({ clients, writable = true }: { clients: ClientDevice[]; writable?: boolean }) {
  const [rules, setRules] = useState<PortForwardRule[] | null>(null);
  const [status, setStatus] = useState<{ loading: boolean; busy: boolean; msg: { tone: "ok" | "err"; text: string } | null }>({
    loading: false,
    busy: false,
    msg: null,
  });
  const [ui, setUi] = useState<{ openForm: boolean; armedDelete: string | null }>({ openForm: false, armedDelete: null });
  const [draft, setDraft] = useState<PortForwardDraft>(EMPTY_DRAFT);
  useDeferPageUpdate(status.busy || ui.openForm || !!ui.armedDelete);

  const lanClients = useMemo(
    () =>
      clients
        .filter((c) => isPrivateLanHostIp(c.ip))
        .sort((a, b) => Number(b.online) - Number(a.online) || (a.alias || a.name).localeCompare(b.alias || b.name)),
    [clients],
  );

  const load = useCallback(async (signal?: AbortSignal) => {
    setStatus((prev) => ({ ...prev, loading: true }));
    try {
      const res = await getJSON<{ rules: PortForwardRule[] }>("/api/v1/system/port-forwards", signal);
      if (!signal?.aborted) setRules(res.rules ?? []);
    } catch (e) {
      if (!signal?.aborted) setStatus((prev) => ({ ...prev, msg: { tone: "err", text: errorText(e) } }));
    } finally {
      if (!signal?.aborted) setStatus((prev) => ({ ...prev, loading: false }));
    }
  }, []);

  useEffect(() => {
    const ctrl = new AbortController();
    void load(ctrl.signal);
    return () => ctrl.abort();
  }, [load]);

  useEffect(() => {
    if (!ui.armedDelete) return;
    const t = window.setTimeout(() => setUi((prev) => ({ ...prev, armedDelete: null })), 5000);
    return () => window.clearTimeout(t);
  }, [ui.armedDelete]);

  const mutate = async (payload: Record<string, unknown>, okText: string) => {
    if (status.busy) return false;
    setStatus((prev) => ({ ...prev, busy: true, msg: null }));
    try {
      let headers: Record<string, string> = { "Content-Type": "application/json" };
      const probe = await httpRaw("/api/v1/system/port-forwards", {
        method: "POST",
        body: payload,
      });
      let res = probe;
      if (probe.status === 428) {
        let challenge: Record<string, unknown> = {};
        try {
          const parsed: unknown = await probe.json();
          if (isRecord(parsed)) challenge = parsed;
        } catch (err) {
          console.warn("[PortForwardPanel] confirm challenge parse failed:", err);
        }
        const op = typeof challenge.confirmOp === "string" ? challenge.confirmOp : "port-forward";
        const target = typeof challenge.confirmTarget === "string" ? challenge.confirmTarget : "";
        if (!target) {
          throw new Error(typeof challenge.error === "string" && challenge.error ? challenge.error : tr("缺少确认目标"));
        }
        const token = await requestToolsConfirm(op, target);
        headers = confirmHeaders(token, headers);
        res = await networkChange("/api/v1/system/port-forwards", {
          method: "POST",
          headers,
          body: JSON.stringify(payload),
        });
      }
      if (!res.ok) {
        let msg = tr("防火墙变更失败");
        const rawText = (await res.text()).trim();
        if (rawText) {
          try {
            const parsed: unknown = JSON.parse(rawText);
            msg = isRecord(parsed) && typeof parsed.error === "string" && parsed.error ? parsed.error : rawText;
          } catch (err) {
            void err;
            msg = rawText;
          }
        }
        throw new Error(msg);
      }
      let out: { ok?: boolean; rolledBack?: boolean } = {};
      try {
        out = (await res.json()) as { ok?: boolean; rolledBack?: boolean };
      } catch (err) {
        console.warn("[PortForwardPanel] response json parse failed:", err);
      }
      if (out.rolledBack) setStatus((prev) => ({ ...prev, msg: { tone: "ok", text: tr("防火墙配置已还原") } }));
      else if (out.ok) {
        setStatus((prev) => ({ ...prev, msg: { tone: "ok", text: okText } }));
        return true;
      } else setStatus((prev) => ({ ...prev, msg: { tone: "err", text: tr("防火墙变更未生效") } }));
    } catch (e) {
      setStatus((prev) => ({ ...prev, msg: { tone: "err", text: e instanceof Error ? e.message : tr("防火墙变更失败") } }));
    } finally {
      setStatus((prev) => ({ ...prev, busy: false }));
      await load();
    }
    return false;
  };

  const handleCreate = async (e: FormEvent) => {
    e.preventDefault();
    const ok = await mutate(
      {
        action: "create",
        name: draft.name.trim(),
        proto: draft.proto,
        srcDport: draft.srcDport.trim(),
        destIp: draft.destIp.trim(),
        destPort: draft.destPort.trim() || draft.srcDport.trim(),
        enabled: true,
        reflection: true,
      },
      tr("端口转发已保存并生效"),
    );
    if (ok) {
      setDraft((prev) => ({ ...prev, name: "", srcDport: "", destPort: "" }));
      setUi((prev) => ({ ...prev, openForm: false }));
    }
  };

  const handleDelete = async (id: string) => {
    if (ui.armedDelete !== id) {
      setUi((prev) => ({ ...prev, armedDelete: id }));
      return;
    }
    setUi((prev) => ({ ...prev, armedDelete: null }));
    await mutate({ action: "delete", id }, tr("端口转发规则已删除"));
  };

  const setField = <K extends keyof PortForwardDraft>(key: K, val: PortForwardDraft[K]) =>
    setDraft((prev) => ({ ...prev, [key]: val }));

  return (
    <section className="ui-panel overflow-hidden">
      <div className="ui-hairline-b flex flex-wrap items-center justify-between gap-2 px-4 py-3">
        <div className="flex items-center gap-2">
          <h3 className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("端口转发")}</h3>
          {rules && <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("{0} 条", rules.length)}</span>}
          {!writable && <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{tr("只读")}</span>}
        </div>
        <div className="flex items-center gap-1.5">
          {writable && (
            <Button
              variant={ui.openForm ? "secondary" : "secondary"}
              disabled={status.busy}
              onClick={() => {
                setUi((prev) => ({ ...prev, openForm: !prev.openForm }));
                setStatus((prev) => ({ ...prev, msg: null }));
              }}
            >
              <Plus size={12} />
              <span>{ui.openForm ? tr("收起") : tr("新增")}</span>
            </Button>
          )}
          <IconButton aria-label={tr("刷新端口转发")} disabled={status.loading || status.busy} onClick={() => void load()}>
            <RefreshCw size={13} className={status.loading ? "animate-spin" : ""} />
          </IconButton>
        </div>
      </div>

      {status.msg && (
        <div role="status" className={`ui-hairline-b px-4 py-2 text-[length:var(--u5-fs-sm)] ${status.msg.tone === "err" ? "text-[var(--u5-bad)]" : "text-[var(--u5-blue)]"}`}>
          {status.msg.text}
        </div>
      )}

      {writable && ui.openForm && (
        <form onSubmit={(e) => void handleCreate(e)} className="ui-hairline-b space-y-2.5 bg-[var(--u5-subtle)]/40 p-4">
          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
            <div>
              <label htmlFor="pf-name" className="mb-1 block text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("规则名称")}</label>
              <input id="pf-name" required maxLength={48} placeholder={tr("例如 WireGuard / NAS")} value={draft.name} onChange={(e) => setField("name", e.target.value)} className="u5-input" />
            </div>
            <div>
              <span className="mb-1 block text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("协议")}</span>
              <CapsuleSeg value={draft.proto} onChange={(p) => setField("proto", p)} options={PROTOS} className="w-full [&_button]:flex-1" />
            </div>
            <div>
              <label htmlFor="pf-ext" className="mb-1 block text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("外部端口")}</label>
              <input id="pf-ext" required placeholder={tr("8443 或 10000-10010")} value={draft.srcDport} onChange={(e) => setField("srcDport", e.target.value)} className="u5-input u5-mono" />
            </div>
            <div>
              <label htmlFor="pf-int" className="mb-1 block text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("内网端口（留空同外部）")}</label>
              <input id="pf-int" placeholder={tr("同外部端口")} value={draft.destPort} onChange={(e) => setField("destPort", e.target.value)} className="u5-input u5-mono" />
            </div>
            <div className="sm:col-span-2">
              <label htmlFor="pf-ip" className="mb-1 block text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("目标设备 IP")}</label>
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <input id="pf-ip" required placeholder="192.0.2.10" value={draft.destIp} onChange={(e) => setField("destIp", e.target.value)} className="u5-input u5-mono" />
                {lanClients.length > 0 && (
                  <UniFiSelect
                    ariaLabel={tr("选择局域网设备")}
                    className="w-full"
                    value={lanClients.some((c) => c.ip === draft.destIp) ? draft.destIp : ""}
                    onChange={(next) => { if (next) setField("destIp", next); }}
                    options={[
                      { value: "", label: tr("从在线/历史设备快选") },
                      ...lanClients.map((c) => ({ value: c.ip, label: `${c.alias || c.name} (${c.ip})`, icon: <DeviceIcon kind={c.kind} size={20} dim={!c.online} /> })),
                    ]}
                  />
                )}
              </div>
            </div>
          </div>
          <div className="flex items-center justify-end gap-2 pt-1">
            <Button type="submit" variant="primary" disabled={status.busy || !draft.name.trim() || !draft.srcDport.trim() || !draft.destIp.trim()}>
              {tr("保存并应用")}
            </Button>
          </div>
        </form>
      )}

      {rules && rules.length === 0 ? (
        <div className="px-4 py-6 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">{tr("暂无端口转发规则")}</div>
      ) : rules ? (
        <div className="divide-y divide-[var(--u5-hairline)]">
          {rules.map((r) => (
            <div key={r.id} className="flex flex-wrap items-center justify-between gap-2 px-4 py-3 text-[length:var(--u5-fs-base)]">
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <span className="truncate font-medium text-[var(--u5-ink)]">{r.name || r.id}</span>
                  <span className="u5-badge bg-[var(--u5-subtle)] font-code uppercase text-[var(--u5-ink-2)]">{r.proto}</span>
                </div>
                <div className="mt-0.5 truncate u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                  WAN :{r.srcDport} → {r.destIp}:{r.destPort}
                </div>
              </div>
              <div className="flex shrink-0 items-center gap-2">
                {writable ? (
                  <>
                    <ToggleSwitch
                      checked={r.enabled}
                      ariaLabel={tr("切换 {0}", r.name || r.id)}
                      onChange={() => {
                        if (!status.busy) void mutate({ action: "toggle", id: r.id, enabled: !r.enabled }, !r.enabled ? tr("规则已启用") : tr("规则已停用"));
                      }}
                    />
                    <Button variant={ui.armedDelete === r.id ? "danger-solid" : "ghost"} disabled={status.busy} onClick={() => void handleDelete(r.id)}>
                      <Trash2 size={12} />
                      {ui.armedDelete === r.id && <span>{tr("确认删除")}</span>}
                    </Button>
                  </>
                ) : (
                  <span
                    className={`u5-badge ${
                      r.enabled
                        ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                        : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                    }`}
                  >
                    {r.enabled ? tr("已启用") : tr("已停用")}
                  </span>
                )}
              </div>
            </div>
          ))}
        </div>
      ) : null}
    </section>
  );
}
