import { tr } from "../../i18n/index.ts";
import { DeviceIcon } from "../DeviceIcon";
import { useDeferPageUpdate, keepPageFor } from "../../engine/pageUpdate.ts";
import { useCallback, useMemo, useRef, useState } from "react";
import type { NetworkSnapshot } from "../../types/network";
import { Button, SummaryStrip } from "../ui/Primitives";
import { CapsuleSeg } from "../v5/UniFiPrimitives";
import {
  changeDnsRewrite, fetchDnsQueries, fetchDnsRewrites, syncDnsRewrites, useObserved,
  type DnsLogGap, type DnsQueryPage, type DnsQueryRow, type DnsRewrite, type DnsRewriteView,
} from "./api";

const RESULT: Record<DnsQueryRow["result"], { label: string; tone?: string }> = {
  pending: { label: tr("等待") },
  cached: { label: tr("缓存"), tone: "good" },
  forwarded: { label: tr("转发"), tone: "info" },
  local: { label: tr("本地"), tone: "good" },
  nxdomain: { label: "NXDOMAIN", tone: "bad" },
  nodata: { label: tr("无记录"), tone: "warn" },
};
const GAP: Record<DnsLogGap["reason"], string> = {
  truncated: tr("日志被外部截断"),
  replaced: tr("日志文件被替换"),
  rewritten: tr("日志被改写"),
  missing: tr("日志文件消失"),
  limit: tr("超过单页上限"),
  overwritten: tr("部分查询已被覆盖"),
};
const KEEP = 200;

const clock = (at: number) => {
  const d = new Date(at);
  return [d.getHours(), d.getMinutes(), d.getSeconds()].map((n) => String(n).padStart(2, "0")).join(":");
};

type StreamRow = { key: string; at: number; query?: DnsQueryRow; gap?: DnsLogGap };

/** Newest first; a gap sits where the log lost lines so the stream never reads as continuous. */
export function mergeDnsStream(prev: StreamRow[], page: DnsQueryPage): StreamRow[] {
  const byKey = new Map(prev.map((r) => [r.key, r]));
  for (const q of page.events) {
    const key = "q" + (q.id ?? q.seq);
    if ((byKey.get(key)?.query?.seq ?? -1) < q.seq) byKey.set(key, { key, at: q.ts, query: q });
  }
  for (const g of page.gaps ?? []) {
    const key = `g${g.at}${g.reason}`;
    // Pagination notices describe this read and stay visible even when
    // the oldest returned event is a late answer outside the display.
    const at = g.reason === "limit" || g.reason === "overwritten"
      ? page.events.reduce((latest, q) => Math.max(latest, q.ts), g.at) : g.at;
    byKey.set(key, { key, at, gap: g });
  }
  const next = [...byKey.values()].sort((a, b) => b.at - a.at || Number(!!b.gap) - Number(!!a.gap) || (b.query?.id ?? b.query?.seq ?? 0) - (a.query?.id ?? a.query?.seq ?? 0));
  // Keep a full page of queries plus its gap notices, even on a 200-row burst.
  const cutoff = next.filter((r) => r.query)[KEEP - 1]?.at;
  let kept = 0, gaps = 0;
  return next.filter((r) => r.query ? kept++ < KEEP : gaps++ < 18 && (cutoff == null || r.at >= cutoff));
}

/** The four headline numbers. While the log cannot be read they are unknown, not zero. */
export function dnsStatItems(page: DnsQueryPage | null) {
  const down = !page || page.log.missing || Boolean(page.log.error);
  const s = down ? undefined : page.stats;
  const pct = (n: number) => (s && s.queries > 0 ? `${Math.round((n / s.queries) * 100)}%` : "—");
  return [
    { label: tr("{0} 分钟查询", page?.stats.windowMin ?? 60), value: s ? s.queries.toLocaleString() : "—" },
    { label: tr("缓存命中"), value: s ? pct(s.cached) : "—", tone: s ? "green" as const : undefined },
    { label: tr("上游转发"), value: s ? pct(s.forwarded) : "—", tone: s ? "blue" as const : undefined },
    { label: "NXDOMAIN", value: s ? s.nxdomain.toLocaleString() : "—", tone: s && s.nxdomain > 0 ? "amber" as const : "default" as const },
  ];
}

function QueryStream({ snap, live }: { snap: NetworkSnapshot; live: boolean }) {
  const after = useRef(0);
  const [rows, setRows] = useState<StreamRow[]>([]);
  const names = useMemo(() => new Map(snap.clients.map((c) => [c.ip, c.alias || c.name])), [snap.clients]);
  const load = useCallback(async (signal: AbortSignal) => {
    const page = await fetchDnsQueries(after.current, signal);
    if (page && !signal.aborted) {
      // A sequence that went backwards means the agent restarted.
      const restarted = page.seq < after.current;
      after.current = page.seq;
      setRows((prev) => mergeDnsStream(restarted ? [] : prev, page));
    }
    return page;
  }, []);
  // The request itself renews the capture lease; nothing is collected once this unmounts.
  const { data, ref } = useObserved(load, 2000, live);
  const logDown = data?.log.missing || Boolean(data?.log.error);

  return (
    <div ref={ref}>
      <SummaryStrip embedded items={dnsStatItems(data)} />
      {(logDown || (data?.dropped ?? 0) > 0) && (
        <p role="status" className="px-4 pt-2 text-[length:var(--u5-fs-sm)] text-[var(--u5-warn)]">
          {logDown ? tr("dnsmasq 查询日志不可读") : tr("查询过快，已略过 {0} 条", data?.dropped)}
        </p>
      )}
      <ul className="observe-dns-list">
        {rows.length === 0 ? (
          <li className="px-4 py-8 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{!live ? tr("实时数据已暂停") : data ? tr("等待新查询") : "—"}</li>
        ) : rows.map((r) => r.gap ? (
          <li key={r.key} className="observe-dns-gap">
            <span className="u5-mono">{clock(r.at)}</span>
            <span>{GAP[r.gap.reason] ?? tr("日志缺口")}{tr("，")}{r.gap.count ? tr("略过 {0} 条", r.gap.count) : tr("此前记录不完整")}</span>
          </li>
        ) : r.query && (
          <li key={r.key} className="observe-dns-row">
            <span className="u5-mono text-[var(--u5-ink-3)]">{clock(r.at)}</span>
            <span className="observe-tag" data-tone={RESULT[r.query.result]?.tone}>{RESULT[r.query.result]?.label ?? r.query.result}</span>
            <span className="min-w-0 truncate font-code text-[var(--u5-ink)]" title={r.query.name}>{r.query.name}</span>
            <span className="font-code text-[var(--u5-ink-3)]">{r.query.type}</span>
            <span className="observe-dns-meta">
              <span className="inline-flex items-center gap-1.5">
                <DeviceIcon ip={r.query.client} name={names.get(r.query.client)} size={18} />
                <span className="truncate">{names.get(r.query.client) ?? r.query.client}</span>
              </span>
              {r.query.answer && <span className="truncate font-code">{r.query.answer}</span>}
              {r.query.egress && <span className="truncate" title={r.query.rule}>{r.query.isProxy ? tr("代理") : tr("直连")} {r.query.egress}</span>}
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}

export function rewriteSyncState(view: DnsRewriteView) {
  const synced = view.pending ? undefined : view.mihomoSynced;
  return {
    label: synced == null ? tr("无法确认") : synced ? tr("已同步") : tr("未同步"),
    canSync: !!view.writable && view.mihomoSync && synced === false,
  };
}

function Rewrites({ live }: { live: boolean }) {
  const [revision, setRevision] = useState(0);
  const { data: view, ref, loaded } = useObserved(fetchDnsRewrites, 0, live, String(revision));
  const [draft, setDraft] = useState<DnsRewrite>({ domain: "", a: "", aaaa: "" });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [arming, setArming] = useState("");
  useDeferPageUpdate(busy || !!arming || !!(draft.domain || draft.a || draft.aaaa));

  const submit = async (action: "set" | "delete" | "sync", entry = draft) => {
    setBusy(true);
    setError("");
    try {
      if (action === "sync") {
        setError(await keepPageFor(syncDnsRewrites()));
      } else {
        const res = await keepPageFor(changeDnsRewrite(action, entry));
        if (res.error || !res.view) setError(res.error || tr("保存失败"));
        else if (action === "set") setDraft({ domain: "", a: "", aaaa: "" });
      }
    } finally {
      setBusy(false);
      setArming("");
      setRevision((v) => v + 1);
    }
  };
  const input = "u5-input font-code";
  const sync = view && rewriteSyncState(view);

  return (
    <div ref={ref}>
      {error && <p role="alert" className="px-4 pt-3 text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)]">{error}</p>}
      {!view || !sync ? (
        <p className="px-4 py-8 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{loaded ? tr("暂时无法读取") : "—"}</p>
      ) : (
        <>
          <div role="status" className="flex flex-wrap items-center gap-x-3 px-4 pt-3 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
            {view.pending ? <span className="text-[var(--u5-warn)]">{tr("本地解析待恢复，当前显示上次确认的记录")}</span> : !view.writable && <span>{tr("只读")}</span>}
            <span className={sync.label === tr("未同步") ? "text-[var(--u5-warn)]" : undefined}>{tr("Mihomo 配置{0}", sync.label)}</span>
            {sync.canSync && <button type="button" disabled={busy} className="h-11 text-[var(--u5-blue)]"
              onClick={() => arming === "sync" ? void submit("sync") : setArming("sync")}>
              {arming === "sync" ? tr("确认同步并重载代理") : tr("同步到代理")}
            </button>}
            {(view.pending || view.mihomoSynced == null) && <button type="button" disabled={busy} className="h-11" onClick={() => setRevision((v) => v + 1)}>{tr("刷新")}</button>}
          </div>
          <ul className="divide-y divide-[var(--u5-hairline)]">
            {view.entries.length === 0 && <li className="px-4 py-6 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("暂无改写")}</li>}
            {view.entries.map((e) => (
              <li key={e.domain} className="flex min-h-[44px] items-center gap-3 px-4 text-[length:var(--u5-fs-sm)]">
                <span className="min-w-0 flex-1 truncate font-code font-medium text-[var(--u5-ink)]">{e.domain}</span>
                <span className="min-w-0 truncate font-code text-[var(--u5-ink-2)]">{[e.a, e.aaaa].filter(Boolean).join(" / ")}</span>
                {view.writable && (
                  <button type="button" disabled={busy || view.pending}
                    onClick={() => (arming === e.domain ? void submit("delete", e) : setArming(e.domain))}
                    className={`h-11 shrink-0 px-2 text-[length:var(--u5-fs-sm)] font-medium ${arming === e.domain ? "text-[var(--u5-bad)]" : "text-[var(--u5-ink-2)]"}`}>
                    {arming === e.domain ? tr("确认删除") : tr("删除")}
                  </button>
                )}
              </li>
            ))}
          </ul>
          {view.writable && view.entries.length < view.max && !view.pending && (
            <form className="observe-rewrite-form ui-hairline-t" onSubmit={(ev) => { ev.preventDefault(); void submit("set", draft); }}>
              <input aria-label={tr("域名")} placeholder={tr("域名")} className={input} value={draft.domain} onChange={(e) => setDraft({ ...draft, domain: e.target.value })} />
              <input aria-label={tr("IPv4 地址")} placeholder="IPv4" inputMode="decimal" className={input} value={draft.a} onChange={(e) => setDraft({ ...draft, a: e.target.value })} />
              <input aria-label={tr("IPv6 地址")} placeholder={view.aaaaFiltered ? tr("IPv6 已被过滤") : "IPv6"} disabled={view.aaaaFiltered} className={input} value={draft.aaaa} onChange={(e) => setDraft({ ...draft, aaaa: e.target.value })} />
              <Button variant="primary" type="submit" disabled={busy || !draft.domain.trim() || !(draft.a?.trim() || draft.aaaa?.trim())}>
                {busy ? tr("保存中…") : tr("添加")}
              </Button>
            </form>
          )}
        </>
      )}
    </div>
  );
}

/** Mounted only while the DNS diagnostics drawer is open, so closing it stops both polling and capture. */
export function DnsObservePanel({
  snap,
  live,
  showStream = true,
  showRewrites = true,
}: {
  snap: NetworkSnapshot;
  live: boolean;
  showStream?: boolean;
  showRewrites?: boolean;
}) {
  const [tab, setTab] = useState<"stream" | "rewrites">(showStream ? "stream" : "rewrites");
  if (!showStream && !showRewrites) return null;
  const activeTab: "stream" | "rewrites" =
    tab === "stream" && showStream ? "stream" : showRewrites ? "rewrites" : "stream";
  const options: Array<{ id: "stream" | "rewrites"; label: string }> = [
    ...(showStream ? [{ id: "stream" as const, label: tr("查询流") }] : []),
    ...(showRewrites ? [{ id: "rewrites" as const, label: tr("改写") }] : []),
  ];
  return (
    <section className="ui-panel overflow-hidden" aria-label={tr("DNS 查询与改写")}>
      <div className="flex items-center justify-between gap-2 px-4 py-2.5 ui-hairline-b">
        <h3 className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{activeTab === "stream" ? tr("dnsmasq 查询流") : tr("本地 DNS 改写")}</h3>
        {options.length > 1 && <CapsuleSeg value={activeTab} onChange={setTab} options={options} />}
      </div>
      {activeTab === "stream" ? <QueryStream snap={snap} live={live} /> : <Rewrites live={live} />}
    </section>
  );
}
