import { tr } from "../../i18n/index.ts";
import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import { IconArrowUpRight as ArrowUpRight, IconSearch as Search } from "./KubaiIcons";
import type {
  ClientDevice,
  GatewayRouterTelemetry,
  NetworkAccessInspectTarget,
  NetworkSnapshot,
  PlatformCapabilities,
} from "../../types/network";
import {
  getVisiblePolicyTabs,
  hasDevicePolicyRules,
  resolveCapabilities,
  resolvePolicyTab,
} from "../../engine/capabilities";
import { useCompactLayout } from "../../hooks/useCompactLayout";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { fetchZoneFirewall, type ZoneFirewallRule } from "../../engine/policy6Api";
import { HardwareGlyph } from "../HardwareGlyph";
import { isInfrastructureClient } from "../../lib/clientGuards";
import { DevicePauseControls } from "../control/DevicePauseControls";
import { useControlStatus } from "../control/controlHooks";
import { deviceControl, deviceControlState, formatRemaining, modeLabel } from "../control/controlModel";
import { MobileGlassHeader, OutlineSeg } from "./UniFiPrimitives";
import { useDevicePolicies } from "./DevicePolicyEditor";
import {
  buildDeviceEntries,
  summarizeCell,
  zoneState,
  type PolicySubTab,
} from "../../features/policy/policyHelpers";
import { ZoneMatrixTab } from "../../features/policy/ZoneMatrixTab";
import { UnifiedPolicyTab } from "../../features/policy/UnifiedPolicyTab";
import { DevicePolicyTab } from "../../features/policy/DevicePolicyTab";

export type { PolicySubTab };
export { summarizeCell, zoneState };

const selectPolicySlice = (s: TelemetryState) => ({
  platformMode: s.snap.platformMode,
  capabilities: s.snap.capabilities,
  gatewayRouter: s.snap.gatewayRouter,
  router: s.snap.router,
  apNodes: s.snap.apNodes,
  specialNodes: s.snap.specialNodes,
  clients: s.snap.clients,
  firewallRules: s.snap.firewallRules,
});

function DevicePauseOnlyTab({
  compact,
  mobilePolicyNav,
  clients,
  caps,
  gatewayRouter,
  infraSnap,
  selectedMac,
  onSelectMac,
  onOpenNetworkAccess,
}: {
  compact: boolean;
  mobilePolicyNav: ReactNode;
  clients: ClientDevice[];
  caps: PlatformCapabilities;
  gatewayRouter?: GatewayRouterTelemetry;
  infraSnap: Pick<NetworkSnapshot, "router" | "gatewayRouter" | "apNodes" | "specialNodes">;
  selectedMac: string;
  onSelectMac: (mac: string) => void;
  onOpenNetworkAccess?: (inspect?: NetworkAccessInspectTarget) => void;
}) {
  const control = useControlStatus();
  const [search, setSearch] = useState("");

  const sortedClients = useMemo(() => {
    const q = search.trim().toLowerCase();
    return [...clients]
      .filter((c) => {
        if (!c.mac) return false;
        if (isInfrastructureClient(c, infraSnap)) return false;
        if (!q) return true;
        return (
          (c.alias || c.name).toLowerCase().includes(q) ||
          c.ip.toLowerCase().includes(q) ||
          c.mac.toLowerCase().includes(q) ||
          (c.haRoom || "").toLowerCase().includes(q)
        );
      })
      .sort((a, b) => {
        const pa = Boolean(a.internetPaused || deviceControlState(control, a.mac));
        const pb = Boolean(b.internetPaused || deviceControlState(control, b.mac));
        if (pa !== pb) return pa ? -1 : 1;
        if (a.online !== b.online) return a.online ? -1 : 1;
        return (a.alias || a.name).localeCompare(b.alias || b.name, "zh-CN");
      });
  }, [clients, control, infraSnap, search]);

  const activeClient =
    sortedClients.find((c) => c.mac.toUpperCase() === selectedMac.toUpperCase()) ?? sortedClients[0] ?? null;
  const pausedDevices = control?.devices ?? [];

  const exposureItems: Array<{ label: string; value: string; tone?: string }> = [];
  if (gatewayRouter) {
    exposureItems.push({
      label: tr("端口转发"),
      value: typeof gatewayRouter.portForwards === "number" ? tr("{0} 条", gatewayRouter.portForwards) : "—",
    });
    if (typeof gatewayRouter.upnpEnabled === "boolean") {
      exposureItems.push({
        label: "UPnP",
        value: gatewayRouter.upnpEnabled ? tr("已开启") : tr("已关闭"),
        tone: gatewayRouter.upnpEnabled ? "text-[var(--u5-warn)]" : "text-[var(--u5-ok)]",
      });
    }
    if (typeof gatewayRouter.dmzEnabled === "boolean") {
      exposureItems.push({
        label: "DMZ",
        value: gatewayRouter.dmzEnabled ? tr("已开启") : tr("已关闭"),
        tone: gatewayRouter.dmzEnabled ? "text-[var(--u5-bad)]" : "text-[var(--u5-ok)]",
      });
    }
  }
  const exposureGridCls =
    exposureItems.length >= 3 ? "grid-cols-3" : exposureItems.length === 2 ? "grid-cols-2" : "grid-cols-1";

  const exposureCard =
    (caps.portForwardsRead || caps.upnpRead) && gatewayRouter ? (
      <section className="u5-m-card flex flex-col gap-2.5 p-4 md:border md:border-[var(--u5-hairline)] md:shadow-none">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
              {tr("主路由端口与暴露摘要")}
            </span>
            {gatewayRouter.wanIsPrivate === true && (
              <span className="u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
                {tr("光猫 NAT 后")}
              </span>
            )}
          </div>
          <div className="flex items-center gap-2.5">
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {gatewayRouter.model || gatewayRouter.name}
            </span>
            {onOpenNetworkAccess && (
              <button
                type="button"
                onClick={() => onOpenNetworkAccess("gateway")}
                className="inline-flex items-center gap-0.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline"
              >
                <span>{tr("网络与远程")}</span>
                <ArrowUpRight size={12} />
              </button>
            )}
          </div>
        </div>
        <div className={`grid ${exposureGridCls} gap-3 text-[length:var(--u5-fs-sm)]`}>
          {exposureItems.map((item) => (
            <div key={item.label} className="min-w-0">
              <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{item.label}</div>
              <div className={`u5-mono mt-0.5 font-semibold ${item.tone ?? "text-[var(--u5-ink)]"}`}>
                {item.value}
              </div>
            </div>
          ))}
        </div>
      </section>
    ) : null;

  const gatewayAccessLink = onOpenNetworkAccess ? (
    <section className="u5-m-card flex flex-wrap items-center justify-between gap-3 p-4 md:border md:border-[var(--u5-hairline)] md:shadow-none">
      <span className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
        {tr("HTTPS 网关与远程访问")}
      </span>
      <button
        type="button"
        onClick={() => onOpenNetworkAccess("gateway")}
        className="u5-btn u5-btn-secondary"
      >
        <span>{tr("前往网络与远程")}</span>
        <ArrowUpRight size={13} />
      </button>
    </section>
  ) : null;

  const controlDetail = activeClient ? (
    <section className="u5-m-card u5-detail-card flex w-full max-w-[740px] flex-col gap-3 p-4 md:border md:border-[var(--u5-hairline)] md:p-5 md:shadow-none">
      <div className="flex min-w-0 items-center gap-3">
        <HardwareGlyph kind={activeClient.kind} size="sm" />
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="truncate text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
              {activeClient.alias || activeClient.name}
            </span>
            {activeClient.familyProtected && (
              <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
                {tr("家人保护")}
              </span>
            )}
          </div>
          <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {[activeClient.ip || "—", activeClient.mac, activeClient.haRoom].filter(Boolean).join(" / ")}
          </div>
        </div>
        <span className={`u5-mono shrink-0 text-[length:var(--u5-fs-xs)] ${activeClient.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}>
          {activeClient.online ? tr("在线") : tr("离线")}
        </span>
      </div>
      <div className="border-t border-[var(--u5-hairline)]">
        <DevicePauseControls
          key={activeClient.mac}
          mac={activeClient.mac}
          name={activeClient.alias || activeClient.name}
          wired={activeClient.band === "wired"}
          pauseEnabled={caps.devicePause}
          familyProtected={activeClient.familyProtected}
        />
      </div>
    </section>
  ) : (
    <p role="status" className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
      {tr("暂无可选终端")}
    </p>
  );

  const clientList = (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-y-contain divide-y divide-[var(--u5-hairline)]">
      {sortedClients.map((c) => {
        const entry = deviceControl(control, c.mac);
        const active = activeClient?.mac.toUpperCase() === c.mac.toUpperCase();
        return (
          <button
            key={c.mac}
            type="button"
            onClick={() => onSelectMac(c.mac.toUpperCase())}
            className={`flex min-h-[52px] w-full items-center justify-between gap-2.5 px-3 py-2 text-left transition ${
              active ? "bg-[var(--u5-selected)]" : "hover:bg-[var(--u5-hover)]"
            }`}
          >
            <div className="flex min-w-0 flex-1 items-center gap-2.5">
              <HardwareGlyph kind={c.kind} size="xs" />
              <div className="min-w-0 flex-1">
                <div className={`truncate text-[length:var(--u5-fs-sm)] font-medium ${active ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink)]"}`}>
                  {c.alias || c.name}
                </div>
                <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {entry
                    ? `${modeLabel(entry.mode)} / ${formatRemaining(entry.remainingSec)}`
                    : c.ip || c.mac}
                </div>
              </div>
            </div>
            {entry ? (
              <span className="u5-badge shrink-0 bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]">
                {tr("已暂停")}
              </span>
            ) : c.online ? (
              <span aria-label={tr("在线")} className="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--u5-ok)]" />
            ) : (
              <span className="shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("离线")}</span>
            )}
          </button>
        );
      })}
      {sortedClients.length === 0 && (
        <div className="px-4 py-8 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {tr("未找到匹配终端")}
        </div>
      )}
    </div>
  );

  if (compact) {
    return (
      <div className="flex min-w-0 flex-col gap-4 px-4 py-4">
        {mobilePolicyNav}
        {controlDetail}
        {exposureCard}
        {gatewayAccessLink}
        <section className="u5-m-card flex flex-col gap-2 overflow-hidden p-3">
          <div className="flex items-center justify-between px-1">
            <span className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{tr("终端列表")}</span>
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("已暂停 {0} 台", pausedDevices.length)}
            </span>
          </div>
          <div className="u5-search u5-search-raised w-full">
            <Search size={14} />
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={tr("搜索设备名称或 IP")}
              aria-label={tr("搜索设备名称或 IP")}
            />
          </div>
          <div className="max-h-[320px] overflow-y-auto">{clientList}</div>
        </section>
      </div>
    );
  }

  return (
    <div className="grid min-h-0 flex-1 grid-cols-[284px_minmax(0,1fr)] overflow-hidden bg-[var(--u5-canvas)]">
      <aside className="u5-sticky-rail flex min-h-0 flex-col gap-3 !overflow-hidden border-r border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
        <div className="flex items-center justify-between px-0.5">
          <span className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{tr("设备上网管控")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("已暂停 {0} 台", pausedDevices.length)}
          </span>
        </div>
        <div className="u5-search w-full">
          <Search size={14} />
          <input
            type="search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder={tr("搜索设备名称或 IP")}
            aria-label={tr("搜索设备名称或 IP")}
          />
        </div>
        <div className="-mx-4 flex min-h-0 flex-1 flex-col">{clientList}</div>
      </aside>
      <div className="u5-pane-scroll flex min-h-0 min-w-0 flex-col items-start gap-4 px-6 py-5">
        {controlDetail}
        {exposureCard && <div className="w-full max-w-[740px]">{exposureCard}</div>}
        {gatewayAccessLink && <div className="w-full max-w-[740px]">{gatewayAccessLink}</div>}
      </div>
    </div>
  );
}

interface PolicyV5Props {
  snap?: NetworkSnapshot;
  subTab: PolicySubTab;
  initialMac?: string;
  onSubTabChange: (tab: PolicySubTab) => void;
  onOpenNetworkAccess?: (inspect?: NetworkAccessInspectTarget) => void;
}

export function PolicyV5({ snap, subTab, initialMac = "", onSubTabChange, onOpenNetworkAccess }: PolicyV5Props) {
  const storeSlice = useTelemetrySlice(selectPolicySlice, shallowEqual);
  const caps = resolveCapabilities(snap ?? storeSlice);
  const clients = snap ? snap.clients : storeSlice.clients;
  const gatewayRouter = snap ? snap.gatewayRouter : storeSlice.gatewayRouter;
  const infraSnap = useMemo(
    () => ({
      router: snap ? snap.router : storeSlice.router,
      gatewayRouter,
      apNodes: snap ? snap.apNodes : storeSlice.apNodes,
      specialNodes: snap ? snap.specialNodes : storeSlice.specialNodes,
    }),
    [snap, storeSlice.router, gatewayRouter, storeSlice.apNodes, storeSlice.specialNodes],
  );
  const compact = useCompactLayout();
  const [zoneRead, setZoneRead] = useState<"loading" | "ok" | "failed">("loading");
  const [zoneRules, setZoneRules] = useState<ZoneFirewallRule[]>([]);
  const [iotCount, setIotCount] = useState(0);
  const [selectedMac, setSelectedMac] = useState(() => initialMac.toUpperCase());

  const supportsDeviceRules = hasDevicePolicyRules(caps);
  const visibleTabs = useMemo(() => getVisiblePolicyTabs(caps), [caps]);
  const effectiveSubTab = resolvePolicyTab(subTab, caps);

  const source = useDevicePolicies(supportsDeviceRules && effectiveSubTab !== "zones");
  const devPolicies = useMemo(() => source.data?.devices ?? [], [source.data]);

  const loadZones = useCallback(async (signal?: AbortSignal) => {
    const z = await fetchZoneFirewall(signal);
    if (signal?.aborted) return;
    if (z && Array.isArray(z.rules)) {
      setZoneRead("ok");
      setZoneRules(z.rules);
      setIotCount(z.iotCount);
    } else {
      setZoneRead("failed");
    }
  }, []);

  useEffect(() => {
    if (!caps.zoneFirewall) return;
    const ctl = new AbortController();
    void loadZones(ctl.signal);
    return () => ctl.abort();
  }, [caps.zoneFirewall, loadZones]);

  const deviceEntries = useMemo(
    () => buildDeviceEntries(clients, devPolicies),
    [clients, devPolicies],
  );

  useEffect(() => {
    if (effectiveSubTab !== "device" || !source.data || !deviceEntries.length) return;
    if (!selectedMac) setSelectedMac(deviceEntries[0].mac);
  }, [deviceEntries, effectiveSubTab, selectedMac, source.data]);

  const mobilePolicyNav = compact ? (
    <div className="flex flex-col gap-3">
      <MobileGlassHeader
        title={supportsDeviceRules || caps.zoneFirewall ? tr("安全与管控") : tr("设备上网管控")}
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
      {visibleTabs.length > 1 && (
        <OutlineSeg
          ariaLabel={tr("策略页面切换")}
          value={effectiveSubTab}
          onChange={onSubTabChange}
          options={visibleTabs.map((t) => ({
            id: t.id,
            label:
              t.id === "zones"
                ? tr("安全域")
                : t.id === "unified"
                  ? tr("策略总览")
                  : tr("终端限速"),
          }))}
        />
      )}
    </div>
  ) : null;

  if (!supportsDeviceRules && !caps.zoneFirewall) {
    return (
      <div role="tabpanel" aria-label={tr("设备上网管控")} className="flex min-h-0 flex-1 flex-col">
        <DevicePauseOnlyTab
          compact={compact}
          mobilePolicyNav={mobilePolicyNav}
          clients={clients}
          caps={caps}
          gatewayRouter={gatewayRouter}
          infraSnap={infraSnap}
          selectedMac={selectedMac}
          onSelectMac={setSelectedMac}
          onOpenNetworkAccess={onOpenNetworkAccess}
        />
      </div>
    );
  }

  if (effectiveSubTab === "zones" && zoneRead !== "ok") {
    return (
      <div role="tabpanel" aria-label={tr("安全域矩阵")} className="flex min-h-0 flex-1 flex-col">
        <div role="status" className="u5-page text-[length:var(--u5-fs-base)] text-[var(--u5-ink-2)]">
          {zoneRead === "loading" ? tr("正在读取安全域…") : tr("安全域状态未知，请刷新重试")}
        </div>
      </div>
    );
  }

  if (effectiveSubTab === "zones") {
    return (
      <div role="tabpanel" aria-label={tr("安全域矩阵")} className="w-full">
        <ZoneMatrixTab
          compact={compact}
          mobilePolicyNav={mobilePolicyNav}
          zoneRules={zoneRules}
          iotCount={iotCount}
          onZoneRulesChange={setZoneRules}
        />
      </div>
    );
  }

  if (effectiveSubTab === "unified") {
    return (
      <div role="tabpanel" aria-label={tr("策略总表")} className="w-full">
        <UnifiedPolicyTab
          compact={compact}
          mobilePolicyNav={mobilePolicyNav}
          zoneRead={zoneRead}
          zoneRules={zoneRules}
          devPolicies={devPolicies}
          source={source}
        />
      </div>
    );
  }

  return (
    <div role="tabpanel" aria-label={tr("设备限速")} className="flex min-h-0 flex-1 flex-col">
      <DevicePolicyTab
        compact={compact}
        mobilePolicyNav={mobilePolicyNav}
        deviceEntries={deviceEntries}
        devPolicies={devPolicies}
        selectedMac={selectedMac}
        onSelectMac={setSelectedMac}
        source={source}
      />
    </div>
  );
}
