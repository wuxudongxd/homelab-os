import { tr } from "../../i18n/index.ts";
import { useEffect, useMemo, useState } from "react";
import type { MihomoMode, NetworkSnapshot } from "../../types/network";
import { createLiveBaseSnapshot } from "../../engine/liveAdapter";
import { useCompactLayout } from "../../hooks/useCompactLayout";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { flowTarget, windowTotals, type ProxySubTab } from "../../features/proxy/ProxyHelpers";
import { ProxyOverviewTab } from "../../features/proxy/ProxyOverviewTab";
import { ProxyPolicyTab } from "../../features/proxy/ProxyPolicyTab";
import { ProxyFlowsTab } from "../../features/proxy/ProxyFlowsTab";

export type { ProxySubTab };
export { flowTarget, windowTotals };

interface ProxyV5Props {
  snap?: NetworkSnapshot;
  subTab: ProxySubTab;
  initialFlowQuery?: string;
  onSubTabChange: (tab: ProxySubTab) => void;
  onChangeMode: (mode: MihomoMode) => Promise<void>;
  onSelectProxy: (group: string, node: string) => Promise<void>;
  onTestDelay: (nodeName?: string) => Promise<void>;
  onUpdateRules: () => Promise<void>;
  onTerminateFlow: (id: string) => Promise<void>;
}

const BASE_SNAP = createLiveBaseSnapshot();

const selectProxySlice = (s: TelemetryState) => ({
  platformMode: s.snap.platformMode,
  capabilities: s.snap.capabilities,
  mihomo: s.snap.mihomo,
  proxyGroups: s.snap.proxyGroups,
  flows: s.snap.flows,
  flowsFreshness: s.snap.flowsFreshness,
  traffic24h: s.snap.traffic24h,
  clients: s.snap.clients,
  usNodes: s.snap.usNodes,
  regionPools: s.snap.regionPools,
  ruleProviders: s.snap.ruleProviders,
  systemEvents: s.snap.systemEvents,
  freshness: s.snap.freshness,
});

export function ProxyV5({
  snap: snapProp,
  subTab,
  initialFlowQuery = "",
  onSubTabChange,
  onChangeMode,
  onSelectProxy,
  onTestDelay,
  onUpdateRules,
  onTerminateFlow,
}: ProxyV5Props) {
  const storeSlice = useTelemetrySlice(selectProxySlice, shallowEqual);
  const snap = useMemo<NetworkSnapshot>(
    () => snapProp ?? { ...BASE_SNAP, ...storeSlice },
    [snapProp, storeSlice],
  );
  const compact = useCompactLayout();
  const [flowQuery, setFlowQuery] = useState(initialFlowQuery);
  const [busyAction, setBusyAction] = useState<string | null>(null);

  useEffect(() => {
    if (subTab === "flows" && initialFlowQuery) {
      setFlowQuery(initialFlowQuery);
    }
  }, [subTab, initialFlowQuery]);

  const totalRules = useMemo(
    () => snap.ruleProviders.reduce((sum, r) => sum + (r.ruleCount || 0), 0),
    [snap.ruleProviders],
  );

  const runDelayTest = async (groupName?: string) => {
    if (busyAction !== null) return;
    setBusyAction(groupName ? `delay:${groupName}` : "delay");
    try {
      await onTestDelay(groupName);
    } finally {
      setBusyAction(null);
    }
  };

  const runUpdateRules = async () => {
    if (busyAction !== null) return;
    setBusyAction("rules");
    try {
      await onUpdateRules();
    } finally {
      setBusyAction(null);
    }
  };

  const inspectInFlows = (query: string) => {
    setFlowQuery(query);
    onSubTabChange("flows");
  };

  if (subTab === "flows") {
    return (
      <div role="tabpanel" aria-label={tr("实时连接")} className="flex min-h-0 min-w-0 flex-1 flex-col">
        <ProxyFlowsTab
          snap={snap}
          compact={compact}
          flowQuery={flowQuery}
          onFlowQueryChange={setFlowQuery}
          onSubTabChange={onSubTabChange}
          onTerminateFlow={onTerminateFlow}
        />
      </div>
    );
  }

  if (subTab === "policy") {
    return (
      <div role="tabpanel" aria-label={tr("分流策略")} className="flex min-h-0 min-w-0 flex-1 flex-col">
        <ProxyPolicyTab
          snap={snap}
          compact={compact}
          totalRules={totalRules}
          busyAction={busyAction}
          onSubTabChange={onSubTabChange}
          onChangeMode={onChangeMode}
          onSelectProxy={onSelectProxy}
          onRunDelayTest={runDelayTest}
          onRunUpdateRules={runUpdateRules}
          onInspectFlows={inspectInFlows}
        />
      </div>
    );
  }

  return (
    <div role="tabpanel" aria-label={tr("全球流向")} className="flex min-h-0 min-w-0 flex-1 flex-col">
      <ProxyOverviewTab
        snap={snap}
        compact={compact}
        totalRules={totalRules}
        busyAction={busyAction}
        onSubTabChange={onSubTabChange}
        onChangeMode={onChangeMode}
        onRunDelayTest={() => runDelayTest()}
        onInspectFlows={inspectInFlows}
      />
    </div>
  );
}
