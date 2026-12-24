import { tr } from "../../i18n/index.ts";
import {
  IconChevronRight as ChevronRight,
  IconCloud as Cloud,
  IconCode as Code2,
  IconGamepad as Gamepad2,
  IconGlobe as Globe,
  IconHome as Home,
  IconMessages as MessagesSquare,
  IconPlay as Play,
  IconServer as Server,
} from "../../components/v5/KubaiIcons";
import type {
  NetworkAccessInspectTarget,
  NetworkAccessPayload,
  NetworkSnapshot,
  SnapshotFreshness,
} from "../../types/network";
import type { PingProbeItem } from "../../engine/policy6Api";
import { isDualNodeMode, isFnosMode, resolveCapabilities } from "../../engine/capabilities";
import { dataVolumes } from "../../engine/liveAdapter";
import { IspCarrierLogo } from "../../components/IspCarrierLogo";
import { HardwareGlyph } from "../../components/HardwareGlyph";
import { ChassisThumbnailSwitch } from "../../components/ChassisTwinSwitch";
import { CapsuleSeg, DualAreaChart, VendorLatencyGrid, fmtGb, fmtMbps, fmtUptimeZh } from "../../components/v5/UniFiPrimitives";

export interface OverviewChartSeries {
  down: number[];
  up: number[];
  labels: string[];
  span: string;
}

export interface LiveAppItem {
  id: string;
  label: string;
  color: string;
  conns: number;
}

export function FreshnessBadge({ freshness }: { freshness: SnapshotFreshness }) {
  if (freshness !== "paused" && freshness !== "stale") return null;
  const isStale = freshness === "stale";
  return (
    <span
      role="status"
      aria-live="polite"
      className={`u5-badge ${
        isStale
          ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
          : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
      }`}
    >
      <span
        className={`h-1.5 w-1.5 rounded-full ${
          isStale ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ink-3)]"
        }`}
      />
      <span>{isStale ? tr("数据已过期") : tr("已暂停")}</span>
    </span>
  );
}

export function SmartCategoryIcon({ id, label }: { id: string; label: string }) {
  const hay = `${id} ${label}`.toLowerCase();
  const cls = "shrink-0 text-[var(--u5-ink-2)]";
  if (hay.includes("ai") || hay.includes("llm") || hay.includes("gpt") || hay.includes("claude")) {
    return <MessagesSquare size={13} className={cls} />;
  }
  if (hay.includes("云") || hay.includes("办公") || hay.includes("cloud") || hay.includes("apple") || hay.includes("microsoft")) {
    return <Cloud size={13} className={cls} />;
  }
  if (hay.includes("家居") || hay.includes("iot") || hay.includes("home") || hay.includes("米家")) {
    return <Home size={13} className={cls} />;
  }
  if (hay.includes("自建") || hay.includes("内网") || hay.includes("nas") || hay.includes("server") || hay.includes("lan")) {
    return <Server size={13} className={cls} />;
  }
  if (hay.includes("视频") || hay.includes("流媒体") || hay.includes("media") || hay.includes("video") || hay.includes("youtube")) {
    return <Play size={13} className={cls} />;
  }
  if (hay.includes("游戏") || hay.includes("game") || hay.includes("steam")) {
    return <Gamepad2 size={13} className={cls} />;
  }
  if (hay.includes("开发") || hay.includes("代码") || hay.includes("github") || hay.includes("dev")) {
    return <Code2 size={13} className={cls} />;
  }
  return <Globe size={13} className={cls} />;
}

export function IspHealthBar({
  timeline,
  emptyTone = "subtle",
}: {
  timeline: NetworkSnapshot["ispTimeline"];
  emptyTone?: "subtle" | "ok";
}) {
  if (timeline.length === 0) {
    return (
      <div
        className={`h-[6px] w-full rounded-full ${
          emptyTone === "ok" ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-subtle)]"
        }`}
      />
    );
  }
  return (
    <div className="flex h-[6px] gap-[1.5px] overflow-hidden rounded-full">
      {timeline.map((slot, idx) => {
        const color =
          slot.status === "outage"
            ? "var(--u5-bad)"
            : slot.status === "degraded"
              ? "var(--u5-warn)"
              : slot.status === "minor"
                ? "var(--u5-ok-soft)"
                : slot.status === "unknown"
                  ? "var(--u5-border)"
                  : "var(--u5-ok)";
        const tip =
          slot.status === "unknown"
            ? tr("{0} 无采样", slot.hourLabel)
            : slot.status === "outage"
              ? slot.offlineSamples != null && slot.samples != null
                ? tr("{0} 线路故障 (离线 {1}/{2})", slot.hourLabel, slot.offlineSamples, slot.samples)
                : tr("{0} 线路故障", slot.hourLabel)
              : slot.status === "degraded"
                ? slot.offlineSamples
                  ? tr("{0} 线路波动 (离线 {1}/{2})", slot.hourLabel, slot.offlineSamples, slot.samples ?? "—")
                  : tr("{0} 延迟偏高 (峰值 {1}ms)", slot.hourLabel, slot.latencyMs)
                : slot.status === "minor"
                  ? tr("{0} 瞬断 {1} 次 (峰值 {2}ms)", slot.hourLabel, slot.offlineSamples ?? 1, slot.latencyMs)
                  : tr("{0} 正常 (峰值 {1}ms)", slot.hourLabel, slot.latencyMs);
        return <div key={idx} className="flex-1" title={tip} style={{ background: color }} />;
      })}
    </div>
  );
}

function formatPeakMbps(val: number): string {
  if (!Number.isFinite(val) || val < 0) return "—";
  if (val === 0) return "0 Mbps";
  if (val >= 1000) return `${(val / 1000).toFixed(2)} Gbps`;
  if (val >= 100) return `${val.toFixed(0)} Mbps`;
  if (val >= 1) return `${val.toFixed(1)} Mbps`;
  return `${Math.round(val * 1000)} Kbps`;
}

export function OverviewThroughputPanel({
  snap,
  chartSeries,
  total24hGb,
}: {
  snap: NetworkSnapshot;
  chartSeries: OverviewChartSeries;
  total24hGb: number;
}) {
  let maxUp = -1;
  for (const v of chartSeries.up) {
    if (Number.isFinite(v) && v >= 0 && v > maxUp) maxUp = v;
  }
  let maxDown = -1;
  for (const v of chartSeries.down) {
    if (Number.isFinite(v) && v >= 0 && v > maxDown) maxDown = v;
  }
  const hasPeak = maxUp >= 0 || maxDown >= 0;

  return (
    <section className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-3">
          <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("互联网实时吞吐")}</span>
          <FreshnessBadge freshness={snap.freshness} />
          <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
            {tr("24 小时总计")}{" "}<strong className="font-medium text-[var(--u5-ink)]">{fmtGb(total24hGb)}</strong>
          </span>
          <span className="u5-mono inline-flex items-center gap-3 text-[length:var(--u5-fs-sm)] font-medium">
            <span className="text-[var(--rate-up)]">↑ {fmtMbps(snap.router.wan1UpMbps)}</span>
            <span className="text-[var(--rate-down)]">↓ {fmtMbps(snap.router.wan1DownMbps)}</span>
          </span>
        </div>
        <div className="u5-mono flex flex-wrap items-center gap-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {hasPeak && (
            <span className="whitespace-nowrap">
              {tr("峰值 ↑ {0} / ↓ {1}", formatPeakMbps(maxUp), formatPeakMbps(maxDown))}
            </span>
          )}
          {chartSeries.span && <span className="whitespace-nowrap">{chartSeries.span}</span>}
        </div>
      </div>
      <div className="[&_.u5-mono>span:last-child>span:not(:last-child)]:!hidden">
        <DualAreaChart
          downSeries={chartSeries.down}
          upSeries={chartSeries.up}
          xLabels={chartSeries.labels}
          height={244}
        />
      </div>
    </section>
  );
}

export interface OverviewWanSidebarProps {
  snap: NetworkSnapshot;
  sidebarTab: "wan1" | "tailscale";
  onSidebarTabChange: (tab: "wan1" | "tailscale") => void;
  pings: PingProbeItem[] | null;
  networkAccess?: NetworkAccessPayload | null;
  upPorts: number;
  onlineCount: number;
  runningDocker: number;
  total24hGb: number;
  proxySharePct: number;
  usLatency: number | undefined;
  liveApps: LiveAppItem[];
  nvmeDrive: NetworkSnapshot["storage"][number] | undefined;
  sataDrive: NetworkSnapshot["storage"][number] | undefined;
  onOpenHardware: () => void;
  onOpenRadio: () => void;
  onOpenClients: () => void;
  onOpenDocker: () => void;
  onOpenProxy: () => void;
  onOpenSpeed: () => void;
  onOpenDrive: () => void;
  onOpenEvents: () => void;
  onOpenNetworkAccess?: (inspect?: NetworkAccessInspectTarget) => void;
}

function OverviewTailscaleTab({
  snap,
  networkAccess,
  fnosMode,
  onOpenNetworkAccess,
}: {
  snap: NetworkSnapshot;
  networkAccess?: NetworkAccessPayload | null;
  fnosMode: boolean;
  onOpenNetworkAccess?: (inspect?: NetworkAccessInspectTarget) => void;
}) {
  const gatewayOnly = fnosMode || Boolean(networkAccess && !networkAccess.architecture.subnetRouting);
  const tsOnline = networkAccess ? networkAccess.tailscale.online : snap.tailscale.online;
  const directPeers = networkAccess ? networkAccess.tailscale.directPeers : snap.tailscale.directPeers;
  const relayPeers = networkAccess ? networkAccess.tailscale.relayPeers : snap.tailscale.relayPeers;

  if (!gatewayOnly) {
    return (
      <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
        <div className="flex items-center justify-between gap-3 py-[3px]">
          <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("运行状态")}</span>
          <span className={`whitespace-nowrap font-medium ${tsOnline ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}>
            {tsOnline ? tr("子网网关在线") : tr("未启动")}
          </span>
        </div>
        <div className="flex items-center justify-between gap-3 py-[3px]">
          <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("宣告子网")}</span>
          <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
            {snap.tailscale.subnet || "—"}
          </span>
        </div>
        <div className="flex items-center justify-between gap-3 py-[3px]">
          <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("节点版本")}</span>
          <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
            {networkAccess?.tailscale.version || snap.tailscale.version || "—"}
          </span>
        </div>
        <div className="flex items-center justify-between gap-3 py-[3px]">
          <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("直连 / 中继")}</span>
          <span className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)]">
            {tr("{0} 直连 / {1} 中继", directPeers, relayPeers)}
          </span>
        </div>
        {onOpenNetworkAccess && (
          <div className="flex items-center justify-between gap-3 py-[3px]">
            <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("网络与远程")}</span>
            <button
              type="button"
              onClick={() => onOpenNetworkAccess("tailscale")}
              className="inline-flex items-center gap-0.5 whitespace-nowrap font-medium text-[var(--u5-blue)] hover:underline"
            >
              <span>{tr("网络与远程")}</span>
              <ChevronRight size={13} />
            </button>
          </div>
        )}
      </div>
    );
  }

  const nc = networkAccess?.netcheck;
  const derpName = nc?.preferredDerpName || (networkAccess?.tailscale.selfRelay ? networkAccess.tailscale.selfRelay.toUpperCase() : "");
  const derpLatency = typeof nc?.preferredLatencyMs === "number" && nc.preferredLatencyMs > 0 ? Math.round(nc.preferredLatencyMs) : undefined;
  const derpText = derpName
    ? derpLatency !== undefined
      ? `${derpName} ${derpLatency} ms`
      : derpName
    : "—";
  const natText =
    nc?.natType === "cone"
      ? tr("锥型 NAT")
      : nc?.natType === "symmetric"
        ? tr("对称 NAT")
        : "—";

  return (
    <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
      <div className="flex items-center justify-between gap-3 py-[3px]">
        <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("网关节点")}</span>
        <span className={`inline-flex min-w-0 items-center gap-1.5 font-medium ${tsOnline ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}>
          <span className="u5-mono truncate">
            {tsOnline ? networkAccess?.tailscale.selfHostName || tr("仅网关接入") : tr("未启动")}
          </span>
          <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${tsOnline ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-border-strong)]"}`} />
        </span>
      </div>
      <div className="flex items-center justify-between gap-3 py-[3px]">
        <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">Tailnet IP</span>
        <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
          {networkAccess?.tailscale.ip || "—"}
        </span>
      </div>
      <div className="flex items-center justify-between gap-3 py-[3px]">
        <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("首选 DERP")}</span>
        <span className={`u5-mono truncate text-right font-medium ${derpLatency !== undefined && derpLatency < 80 ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink)]"}`}>
          {derpText}
        </span>
      </div>
      <div className="flex items-center justify-between gap-3 py-[3px]">
        <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("NAT 穿透")}</span>
        <span className="truncate text-right font-medium text-[var(--u5-ink)]">{natText}</span>
      </div>
      <div className="flex items-center justify-between gap-3 py-[3px]">
        <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("在线对端")}</span>
        <span className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)]">
          {tr("{0} 直连 / {1} 中继", directPeers, relayPeers)}
        </span>
      </div>
      {onOpenNetworkAccess && (
        <div className="flex items-center justify-between gap-3 py-[3px]">
          <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("网络与远程")}</span>
          <button
            type="button"
            onClick={() => onOpenNetworkAccess("tailscale")}
            className="inline-flex items-center gap-0.5 whitespace-nowrap font-medium text-[var(--u5-blue)] hover:underline"
          >
            <span>{tr("查看全网拓扑")}</span>
            <ChevronRight size={13} />
          </button>
        </div>
      )}
    </div>
  );
}

function OverviewServicesSection({
  snap,
  networkAccess,
  fnosMode,
  runningDocker,
  dualNvme,
  volumes,
  nvmeDrive,
  sataDrive,
  onOpenDocker,
  onOpenDrive,
  onOpenNetworkAccess,
}: {
  snap: NetworkSnapshot;
  networkAccess?: NetworkAccessPayload | null;
  fnosMode: boolean;
  runningDocker: number;
  dualNvme: boolean;
  volumes: NetworkSnapshot["storage"];
  nvmeDrive: NetworkSnapshot["storage"][number] | undefined;
  sataDrive: NetworkSnapshot["storage"][number] | undefined;
  onOpenDocker: () => void;
  onOpenDrive: () => void;
  onOpenNetworkAccess?: (inspect?: NetworkAccessInspectTarget) => void;
}) {
  const totalRoutes = networkAccess?.caddy.totalRoutes ?? networkAccess?.caddy.routes.length ?? 0;
  const minCertDays =
    networkAccess && networkAccess.certs.length > 0
      ? Math.min(...networkAccess.certs.map((c) => Math.floor(c.daysLeft)))
      : undefined;
  const hasHttpsGateway = Boolean(
    networkAccess && (networkAccess.caddy.configured || totalRoutes > 0 || networkAccess.certs.length > 0),
  );

  const httpsSummary = (() => {
    if (totalRoutes > 0 && typeof minCertDays === "number") {
      return minCertDays <= 0
        ? tr("{0} 入口 / 已过期", totalRoutes)
        : tr("{0} 入口 / 剩 {1} 天", totalRoutes, minCertDays);
    }
    if (totalRoutes > 0) return tr("{0} 入口", totalRoutes);
    if (typeof minCertDays === "number") {
      return minCertDays <= 0 ? tr("已过期") : tr("剩 {0} 天", minCertDays);
    }
    return networkAccess?.caddy.running ? tr("运行中") : tr("已停止");
  })();

  const certAlert = typeof minCertDays === "number" && minCertDays <= 14;

  return (
    <section className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3.5">
      <div className="flex items-center justify-between">
        <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("服务与存储")}</span>
        <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ok)]">
          {hasHttpsGateway || fnosMode
            ? runningDocker > 0 || networkAccess?.caddy.running
              ? tr("运行正常")
              : tr("待机")
            : snap.tailscale.online
              ? tr("已接管")
              : tr("待机")}
        </span>
      </div>
      <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
        {hasHttpsGateway ? (
          <div className="flex items-center justify-between gap-3 py-[2px]">
            <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("HTTPS 网关")}</span>
            {onOpenNetworkAccess ? (
              <button
                type="button"
                onClick={() => onOpenNetworkAccess("gateway")}
                className={`u5-mono truncate text-right font-medium hover:underline ${
                  certAlert ? "text-[var(--u5-warn)]" : "text-[var(--u5-blue)]"
                }`}
              >
                {httpsSummary}
              </button>
            ) : (
              <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
                {httpsSummary}
              </span>
            )}
          </div>
        ) : (
          <div className="flex items-center justify-between gap-3 py-[2px]">
            <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">Tailscale</span>
            {onOpenNetworkAccess ? (
              <button
                type="button"
                onClick={() => onOpenNetworkAccess("tailscale")}
                className="u5-mono truncate text-right font-medium text-[var(--u5-blue)] hover:underline"
              >
                {snap.tailscale.online ? snap.tailscale.subnet || tr("在线") : tr("未连接")}
              </button>
            ) : (
              <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
                {snap.tailscale.online ? snap.tailscale.subnet || tr("在线") : tr("未连接")}
              </span>
            )}
          </div>
        )}
        <div className="flex items-center justify-between gap-3 py-[2px]">
          <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("容器服务")}</span>
          <button type="button" onClick={onOpenDocker} className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ok)] hover:underline">
            {tr("{0} / {1} 运行中", runningDocker, snap.docker.length)}
          </button>
        </div>
        <div className="flex items-center justify-between gap-3 py-[2px]">
          <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("本地存储")}</span>
          <button type="button" onClick={onOpenDrive} className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)] hover:text-[var(--u5-blue)]">
            {dualNvme
              ? volumes
                  .slice(0, 2)
                  .map((d) => `${d.mountPoint || d.name} ${typeof d.tempC === "number" && d.tempC > 0 ? `${Math.round(d.tempC)}°C` : "—"}`)
                  .join("  ")
              : (
                <>
                  {nvmeDrive ? `NVMe ${typeof nvmeDrive.tempC === "number" && nvmeDrive.tempC > 0 ? `${Math.round(nvmeDrive.tempC)}°C` : "—"}` : "-"}
                  {sataDrive ? `  ${sataDrive.driveBus === "nvme" || sataDrive.interface.includes("NVMe") ? "NVMe" : "SATA"} ${sataDrive.state === "standby" ? tr("休眠") : typeof sataDrive.tempC === "number" && sataDrive.tempC > 0 ? `${Math.round(sataDrive.tempC)}°C` : "—"}` : ""}
                </>
              )}
          </button>
        </div>
      </div>
    </section>
  );
}

export function OverviewWanSection({
  snap,
  sidebarTab,
  onSidebarTabChange,
  pings,
  networkAccess,
  upPorts,
  onlineCount,
  runningDocker,
  total24hGb,
  proxySharePct,
  usLatency,
  liveApps,
  nvmeDrive,
  sataDrive,
  onOpenHardware,
  onOpenRadio,
  onOpenClients,
  onOpenDocker,
  onOpenProxy,
  onOpenSpeed,
  onOpenDrive,
  onOpenEvents,
  onOpenNetworkAccess,
}: OverviewWanSidebarProps) {
  const caps = resolveCapabilities(snap);
  const dualNode = isDualNodeMode(caps) && Boolean(snap.gatewayRouter);
  const fnosMode = isFnosMode(caps);
  const volumes = dataVolumes(snap.storage);
  const dualNvme = volumes.length >= 2 && volumes.every((d) => d.driveBus === "nvme" || d.interface.includes("NVMe"));
  const routingItems =
    liveApps.length > 0
      ? liveApps.slice(0, 6)
      : snap.appTraffic.slice(0, 6).map((a) => ({
          id: a.id,
          label: a.name,
          color: "var(--u5-blue)",
          conns: a.connections,
        }));

  return (
    <aside className="u5-sticky-rail u5-pane-scroll flex min-h-0 flex-col justify-start gap-4 border-r border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-5 py-4">
      <section className="flex flex-col gap-2.5">
        <button
          type="button"
          onClick={onOpenHardware}
          className="group flex flex-col items-center gap-1 pt-0.5 text-center"
          title={tr("查看硬件与物理网口")}
        >
          <div className="flex h-[122px] w-full items-center justify-center">
            <ChassisThumbnailSwitch
              chassisProfile={caps.chassisProfile}
              size={212}
              leads
              ports={snap.ports}
              router={snap.router}
            />
          </div>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("运行 {0}", fmtUptimeZh(snap.router.uptimeSec))}
          </span>
        </button>

        <div className="u5-mono grid grid-cols-4 gap-1 rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-2 py-1.5 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          <button type="button" onClick={onOpenHardware} className="hover:text-[var(--u5-blue)]">
            <span className="font-semibold text-[var(--u5-ink)]">{upPorts}/{snap.ports.length}</span>{" "}{tr("口")}
          </button>
          <button type="button" onClick={onOpenRadio} className="hover:text-[var(--u5-blue)]">
            {dualNode ? (
              <>
                <span className="font-semibold text-[var(--u5-ink)]">{Math.max(snap.apNodes.length, 2)}</span>{" "}{tr("频段")}
              </>
            ) : (
              <>
                <span className="font-semibold text-[var(--u5-ink)]">{snap.apNodes.length}</span> AP
              </>
            )}
          </button>
          <button type="button" onClick={onOpenClients} className="hover:text-[var(--u5-blue)]">
            <span className="font-semibold text-[var(--u5-ink)]">{onlineCount}</span>{" "}{tr("终端")}
          </button>
          <button type="button" onClick={onOpenDocker} className="hover:text-[var(--u5-blue)]">
            <span className="font-semibold text-[var(--u5-ink)]">{runningDocker}</span>{" "}{tr("容器##个数")}
          </button>
        </div>

        <CapsuleSeg
          className="w-full [&>button]:flex-1"
          value={sidebarTab}
          onChange={onSidebarTabChange}
          options={[
            { id: "wan1", label: dualNode ? "WAN" : "WAN1" },
            { id: "tailscale", label: "Tailscale" },
          ]}
        />

        {sidebarTab === "wan1" ? (
          <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
            {dualNode && snap.gatewayRouter && (
              <div className="flex items-center justify-between gap-3 py-[3px]">
                <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("主路由")}</span>
                <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
                  {snap.gatewayRouter.ip}
                </span>
              </div>
            )}
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">
                {snap.router.wanProto === "dhcp" ? "WAN (DHCP)" : "WAN IPv4"}
              </span>
              <span className="u5-mono truncate text-right font-medium text-[var(--u5-ink)]">
                {snap.router.wanIp || snap.gatewayRouter?.wanIp || "—"}
              </span>
            </div>
            {(snap.router.wanAddress?.ipv6Prefix || snap.gatewayRouter?.wanIpv6 || !fnosMode) && (
              <div className="flex items-center justify-between gap-3 py-[3px]">
                <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("IPv6 前缀")}</span>
                <span className="u5-mono truncate text-right text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">
                  {snap.router.wanAddress?.ipv6Prefix || snap.gatewayRouter?.wanIpv6 || "-"}
                </span>
              </div>
            )}
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("CPU / 内存")}</span>
              <span className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)]">
                {typeof snap.router.cpuLoadPct === "number" ? `${snap.router.cpuLoadPct.toFixed(1)}%` : "—"}{" "}
                {typeof snap.router.memUsedGb === "number" && typeof snap.router.memTotalGb === "number"
                  ? `${snap.router.memUsedGb.toFixed(1)} / ${snap.router.memTotalGb.toFixed(1)} GB`
                  : "—"}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("温度 / 功耗")}</span>
              <span className="u5-mono whitespace-nowrap font-medium text-[var(--u5-ink)]">
                {typeof snap.router.tempC === "number" && snap.router.tempC > 0 ? `${Math.round(snap.router.tempC)}°C` : "—"}{" "}
                {typeof snap.router.cpuPowerW === "number" ? `${snap.router.cpuPowerW.toFixed(1)} W` : ""}
              </span>
            </div>
            <div className="flex items-center justify-between gap-3 py-[3px]">
              <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">{tr("代理内核")}</span>
              <button type="button" onClick={onOpenProxy} className="u5-mono whitespace-nowrap font-medium text-[var(--u5-blue)] hover:underline">
                {tr("{0} {1} 连接", snap.mihomo.mode === "rule" ? tr("智能分流") : snap.mihomo.mode === "global" ? tr("全局代理") : tr("全部直连"), snap.mihomo.activeConnections)}
              </button>
            </div>
          </div>
        ) : (
          <OverviewTailscaleTab
            snap={snap}
            networkAccess={networkAccess}
            fnosMode={fnosMode}
            onOpenNetworkAccess={onOpenNetworkAccess}
          />
        )}
      </section>

      <section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-1.5">
            {dualNode || snap.router.modemLabel || !snap.router.ispCarrierId || snap.router.ispCarrierId === "other" ? (
              <HardwareGlyph kind="modem-ont" size="xs" />
            ) : (
              <IspCarrierLogo carrierId={snap.router.ispCarrierId} size={17} />
            )}
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {snap.router.modemLabel || snap.router.ispDisplay || snap.router.ispName || tr("宽带接入")}
            </span>
          </div>
          <button type="button" onClick={onOpenSpeed} className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] hover:underline">
            {tr("测速")}
          </button>
        </div>

        <div className="flex flex-col text-[length:var(--u5-fs-sm)]">
          <div className="flex items-center justify-between py-0.5">
            <span className="text-[var(--u5-ink-2)]">{tr("24 小时流量")}</span>
            <span className="u5-mono font-medium text-[var(--u5-ink)]">
              {fmtGb(total24hGb)}{" "}
              <span
                className="text-[var(--u5-ink-3)]"
                title={
                  dualNode
                    ? tr("仅统计经 NAS Mihomo 转发的流量，含指向该代理的局域网终端，不含终端本机独立代理")
                    : undefined
                }
              >
                {dualNode ? tr("({0}% NAS 代理)", proxySharePct) : tr("({0}% 代理)", proxySharePct)}
              </span>
            </span>
          </div>
          <div className="flex items-center justify-between py-0.5">
            <span className="text-[var(--u5-ink-2)]">{tr("实时速率")}</span>
            <span className="u5-mono inline-flex items-center gap-2 font-medium">
              <span className="text-[var(--rate-up)]">↑ {fmtMbps(snap.router.wan1UpMbps)}</span>{" "}
              <span className="text-[var(--rate-down)]">↓ {fmtMbps(snap.router.wan1DownMbps)}</span>
            </span>
          </div>
          <div className="flex items-center justify-between py-0.5">
            <span className="text-[var(--u5-ink-2)]">{tr("峰值带宽")}</span>
            <span className="u5-mono text-[var(--u5-ink-2)]">
              {snap.router.ispPeakMbps > 0 ? `↓ ${Math.round(snap.router.ispPeakMbps)}M` : "-"}
            </span>
          </div>
        </div>

        <div className="flex flex-col gap-1.5 pt-0.5">
          <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
            <span className="text-[var(--u5-ink-2)]">
              {tr("24h 线路健康")}{" "}
              <span className="u5-mono font-semibold text-[var(--u5-ok)]">
                {snap.wanUptime !== null ? `${snap.wanUptime.toFixed(2)}%` : snap.wanOnline ? "100%" : tr("离线")}
              </span>
            </span>
            {caps.wanAddressHistory && (
              <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("重拨 {0}", typeof snap.router.wanAddress?.redials === "number" ? tr("{0} 次", snap.router.wanAddress.redials) : "—")}
              </span>
            )}
          </div>
          <IspHealthBar timeline={snap.ispTimeline} />
        </div>

        <VendorLatencyGrid
          pings={pings}
          fallbackDirectMs={snap.router.wan1LatencyMs}
          fallbackProxyMs={usLatency}
        />
      </section>

      <section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("智能分流托管")}</span>
          <button type="button" onClick={onOpenProxy} className="text-[length:var(--u5-fs-sm)] text-[var(--u5-blue)] hover:underline">
            {snap.mihomo.online ? tr("托管中") : tr("离线")}
          </button>
        </div>
        <div className="grid grid-cols-2 gap-x-2 gap-y-0.5">
          {routingItems.map((app) => (
            <button
              key={app.id}
              type="button"
              onClick={onOpenProxy}
              className="-mx-1.5 flex h-7 min-w-0 items-center gap-1.5 rounded-[var(--u5-r-xs)] px-1.5 text-left text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)] transition hover:bg-[var(--u5-hover)]"
            >
              <SmartCategoryIcon id={app.id} label={app.label} />
              <span className="truncate">{app.label}</span>
            </button>
          ))}
        </div>
      </section>

      <OverviewServicesSection
        snap={snap}
        networkAccess={networkAccess}
        fnosMode={fnosMode}
        runningDocker={runningDocker}
        dualNvme={dualNvme}
        volumes={volumes}
        nvmeDrive={nvmeDrive}
        sataDrive={sataDrive}
        onOpenDocker={onOpenDocker}
        onOpenDrive={onOpenDrive}
        onOpenNetworkAccess={onOpenNetworkAccess}
      />

      <section className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3.5">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("近期动态与告警")}</span>
          <button type="button" onClick={onOpenEvents} className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline">
            {tr("全部日志")}
          </button>
        </div>
        <div className="flex flex-col gap-1.5 text-[length:var(--u5-fs-sm)]">
          {(snap.systemEvents ?? []).slice(0, 3).length > 0 ? (
            (snap.systemEvents ?? []).slice(0, 3).map((ev, idx) => (
              <div key={ev.id || idx} className="flex items-center justify-between gap-2">
                <span
                  className={`truncate ${
                    ev.severity === "warning" || ev.severity === "critical"
                      ? "text-[var(--u5-warn)]"
                      : "text-[var(--u5-ink-2)]"
                  }`}
                >
                  {ev.message}
                </span>
                <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{ev.time}</span>
              </div>
            ))
          ) : (
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("暂无未处理告警")}</div>
          )}
        </div>
      </section>
    </aside>
  );
}
