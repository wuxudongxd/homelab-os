import { tr } from "../../i18n/index.ts";
import React from "react";
import {
  IconCable as Cable,
  IconHome as Home,
  IconLaptop as Laptop,
  IconMinus as Minus,
  IconPlus as Plus,
  IconTv as Tv,
  IconWifi as Wifi,
} from "../../components/v5/KubaiIcons";
import type { NetworkSnapshot } from "../../types/network";
import { IspCarrierLogo } from "../../components/IspCarrierLogo";
import { HardwareGlyph as UnifiedHardwareGlyph } from "../../components/HardwareGlyph";
import { rateLabel, type TopoNode } from "./topologyGraph";

function TopologyNodeGlyph({
  kind,
  carrierId,
  ports,
  badge,
  badgeColor,
  badgeIcon,
  count,
}: {
  kind: TopoNode["kind"];
  carrierId?: string;
  ports?: NetworkSnapshot["ports"];
  badge?: string;
  badgeColor?: string;
  badgeIcon?: TopoNode["badgeIcon"];
  count?: number;
}) {
  if (kind === "ssid") {
    const col = badgeColor || "var(--u5-blue)";
    const renderIcon = () => {
      if (badgeIcon === "personal") return <Laptop size={12} strokeWidth={2.3} />;
      if (badgeIcon === "media") return <Tv size={12} strokeWidth={2.3} />;
      if (badgeIcon === "iot") return <Home size={12} strokeWidth={2.3} />;
      if (badgeIcon === "wired" || (badge && badge.includes(tr("有线")))) return <Cable size={12} strokeWidth={2.3} />;
      return <Wifi size={12} strokeWidth={2.4} />;
    };
    return (
      <div
        className="flex h-10 w-[108px] md:w-[168px] items-center justify-between gap-1 md:gap-2 rounded-[var(--u5-r-panel)] border bg-[var(--u5-surface)] px-1.5 md:px-2.5 shadow-xs transition-colors"
        style={{ borderColor: `color-mix(in srgb, ${col} 27%, transparent)` }}
      >
        <div className="flex min-w-0 items-center gap-1 md:gap-1.5">
          <span
            className="flex h-5 w-5 md:h-6 md:w-6 shrink-0 items-center justify-center rounded-full text-white"
            style={{ backgroundColor: col }}
          >
            {renderIcon()}
          </span>
          <span className="truncate whitespace-nowrap text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">{badge}</span>
        </div>
        {typeof count === "number" && (
          <span className="shrink-0 rounded-full bg-[var(--u5-subtle)] px-1 md:px-1.5 py-0.5 u5-mono text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink-2)]">
            {count}
          </span>
        )}
      </div>
    );
  }
  if (kind === "isp" && carrierId !== "telecom") return <IspCarrierLogo carrierId={carrierId} size={40} />;
  return <UnifiedHardwareGlyph kind={kind} ports={ports} size="md" />;
}

export function TopologyNodeOverlay({
  nodes,
  ports,
  collapsed,
  forceExpandSsids,
  narrow,
  orientation,
  zoom,
  spotlightId,
  spot,
  onToggleCollapse,
  onSpotlight,
  onSelectClient,
  onOpenHardware,
}: {
  nodes: TopoNode[];
  ports: NetworkSnapshot["ports"];
  collapsed: Record<string, boolean>;
  forceExpandSsids: boolean;
  narrow: boolean;
  orientation: "horizontal" | "vertical";
  zoom: number;
  spotlightId?: string | null;
  spot: { nodes: Set<string>; edges: Set<string>; chain: string[] } | null;
  onToggleCollapse: (key: string) => void;
  onSpotlight?: (clientId: string | null) => void;
  onSelectClient: (clientId: string) => void;
  onOpenHardware?: () => void;
}) {
  return (
    <>
      {nodes.map((node) => {
        const isSsidNode = node.kind === "ssid";
        const clickable = Boolean(node.clientId) || node.actionKind === "hardware" || (isSsidNode && !forceExpandSsids);
        const isIdle = (node.rxMbps ?? 0) + (node.txMbps ?? 0) <= 0.00005;
        const isCollapsed = node.collapsibleKey ? Boolean(collapsed[node.collapsibleKey]) : false;

        const junctionOffsetX = node.kind === "gateway" || node.kind === "router-be3600" ? 56 : isSsidNode ? (narrow ? 60 : 84) : 36;
        const jLeft = orientation === "horizontal" ? node.x + junctionOffsetX : node.x;
        const jTop = orientation === "horizontal" ? node.y - 14 : isSsidNode ? node.y + 44 : node.y + 68;

        return (
          <React.Fragment key={node.id}>
            <div
              style={{ left: node.x, top: node.y }}
              data-spot={spot ? (spot.nodes.has(node.id) ? "on" : "off") : undefined}
              className="observe-spot-node absolute -translate-x-1/2 -translate-y-1/2"
            >
              <button
                type="button"
                disabled={!clickable}
                onClick={() => {
                  if (isSsidNode && node.collapsibleKey) {
                    onToggleCollapse(node.collapsibleKey);
                  } else if (node.actionKind === "hardware" && onSpotlight) {
                    onSpotlight(spotlightId === node.clientId ? null : (node.clientId ?? node.id));
                  } else if (node.actionKind === "hardware" && onOpenHardware) {
                    onOpenHardware();
                  } else if (node.clientId && onSpotlight) {
                    onSpotlight(spotlightId === node.clientId ? null : node.clientId);
                  } else if (node.clientId) {
                    onSelectClient(node.clientId);
                  }
                }}
                aria-pressed={node.clientId && onSpotlight ? spotlightId === node.clientId : undefined}
                className={`group flex flex-col items-center text-center transition-transform ${
                  clickable ? "cursor-pointer hover:scale-105" : "cursor-default"
                }`}
              >
                <TopologyNodeGlyph
                  kind={node.kind}
                  carrierId={node.carrierId}
                  ports={node.kind === "gateway" || node.kind === "homelab-eq13" ? ports : undefined}
                  badge={
                    narrow
                      ? node.badge?.replace(/ (?:\(.*\)|IoT)$/, "").replace(tr("影音与音箱"), tr("影音音箱"))
                      : node.badge
                  }
                  badgeColor={node.badgeColor}
                  badgeIcon={node.badgeIcon}
                  count={node.collapsedCount}
                />
                {!isSsidNode && (
                  <span className="mt-1 inline-flex max-w-[116px] md:max-w-[152px] items-center justify-center gap-1 text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)] group-hover:text-[var(--u5-blue)]">
                    <span className="truncate whitespace-nowrap">
                      {narrow ? node.title.replace("Internet (WAN)", "WAN") : node.title}
                    </span>
                    {node.specialRole && (
                      <span
                        className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                          node.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-offline)]"
                        }`}
                      />
                    )}
                  </span>
                )}
                {!isSsidNode && node.subtitle && (
                  <span className="max-w-[112px] md:max-w-[132px] truncate whitespace-nowrap text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                    {node.subtitle}
                  </span>
                )}
                {node.specialRole ? (
                  <div className="mt-0.5 whitespace-nowrap u5-mono text-[length:var(--u5-fs-xs)]">
                    <span className={node.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}>
                      {node.online
                        ? typeof node.latencyMs === "number" && Number.isFinite(node.latencyMs)
                          ? `${Math.round(node.latencyMs)} ms`
                          : tr("在线")
                        : tr("离线")}
                    </span>
                  </div>
                ) : (
                  node.kind !== "isp" && node.kind !== "modem-ont" && (
                    <div className="mt-0.5 flex items-center gap-1 md:gap-1.5 whitespace-nowrap u5-mono text-[length:var(--u5-fs-xs)]">
                      <span className={isIdle ? "text-[var(--u5-ink-3)]/60" : "text-[var(--rate-up)]"}>
                        ↑{rateLabel(node.txMbps, narrow)}
                      </span>
                      <span className={isIdle ? "text-[var(--u5-ink-3)]/60" : "text-[var(--rate-down)]"}>
                        ↓{rateLabel(node.rxMbps, narrow)}
                      </span>
                    </div>
                  )
                )}
              </button>
            </div>

            {!forceExpandSsids && node.collapsibleKey && (
              <button
                type="button"
                onClick={() => onToggleCollapse(node.collapsibleKey!)}
                title={
                  isCollapsed
                    ? tr("展开 {0} ({1} 台)", node.title, node.collapsedCount ?? 0)
                    : tr("折叠 {0}", node.title)
                }
                style={{
                  left: jLeft,
                  top: jTop,
                  transform: `translate(-50%, -50%) scale(${Math.min(1.18, 1 / zoom)})`,
                }}
                className="absolute z-10 grid size-9 place-items-center rounded-full text-white hover:brightness-105"
              >
                <span className="grid size-[18px] place-items-center rounded-full bg-[var(--u5-blue)] text-white shadow-[0_2px_8px_color-mix(in_srgb,var(--u5-blue)_42%,transparent)]">
                  {isCollapsed ? <Plus size={11} strokeWidth={2.6} /> : <Minus size={11} strokeWidth={2.6} />}
                </span>
              </button>
            )}
          </React.Fragment>
        );
      })}
    </>
  );
}

export function TopologySpotlightBar({
  spotlightId,
  spot,
  onSelectClient,
  onOpenHardware,
  onDismiss,
}: {
  spotlightId: string;
  spot: { chain: string[] } | null;
  onSelectClient: (id: string) => void;
  onOpenHardware?: () => void;
  onDismiss?: () => void;
}) {
  const isHostSpotlight = spotlightId === "homelab-host";
  return (
    <div className="observe-spot-bar fixed inset-x-3 bottom-[90px] z-20 flex items-center gap-2 rounded-[var(--u5-r-modal)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)]/95 py-1.5 pl-3.5 pr-1.5 shadow-[0_0_3px_rgba(15,23,42,0.06)] backdrop-blur-sm md:inset-x-auto md:bottom-[68px] md:left-1/2 md:max-w-[560px] md:-translate-x-1/2 lg:bottom-5">
      <span className="min-w-0 flex-1 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink)]">
        {spot ? spot.chain.join(" / ") : tr("该设备不在当前拓扑视图")}
      </span>
      {spot && isHostSpotlight && onOpenHardware && (
        <button
          type="button"
          onClick={onOpenHardware}
          className="u5-btn u5-btn-ghost shrink-0 text-[var(--u5-blue)]"
        >
          {tr("查看硬件孪生")}
        </button>
      )}
      {spot && !isHostSpotlight && (
        <button
          type="button"
          onClick={() => onSelectClient(spotlightId)}
          className="u5-btn u5-btn-ghost shrink-0 text-[var(--u5-blue)]"
        >
          {tr("详情")}
        </button>
      )}
      <button
        type="button"
        onClick={onDismiss}
        className="u5-btn u5-btn-ghost shrink-0"
      >
        {tr("取消")}
      </button>
    </div>
  );
}
