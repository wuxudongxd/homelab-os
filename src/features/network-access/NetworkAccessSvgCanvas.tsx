import React from "react";
import { tr } from "../../i18n/index.ts";
import { isValidNum } from "../../lib/format.ts";
import { HardwareGlyph, type GlyphKind } from "../../components/HardwareGlyph";
import {
  IconCloud,
  IconGlobe,
  IconGrid,
  IconLock,
  IconNetwork,
  IconServer,
  IconShieldCheck,
} from "../../components/v5/KubaiIcons";
import type { NetworkAccessPayload, NetworkSnapshot } from "../../types/network";
import {
  extractWildcardDomain,
  getNonDerpPeers,
  inferPeerGlyphKind,
  inferRouterGlyphKind,
  inferSpecialGlyphKind,
  isDirectPeerLink,
  isEdgeActiveForSpotlight,
  isNodeActiveForSpotlight,
  minCertDaysLeft,
  peerLinkLabel,
  pickBestDerp,
  resolvePeerLinkType,
  sanitizeCanvasLabel,
  shortIpSuffix,
  summarizeRouterBandCounts,
  type NetworkAccessNodeId,
  type NetworkAccessSpotlight,
  type ResolvedPeerLinkType,
} from "./networkAccessModel";

interface NetworkAccessSvgCanvasProps {
  snap: NetworkSnapshot;
  access: NetworkAccessPayload;
  loaded: boolean;
  spotlight: NetworkAccessSpotlight;
  selectedNode: NetworkAccessNodeId;
  onSelectNode: (nodeId: NetworkAccessNodeId) => void;
}

function fitSvgText(text: string, maxUnits: number): string {
  let units = 0;
  let out = "";
  for (const ch of text) {
    const code = ch.charCodeAt(0);
    const w =
      code > 0x2e7f
        ? 1.75
        : "il1.,:- ".includes(ch)
          ? 0.62
          : code >= 65 && code <= 90
            ? 1.08
            : 0.94;
    if (units + w > maxUnits) return `${out.trimEnd()}…`;
    units += w;
    out += ch;
  }
  return out;
}

interface SvgNodeCardProps {
  id: NetworkAccessNodeId;
  x: number;
  y: number;
  w: number;
  h: number;
  title: string;
  subtitle: string;
  glyph?: GlyphKind;
  icon?: React.ReactNode;
  iconTone?: "default" | "blue" | "ok" | "warn";
  badge?: string;
  onlineDot?: "ok" | "warn" | "off";
  selected: boolean;
  dim: boolean;
  onSelect: (id: NetworkAccessNodeId) => void;
}

function SvgNodeCard({
  id,
  x,
  y,
  w,
  h,
  title,
  subtitle,
  glyph,
  icon,
  iconTone = "default",
  badge,
  onlineDot,
  selected,
  dim,
  onSelect,
}: SvgNodeCardProps) {
  const cx = x + w / 2;
  const maxUnits = Math.max(12, Math.floor((w - 14) / 6.3));
  const iconToneCls =
    iconTone === "blue"
      ? "na-node-icon-blue"
      : iconTone === "ok"
        ? "na-node-icon-ok"
        : iconTone === "warn"
          ? "na-node-icon-warn"
          : "";
  const dotFill =
    onlineDot === "ok"
      ? "var(--u5-ok)"
      : onlineDot === "warn"
        ? "var(--u5-warn)"
        : onlineDot === "off"
          ? "var(--u5-offline)"
          : null;

  const handleKeyDown = (e: React.KeyboardEvent<SVGGElement>) => {
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      onSelect(id);
    }
  };

  return (
    <g
      role="button"
      tabIndex={0}
      aria-label={`${title} ${subtitle}`}
      aria-pressed={selected}
      className={`na-node ${selected ? "is-selected" : ""} ${dim ? "is-dim" : ""}`}
      onClick={() => onSelect(id)}
      onKeyDown={handleKeyDown}
    >
      {selected && (
        <rect
          x={x - 3}
          y={y - 3}
          width={w + 6}
          height={h + 6}
          rx={13}
          className="na-node-ring"
        />
      )}
      <rect x={x} y={y} width={w} height={h} rx={10} className="na-node-box" />
      {dotFill && <circle cx={x + w - 10} cy={y + 10} r={3.2} fill={dotFill} />}
      {badge && (
        <text
          x={x + w - 18}
          y={y + 14}
          textAnchor="end"
          className="na-node-sub"
        >
          {badge}
        </text>
      )}
      {glyph ? (
        <foreignObject x={cx - 16} y={y + 7} width={32} height={32}>
          <div className="na-node-glyph-slot">
            <HardwareGlyph kind={glyph} size="xs" />
          </div>
        </foreignObject>
      ) : (
        <foreignObject x={cx - 14} y={y + 9} width={28} height={28}>
          <div className={`na-node-icon-box ${iconToneCls}`}>{icon}</div>
        </foreignObject>
      )}
      <text x={cx} y={y + h - 22} textAnchor="middle" className="na-node-title">
        {fitSvgText(title, maxUnits)}
      </text>
      <text x={cx} y={y + h - 8} textAnchor="middle" className="na-node-sub">
        {fitSvgText(subtitle, maxUnits + 2)}
      </text>
    </g>
  );
}

interface EdgesProps {
  spotlight: NetworkAccessSpotlight;
  hasSpecial: boolean;
  hasSecondPeer: boolean;
  peer0Link: ResolvedPeerLinkType;
  peer1Link: ResolvedPeerLinkType;
  hasActiveDerpRelay: boolean;
  hostIpSuffix: string;
  tailnetSuffix: string;
}

function NetworkAccessEdges({
  spotlight,
  hasSpecial,
  hasSecondPeer,
  peer0Link,
  peer1Link,
  hasActiveDerpRelay,
  hostIpSuffix,
  tailnetSuffix,
}: EdgesProps) {
  const lanOn = isEdgeActiveForSpotlight(["lan"], spotlight);
  const tsOn = isEdgeActiveForSpotlight(["tailscale"], spotlight);
  const outOn = isEdgeActiveForSpotlight(["outbound"], spotlight);
  const appOn = isEdgeActiveForSpotlight(["lan", "tailscale"], spotlight);

  const lanPath = "M 390 198 C 452 198, 456 368, 536 368";
  const tsDerpPath = "M 390 516 L 536 516";
  const tsUpPath = "M 602 466 L 602 408";
  // Outbound paths run strictly OUTBOUND: Mihomo -> Main Router -> Modem
  const outMihomoPath = "M 536 250 C 468 250, 454 176, 390 176";
  const outModemPath = "M 220 164 C 198 164, 198 104, 176 104";

  // Direct P2P curves cleanly bypass DERP (peer-0 above DERP, peer-1 below DERP, zero crossings!)
  const peer0DirectPath = "M 176 426 L 436 426 C 482 426, 488 486, 536 486";
  const peer1DirectPath = "M 176 554 C 202 554, 210 578, 256 578 L 444 578 C 488 578, 494 532, 536 532";
  const peer0DerpPath = "M 176 434 C 198 434, 198 504, 220 504";
  const peer1DerpPath = "M 176 534 C 198 534, 198 526, 220 526";

  const peer0Direct = isDirectPeerLink(peer0Link);
  const peer1Direct = hasSecondPeer && isDirectPeerLink(peer1Link);
  const peer0EdgeCls =
    peer0Link === "offline"
      ? "na-edge na-edge-offline"
      : peer0Direct
        ? "na-edge na-edge-p2p"
        : "na-edge na-edge-ts";
  const peer1EdgeCls =
    peer1Link === "offline"
      ? "na-edge na-edge-offline"
      : peer1Direct
        ? "na-edge na-edge-p2p"
        : "na-edge na-edge-ts";

  return (
    <g aria-hidden="true">
      {/* Optical Modem <-> Main Router */}
      <path
        d={outModemPath}
        className={`na-edge ${spotlight === "outbound" ? "na-edge-out" : "na-edge-muted"} ${isEdgeActiveForSpotlight(["lan", "outbound"], spotlight) ? "" : "is-dim"}`}
      />
      {spotlight === "outbound" && (
        <path d={outModemPath} className="na-edge-flow na-edge-out" />
      )}

      {/* Home LAN Clients -> Main Router */}
      <path
        d="M 176 248 C 198 248, 198 182, 220 182"
        className={`na-edge na-edge-lan ${lanOn ? "" : "is-dim"}`}
      />

      {/* Main Router -> Independent Auxiliary Node (strictly above EQ13) */}
      {hasSpecial && (
        <path
          d="M 390 148 C 452 148, 466 79, 536 79"
          className={`na-edge na-edge-muted ${lanOn ? "" : "is-dim"}`}
        />
      )}

      {/* EQ13 Mihomo -> Main Router (outbound direction!) */}
      <path
        d={outMihomoPath}
        className={`na-edge na-edge-out na-edge-dashed ${outOn ? "" : "is-dim"}`}
      />
      {spotlight === "outbound" && (
        <path d={outMihomoPath} className="na-edge-flow na-edge-out" />
      )}

      {/* Main Router -> Caddy LAN HTTPS */}
      <path
        d={lanPath}
        className={`na-edge na-edge-lan ${lanOn ? "" : "is-dim"}`}
      />
      {spotlight === "lan" && (
        <path d={lanPath} className="na-edge-flow na-edge-lan" />
      )}
      {/* Inline DNS pill on LAN HTTPS edge */}
      <g className={lanOn ? "" : "na-pill-dim"}>
        <rect x={398} y={271} width={108} height={22} rx={11} className="na-pill-rect" />
        <text x={452} y={286} textAnchor="middle" className="na-pill-text">
          {`DNS → ${hostIpSuffix}`}
        </text>
      </g>

      {/* Remote Peer 0: Direct P2P bypasses DERP; DERP routes into DERP; Offline is muted dashed */}
      <path
        d={peer0Direct ? peer0DirectPath : peer0DerpPath}
        className={`${peer0EdgeCls} ${tsOn ? "" : "is-dim"}`}
      />
      {spotlight === "tailscale" && peer0Direct && (
        <path d={peer0DirectPath} className="na-edge-flow na-edge-p2p" />
      )}
      {peer0Direct && (
        <g className={tsOn ? "" : "na-pill-dim"}>
          <rect x={256} y={415} width={96} height={22} rx={11} className="na-pill-rect" />
          <text x={304} y={430} textAnchor="middle" className="na-pill-text">
            {peer0Link === "lan-direct" ? tr("LAN 直连") : tr("P2P 直连")}
          </text>
        </g>
      )}

      {/* Remote Peer 1 */}
      {hasSecondPeer && (
        <>
          <path
            d={peer1Direct ? peer1DirectPath : peer1DerpPath}
            className={`${peer1EdgeCls} ${tsOn ? "" : "is-dim"}`}
          />
          {spotlight === "tailscale" && peer1Direct && (
            <path d={peer1DirectPath} className="na-edge-flow na-edge-p2p" />
          )}
        </>
      )}

      {/* DERP -> nas-gateway (active solid ONLY when relaying, else standby dashed) */}
      <path
        d={tsDerpPath}
        className={`na-edge ${hasActiveDerpRelay ? "na-edge-ts" : "na-edge-standby"} ${tsOn ? "" : "is-dim"}`}
      />
      {spotlight === "tailscale" && hasActiveDerpRelay && (
        <path d={tsDerpPath} className="na-edge-flow na-edge-ts" />
      )}
      {/* Inline Split DNS pill cleanly below DERP -> nas-gateway wire */}
      <g className={tsOn ? "" : "na-pill-dim"}>
        <rect x={396} y={524} width={112} height={22} rx={11} className="na-pill-rect" />
        <text x={452} y={539} textAnchor="middle" className="na-pill-text">
          {`Split DNS → ${tailnetSuffix}`}
        </text>
      </g>

      {/* Straight vertical wire UP: nas-gateway -> Caddy */}
      <path
        d={tsUpPath}
        className={`na-edge na-edge-ts ${tsOn ? "" : "is-dim"}`}
      />
      {spotlight === "tailscale" && (
        <path d={tsUpPath} className="na-edge-flow na-edge-ts" />
      )}

      {/* Caddy -> Web Services */}
      <path
        d="M 668 368 L 706 368"
        className={`na-edge ${spotlight === "tailscale" ? "na-edge-ts" : "na-edge-lan"} ${appOn ? "" : "is-dim"}`}
      />

      {/* Dashed horizontal wire RIGHT: nas-gateway -> Serve TCP (bypassing Caddy/Authelia) */}
      <path
        d="M 668 504 L 706 504"
        className={`na-edge na-edge-ts na-edge-dashed ${tsOn ? "" : "is-dim"}`}
      />
    </g>
  );
}

export function NetworkAccessSvgCanvas({
  snap,
  access,
  loaded,
  spotlight,
  selectedNode,
  onSelectNode,
}: NetworkAccessSvgCanvasProps) {
  const peers = getNonDerpPeers(access.tailscale.peers);
  const peer0 = peers[0];
  const peer1 = peers[1];
  const extraPeersCount = Math.max(0, peers.length - 2);
  const peer0Link = resolvePeerLinkType(peer0);
  const peer1Link = resolvePeerLinkType(peer1);
  const hasActiveDerpRelay =
    access.tailscale.relayPeers > 0 || peers.some((p) => resolvePeerLinkType(p) === "derp");

  const special = snap.specialNodes?.[0];
  const extraSpecialCount = Math.max(0, (snap.specialNodes?.length ?? 0) - 1);

  const gw = snap.gatewayRouter;
  const hostName = sanitizeCanvasLabel(snap.router.model || "Beelink EQ13");
  const hostIp = snap.router.hostIp || "—";
  const routerTitle = sanitizeCanvasLabel(gw?.model || gw?.name || snap.router.model || tr("主路由"));
  const routerIp = gw?.ip || snap.router.gatewayIp || "—";
  const modemTitle = sanitizeCanvasLabel(snap.router.modemLabel || tr("光猫"));
  const modemSub = gw?.wanGateway || snap.router.wanGateway || (snap.wanOnline ? tr("外网在线") : tr("离线"));

  const bandCounts = summarizeRouterBandCounts(snap);
  const bestDerp = pickBestDerp(access);
  const certDays = minCertDaysLeft(access);
  const wildcardDomain = extractWildcardDomain(access);
  const totalRoutes = access.caddy.totalRoutes || access.caddy.routes.length;
  const firstServe = access.tailscale.serves[0];

  const derpSub = (() => {
    const idPart = isValidNum(bestDerp.id) ? `#${bestDerp.id}` : "";
    const msPart = isValidNum(bestDerp.latencyMs) ? `${Math.round(bestDerp.latencyMs)} ms` : "";
    const statePart = !hasActiveDerpRelay && access.netcheck.available ? tr("备用") : "";
    const joined = [idPart, msPart, statePart].filter(Boolean).join("  ");
    return joined || tr("中继探测");
  })();

  const specialSub = special
    ? isValidNum(special.latencyMs)
      ? `${special.ip}  ${Math.round(special.latencyMs)} ms`
      : special.ip
    : "";

  const mihomoSub = !snap.mihomo.online
    ? tr("未运行")
    : isValidNum(snap.mihomo.activeConnections)
      ? tr("{0} 活跃连接", snap.mihomo.activeConnections)
      : tr("运行中");

  return (
    <svg
      viewBox="0 0 880 612"
      className="na-svg"
      role="img"
      aria-label={tr("网络与远程接入架构拓扑图")}
    >
      {/* Column & domain section captions */}
      <text x={20} y={54} className="na-svg-section">{tr("入网与家庭内网")}</text>
      <text x={220} y={118} className="na-svg-section">{tr("家庭边界路由")}</text>
      <text x={20} y={386} className="na-svg-section">{tr("异地远程终端")}</text>
      <text x={220} y={462} className="na-svg-section">{tr("DERP 中继节点")}</text>

      {/* Right Host Enclosure (STRICT Network-Layer Purity: Host Name + LAN IP ONLY) */}
      <rect x={514} y={162} width={346} height={418} rx={14} className="na-svg-enclosure" />
      <foreignObject x={528} y={172} width={24} height={24}>
        <div className="na-enclosure-icon">
          <IconServer size={14} />
        </div>
      </foreignObject>
      <text x={558} y={189} className="na-svg-enclosure-title">
        {fitSvgText(hostName, 24)}
      </text>
      <text x={846} y={189} textAnchor="end" className="na-svg-enclosure-ip">
        {hostIp}
      </text>
      <text x={687} y={568} textAnchor="middle" className="na-svg-enclosure-foot">
        {!loaded
          ? "—"
          : access.architecture.subnetRouting
            ? tr("子网路由已开启")
            : tr("仅网关模式 (无子网路由回流)")}
      </text>

      {/* Planar Zero-Crossing Edges */}
      <NetworkAccessEdges
        spotlight={spotlight}
        hasSpecial={Boolean(special)}
        hasSecondPeer={Boolean(peer1)}
        peer0Link={peer0Link}
        peer1Link={peer1Link}
        hasActiveDerpRelay={hasActiveDerpRelay}
        hostIpSuffix={shortIpSuffix(snap.router.hostIp)}
        tailnetSuffix={shortIpSuffix(access.tailscale.ip)}
      />

      {/* Left Top: Optical Modem & Home LAN Clients */}
      <SvgNodeCard
        id="modem"
        x={20}
        y={68}
        w={156}
        h={72}
        title={modemTitle}
        subtitle={modemSub}
        glyph="modem-ont"
        onlineDot={snap.wanOnline ? "ok" : "off"}
        selected={selectedNode === "modem"}
        dim={!isNodeActiveForSpotlight("modem", spotlight)}
        onSelect={onSelectNode}
      />
      <SvgNodeCard
        id="lan"
        x={20}
        y={212}
        w={156}
        h={72}
        title={tr("家庭内网终端")}
        subtitle={tr("{0} 台在线", bandCounts.total)}
        glyph="laptop"
        selected={selectedNode === "lan"}
        dim={!isNodeActiveForSpotlight("lan", spotlight)}
        onSelect={onSelectNode}
      />

      {/* Middle Top: Main Router */}
      <SvgNodeCard
        id="router"
        x={220}
        y={130}
        w={170}
        h={86}
        title={routerTitle}
        subtitle={routerIp}
        glyph={inferRouterGlyphKind(snap)}
        onlineDot={gw ? (gw.online ? "ok" : "off") : (snap.wanOnline ? "ok" : "off")}
        selected={selectedNode === "router"}
        dim={!isNodeActiveForSpotlight("router", spotlight)}
        onSelect={onSelectNode}
      />

      {/* Upper Right: Independent Special Branch Node (directly off Main Router) */}
      {special && (
        <SvgNodeCard
          id="special"
          x={536}
          y={42}
          w={188}
          h={74}
          title={sanitizeCanvasLabel(special.name)}
          subtitle={specialSub}
          glyph={inferSpecialGlyphKind(special)}
          badge={extraSpecialCount > 0 ? `+${extraSpecialCount}` : undefined}
          onlineDot={special.online ? "ok" : "off"}
          selected={selectedNode === "special"}
          dim={!isNodeActiveForSpotlight("special", spotlight)}
          onSelect={onSelectNode}
        />
      )}

      {/* Inside EQ13 Row 1: Mihomo Outbound Proxy */}
      <SvgNodeCard
        id="eq13-mihomo"
        x={536}
        y={212}
        w={132}
        h={76}
        title={tr("NAS 代理出站")}
        subtitle={mihomoSub}
        icon={<IconGlobe size={15} />}
        iconTone="warn"
        onlineDot={snap.mihomo.online ? "ok" : "off"}
        selected={selectedNode === "eq13-mihomo"}
        dim={!isNodeActiveForSpotlight("eq13-mihomo", spotlight)}
        onSelect={onSelectNode}
      />

      {/* Inside EQ13 Row 2: Caddy + Authelia (:443) -> Web Services */}
      <SvgNodeCard
        id="eq13-caddy"
        x={536}
        y={328}
        w={132}
        h={80}
        title={tr("网关反代 (:443)")}
        subtitle={!loaded ? "—" : certDays !== null ? tr("证书余 {0} 天", certDays) : tr("TLS 与认证")}
        icon={<IconShieldCheck size={15} />}
        iconTone="ok"
        onlineDot={!loaded ? undefined : access.caddy.running ? "ok" : access.caddy.configured ? "warn" : "off"}
        selected={selectedNode === "eq13-caddy"}
        dim={!isNodeActiveForSpotlight("eq13-caddy", spotlight)}
        onSelect={onSelectNode}
      />
      <SvgNodeCard
        id="eq13-apps"
        x={706}
        y={328}
        w={132}
        h={80}
        title={!loaded ? tr("反代目录") : tr("{0} 个网页服务", totalRoutes)}
        subtitle={wildcardDomain ? `*.${wildcardDomain}` : "—"}
        icon={<IconGrid size={15} />}
        iconTone="default"
        selected={selectedNode === "eq13-apps"}
        dim={!isNodeActiveForSpotlight("eq13-apps", spotlight)}
        onSelect={onSelectNode}
      />

      {/* Inside EQ13 Row 3: nas-gateway -> Serve TCP Tunnel */}
      <SvgNodeCard
        id="eq13-ts"
        x={536}
        y={466}
        w={132}
        h={76}
        title={sanitizeCanvasLabel(access.tailscale.selfHostName || tr("远程网关"))}
        subtitle={access.tailscale.ip || (access.tailscale.online ? tr("在线") : tr("离线"))}
        icon={<IconNetwork size={15} />}
        iconTone="blue"
        onlineDot={access.tailscale.online ? "ok" : "off"}
        selected={selectedNode === "eq13-ts"}
        dim={!isNodeActiveForSpotlight("eq13-ts", spotlight)}
        onSelect={onSelectNode}
      />
      <SvgNodeCard
        id="eq13-serve"
        x={706}
        y={466}
        w={132}
        h={76}
        title={
          loaded && access.tailscale.serves.length > 0
            ? tr("Serve 隧道 ({0})", access.tailscale.serves.length)
            : tr("Serve 隧道")
        }
        subtitle={
          !loaded
            ? "—"
            : firstServe
              ? `${firstServe.proto.toUpperCase()} :${firstServe.listenPort}`
              : tr("无暴露隧道")
        }
        icon={<IconLock size={15} />}
        iconTone="blue"
        selected={selectedNode === "eq13-serve"}
        dim={!isNodeActiveForSpotlight("eq13-serve", spotlight)}
        onSelect={onSelectNode}
      />

      {/* Middle Bottom: Preferred DERP Relay */}
      <SvgNodeCard
        id="derp"
        x={220}
        y={472}
        w={170}
        h={82}
        title={sanitizeCanvasLabel(bestDerp.name)}
        subtitle={loaded ? derpSub : "—"}
        icon={<IconCloud size={15} />}
        iconTone="blue"
        onlineDot={!loaded ? undefined : access.netcheck.available ? "ok" : "off"}
        selected={selectedNode === "derp"}
        dim={!isNodeActiveForSpotlight("derp", spotlight)}
        onSelect={onSelectNode}
      />

      {/* Left Bottom: Remote Tailscale Peers (up to 2 non-DERP peers) */}
      <SvgNodeCard
        id="peer-0"
        x={20}
        y={400}
        w={156}
        h={68}
        title={peer0 ? sanitizeCanvasLabel(peer0.hostName) : tr("暂无远端设备")}
        subtitle={peer0 ? peerLinkLabel(peer0) : tr("等待接入")}
        glyph={peer0 ? inferPeerGlyphKind(peer0) : "laptop"}
        onlineDot={peer0 ? (peer0.online ? "ok" : "off") : "off"}
        selected={selectedNode === "peer-0"}
        dim={!isNodeActiveForSpotlight("peer-0", spotlight)}
        onSelect={onSelectNode}
      />
      {peer1 && (
        <SvgNodeCard
          id="peer-1"
          x={20}
          y={500}
          w={156}
          h={68}
          title={sanitizeCanvasLabel(peer1.hostName)}
          subtitle={peerLinkLabel(peer1)}
          glyph={inferPeerGlyphKind(peer1)}
          onlineDot={peer1.online ? "ok" : "off"}
          selected={selectedNode === "peer-1"}
          dim={!isNodeActiveForSpotlight("peer-1", spotlight)}
          onSelect={onSelectNode}
        />
      )}
      {extraPeersCount > 0 && (
        <text x={98} y={596} textAnchor="middle" className="na-svg-enclosure-foot">
          {tr("另有 {0} 台远程设备", extraPeersCount)}
        </text>
      )}
    </svg>
  );
}
