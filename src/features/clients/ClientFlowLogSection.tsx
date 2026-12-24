import { tr } from "../../i18n/index.ts";
import {
  IconActivity as Activity,
  IconExternalLink as ExternalLink,
  IconPause as Pause,
  IconPlay as Play,
  IconSearch as Search,
  IconTrash as Trash2,
  IconX as X,
} from "../../components/v5/KubaiIcons";
import { DomainBrandIcon } from "../../components/v5/DomainBrandIcon";
import { fmtCompactRate } from "../../components/v5/UniFiPrimitives";
import type { ClientDevice, LiveFlow } from "../../types/network";
import type { DnsQueryRow } from "../../components/observe/api";
import { dnsResultMeta, fmtDnsTime } from "./useClientLogs";

interface ClientFlowLogSectionProps {
  client: ClientDevice;
  deviceLiveFlows: LiveFlow[];
  dnsRowsCount: number;
  filteredDnsRows: DnsQueryRow[];
  dnsPaused: boolean;
  dnsReady: boolean;
  dnsFilter: string;
  onToggleDnsPaused: () => void;
  onClearDnsRows: () => void;
  onDnsFilterChange: (next: string) => void;
  onOpenFlows?: (query: string) => void;
  showDnsStream?: boolean;
}

export function ClientFlowLogSection({
  client,
  deviceLiveFlows,
  dnsRowsCount,
  filteredDnsRows,
  dnsPaused,
  dnsReady,
  dnsFilter,
  onToggleDnsPaused,
  onClearDnsRows,
  onDnsFilterChange,
  onOpenFlows,
  showDnsStream = true,
}: ClientFlowLogSectionProps) {
  return (
    <div className="grid grid-cols-1 gap-3 lg:grid-cols-12 lg:gap-4">
      <section className={`u5-m-card md:border md:border-[var(--u5-hairline)] md:shadow-none ${showDnsStream ? "lg:col-span-5" : "lg:col-span-12"}`}>
        <div className="flex items-center justify-between gap-2 border-b border-[var(--u5-hairline)] px-4 py-3">
          <div className="flex items-center gap-2 text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
            <Activity size={14} variant="line-duo" className="text-[var(--u5-blue)]" />
            <span>{tr("活跃连接流")}</span>
            <span className="u5-mono text-[length:var(--u5-fs-sm)] font-normal text-[var(--u5-ink-3)]">
              {deviceLiveFlows.length}
            </span>
          </div>
          {onOpenFlows && (
            <button
              type="button"
              onClick={() => onOpenFlows(client.ip || client.alias || client.name)}
              className="inline-flex items-center gap-1 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] hover:underline"
            >
              <span>{tr("全部流表")}</span>
              <ExternalLink size={12} />
            </button>
          )}
        </div>

        {deviceLiveFlows.length === 0 ? (
          <div className="px-4 py-10 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("当前暂无活跃长连接")}</div>
        ) : (
          <div className="divide-y divide-[var(--u5-hairline)]">
            {deviceLiveFlows.slice(0, 60).map((f) => (
              <div key={f.id} className="flex items-center justify-between gap-2.5 px-4 py-2.5 text-[length:var(--u5-fs-sm)]">
                <div className="flex min-w-0 flex-1 items-center gap-2.5">
                  <span className="flex h-4 w-4 shrink-0 items-center justify-center">
                    <DomainBrandIcon host={f.destination} isProxy={f.action === "proxy"} size={15} />
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="u5-mono truncate font-medium text-[var(--u5-ink)]" title={f.destination}>
                      {f.destination}:{f.port}
                    </div>
                    <div className="mt-0.5 flex flex-nowrap items-center gap-2 overflow-hidden text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      <span className="shrink-0">{f.protocol}</span>
                      <span
                        className={`shrink-0 whitespace-nowrap ${
                          f.action === "proxy" ? "text-[var(--u5-blue)]" : "text-[var(--u5-ok)]"
                        }`}
                      >
                        {f.egress || (f.action === "proxy" ? tr("代理") : tr("直连"))}
                      </span>
                      {f.ruleMatched && <span className="min-w-0 truncate">{f.ruleMatched}</span>}
                    </div>
                  </div>
                </div>
                <div className="u5-mono shrink-0 whitespace-nowrap text-right">
                  <div className="font-semibold text-[var(--u5-ink)]">{fmtCompactRate(f.rateMbps)}</div>
                  <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{f.totalMb.toFixed(1)} MB</div>
                </div>
              </div>
            ))}
          </div>
        )}
      </section>

      {showDnsStream && (
      <section className="u5-m-card md:border md:border-[var(--u5-hairline)] md:shadow-none lg:col-span-7">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--u5-hairline)] px-4 py-3">
          <div className="flex items-center gap-2 text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
            <span
              className={`h-2 w-2 rounded-full ${
                dnsPaused ? "bg-[var(--u5-ink-3)]" : "animate-pulse bg-[var(--u5-ok)]"
              }`}
            />
            <span>{tr("实时 DNS")}</span>
            <span className="u5-mono text-[length:var(--u5-fs-sm)] font-normal text-[var(--u5-ink-3)]">
              {filteredDnsRows.length}
            </span>
          </div>

          <div className="flex items-center gap-1.5">
            <button type="button" onClick={onToggleDnsPaused} className="u5-btn u5-btn-secondary">
              {dnsPaused ? <Play size={11.5} variant="fill" /> : <Pause size={11.5} variant="outline" />}
              <span>{dnsPaused ? tr("继续") : tr("暂停##动作")}</span>
            </button>
            {dnsRowsCount > 0 && (
              <button
                type="button"
                onClick={onClearDnsRows}
                title={tr("清空列表")}
                aria-label={tr("清空 DNS 列表")}
                className="u5-btn u5-btn-secondary u5-btn-icon"
              >
                <Trash2 size={12.5} />
              </button>
            )}
          </div>
        </div>

        <div className="border-b border-[var(--u5-hairline)] px-4 py-2">
          <div className="flex items-center gap-2 text-[length:var(--u5-fs-sm)]">
            <Search size={14} className="shrink-0 text-[var(--u5-ink-3)]" />
            <input
              type="text"
              value={dnsFilter}
              onChange={(e) => onDnsFilterChange(e.target.value)}
              placeholder={tr("筛选 DNS 域名…")}
              aria-label={tr("筛选 DNS 域名")}
              className="w-full min-w-0 bg-transparent text-[var(--u5-ink)] outline-none placeholder:text-[var(--u5-ink-3)]"
            />
            {dnsFilter && (
              <button
                type="button"
                onClick={() => onDnsFilterChange("")}
                aria-label={tr("清空 DNS 筛选")}
                className="shrink-0 text-[var(--u5-ink-3)]"
              >
                <X size={13} />
              </button>
            )}
          </div>
        </div>

        {filteredDnsRows.length === 0 ? (
          <div className="px-4 py-10 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
            {dnsReady ? (dnsFilter.trim() ? tr("无匹配记录") : tr("等待 {0} DNS 请求…", client.ip)) : tr("连接中…")}
          </div>
        ) : (
          <div className="divide-y divide-[var(--u5-hairline)]">
            {filteredDnsRows.map((row) => {
              const resMeta = dnsResultMeta(row.result);
              return (
                <div key={row.seq} className="flex items-center justify-between gap-2.5 px-4 py-2 text-[length:var(--u5-fs-sm)]">
                  <div className="flex min-w-0 flex-1 items-center gap-2">
                    <span className="u5-mono shrink-0 whitespace-nowrap text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {fmtDnsTime(row.ts)}
                    </span>
                    <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {row.type || "A"}
                    </span>
                    <DomainBrandIcon host={row.name} isProxy={row.result !== "local"} size={13} />
                    <span className="u5-mono truncate font-medium text-[var(--u5-ink)]" title={row.name}>
                      {row.name}
                    </span>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    {row.answer && (
                      <span
                        className="u5-mono hidden max-w-[160px] truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] sm:inline"
                        title={row.answer}
                      >
                        {row.answer}
                      </span>
                    )}
                    <span className={`shrink-0 whitespace-nowrap rounded px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${resMeta.cls}`}>
                      {resMeta.label}
                    </span>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>
      )}
    </div>
  );
}
