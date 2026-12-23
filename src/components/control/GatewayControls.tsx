import { tr } from "../../i18n/index.ts";
import { DeviceIcon } from "../DeviceIcon";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { useCallback, useEffect, useRef, useState } from "react";
import {
  IconRefresh as RefreshCw,
} from "../v5/KubaiIcons";
import { networkChange } from "../../engine/networkChange";
import { Button, IconButton, SummaryStrip } from "../ui/Primitives";
import { CapsuleSeg } from "../v5/UniFiPrimitives";
import { useConfirmedAction, useControlStatus } from "./controlHooks";
import {
  SQM_MODES, fetchSqm, fetchUpnp, fmtCount, fmtSize, sqmBody,
  type SqmModeKey, type SqmQueue, type SqmState, type UpnpLease, type UpnpState,
} from "./controlModel";

const inputCls = "u5-input u5-mono";

function queueItems(q: SqmQueue) {
  return [
    { label: tr("丢包"), value: fmtCount(q.drops), tone: q.drops > 0 ? "amber" as const : undefined },
    { label: tr("ECN 标记"), value: fmtCount(q.ecnMarks) },
    { label: tr("积压"), value: fmtSize(q.backlogBytes), detail: tr("{0} 包", q.backlogPkts) },
    { label: tr("已发送"), value: fmtSize(q.sentBytes) },
  ];
}

/** A saved rate as the form shows it: the exact kbit/s in Mbps, and nothing for "not set". */
export function sqmRateText(kbps: number | undefined | null): string {
  return kbps != null && Number.isFinite(kbps) && kbps > 0 ? String(kbps / 1000) : "";
}

/**
 * Whether the shaper the saved mode asks for is really installed. A saved
 * configuration is not that yet: only a CAKE queue read back from the kernel is.
 */
export function sqmEffective(state: SqmState, saved: NonNullable<ReturnType<typeof sqmBody>>): boolean {
  if (saved.mode === "off" || state.mode !== saved.mode || state.upKbps !== saved.upKbps || state.downKbps !== saved.downKbps) return false;
  const has = (direction: SqmQueue["direction"], kbps: number) =>
    state.queues.some(q => q.direction === direction && q.kind === "cake" && q.bandwidthKbps === kbps);
  return has("up", saved.upKbps) && (saved.mode === "both" ? has("down", saved.downKbps) : !state.queues.some(q => q.direction === "down"));
}

type SqmLoad = "loading" | "ready" | "failed";

/** SQM in three states. Changes go through the existing confirm-or-roll-back flow. */
export function SqmControl({ preview = "off" }: { preview?: SqmModeKey }) {
  const [state, setState] = useState<SqmState | null>(null);
  const [phase, setPhase] = useState<SqmLoad>("loading");
  // Telemetry only previews the mode. Rates and "apply" wait for the router's
  // own configuration: a download of 0 there means upload only, not "unset".
  const [mode, setMode] = useState<SqmModeKey>(preview);
  const [down, setDown] = useState("");
  const [up, setUp] = useState("");
  const seq = useRef(0);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ tone: "ok" | "err"; text: string } | null>(null);

  const load = useCallback(async (adopt: boolean): Promise<SqmState | null> => {
    const request = ++seq.current;
    setPhase("loading");
    try {
      const next = await fetchSqm();
      if (seq.current !== request) return null;
      if (!SQM_MODES.some(m => m.id === next.mode) || !Number.isInteger(next.upKbps) || !Number.isInteger(next.downKbps) || !Array.isArray(next.queues)) {
        throw new Error(tr("SQM 配置不完整"));
      }
      setState(next);
      setPhase("ready");
      if (adopt) {
        setMode(next.mode);
        setUp(sqmRateText(next.upKbps));
        setDown(sqmRateText(next.downKbps));
      }
      return next;
    } catch (e) {
      if (seq.current !== request) return null;
      setMsg({ tone: "err", text: e instanceof Error ? e.message : tr("SQM 配置读取失败") });
      setState(null);
      setPhase("failed");
      return null;
    }
  }, []);
  useEffect(() => {
    void load(true);
    const seqRef = seq;
    return () => {
      seqRef.current += 1;
    };
  }, [load]);

  const body = sqmBody(mode, up, down);
  const dirty = state !== null && (state.mode !== mode ||
    (mode !== "off" && (body === null || body.upKbps !== state.upKbps || (mode === "both" && body.downKbps !== state.downKbps))));

  useDeferPageUpdate(dirty || busy);

  const save = async () => {
    if (busy || phase !== "ready" || !state || !dirty) return;
    if (!body) { setMsg({ tone: "err", text: tr("带宽需在 1 到 10000 Mbps 之间") }); return; }
    setBusy(true);
    setMsg(null);
    let saved = false;
    try {
      const res = await networkChange("/api/v1/system/sqm-mode", {
        method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
      });
      if (!res.ok) throw new Error((await res.text()).trim() || tr("SQM 未能应用"));
      const out = await res.json() as { ok?: boolean; rolledBack?: boolean };
      if (out.rolledBack) setMsg({ tone: "ok", text: tr("SQM 已还原") });
      else if (out.ok) saved = true;
      else setMsg({ tone: "err", text: tr("SQM 未能应用") });
    } catch (e) {
      setMsg({ tone: "err", text: e instanceof Error ? e.message : tr("SQM 未能应用") });
    } finally {
      const next = await load(true);
      // Saved is what the router confirmed. In effect is what the kernel shows.
      if (saved) setMsg({
        tone: next ? "ok" : "err",
        text: !next ? tr("配置已保存，未能复核") : sqmEffective(next, body) ? tr("配置已保存，CAKE 队列已生效") : tr("配置已保存"),
      });
      setBusy(false);
    }
  };

  return (
    <section className="ui-panel p-4">
      <div className="flex flex-wrap items-center justify-between gap-2 whitespace-nowrap">
        <h3 className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]" title={state?.iface}>SQM CAKE</h3>
        <CapsuleSeg value={mode} onChange={v => { if (!busy && phase === "ready") { setMode(v); setMsg(null); } }} options={SQM_MODES} />
      </div>
      {mode !== "off" && (
        <div className="mt-3 grid grid-cols-2 gap-2.5">
          <div>
            <label htmlFor="sqm-up" className="mb-1 block text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("上行 (Mbps)")}</label>
            <input id="sqm-up" type="number" inputMode="decimal" disabled={busy || phase !== "ready"} step="any" min={1} max={10000} value={up} onChange={e => setUp(e.target.value)} className={inputCls} />
          </div>
          {mode === "both" && (
            <div>
              <label htmlFor="sqm-down" className="mb-1 block text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("下行 (Mbps)")}</label>
              <input id="sqm-down" type="number" inputMode="decimal" disabled={busy || phase !== "ready"} step="any" min={1} max={10000} value={down} onChange={e => setDown(e.target.value)} className={inputCls} />
            </div>
          )}
        </div>
      )}
      {(dirty || msg || phase === "failed") && (
      <div className="mt-3 flex items-center justify-between gap-2">
        <span role="status" className={"min-w-0 text-[length:var(--u5-fs-sm)] [overflow-wrap:anywhere] " + (msg?.tone === "err" || (!msg && phase === "failed") ? "text-[var(--u5-bad)]" : "text-[var(--u5-ink-3)]")}>
          {msg?.text ?? (phase === "failed" ? tr("SQM 配置读取失败") : "")}
        </span>
        {phase === "failed" ? (
          <Button className="control-action shrink-0" variant="ghost" disabled={busy} onClick={() => { setMsg(null); void load(true); }}>{tr("重新读取")}</Button>
        ) : dirty && (
          <Button className="control-action shrink-0" variant="primary" disabled={busy || phase !== "ready" || !dirty || !body} onClick={() => void save()}>{tr("应用")}</Button>
        )}
      </div>
      )}
      {state && state.mode !== "off" && (
        <div className="mt-3 space-y-2">
          <div className="flex items-center justify-between">
            <span className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-2)]">{tr("队列实测")}</span>
            <IconButton variant="ghost" aria-label={tr("刷新队列实测")} disabled={busy || phase === "loading"} onClick={() => { setMsg(null); void load(false); }}><RefreshCw size={13} /></IconButton>
          </div>
          {state.queues.length === 0 && <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("未读到 CAKE 队列")}</p>}
          {state.queues.map(q => (
            <div key={q.dev} className="control-queue">
              <div className="control-queue-head">
                <span>{q.direction === "up" ? tr("上行") : tr("下行")}</span>
                <span className="u5-mono">{q.bandwidthKbps ? sqmRateText(q.bandwidthKbps) + " Mbps" : "—"}</span>
              </div>
              <SummaryStrip embedded noBottomBorder items={queueItems(q)} />
            </div>
          ))}
        </div>
      )}
    </section>
  );
}

function leaseExpiry(l: UpnpLease): string {
  if (!l.expires) return tr("不过期");
  const left = l.expires - Math.floor(Date.now() / 1000);
  return left <= 0 ? tr("已到期") : left >= 3600 ? tr("{0} 小时", Math.floor(left / 3600)) : tr("{0} 分钟", Math.ceil(left / 60));
}

/** UPnP port mappings read from miniupnpd or companion router, revocable only when enabled. */
export function UpnpAudit({ canRevoke = true }: { canRevoke?: boolean } = {}) {
  const status = useControlStatus();
  const [state, setState] = useState<UpnpState | null>(null);
  const [failed, setFailed] = useState(false);
  const load = useCallback(async () => {
    try { setState(await fetchUpnp()); setFailed(false); } catch (err) { console.warn("[GatewayControls]", err); setFailed(true); }
  }, []);
  useEffect(() => { void load(); }, [load]);
  const action = useConfirmedAction(() => { void load(); window.dispatchEvent(new Event("hl-gateway-changed")); });
  const key = (l: UpnpLease) => l.proto + l.extPort;
  const armedKey = action.armed ? String(action.armed.intent.proto) + action.armed.intent.extPort : null;

  return (
    <section className="ui-panel overflow-hidden">
      <div className="flex items-center justify-between gap-2 px-4 py-3.5 ui-hairline-b">
        <h2 className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("UPnP 映射")}</h2>
        <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{failed ? tr("读取失败") : !state ? tr("读取中") : state.enabled ? tr("{0} 条", state.leases.length) : tr("未启用")}</span>
      </div>
      {action.error && <p role="alert" className="control-error mx-4 mt-3">{action.error}</p>}
      {state && state.leases.length > 0 && (
        <div className="divide-y divide-[var(--u5-hairline)]">
          {state.leases.map(l => (
            <div key={key(l)} className="control-row px-4">
              <DeviceIcon ip={l.intAddr} name={l.name} size={28} />
              <div className="control-row-name">
                <span className="truncate">{l.name || l.intAddr}{l.desc ? " / " + l.desc : ""}</span>
                <span className="control-row-state u5-mono">{l.proto} {l.extPort} → {l.intAddr}:{l.intPort} / {leaseExpiry(l)}</span>
              </div>
              {canRevoke && (
                armedKey === key(l) ? (
                  <div className="control-actions">
                    <Button className="control-action" variant="ghost" onClick={action.cancel}>{tr("取消")}</Button>
                    <Button className="control-action" variant="danger-solid" disabled={action.busy} onClick={() => void action.confirm()}>{tr("确认撤销")}</Button>
                  </div>
                ) : (
                  <Button className="control-action" variant="danger" disabled={action.busy || !status?.armed}
                    onClick={() => void action.request({ action: "upnp-revoke", proto: l.proto, extPort: l.extPort }, tr("撤销 {0} {1}", l.proto, l.extPort))}>
                    {tr("撤销")}
                  </Button>
                )
              )}
            </div>
          ))}
        </div>
      )}
    </section>
  );
}
