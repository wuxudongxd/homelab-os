import { tr } from "../../i18n/index.ts";
import { useEffect, useMemo, useState } from "react";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import {
  IconCheck as Check,
  IconChevronDown as ChevronDown,
  IconChevronRight as ChevronRight,
  IconRefresh as RefreshCw,
  IconSearch as Search,
  IconZap as Zap,
  IconMore as MoreHorizontal,
} from "../../components/v5/KubaiIcons";
import type { MihomoMode, NetworkSnapshot, ProxyGroup, RegionPool } from "../../types/network";
import { resolveCapabilities } from "../../engine/capabilities";
import {
  fetchLiveTrafficAnalytics,
  type LiveTrafficAnalyticsResponse,
} from "../../engine/liveAdapter";
import { defaultExpanded, isInternalOrAutoGroup, selectionPath } from "../../engine/monitor";
import { fmtBytes, fmtCount } from "../../lib/format";
import { AutopilotCard } from "../../components/AutopilotCard";
import { CapsuleSeg, MobileGlassHeader, OutlineSeg, SafeModePicker } from "../../components/v5/UniFiPrimitives";
import {
  POLICY_MODE_LABELS,
  cleanPolicyGroupName,
  isDirectTarget,
  isRegionPoolEntry,
  proxyOptionPriority,
  sortOptionsForGroup,
  type ProxySubTab,
} from "./ProxyHelpers";
import { PolicyGroupIcon } from "./PolicyGroupIcon";
import { ProxyMobileAutopilotRow } from "./ProxyMobileAutopilotRow";
import { latencyTextClass } from "../../lib/signalTone";

type NodeMap = Map<string, NetworkSnapshot["usNodes"][number]>;
type PolicySubView = "groups" | "regions" | "rules";

function LatencyBadge({ nodeName, nodeMap }: { nodeName: string; nodeMap: NodeMap }) {
  const node = nodeMap.get(nodeName);
  if (node?.status === "tripped") {
    return <span className="u5-mono text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-bad)]">{tr("超时")}</span>;
  }
  if (!node?.latencyMs) {
    if (isDirectTarget(nodeName)) {
      return <span className="u5-mono text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ok)]">{tr("直连")}</span>;
    }
    return <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">-</span>;
  }
  return (
    <span className={`u5-mono text-[length:var(--u5-fs-sm)] font-medium ${latencyTextClass(node.latencyMs)}`}>
      {Math.round(node.latencyMs)} ms
    </span>
  );
}

function PolicyNodeGrid({
  group,
  colsClass,
  nodeMap,
  selectionMap,
  switchingGroupId,
  onPickOption,
}: {
  group: ProxyGroup;
  colsClass: string;
  nodeMap: NodeMap;
  selectionMap: Map<string, string>;
  switchingGroupId: string | null;
  onPickOption: (g: ProxyGroup, opt: string) => void;
}) {
  const sortedOpts = sortOptionsForGroup(group.options, nodeMap);
  return (
    <div className={`grid min-w-0 gap-2.5 ${colsClass}`}>
      {sortedOpts.map((opt) => {
        const active = opt === group.selected;
        const resolved = selectionPath(opt, selectionMap).at(-1) ?? opt;
        const node = nodeMap.get(resolved) ?? nodeMap.get(opt);
        const tier = proxyOptionPriority(opt);
        const canPick = group.mode === "select" && !active && node?.status !== "tripped" && !switchingGroupId;

        return (
          <button
            key={opt}
            type="button"
            disabled={!canPick && !active}
            aria-pressed={active}
            title={selectionPath(opt, selectionMap).join(" → ")}
            onClick={() => onPickOption(group, opt)}
            className={`flex min-w-0 flex-col justify-between gap-2 rounded-[var(--u5-r-panel)] border px-4 py-3 text-left transition ${
              active
                ? "border-[var(--u5-blue)] bg-[var(--u5-selected)]"
                : canPick
                  ? "border-[var(--u5-hairline)] bg-[var(--u5-surface)] hover:border-[var(--u5-blue)]/60 hover:bg-[var(--u5-hover)]"
                  : "border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 opacity-75"
            }`}
          >
            <div className="flex min-w-0 items-center justify-between gap-1.5">
              <span className="flex min-w-0 items-center gap-1.5">
                {tier === 0 && (
                  <span className="u5-badge bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">
                    {tr("自建")}
                  </span>
                )}
                <span
                  className={`[overflow-wrap:anywhere] text-[length:var(--u5-fs-base)] font-medium ${
                    active ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink)]"
                  }`}
                >
                  {cleanPolicyGroupName(opt)}
                </span>
              </span>
              {active && <Check size={14} className="shrink-0 text-[var(--u5-blue)]" />}
            </div>

            <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-2 gap-y-0.5 text-[length:var(--u5-fs-sm)]">
              <span
                className={`[overflow-wrap:anywhere] ${
                  isDirectTarget(resolved) && resolved !== opt
                    ? "text-[var(--u5-ok)]"
                    : "text-[var(--u5-ink-3)]"
                }`}
              >
                {resolved !== opt
                  ? cleanPolicyGroupName(resolved)
                  : node?.provider || (isDirectTarget(opt) ? tr("本地出口") : opt === "REJECT" ? tr("拦截") : tr("代理节点"))}
              </span>
              <span className="ml-auto shrink-0">
                <LatencyBadge nodeName={resolved} nodeMap={nodeMap} />
              </span>
            </div>
          </button>
        );
      })}
    </div>
  );
}

function PolicyRegionsGrid({
  regionPools,
  selectionMap,
  nodeMap,
}: {
  regionPools: RegionPool[];
  selectionMap: Map<string, string>;
  nodeMap: NodeMap;
}) {
  return (
    <section className="grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
      {regionPools.map((rp) => {
        const bestLeaf = selectionPath(rp.bestNode, selectionMap).at(-1) || rp.bestNode;
        const availPct = rp.totalCount > 0 ? Math.min(100, (rp.availableCount / rp.totalCount) * 100) : 0;
        return (
          <div
            key={rp.id}
            className="flex min-w-0 flex-col gap-3 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4"
          >
            <div className="flex items-center justify-between gap-2">
              <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{rp.name}</span>
              <LatencyBadge nodeName={bestLeaf} nodeMap={nodeMap} />
            </div>
            <div className="u5-mono flex items-center justify-between gap-2 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
              <span className="truncate">{rp.bestNode || "-"}</span>
              <span className="shrink-0 text-[var(--u5-ink-3)]">
                {tr("{0} / {1} 可用", rp.availableCount, rp.totalCount)}
              </span>
            </div>
            <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
              <div className="h-full rounded-full bg-[var(--u5-blue)]" style={{ width: `${Math.max(4, availPct)}%` }} />
            </div>
          </div>
        );
      })}
    </section>
  );
}

function PolicyRulesView({ snap, compact }: { snap: NetworkSnapshot; compact: boolean }) {
  const mihomoEvents = snap.systemEvents.filter((e) => e.source === "mihomo").slice(0, 6);
  return (
    <div className="flex min-w-0 flex-col gap-6">
      {compact ? (
        <ul className="u5-m-card divide-y divide-[var(--u5-hairline)] px-3">
          {snap.ruleProviders.map((rp) => (
            <li key={rp.id} className="py-3 text-[length:var(--u5-fs-sm)]">
              <div className="flex items-baseline justify-between gap-2 font-medium">
                <span className="[overflow-wrap:anywhere]">{rp.name}</span>
                <span className="u5-mono shrink-0">{tr("{0} 条", rp.ruleCount.toLocaleString())}</span>
              </div>
              <div className="mt-1 flex flex-wrap justify-between gap-x-2 text-[var(--u5-ink-2)]">
                <span>
                  {rp.target || "—"} / {rp.behavior}
                </span>
                <span className="u5-mono">{rp.updatedAt || "—"}</span>
              </div>
            </li>
          ))}
        </ul>
      ) : (
        <div className="overflow-x-auto">
          <table className="u5-table">
            <thead>
              <tr>
                <th>{tr("规则集名称")}</th>
                <th>{tr("匹配类型")}</th>
                <th>{tr("默认指向")}</th>
                <th className="text-right">{tr("规则条数")}</th>
                <th className="text-right">{tr("最近更新")}</th>
              </tr>
            </thead>
            <tbody>
              {snap.ruleProviders.map((rp) => (
                <tr key={rp.id}>
                  <td className="u5-mono font-medium text-[var(--u5-ink)]">{rp.name}</td>
                  <td className="u5-mono text-[length:var(--u5-fs-sm)] uppercase text-[var(--u5-ink-2)]">{rp.behavior || "-"}</td>
                  <td className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)]">{rp.target || "-"}</td>
                  <td className="u5-mono text-right font-medium text-[var(--u5-ink)]">
                    {tr("{0} 条", rp.ruleCount.toLocaleString())}
                  </td>
                  <td className="u5-mono text-right text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{rp.updatedAt || "-"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {mihomoEvents.length > 0 && (
        <section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-4">
          <span className="u5-sec-title">{tr("近期智能切换记录")}</span>
          <div className="divide-y divide-[var(--u5-hairline)] text-[length:var(--u5-fs-sm)]">
            {mihomoEvents.map((ev) => (
              <div key={ev.id} className="flex items-center justify-between gap-3 py-2">
                <span className="truncate text-[var(--u5-ink)]">{ev.message}</span>
                <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{ev.time}</span>
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}

interface PolicyViewSharedProps {
  snap: NetworkSnapshot;
  policySubView: PolicySubView;
  setPolicySubView: (v: PolicySubView) => void;
  policyQuery: string;
  setPolicyQuery: (q: string) => void;
  primaryPolicyGroups: ProxyGroup[];
  internalPolicyGroups: ProxyGroup[];
  filteredPolicyGroups: ProxyGroup[];
  activePolicyGroup: ProxyGroup | null;
  setSelectedPolicyGroupId: (id: string) => void;
  showInternalGroups: boolean;
  setShowInternalGroups: (fn: (v: boolean) => boolean) => void;
  regionPoolsList: RegionPool[];
  totalRules: number;
  showRuleProviders: boolean;
  nodeMap: NodeMap;
  selectionMap: Map<string, string>;
  switchingGroupId: string | null;
  busyAction: string | null;
  analytics24h: LiveTrafficAnalyticsResponse | null;
  analyticsLoading: boolean;
  onChangeMode: (mode: MihomoMode) => Promise<void>;
  onRunDelayTest: (groupName?: string) => Promise<void>;
  onRunUpdateRules: () => Promise<void>;
  onPickOption: (g: ProxyGroup, opt: string) => void;
  onInspectFlows?: (query: string) => void;
}

function normalizeMatchKey(val: string | undefined): string {
  return cleanPolicyGroupName((val || "").trim()).toLowerCase();
}

function PolicyGroupTelemetryCard({
  group,
  activeLeaf,
  ruleProviders,
  showRuleProviders,
  flows,
  analytics24h,
  analyticsLoading,
  onOpenAllRules,
  onInspectFlows,
}: {
  group: ProxyGroup;
  activeLeaf: string;
  ruleProviders: NetworkSnapshot["ruleProviders"];
  showRuleProviders: boolean;
  flows: NetworkSnapshot["flows"];
  analytics24h: LiveTrafficAnalyticsResponse | null;
  analyticsLoading: boolean;
  onOpenAllRules: () => void;
  onInspectFlows?: (query: string) => void;
}) {
  const rawKey = group.name.trim().toLowerCase();
  const cleanKey = normalizeMatchKey(group.name);
  const selectedKey = normalizeMatchKey(group.selected);
  const leafKey = normalizeMatchKey(activeLeaf);

  const matchesGroupTarget = (value: string | undefined) => {
    const raw = (value || "").trim().toLowerCase();
    const cleaned = normalizeMatchKey(value);
    if (!raw && !cleaned) return false;
    return (
      raw === rawKey ||
      cleaned === cleanKey ||
      (cleanKey.length >= 2 && (cleaned.includes(cleanKey) || cleanKey.includes(cleaned)))
    );
  };

  const matchedProviders = ruleProviders.filter((rp) => matchesGroupTarget(rp.target));
  const providerRuleSum = matchedProviders.reduce((sum, rp) => sum + (rp.ruleCount || 0), 0);

  const matchesEgressOrRule = (egress: string | undefined, rule: string | undefined) => {
    if (matchesGroupTarget(egress) || matchesGroupTarget(rule)) return true;
    const eClean = normalizeMatchKey(egress);
    return Boolean(eClean && (eClean === selectedKey || eClean === leafKey));
  };

  const allMatchedRules = (analytics24h?.topRules ?? []).filter((row) =>
    matchesEgressOrRule(row.egress, row.rule || row.label),
  );
  const matchedTopRules = allMatchedRules.slice(0, 8);
  const matchedRuleSetCount = allMatchedRules.filter((row) =>
    /^RuleSet\b/i.test(row.label || row.rule || row.key || ""),
  ).length;

  const matchedProxyRow = (analytics24h?.topProxies ?? []).find(
    (row) => matchesGroupTarget(row.label || row.key) || normalizeMatchKey(row.label || row.key) === leafKey,
  );

  const totalBytes =
    allMatchedRules.length > 0
      ? allMatchedRules.reduce((sum, r) => sum + r.total, 0)
      : (matchedProxyRow?.total ?? 0);
  const upBytes =
    allMatchedRules.length > 0
      ? allMatchedRules.reduce((sum, r) => sum + r.up, 0)
      : (matchedProxyRow?.up ?? 0);
  const downBytes =
    allMatchedRules.length > 0
      ? allMatchedRules.reduce((sum, r) => sum + r.down, 0)
      : (matchedProxyRow?.down ?? 0);
  const totalConns =
    allMatchedRules.length > 0
      ? allMatchedRules.reduce((sum, r) => sum + r.conns, 0)
      : (matchedProxyRow?.conns ?? 0);

  const liveFlowCount = flows.filter((f) => matchesEgressOrRule(f.egress, f.ruleMatched)).length;

  return (
    <section className="flex flex-col gap-3.5 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="u5-sec-title">{tr("相关命中规则与 24h 流量")}</span>
          <span className="u5-badge u5-mono bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
            {tr("{0} 条命中规则", allMatchedRules.length)}
          </span>
        </div>
        {showRuleProviders && (
          <button
            type="button"
            onClick={onOpenAllRules}
            className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] hover:underline"
          >
            {tr("查看全部规则集")}
          </button>
        )}
      </div>

      <div className={`grid grid-cols-1 gap-2.5 ${showRuleProviders || matchedProviders.length > 0 ? "sm:grid-cols-3" : "sm:grid-cols-2"}`}>
        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)]/75 px-3.5 py-2.5">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全部命中规则 24h 流量")}</div>
          <div className="u5-mono mt-1 text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {totalBytes > 0 ? fmtBytes(totalBytes) : "—"}
          </div>
          <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {totalBytes > 0 ? (
              <>
                <span className="text-[var(--rate-up)]">↑ {fmtBytes(upBytes)}</span>
                <span className="mx-1">/</span>
                <span className="text-[var(--rate-down)]">↓ {fmtBytes(downBytes)}</span>
              </>
            ) : (
              tr("暂无 24h 统计记录")
            )}
          </div>
        </div>

        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)]/75 px-3.5 py-2.5">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全部命中规则连接")}</div>
          <div className="u5-mono mt-1 text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {totalConns > 0 ? tr("{0} 次##连接", fmtCount(totalConns)) : "—"}
          </div>
          <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {liveFlowCount > 0 ? tr("当前活跃 {0} 条连接", liveFlowCount) : tr("当前无活跃连接")}
          </div>
        </div>

        {(showRuleProviders || matchedProviders.length > 0) && (
          <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)]/75 px-3.5 py-2.5">
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("直接绑定规则集")}</div>
            <div className="u5-mono mt-1 text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
              {tr("{0} 个", matchedProviders.length)}
            </div>
            <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {providerRuleSum > 0
                ? tr("共 {0} 条规则", providerRuleSum.toLocaleString())
                : matchedRuleSetCount > 0
                  ? tr("相关命中 {0} 个规则集", matchedRuleSetCount)
                  : "—"}
            </div>
          </div>
        )}
      </div>

      {matchedTopRules.length > 0 && (
        <div className="overflow-x-auto">
          <table className="u5-table w-full">
            <thead>
              <tr>
                <th>
                  {allMatchedRules.length > matchedTopRules.length
                    ? tr("命中规则（24H 前 {0} 条）", matchedTopRules.length)
                    : tr("命中规则 (24H)")}
                </th>
                <th>{tr("当前出口")}</th>
                <th className="text-right">{tr("上传 / 下载")}</th>
                <th className="text-right">{tr("连接")}</th>
                <th className="text-right">{tr("24h 流量")}</th>
              </tr>
            </thead>
            <tbody>
              {matchedTopRules.map((row) => {
                const label = row.label || row.rule || row.key;
                return (
                  <tr
                    key={row.key}
                    onClick={() => onInspectFlows?.(label)}
                    className={onInspectFlows ? "cursor-pointer" : undefined}
                  >
                    <td className="u5-mono max-w-[240px] truncate font-medium text-[var(--u5-ink)]" title={label}>
                      {label}
                    </td>
                    <td>
                      <span
                        className={`u5-badge ${
                          row.isProxy
                            ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                            : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                        }`}
                      >
                        {row.egress || (row.isProxy ? tr("代理") : tr("直连"))}
                      </span>
                    </td>
                    <td className="u5-mono whitespace-nowrap text-right text-[length:var(--u5-fs-sm)]">
                      <span className="text-[var(--rate-up)]">↑{fmtBytes(row.up)}</span>{" "}
                      <span className="text-[var(--rate-down)]">↓{fmtBytes(row.down)}</span>
                    </td>
                    <td className="u5-mono text-right text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                      {row.conns > 0 ? fmtCount(row.conns) : "—"}
                    </td>
                    <td className="u5-mono text-right font-semibold text-[var(--u5-ink)]">{fmtBytes(row.total)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {matchedProviders.length > 0 && (
        <div className={matchedTopRules.length > 0 ? "border-t border-[var(--u5-hairline)] pt-3" : ""}>
          <div className="mb-1.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{tr("关联规则集明细")}</div>
          <div className="overflow-x-auto">
            <table className="u5-table w-full">
              <thead>
                <tr>
                  <th>{tr("规则集名称")}</th>
                  <th>{tr("匹配类型")}</th>
                  <th className="text-right">{tr("规则条数")}</th>
                  <th className="text-right">{tr("最近更新")}</th>
                </tr>
              </thead>
              <tbody>
                {matchedProviders.map((rp) => (
                  <tr key={rp.id}>
                    <td className="u5-mono font-medium text-[var(--u5-ink)]">{rp.name}</td>
                    <td className="u5-mono text-[length:var(--u5-fs-sm)] uppercase text-[var(--u5-ink-2)]">
                      {rp.behavior || "-"}
                    </td>
                    <td className="u5-mono text-right font-medium text-[var(--u5-ink)]">
                      {tr("{0} 条", rp.ruleCount.toLocaleString())}
                    </td>
                    <td className="u5-mono text-right text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                      {rp.updatedAt || "-"}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {matchedTopRules.length === 0 && matchedProviders.length === 0 && (
        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)]/50 px-4 py-4 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {analyticsLoading
            ? tr("正在加载该策略组近 24 小时命中数据…")
            : showRuleProviders
              ? tr("近 24 小时暂无命中该策略组的规则记录，可点击右上角查看全部规则集。")
              : tr("近 24 小时暂无命中该策略组的流量记录")}
        </div>
      )}
    </section>
  );
}

function PolicyDesktopView({
  snap,
  policySubView,
  setPolicySubView,
  policyQuery,
  setPolicyQuery,
  primaryPolicyGroups,
  internalPolicyGroups,
  filteredPolicyGroups,
  activePolicyGroup,
  setSelectedPolicyGroupId,
  showInternalGroups,
  setShowInternalGroups,
  regionPoolsList,
  totalRules,
  showRuleProviders,
  nodeMap,
  selectionMap,
  switchingGroupId,
  busyAction,
  analytics24h,
  analyticsLoading,
  onChangeMode,
  onRunDelayTest,
  onRunUpdateRules,
  onPickOption,
  onInspectFlows,
}: PolicyViewSharedProps) {
  const activeRoute = activePolicyGroup ? selectionPath(activePolicyGroup.selected, selectionMap) : [];
  const activeLeaf = activeRoute.at(-1) ?? activePolicyGroup?.selected ?? "";

  return (
    <div className="grid min-h-0 flex-1 grid-cols-[276px_minmax(0,1fr)] overflow-hidden bg-[var(--u5-canvas)]">
      <aside className="u5-sticky-rail flex min-h-0 flex-col gap-2.5 !overflow-hidden border-r border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3.5 py-3.5">
        <CapsuleSeg
          className="w-full [&>button]:flex-1"
          value={policySubView}
          onChange={setPolicySubView}
          options={[
            { id: "groups", label: tr("策略组##页签") },
            { id: "regions", label: tr("地区池##页签") },
            ...(showRuleProviders ? [{ id: "rules" as const, label: tr("规则集##页签") }] : []),
          ]}
        />

        <SafeModePicker mode={snap.mihomo.mode} onConfirmMode={(next) => void onChangeMode(next)} />

        <div className="flex items-center gap-1.5">
          <div className="u5-search min-w-0 flex-1">
            <Search size={13} className="shrink-0 text-[var(--u5-ink-3)]" />
            <input
              value={policyQuery}
              onChange={(e) => {
                setPolicyQuery(e.target.value);
                if (policySubView !== "groups") setPolicySubView("groups");
              }}
              placeholder={tr("搜索策略组或节点")}
              aria-label={tr("搜索策略组或节点")}
            />
          </div>
          <button
            type="button"
            disabled={busyAction !== null}
            onClick={() => void onRunDelayTest()}
            title={tr("全部测延迟")}
            className="u5-btn u5-btn-secondary shrink-0"
          >
            <Zap size={12} className={busyAction === "delay" ? "animate-pulse text-[var(--u5-blue)]" : ""} />
            <span>{busyAction === "delay" ? tr("测速中…") : tr("全部测延迟")}</span>
          </button>
        </div>

        <div className="-mx-2 flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto overscroll-y-contain border-t border-[var(--u5-hairline)] px-1 pb-6 pt-2.5">
          <div className="mb-1 flex items-center justify-between px-2 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
            <span>{tr("核心策略组 ({0})", primaryPolicyGroups.length)}</span>
            <span>{tr("当前延迟")}</span>
          </div>
          {filteredPolicyGroups.map((g) => {
            const isSel = policySubView === "groups" && activePolicyGroup?.id === g.id;
            const leaf = selectionPath(g.selected, selectionMap).at(-1) ?? g.selected;
            const leafIsDirect = isDirectTarget(leaf);
            const displayName = cleanPolicyGroupName(g.name);
            return (
              <button
                key={g.id}
                type="button"
                onClick={() => {
                  setPolicySubView("groups");
                  setSelectedPolicyGroupId(g.id);
                }}
                aria-pressed={isSel}
                className={`flex w-full shrink-0 items-center justify-between gap-2 rounded-[var(--u5-r-sm)] px-2 py-1.5 text-left transition ${
                  isSel
                    ? "bg-[var(--u5-selected)] text-[var(--u5-ink)]"
                    : "text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                }`}
              >
                <div className="flex min-w-0 flex-1 items-center gap-2.5">
                  <PolicyGroupIcon name={g.name} active={isSel} />
                  <div className="min-w-0 flex-1">
                    <div
                      className={`truncate text-[length:var(--u5-fs-sm)] leading-[1.3] ${
                        isSel ? "font-medium text-[var(--u5-blue)]" : "font-medium text-[var(--u5-ink)]"
                      }`}
                    >
                      {displayName}
                    </div>
                    <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-xs)] leading-[1.2] text-[var(--u5-ink-3)]">
                      {leafIsDirect ? tr("WAN 直连") : cleanPolicyGroupName(leaf)}
                    </div>
                  </div>
                </div>
                <div className="shrink-0">
                  <LatencyBadge nodeName={leaf} nodeMap={nodeMap} />
                </div>
              </button>
            );
          })}

          {internalPolicyGroups.length > 0 && !policyQuery.trim() && (
            <button
              type="button"
              onClick={() => setShowInternalGroups((v) => !v)}
              className="mt-1 flex items-center justify-center gap-1 rounded-[var(--u5-r-sm)] py-2 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-blue)]"
            >
              <ChevronDown size={12} className={`transition-transform ${showInternalGroups ? "rotate-180" : ""}`} />
              <span>{showInternalGroups ? tr("收起底层分组") : tr("展开底层分组 ({0})", internalPolicyGroups.length)}</span>
            </button>
          )}
        </div>

        <div className="u5-mono flex items-center justify-between border-t border-[var(--u5-hairline)] pt-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          <span>
            {snap.mihomo.version}
            {typeof snap.mihomo.memoryMb === "number" && snap.mihomo.memoryMb > 0
              ? ` / ${fmtBytes(snap.mihomo.memoryMb * 1024 * 1024)}`
              : ""}
          </span>
          {(showRuleProviders || totalRules > 0) && (
            <span>{tr("{0} 条规则", totalRules.toLocaleString())}</span>
          )}
        </div>
      </aside>

      <main className="u5-pane-scroll flex min-h-0 min-w-0 flex-col gap-5 bg-[var(--u5-canvas)] px-8 py-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          {policySubView === "groups" && activePolicyGroup ? (
            <div className="flex min-w-0 flex-col gap-1">
              <div className="flex items-center gap-2.5">
                <PolicyGroupIcon name={activePolicyGroup.name} active />
                <span className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                  {cleanPolicyGroupName(activePolicyGroup.name)}
                </span>
                <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                  {tr("{0} / {1} 项", POLICY_MODE_LABELS[activePolicyGroup.mode], activePolicyGroup.options.length)}
                </span>
                <LatencyBadge nodeName={activeLeaf} nodeMap={nodeMap} />
              </div>
              <div className="u5-mono truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                {tr("当前链路：")}
                <span className={isDirectTarget(activeLeaf) ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink)]"}>
                  {switchingGroupId === activePolicyGroup.id
                    ? tr("正在切换...")
                    : activeRoute.map((step) => cleanPolicyGroupName(step)).join(" → ") || "-"}
                </span>
              </div>
            </div>
          ) : (
            <div className="flex flex-col gap-0.5">
              <span className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {policySubView === "regions"
                  ? tr("地区节点池 ({0})", regionPoolsList.length)
                  : tr("规则集合与故障记录 ({0})", snap.ruleProviders.length)}
              </span>
              <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                {showRuleProviders || totalRules > 0
                  ? tr("{0} / {1} / 共 {2} 条分流规则", snap.mihomo.version, snap.mihomo.tunStack, totalRules.toLocaleString())
                  : `${snap.mihomo.version} / ${snap.mihomo.tunStack}`}
              </span>
            </div>
          )}

          {resolveCapabilities(snap).mihomoRuleProviders && (
            <div className="flex shrink-0 items-center gap-2">
              <button
                type="button"
                disabled={busyAction !== null}
                onClick={() => void onRunUpdateRules()}
                title={tr("更新分流规则")}
                className="u5-btn u5-btn-secondary"
              >
                <RefreshCw size={13} className={busyAction === "rules" ? "animate-spin text-[var(--u5-blue)]" : ""} />
                <span>{tr("更新规则")}</span>
              </button>
            </div>
          )}
        </div>

        <div className="rounded-[var(--u5-r-ctrl)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3.5 py-1 empty:hidden [&>section]:!gap-2 [&>section]:!border-b-0 [&>section]:!pb-0">
          <AutopilotCard variant="flat" />
        </div>

        {policySubView === "groups" && activePolicyGroup && (
          <>
            <section className="flex flex-col gap-3">
              <div className="flex items-center justify-between gap-2">
                <span className="u5-sec-title">{tr("候选节点 ({0})", activePolicyGroup.options.length)}</span>
                <button
                  type="button"
                  disabled={busyAction !== null}
                  onClick={() => void onRunDelayTest(activePolicyGroup.name)}
                  className="u5-btn u5-btn-secondary"
                >
                  <Zap
                    size={13}
                    className={busyAction === `delay:${activePolicyGroup.name}` ? "animate-pulse text-[var(--u5-blue)]" : ""}
                  />
                  <span>{busyAction === `delay:${activePolicyGroup.name}` ? tr("测延迟中...") : tr("本组测延迟")}</span>
                </button>
              </div>
              <PolicyNodeGrid
                group={activePolicyGroup}
                colsClass="grid-cols-2 md:grid-cols-3 xl:grid-cols-4 2xl:grid-cols-5"
                nodeMap={nodeMap}
                selectionMap={selectionMap}
                switchingGroupId={switchingGroupId}
                onPickOption={onPickOption}
              />
            </section>

            <PolicyGroupTelemetryCard
              group={activePolicyGroup}
              activeLeaf={activeLeaf}
              ruleProviders={snap.ruleProviders}
              showRuleProviders={showRuleProviders}
              flows={snap.flows}
              analytics24h={analytics24h}
              analyticsLoading={analyticsLoading}
              onOpenAllRules={() => setPolicySubView("rules")}
              onInspectFlows={onInspectFlows}
            />
          </>
        )}

        {policySubView === "regions" && (
          <PolicyRegionsGrid regionPools={regionPoolsList} selectionMap={selectionMap} nodeMap={nodeMap} />
        )}
        {policySubView === "rules" && showRuleProviders && <PolicyRulesView snap={snap} compact={false} />}
      </main>
    </div>
  );
}

function PolicyMobileView({
  snap,
  policySubView,
  setPolicySubView,
  policyQuery,
  setPolicyQuery,
  primaryPolicyGroups,
  internalPolicyGroups,
  filteredPolicyGroups,
  showInternalGroups,
  setShowInternalGroups,
  regionPoolsList,
  showRuleProviders,
  nodeMap,
  selectionMap,
  switchingGroupId,
  busyAction,
  openGroups,
  setOpenGroups,
  bulkOpen,
  setBulkOpen,
  onSubTabChange,
  onChangeMode,
  onRunDelayTest,
  onRunUpdateRules,
  onPickOption,
}: PolicyViewSharedProps & {
  openGroups: Record<string, boolean>;
  setOpenGroups: (val: Record<string, boolean> | ((prev: Record<string, boolean>) => Record<string, boolean>)) => void;
  bulkOpen: boolean;
  setBulkOpen: (v: boolean) => void;
  onSubTabChange: (tab: ProxySubTab) => void;
}) {
  return (
    <div className="flex w-full flex-col gap-2.5 px-4 py-2.5">
      <MobileGlassHeader
        title={tr("代理与连接")}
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
      <OutlineSeg
        ariaLabel={tr("代理页面切换")}
        value="policy"
        onChange={onSubTabChange}
        options={[
          { id: "overview", label: tr("流向") },
          { id: "policy", label: tr("策略与节点") },
          { id: "flows", label: tr("实时连接") },
        ]}
      />

      <div className="flex items-center gap-2">
        <SafeModePicker mode={snap.mihomo.mode} compact onConfirmMode={(next) => void onChangeMode(next)} />
        {policySubView === "groups" ? (
          <div className="u5-search u5-search-raised min-w-0 flex-1">
            <Search size={13} className="shrink-0 text-[var(--u5-ink-3)]" />
            <input
              value={policyQuery}
              onChange={(e) => {
                setPolicyQuery(e.target.value);
                setOpenGroups({});
              }}
              placeholder={tr("搜索策略组或节点")}
              aria-label={tr("搜索策略组或节点")}
            />
          </div>
        ) : (
          <div className="flex-1" />
        )}
        <button
          type="button"
          className={`u5-btn u5-btn-secondary u5-btn-icon shrink-0 ${bulkOpen ? "!border-[var(--u5-blue)] !text-[var(--u5-blue)]" : ""}`}
          aria-expanded={bulkOpen}
          aria-label={tr("更多操作")}
          onClick={() => setBulkOpen(!bulkOpen)}
        >
          <MoreHorizontal size={16} strokeWidth={1.9} aria-hidden="true" />
          <span className="sr-only">{tr("更多操作")}</span>
        </button>
      </div>

      {bulkOpen && (
        <div className="flex items-center justify-end gap-2">
          {resolveCapabilities(snap).mihomoRuleProviders && (
            <button
              type="button"
              disabled={busyAction !== null}
              onClick={() => void onRunUpdateRules()}
              className="u5-btn u5-btn-secondary shrink-0"
            >
              <RefreshCw size={13} className={busyAction === "rules" ? "animate-spin" : ""} />
              <span>{tr("更新规则")}</span>
            </button>
          )}
          <button
            type="button"
            disabled={busyAction !== null}
            onClick={() => void onRunDelayTest()}
            className="u5-btn u5-btn-primary shrink-0"
          >
            <Zap size={13} />
            <span>{busyAction === "delay" ? tr("测延迟中...") : tr("全部测延迟")}</span>
          </button>
        </div>
      )}

      <div className="flex items-center justify-between gap-2 border-b border-[var(--u5-hairline)]" role="tablist" aria-label={tr("策略子视图")}>
        {(
          [
            { id: "groups" as const, label: tr("策略组 {0}", primaryPolicyGroups.length) },
            { id: "regions" as const, label: tr("地区池 {0}", regionPoolsList.length) },
            ...(showRuleProviders
              ? [{ id: "rules" as const, label: tr("规则集 {0}", snap.ruleProviders.length) }]
              : []),
          ]
        ).map((item) => {
          const active = policySubView === item.id;
          return (
            <button
              key={item.id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => setPolicySubView(item.id)}
              className={`-mb-px flex-1 border-b-2 py-1.5 text-center text-[length:var(--u5-fs-sm)] transition ${
                active
                  ? "border-[var(--u5-blue)] font-medium text-[var(--u5-blue)]"
                  : "border-transparent font-medium text-[var(--u5-ink-2)]"
              }`}
            >
              {item.label}
            </button>
          );
        })}
      </div>

      {policySubView === "groups" && (
        <section className="u5-m-card divide-y divide-[var(--u5-hairline)] overflow-hidden">
          {!policyQuery.trim() && <ProxyMobileAutopilotRow />}
          {filteredPolicyGroups.map((g) => {
            const expanded = Object.hasOwn(openGroups, g.id) ? openGroups[g.id] : Boolean(policyQuery.trim());
            const route = selectionPath(g.selected, selectionMap);
            const leaf = route.at(-1) || g.selected;
            const leafIsDirect = isDirectTarget(leaf);
            const groupTesting = busyAction === `delay:${g.name}`;
            const displayName = cleanPolicyGroupName(g.name);

            return (
              <div key={g.id} className="flex min-w-0 flex-col">
                <button
                  type="button"
                  aria-expanded={expanded}
                  onClick={() => setOpenGroups((prev) => ({ ...prev, [g.id]: !expanded }))}
                  className="flex w-full min-w-0 items-center justify-between gap-2.5 px-4 py-3 text-left active:bg-[var(--u5-hover)]"
                >
                  <div className="flex min-w-0 flex-1 items-center gap-2.5">
                    <PolicyGroupIcon name={g.name} active={expanded} compact />
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
                          {displayName}
                        </span>
                        <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          {POLICY_MODE_LABELS[g.mode]} / {g.options.length}
                        </span>
                      </div>
                      <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)] [overflow-wrap:anywhere]">
                        {switchingGroupId === g.id
                          ? tr("正在切换…")
                          : expanded
                            ? route.map((step) => cleanPolicyGroupName(step)).join(" → ") || "—"
                            : leafIsDirect
                              ? tr("WAN 直连")
                              : cleanPolicyGroupName(leaf)}
                      </div>
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    {!expanded && (
                      <span className="whitespace-nowrap">
                        <LatencyBadge nodeName={leaf} nodeMap={nodeMap} />
                      </span>
                    )}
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
                      <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("当前：{0}", leaf)}</span>
                      <button
                        type="button"
                        disabled={busyAction !== null}
                        onClick={() => void onRunDelayTest(g.name)}
                        className="u5-btn u5-btn-secondary shrink-0"
                      >
                        <Zap size={11} className={groupTesting ? "animate-pulse text-[var(--u5-blue)]" : ""} />
                        <span>{groupTesting ? tr("测延迟中…") : tr("测延迟")}</span>
                      </button>
                    </div>
                    <PolicyNodeGrid
                      group={g}
                      colsClass="grid-cols-2"
                      nodeMap={nodeMap}
                      selectionMap={selectionMap}
                      switchingGroupId={switchingGroupId}
                      onPickOption={onPickOption}
                    />
                  </div>
                )}
              </div>
            );
          })}
          {internalPolicyGroups.length > 0 && !policyQuery.trim() && (
            <button
              type="button"
              onClick={() => setShowInternalGroups((v) => !v)}
              className="flex w-full items-center justify-center gap-1.5 py-2.5 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-2)]"
            >
              <ChevronDown size={13} className={`transition-transform ${showInternalGroups ? "rotate-180" : ""}`} />
              <span>{showInternalGroups ? tr("收起底层分组") : tr("展开底层与自动分组 ({0})", internalPolicyGroups.length)}</span>
            </button>
          )}
        </section>
      )}

      {policySubView === "regions" && (
        <PolicyRegionsGrid regionPools={regionPoolsList} selectionMap={selectionMap} nodeMap={nodeMap} />
      )}
      {policySubView === "rules" && showRuleProviders && <PolicyRulesView snap={snap} compact />}
    </div>
  );
}

interface ProxyPolicyTabProps {
  snap: NetworkSnapshot;
  compact: boolean;
  totalRules: number;
  busyAction: string | null;
  onSubTabChange: (tab: ProxySubTab) => void;
  onChangeMode: (mode: MihomoMode) => Promise<void>;
  onSelectProxy: (group: string, node: string) => Promise<void>;
  onRunDelayTest: (groupName?: string) => Promise<void>;
  onRunUpdateRules: () => Promise<void>;
  onInspectFlows?: (query: string) => void;
}

export function ProxyPolicyTab({
  snap,
  compact,
  totalRules,
  busyAction,
  onSubTabChange,
  onChangeMode,
  onSelectProxy,
  onRunDelayTest,
  onRunUpdateRules,
  onInspectFlows,
}: ProxyPolicyTabProps) {
  const [policySubView, setPolicySubView] = useState<PolicySubView>("groups");
  const [policyQuery, setPolicyQuery] = useState("");
  const [selectedPolicyGroupId, setSelectedPolicyGroupId] = useState("");
  const [openGroups, setOpenGroups] = useState<Record<string, boolean>>({});
  const [showInternalGroups, setShowInternalGroups] = useState(false);
  const [switchingGroupId, setSwitchingGroupId] = useState<string | null>(null);
  const [bulkOpen, setBulkOpen] = useState(false);
  const [analytics24h, setAnalytics24h] = useState<{ data: LiveTrafficAnalyticsResponse | null; loading: boolean }>({
    data: null,
    loading: true,
  });
  useDeferPageUpdate(bulkOpen || !!busyAction);

  useEffect(() => {
    if (compact) return;
    const ctrl = new AbortController();
    void fetchLiveTrafficAnalytics("24h", "", "", ctrl.signal).then((res) => {
      if (ctrl.signal.aborted) return;
      setAnalytics24h({ data: res && res.ok ? res : null, loading: false });
    });
    return () => ctrl.abort();
  }, [compact]);

  const nodeMap = useMemo(() => new Map(snap.usNodes.map((n) => [n.name, n])), [snap.usNodes]);
  const selectionMap = useMemo(
    () => new Map(snap.proxyGroups.map((g) => [g.name, g.selected])),
    [snap.proxyGroups],
  );
  const primaryPolicyGroups = useMemo(
    () => snap.proxyGroups.filter((g) => !isInternalOrAutoGroup(g)),
    [snap.proxyGroups],
  );
  const internalPolicyGroups = useMemo(
    () => snap.proxyGroups.filter(isInternalOrAutoGroup),
    [snap.proxyGroups],
  );
  const filteredPolicyGroups = useMemo(() => {
    const q = policyQuery.trim().toLowerCase();
    const base = showInternalGroups || q ? [...primaryPolicyGroups, ...internalPolicyGroups] : primaryPolicyGroups;
    if (!q) return base;
    return base.filter(
      (g) =>
        g.name.toLowerCase().includes(q) ||
        g.selected.toLowerCase().includes(q) ||
        g.options.some((opt) => opt.toLowerCase().includes(q)),
    );
  }, [primaryPolicyGroups, internalPolicyGroups, showInternalGroups, policyQuery]);

  const regionPoolsList = useMemo(() => {
    const filtered = snap.regionPools.filter(isRegionPoolEntry);
    return filtered.length > 0 ? filtered : snap.regionPools;
  }, [snap.regionPools]);

  const activePolicyGroup: ProxyGroup | null =
    filteredPolicyGroups.find((g) => g.id === selectedPolicyGroupId) ??
    filteredPolicyGroups.find((g) => defaultExpanded(g)) ??
    filteredPolicyGroups[0] ??
    null;

  const handlePickOption = (group: ProxyGroup, opt: string) => {
    if (switchingGroupId || group.mode !== "select" || group.selected === opt) return;
    setSwitchingGroupId(group.id);
    void onSelectProxy(group.name, opt).finally(() => {
      setSwitchingGroupId(null);
    });
  };

  const showRuleProviders = resolveCapabilities(snap).mihomoRuleProviders || snap.ruleProviders.length > 0;
  const effectiveSubView: PolicySubView = !showRuleProviders && policySubView === "rules" ? "groups" : policySubView;

  const shared: PolicyViewSharedProps = {
    snap,
    policySubView: effectiveSubView,
    setPolicySubView,
    policyQuery,
    setPolicyQuery,
    primaryPolicyGroups,
    internalPolicyGroups,
    filteredPolicyGroups,
    activePolicyGroup,
    setSelectedPolicyGroupId,
    showInternalGroups,
    setShowInternalGroups,
    regionPoolsList,
    totalRules,
    showRuleProviders,
    nodeMap,
    selectionMap,
    switchingGroupId,
    busyAction,
    analytics24h: analytics24h.data,
    analyticsLoading: analytics24h.loading,
    onChangeMode,
    onRunDelayTest,
    onRunUpdateRules,
    onPickOption: handlePickOption,
    onInspectFlows,
  };

  return compact ? (
    <PolicyMobileView
      {...shared}
      openGroups={openGroups}
      setOpenGroups={setOpenGroups}
      bulkOpen={bulkOpen}
      setBulkOpen={setBulkOpen}
      onSubTabChange={onSubTabChange}
    />
  ) : (
    <PolicyDesktopView {...shared} />
  );
}
