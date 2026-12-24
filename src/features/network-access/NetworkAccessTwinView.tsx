import { useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { formatClock, isValidNum } from "../../lib/format.ts";
import { fetchNetworkAccess } from "../../engine/liveAdapter";
import { LiveRefresh, pollVisible } from "../../engine/visiblePolling";
import {
  IconChevronLeft,
  IconChevronRight,
  IconCloud,
  IconGlobe,
  IconNetwork,
  IconRefresh,
  IconRoute,
  IconShieldCheck,
} from "../../components/v5/KubaiIcons";
import type {
  NetworkAccessInspectTarget,
  NetworkAccessPayload,
  NetworkSnapshot,
} from "../../types/network";
import { NetworkAccessInspector } from "./NetworkAccessInspector";
import { NetworkAccessSvgCanvas } from "./NetworkAccessSvgCanvas";
import {
  DEFAULT_NODE_FOR_INSPECT,
  NODE_TO_INSPECT,
  buildFallbackAccess,
  getNonDerpPeers,
  pickBestDerp,
  resolveExposureSummary,
  spotlightSummaryText,
  summarizeRouterBandCounts,
  visitorPathText,
  type NetworkAccessNodeId,
  type NetworkAccessSpotlight,
} from "./networkAccessModel";
import "./network-access.css";

const POLL_INTERVAL_MS = 30_000;

interface NetworkAccessTwinViewProps {
  snap: NetworkSnapshot;
  initialInspect?: NetworkAccessInspectTarget | null;
  onOpenProxy?: () => void;
  onOpenHardware?: () => void;
}

interface SidebarProps {
  snap: NetworkSnapshot;
  access: NetworkAccessPayload;
  loaded: boolean;
  spotlight: NetworkAccessSpotlight;
  inspect: NetworkAccessInspectTarget;
  onSpotlightChange: (next: NetworkAccessSpotlight) => void;
  onSelectInspect: (target: NetworkAccessInspectTarget) => void;
}

function NetworkAccessSidebar({
  snap,
  access,
  loaded,
  spotlight,
  inspect,
  onSpotlightChange,
  onSelectInspect,
}: SidebarProps) {
  const peersCount = useMemo(() => getNonDerpPeers(access.tailscale.peers).length, [access.tailscale.peers]);
  const bestDerp = useMemo(() => pickBestDerp(access), [access]);
  const bandCounts = useMemo(() => summarizeRouterBandCounts(snap), [snap]);
  const exposure = useMemo(() => resolveExposureSummary(snap, access), [snap, access]);
  const routeCount = access.caddy.totalRoutes || access.caddy.routes.length;

  const spotlightItems: ReadonlyArray<{
    id: NetworkAccessSpotlight;
    label: string;
    dotCls: string;
  }> = [
    { id: "all", label: tr("全部链路"), dotCls: "na-side-dot-all" },
    { id: "lan", label: tr("家庭内网直连"), dotCls: "na-side-dot-lan" },
    { id: "tailscale", label: tr("异地 Tailscale 远程"), dotCls: "na-side-dot-ts" },
    { id: "outbound", label: tr("NAS 代理出站"), dotCls: "na-side-dot-out" },
  ];

  const inspectItems: ReadonlyArray<{
    id: NetworkAccessInspectTarget;
    label: string;
    meta: string;
    icon: React.ReactNode;
  }> = [
    {
      id: "tailscale",
      label: tr("Tailscale 网关"),
      meta: String(peersCount),
      icon: <IconNetwork size={14} />,
    },
    {
      id: "derp",
      label: tr("DERP 与 NAT"),
      meta: loaded && isValidNum(bestDerp.latencyMs) ? `${Math.round(bestDerp.latencyMs)}ms` : "—",
      icon: <IconCloud size={14} />,
    },
    {
      id: "gateway",
      label: tr("Caddy 与 SSO"),
      meta: loaded ? String(routeCount) : "—",
      icon: <IconShieldCheck size={14} />,
    },
    {
      id: "router",
      label: tr("光猫与主路由"),
      meta: String(bandCounts.total),
      icon: <IconRoute size={14} />,
    },
    {
      id: "mihomo",
      label: tr("代理出站"),
      meta: isValidNum(snap.mihomo.activeConnections) ? String(snap.mihomo.activeConnections) : "—",
      icon: <IconGlobe size={14} />,
    },
  ];

  const exposureLabel = !loaded
    ? "—"
    : exposure.wanIsPrivate
      ? isValidNum(exposure.portForwards) && exposure.portForwards > 0
        ? tr("NAT 后 ({0} 转发)", exposure.portForwards)
        : tr("光猫 NAT 后")
      : String(exposure.publicExposed);

  return (
    <aside className="na-sidebar u5-pane-scroll" aria-label={tr("路径筛选与节点导航")}>
      <div className="na-side-group">
        <div className="na-side-heading">{tr("流量路径聚光灯")}</div>
        {spotlightItems.map((item) => (
          <button
            key={item.id}
            type="button"
            onClick={() => onSpotlightChange(item.id)}
            className={`u5-side-item ${spotlight === item.id ? "active" : ""}`}
            aria-pressed={spotlight === item.id}
          >
            <span className={`na-side-dot ${item.dotCls}`} aria-hidden="true" />
            <span className="truncate">{item.label}</span>
          </button>
        ))}
      </div>

      <div className="na-side-group">
        <div className="na-side-heading">{tr("节点检视")}</div>
        {inspectItems.map((item) => (
          <button
            key={item.id}
            type="button"
            onClick={() => onSelectInspect(item.id)}
            className={`u5-side-item ${inspect === item.id ? "active" : ""}`}
            aria-pressed={inspect === item.id}
          >
            {item.icon}
            <span className="truncate">{item.label}</span>
            <span className="na-side-meta">{item.meta}</span>
          </button>
        ))}
      </div>

      <div className="na-side-boundary">
        <div className="na-side-heading !px-0">{tr("安全边界")}</div>
        <div className="na-boundary-row">
          <span>{tr("公网暴露")}</span>
          <span
            className={`na-boundary-val ${loaded && exposure.publicExposed === 0 ? "na-boundary-val-ok" : ""}`}
          >
            {exposureLabel}
          </span>
        </div>
        <div className="na-boundary-row">
          <span>{tr("子网路由")}</span>
          <span className="na-boundary-val">
            {!loaded ? "—" : access.architecture.subnetRouting ? tr("已开启") : tr("已关闭")}
          </span>
        </div>
        <div className="na-boundary-row">
          <span>{tr("网关认证")}</span>
          <span className="na-boundary-val">
            {!loaded ? "—" : access.authelia.running ? "Authelia" : tr("未运行")}
          </span>
        </div>
        <div className="na-visitor-chip">
          <span
            className={`na-side-dot ${
              access.visitor.via === "tailscale"
                ? "na-side-dot-ts"
                : access.visitor.via === "lan"
                  ? "na-side-dot-lan"
                  : "na-side-dot-all"
            }`}
            aria-hidden="true"
          />
          <span className="truncate">{loaded ? visitorPathText(access.visitor.via) : "—"}</span>
        </div>
      </div>
    </aside>
  );
}

export function NetworkAccessTwinView({
  snap,
  initialInspect = null,
  onOpenProxy,
  onOpenHardware,
}: NetworkAccessTwinViewProps) {
  const live = useContext(LiveRefresh);
  const [payload, setPayload] = useState<NetworkAccessPayload | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const [spotlight, setSpotlight] = useState<NetworkAccessSpotlight>("all");
  const [inspect, setInspect] = useState<NetworkAccessInspectTarget>(initialInspect ?? "tailscale");
  const [selectedNode, setSelectedNode] = useState<NetworkAccessNodeId>(
    DEFAULT_NODE_FOR_INSPECT[initialInspect ?? "tailscale"],
  );
  const [inspectorOpen, setInspectorOpen] = useState(true);
  const ctrlRef = useRef<AbortController | null>(null);

  useEffect(() => {
    if (!initialInspect) return;
    setInspect(initialInspect);
    setSelectedNode(DEFAULT_NODE_FOR_INSPECT[initialInspect]);
    setInspectorOpen(true);
  }, [initialInspect]);

  const loadAccess = useCallback(async (silent: boolean) => {
    ctrlRef.current?.abort();
    const ctrl = new AbortController();
    ctrlRef.current = ctrl;
    if (!silent) setRefreshing(true);
    try {
      const data = await fetchNetworkAccess(ctrl.signal);
      if (!ctrl.signal.aborted && data) setPayload(data);
    } finally {
      if (ctrlRef.current === ctrl) ctrlRef.current = null;
      if (!silent) setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    return pollVisible(
      (silent) => loadAccess(silent),
      () => {
        ctrlRef.current?.abort();
        ctrlRef.current = null;
      },
      POLL_INTERVAL_MS,
      live,
    );
  }, [loadAccess, live]);

  const loaded = payload !== null;
  const access = useMemo(
    () => payload ?? buildFallbackAccess(snap),
    [payload, snap],
  );

  const handleSelectInspect = useCallback((target: NetworkAccessInspectTarget) => {
    setInspect(target);
    setSelectedNode(DEFAULT_NODE_FOR_INSPECT[target]);
    setInspectorOpen(true);
  }, []);

  const handleSelectNode = useCallback((nodeId: NetworkAccessNodeId) => {
    setSelectedNode(nodeId);
    setInspect(NODE_TO_INSPECT[nodeId]);
    setInspectorOpen(true);
  }, []);

  const updatedLabel = loaded && access.updatedAt > 0 ? formatClock(access.updatedAt * 1000) : "—";

  return (
    <div className="na-shell">
      <NetworkAccessSidebar
        snap={snap}
        access={access}
        loaded={loaded}
        spotlight={spotlight}
        inspect={inspect}
        onSpotlightChange={setSpotlight}
        onSelectInspect={handleSelectInspect}
      />

      <div className="na-center">
        <div className="na-toolbar">
          <div className="na-toolbar-left">
            <span className="na-toolbar-summary">{spotlightSummaryText(spotlight)}</span>
          </div>
          <div className="na-toolbar-right">
            <span className="na-updated">{tr("更新 {0}", updatedLabel)}</span>
            <button
              type="button"
              onClick={() => void loadAccess(false)}
              disabled={refreshing}
              className="u5-btn u5-btn-ghost u5-btn-icon"
              aria-label={tr("刷新网络接入状态")}
              title={tr("刷新网络接入状态")}
            >
              <IconRefresh size={14} className={refreshing ? "animate-spin" : ""} />
            </button>
            <button
              type="button"
              onClick={() => setInspectorOpen((v) => !v)}
              className="u5-btn u5-btn-secondary"
              aria-expanded={inspectorOpen}
            >
              {inspectorOpen ? <IconChevronRight size={14} /> : <IconChevronLeft size={14} />}
              <span>{inspectorOpen ? tr("收起检视") : tr("展开检视")}</span>
            </button>
          </div>
        </div>

        <div className="na-canvas-stage">
          <NetworkAccessSvgCanvas
            snap={snap}
            access={access}
            loaded={loaded}
            spotlight={spotlight}
            selectedNode={selectedNode}
            onSelectNode={handleSelectNode}
          />
        </div>
      </div>

      {inspectorOpen && (
        <NetworkAccessInspector
          snap={snap}
          access={access}
          loaded={loaded}
          target={inspect}
          onSwitchInspect={handleSelectInspect}
          onClose={() => setInspectorOpen(false)}
          onOpenProxy={onOpenProxy}
          onOpenHardware={onOpenHardware}
        />
      )}
    </div>
  );
}
