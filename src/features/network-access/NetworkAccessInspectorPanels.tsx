import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { fmtBytes, isValidNum } from "../../lib/format.ts";
import { HardwareGlyph } from "../../components/HardwareGlyph";
import {
  IconArrowUpRight,
  IconChevronRight,
  IconExternalLink,
  IconEye,
  IconEyeOff,
  IconSearch,
} from "../../components/v5/KubaiIcons";
import { CapsuleSeg } from "../../components/v5/UniFiPrimitives";
import type {
  NetworkAccessInspectTarget,
  NetworkAccessPayload,
  NetworkSnapshot,
} from "../../types/network";
import {
  caddyAuthLabel,
  computeProxySharePct,
  countCaddyAuthBreakdown,
  derpBarPct,
  filterCaddyRoutes,
  formatRelativeSeen,
  getNonDerpPeers,
  inferPeerGlyphKind,
  inferSpecialGlyphKind,
  mihomoModeLabel,
  natTypeLabel,
  peerLinkLabel,
  peerLinkTone,
  pickBestDerp,
  safeHttpsHref,
  summarizeRouterBandCounts,
  type CaddyRouteFilter,
} from "./networkAccessModel";

function toneBadgeClass(tone: "ok" | "blue" | "warn" | "bad" | "muted"): string {
  if (tone === "ok") return "na-badge-ok";
  if (tone === "blue") return "na-badge-blue";
  if (tone === "warn") return "na-badge-warn";
  if (tone === "bad") return "na-badge-bad";
  return "na-badge-muted";
}

export function TailscaleInspectorPanel({
  access,
  onSwitchInspect,
}: {
  access: NetworkAccessPayload;
  onSwitchInspect: (target: NetworkAccessInspectTarget) => void;
}) {
  const peers = useMemo(() => getNonDerpPeers(access.tailscale.peers), [access.tailscale.peers]);
  const bestDerp = useMemo(() => pickBestDerp(access), [access]);

  return (
    <>
      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">{tr("网关与节点状态")}</span>
          <span className={`u5-badge ${access.tailscale.online ? "na-badge-ok" : "na-badge-muted"}`}>
            {access.tailscale.online ? tr("在线") : tr("离线")}
          </span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("网关节点")}</span>
          <span className="na-kv-val">{access.tailscale.selfHostName || "—"}</span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("Tailnet 地址")}</span>
          <span className="na-kv-val">{access.tailscale.ip || "—"}</span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("路由模式")}</span>
          <span className="na-kv-val">
            {access.architecture.subnetRouting
              ? tr("子网路由已开启")
              : tr("仅网关 / 无子网路由")}
          </span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">Tailnet Lock</span>
          <span className="na-kv-val">
            {access.architecture.tailnetLock ? tr("已启用") : tr("未启用")}
          </span>
        </div>
        {access.tailscale.version && (
          <div className="na-kv">
            <span className="na-kv-label">{tr("版本")}</span>
            <span className="na-kv-val">{access.tailscale.version}</span>
          </div>
        )}
      </section>

      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">{tr("首选 DERP 中继")}</span>
          <button
            type="button"
            onClick={() => onSwitchInspect("derp")}
            className="na-inline-link"
          >
            <span>{tr("展开延迟对比")}</span>
            <IconChevronRight size={13} />
          </button>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{bestDerp.name}</span>
          <span className="na-kv-val">
            {isValidNum(bestDerp.latencyMs) ? `${Math.round(bestDerp.latencyMs)} ms` : "—"}
          </span>
        </div>
      </section>

      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">{tr("远程对等设备 ({0})", peers.length)}</span>
          <span className="na-kv-label">
            {tr("直连 {0} / 中继 {1}", access.tailscale.directPeers, access.tailscale.relayPeers)}
          </span>
        </div>
        {peers.length === 0 ? (
          <div className="na-empty">{tr("暂无其他 Tailnet 设备")}</div>
        ) : (
          <div className="na-list">
            {peers.map((peer) => {
              const seen = !peer.online ? formatRelativeSeen(peer.lastSeen) : "";
              const hasBytes = isValidNum(peer.txBytes) || isValidNum(peer.rxBytes);
              return (
                <div key={`${peer.hostName}-${peer.ip ?? ""}`} className="na-row">
                  <div className="na-row-main">
                    <HardwareGlyph kind={inferPeerGlyphKind(peer)} size="xs" />
                    <div className="na-row-text">
                      <span className="na-row-title">{peer.hostName}</span>
                      <span className="na-row-sub">
                        {peer.ip || peer.os || "—"}
                        {seen ? `  ${seen}` : ""}
                      </span>
                    </div>
                  </div>
                  <div className="na-row-end">
                    <span className={`u5-badge ${toneBadgeClass(peerLinkTone(peer))}`}>
                      {peerLinkLabel(peer)}
                    </span>
                    {hasBytes && (
                      <span className="na-traffic">
                        <span className="na-traffic-up">{`↑${fmtBytes(peer.txBytes)}`}</span>
                        <span className="na-traffic-down">{`↓${fmtBytes(peer.rxBytes)}`}</span>
                      </span>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>

      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">
            {tr("Serve 隧道 ({0})", access.tailscale.serves.length)}
          </span>
        </div>
        {access.tailscale.serves.length === 0 ? (
          <div className="na-empty">{tr("未配置 Tailscale Serve 端口映射")}</div>
        ) : (
          <div className="na-list">
            {access.tailscale.serves.map((srv) => (
              <div key={`${srv.proto}-${srv.listenPort}-${srv.target}`} className="na-serve-item">
                <div className="na-serve-head">
                  <span className="na-row-title">
                    {`${srv.proto.toUpperCase()} :${srv.listenPort}${srv.label ? `  ${srv.label}` : ""}`}
                  </span>
                  {srv.tailnetOnly && (
                    <span className="u5-badge na-badge-blue">{tr("仅 Tailnet")}</span>
                  )}
                </div>
                <span className="na-serve-target">{`→ ${srv.target}`}</span>
              </div>
            ))}
          </div>
        )}
      </section>
    </>
  );
}

const DEFAULT_DERP_VISIBLE = 8;

export function DerpInspectorPanel({ access }: { access: NetworkAccessPayload }) {
  const [revealEndpoint, setRevealEndpoint] = useState(false);
  const [showAllRegions, setShowAllRegions] = useState(false);
  const nc = access.netcheck;
  const regions = useMemo(
    () => nc.regions.slice().sort((a, b) => a.latencyMs - b.latencyMs),
    [nc.regions],
  );
  const visibleRegions = useMemo(
    () => (showAllRegions ? regions : regions.slice(0, DEFAULT_DERP_VISIBLE)),
    [regions, showAllRegions],
  );
  const hasMoreRegions = regions.length > DEFAULT_DERP_VISIBLE;
  const maxMs = useMemo(
    () => regions.reduce((acc, r) => (r.latencyMs > acc ? r.latencyMs : acc), 0),
    [regions],
  );
  const canReveal = Boolean(nc.publicEndpoint && nc.publicEndpoint !== nc.publicEndpointMasked);
  const shownEndpoint = revealEndpoint
    ? nc.publicEndpoint || nc.publicEndpointMasked || "—"
    : nc.publicEndpointMasked || nc.publicEndpoint || "—";

  return (
    <>
      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">{tr("NAT 穿透与协议栈")}</span>
          <span className={`u5-badge ${nc.available ? "na-badge-ok" : "na-badge-muted"}`}>
            {nc.available ? tr("探测可用") : tr("未探测")}
          </span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("NAT 类型")}</span>
          <span className="na-kv-val">{natTypeLabel(nc.natType)}</span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("协议支持")}</span>
          <span className="inline-flex items-center gap-1.5">
            <span className={`u5-badge ${nc.udp ? "na-badge-ok" : "na-badge-muted"}`}>UDP</span>
            <span className={`u5-badge ${nc.ipv4 ? "na-badge-ok" : "na-badge-muted"}`}>IPv4</span>
            <span className={`u5-badge ${nc.ipv6 ? "na-badge-ok" : "na-badge-muted"}`}>IPv6</span>
          </span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("公网端点")}</span>
          {canReveal ? (
            <button
              type="button"
              onClick={() => setRevealEndpoint((v) => !v)}
              className="na-endpoint-btn"
              aria-label={revealEndpoint ? tr("隐藏完整公网端点") : tr("显示完整公网端点")}
            >
              <span>{shownEndpoint}</span>
              {revealEndpoint ? <IconEyeOff size={12} /> : <IconEye size={12} />}
            </button>
          ) : (
            <span className="na-kv-val">{shownEndpoint}</span>
          )}
        </div>
      </section>

      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">{tr("DERP 区域延迟对比")}</span>
          <span className="na-kv-label">{tr("{0} 个区域", regions.length)}</span>
        </div>
        {regions.length === 0 ? (
          <div className="na-empty">{tr("暂无 DERP 延迟探测结果")}</div>
        ) : (
          <div className="flex flex-col gap-1">
            {visibleRegions.map((region) => {
              const isBest = Boolean(region.preferred) || region.id === nc.preferredDerp;
              return (
                <div key={region.id} className="na-derp-row">
                  <div className="na-derp-meta">
                    <span className="na-derp-name">
                      <span className="truncate">{`${region.name} (#${region.id})`}</span>
                      {isBest && <span className="u5-badge na-badge-blue">{tr("首选")}</span>}
                      {region.custom && <span className="u5-badge na-badge-ok">{tr("私有")}</span>}
                    </span>
                    <span className="na-derp-ms">{`${Math.round(region.latencyMs)} ms`}</span>
                  </div>
                  <div className="na-bar-track">
                    <div
                      className={`na-bar-fill ${isBest ? "na-bar-fill-best" : ""}`}
                      style={{ width: `${derpBarPct(region.latencyMs, maxMs)}%` }}
                    />
                  </div>
                </div>
              );
            })}
            {hasMoreRegions && (
              <button
                type="button"
                onClick={() => setShowAllRegions((v) => !v)}
                className="na-inline-link mt-1 self-start"
                aria-expanded={showAllRegions}
              >
                <span>{showAllRegions ? tr("收起") : tr("展开全部 ({0})", regions.length)}</span>
              </button>
            )}
          </div>
        )}
      </section>

      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">{tr("双路径 DNS 解析对照")}</span>
        </div>
        <div className="na-dns-grid">
          <div className="na-dns-col">
            <span className="na-dns-col-title">{tr("公网权威解析")}</span>
            <span className="na-dns-line">{access.architecture.publicDnsProvider || "—"}</span>
            <span className="na-dns-line">{access.architecture.publicDnsDomain || "—"}</span>
            <span className="na-dns-line">{access.architecture.publicDnsTarget || "—"}</span>
          </div>
          <div className="na-dns-col">
            <span className="na-dns-col-title">{tr("Split DNS 解析")}</span>
            <span className="na-dns-line">
              {access.dns.running ? tr("运行中") : tr("未运行")}
            </span>
            <span className="na-dns-line">{access.dns.domain || "—"}</span>
            <span className="na-dns-line">{access.dns.targetIp || "—"}</span>
          </div>
        </div>
      </section>
    </>
  );
}

export function GatewayInspectorPanel({ access }: { access: NetworkAccessPayload }) {
  const [filter, setFilter] = useState<CaddyRouteFilter>("all");
  const [query, setQuery] = useState("");
  const breakdown = useMemo(() => countCaddyAuthBreakdown(access.caddy.routes), [access.caddy.routes]);
  const filteredRoutes = useMemo(
    () => filterCaddyRoutes(access.caddy.routes, filter, query),
    [access.caddy.routes, filter, query],
  );

  return (
    <>
      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">{tr("TLS 证书状态")}</span>
          <span className={`u5-badge ${access.caddy.running ? "na-badge-ok" : "na-badge-muted"}`}>
            {access.caddy.running ? tr("反代运行中") : tr("未运行")}
          </span>
        </div>
        {access.certs.length === 0 ? (
          <div className="na-empty">{tr("未检测到有效 TLS 证书")}</div>
        ) : (
          <div className="na-list">
            {access.certs.map((cert) => {
              const badgeCls =
                cert.status === "ok"
                  ? "na-badge-ok"
                  : cert.status === "warn"
                    ? "na-badge-warn"
                    : "na-badge-bad";
              return (
                <div key={cert.domain} className="na-row">
                  <div className="na-row-text">
                    <span className="na-row-title">{cert.domain}</span>
                    <span className="na-row-sub">{cert.issuer || "—"}</span>
                  </div>
                  <span className={`u5-badge ${badgeCls}`}>
                    {tr("余 {0} 天", cert.daysLeft)}
                  </span>
                </div>
              );
            })}
          </div>
        )}
      </section>

      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">{tr("Authelia 单点登录 (24h)")}</span>
          <span className={`u5-badge ${access.authelia.running ? "na-badge-ok" : "na-badge-muted"}`}>
            {access.authelia.running ? tr("运行中") : tr("未运行")}
          </span>
        </div>
        <div className="na-stat-strip">
          <div className="na-stat-cell">
            <span className="na-stat-num">{access.authelia.loginSuccess24h}</span>
            <span className="na-stat-lbl">{tr("登录成功")}</span>
          </div>
          <div className="na-stat-cell">
            <span className="na-stat-num">{access.authelia.loginFailed24h}</span>
            <span className="na-stat-lbl">{tr("登录失败")}</span>
          </div>
          <div className="na-stat-cell">
            <span className="na-stat-num">{access.authelia.blocked24h}</span>
            <span className="na-stat-lbl">{tr("拦截封禁")}</span>
          </div>
        </div>
      </section>

      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">{tr("Caddy 路由目录 ({0})", breakdown.total)}</span>
        </div>
        <div className="na-route-filter">
          <div className="u5-search">
            <IconSearch size={14} />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={tr("搜索域名或上游服务")}
              aria-label={tr("搜索反代路由")}
            />
          </div>
          <CapsuleSeg
            className="w-full [&>button]:flex-1"
            value={filter}
            onChange={setFilter}
            ariaLabel={tr("按认证策略筛选路由")}
            options={[
              { id: "all", label: tr("全部 ({0})", breakdown.total) },
              { id: "sso", label: `SSO (${breakdown.sso})` },
              { id: "exception", label: tr("例外 ({0})", breakdown.exception) },
            ]}
          />
        </div>
        {filteredRoutes.length === 0 ? (
          <div className="na-empty">{tr("无匹配的反代路由")}</div>
        ) : (
          <div className="na-list">
            {filteredRoutes.map((route) => {
              const href = safeHttpsHref(route.host);
              const authBadgeCls =
                route.auth === "sso"
                  ? "na-badge-ok"
                  : route.auth === "tailnet"
                    ? "na-badge-blue"
                    : "na-badge-warn";
              return (
                <div key={route.host} className="na-row">
                  <div className="na-row-text">
                    {href ? (
                      <a
                        href={href}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="na-route-link"
                      >
                        <span className="truncate">{route.label || route.host}</span>
                        <IconExternalLink size={12} className="shrink-0" />
                      </a>
                    ) : (
                      <span className="na-row-title">{route.label || route.host}</span>
                    )}
                    <span className="na-row-sub">
                      {route.label ? `${route.host} → ${route.upstream}` : route.upstream}
                    </span>
                  </div>
                  <span className={`u5-badge ${authBadgeCls}`}>
                    {caddyAuthLabel(route.auth)}
                  </span>
                </div>
              );
            })}
          </div>
        )}
      </section>
    </>
  );
}

export function RouterInspectorPanel({
  snap,
  access,
  onOpenHardware,
}: {
  snap: NetworkSnapshot;
  access: NetworkAccessPayload;
  onOpenHardware?: () => void;
}) {
  const gw = snap.gatewayRouter;
  const bands = useMemo(() => summarizeRouterBandCounts(snap), [snap]);
  const ports = gw?.ports ?? [];
  const specialNodes = snap.specialNodes ?? [];

  return (
    <>
      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">{tr("边界网关与入网")}</span>
          <span className={`u5-badge ${snap.wanOnline ? "na-badge-ok" : "na-badge-bad"}`}>
            {snap.wanOnline ? tr("外网在线") : tr("外网离线")}
          </span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("主路由")}</span>
          <span className="na-kv-val">{gw?.model || snap.router.model || "—"}</span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("管理地址")}</span>
          <span className="na-kv-val">{gw?.ip || snap.router.gatewayIp || "—"}</span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("WAN 接入")}</span>
          <span className="na-kv-val">
            {`${(gw?.wanProto || snap.router.wanProto || "dhcp").toUpperCase()}  ${gw?.wanIp || snap.router.wanIp || "—"}`}
          </span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("光猫网关")}</span>
          <span className="na-kv-val">{gw?.wanGateway || snap.router.wanGateway || "—"}</span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">IPv6</span>
          <span className="na-kv-val">
            {gw?.ipv6Enabled ? tr("已启用") : tr("未启用")}
          </span>
        </div>
      </section>

      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">{tr("在线终端按频段分布")}</span>
          <span className="na-kv-label">{tr("共 {0} 台", bands.total)}</span>
        </div>
        <div className="na-stat-strip na-stat-strip-4">
          <div className="na-stat-cell">
            <span className="na-stat-num">{bands.wired}</span>
            <span className="na-stat-lbl">{tr("有线")}</span>
          </div>
          <div className="na-stat-cell">
            <span className="na-stat-num">{bands.g5}</span>
            <span className="na-stat-lbl">5 GHz</span>
          </div>
          <div className="na-stat-cell">
            <span className="na-stat-num">{bands.g24}</span>
            <span className="na-stat-lbl">2.4 GHz</span>
          </div>
          <div className="na-stat-cell">
            <span className="na-stat-num">{bands.iot}</span>
            <span className="na-stat-lbl">IoT</span>
          </div>
        </div>
      </section>

      {ports.length > 0 && (
        <section className="na-sec">
          <div className="na-sec-head">
            <span className="na-sec-title">{tr("物理链路端口")}</span>
          </div>
          <div className="na-list">
            {ports.map((p) => (
              <div key={`${p.role}-${p.index}`} className="na-row">
                <div className="na-row-text">
                  <span className="na-row-title">{p.label}</span>
                  <span className="na-row-sub">
                    {p.peerName || p.role.toUpperCase()}
                  </span>
                </div>
                <span className={`u5-badge ${p.linkUp ? "na-badge-ok" : "na-badge-muted"}`}>
                  {p.linkUp && isValidNum(p.speedMbps)
                    ? p.speedMbps >= 2500
                      ? "2.5G"
                      : `${p.speedMbps}M`
                    : tr("未连接")}
                </span>
              </div>
            ))}
          </div>
        </section>
      )}

      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">{tr("公网暴露面基线")}</span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("公网暴露端口")}</span>
          <span className={`u5-badge ${access.architecture.publicExposedPorts === 0 ? "na-badge-ok" : "na-badge-warn"}`}>
            {access.architecture.publicExposedPorts}
          </span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("端口转发规则")}</span>
          <span className="na-kv-val">
            {isValidNum(gw?.portForwards) ? String(gw.portForwards) : "—"}
          </span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">UPnP</span>
          <span className="na-kv-val">
            {gw?.upnpEnabled === undefined ? "—" : gw.upnpEnabled ? tr("已开启") : tr("已关闭")}
          </span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">DMZ</span>
          <span className="na-kv-val">
            {gw?.dmzEnabled === undefined ? "—" : gw.dmzEnabled ? tr("已开启") : tr("已关闭")}
          </span>
        </div>
      </section>

      {specialNodes.length > 0 && (
        <section className="na-sec">
          <div className="na-sec-head">
            <span className="na-sec-title">{tr("主路由直挂独立节点")}</span>
          </div>
          <div className="na-list">
            {specialNodes.map((node) => (
              <div key={node.id} className="na-row">
                <div className="na-row-main">
                  <HardwareGlyph kind={inferSpecialGlyphKind(node)} size="xs" />
                  <div className="na-row-text">
                    <span className="na-row-title">{node.name}</span>
                    <span className="na-row-sub">
                      {node.ip}
                      {isValidNum(node.latencyMs) ? `  ${Math.round(node.latencyMs)} ms` : ""}
                    </span>
                  </div>
                </div>
                <span className={`u5-badge ${node.online ? "na-badge-ok" : "na-badge-muted"}`}>
                  {node.online ? tr("在线") : tr("离线")}
                </span>
              </div>
            ))}
          </div>
        </section>
      )}

      {onOpenHardware && (
        <section className="na-sec">
          <button
            type="button"
            onClick={onOpenHardware}
            className="u5-btn u5-btn-secondary w-full"
          >
            <span>{tr("查看网关硬件详情")}</span>
            <IconArrowUpRight size={14} />
          </button>
        </section>
      )}
    </>
  );
}

export function MihomoInspectorPanel({
  snap,
  access,
  onOpenProxy,
}: {
  snap: NetworkSnapshot;
  access: NetworkAccessPayload;
  onOpenProxy?: () => void;
}) {
  const proxySharePct = useMemo(() => computeProxySharePct(snap), [snap]);
  const total24h = snap.traffic24h?.total;
  const proxy24h = snap.traffic24h?.proxy;

  return (
    <>
      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">{tr("NAS 代理内核")}</span>
          <span className={`u5-badge ${snap.mihomo.online ? "na-badge-ok" : "na-badge-muted"}`}>
            {snap.mihomo.online ? tr("运行中") : tr("未运行")}
          </span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("内核版本")}</span>
          <span className="na-kv-val">{snap.mihomo.version || "—"}</span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("分流模式")}</span>
          <span className="na-kv-val">{mihomoModeLabel(snap.mihomo.mode)}</span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("活跃连接")}</span>
          <span className="na-kv-val">
            {isValidNum(snap.mihomo.activeConnections) ? String(snap.mihomo.activeConnections) : "—"}
          </span>
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("24h 代理流量占比")}</span>
          <span className="na-kv-val">
            {proxySharePct !== null ? `${proxySharePct}%` : "—"}
          </span>
        </div>
        {isValidNum(proxy24h) && isValidNum(total24h) && total24h > 0 && (
          <div className="na-kv">
            <span className="na-kv-label">{tr("24h 代理 / 总流量")}</span>
            <span className="na-kv-val">{`${fmtBytes(proxy24h)} / ${fmtBytes(total24h)}`}</span>
          </div>
        )}
      </section>

      <section className="na-sec">
        <div className="na-sec-head">
          <span className="na-sec-title">{tr("出站中继容器")}</span>
          {access.architecture.relayContainer && (
            <span className={`u5-badge ${access.architecture.relayRunning ? "na-badge-ok" : "na-badge-muted"}`}>
              {access.architecture.relayRunning ? tr("运行中") : tr("已停止")}
            </span>
          )}
        </div>
        <div className="na-kv">
          <span className="na-kv-label">{tr("容器名称")}</span>
          <span className="na-kv-val">{access.architecture.relayContainer || "—"}</span>
        </div>
      </section>

      {onOpenProxy && (
        <section className="na-sec">
          <button
            type="button"
            onClick={onOpenProxy}
            className="u5-btn u5-btn-secondary w-full"
          >
            <span>{tr("前往代理模块")}</span>
            <IconArrowUpRight size={14} />
          </button>
        </section>
      )}
    </>
  );
}
