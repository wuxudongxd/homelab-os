import { tr } from "../../i18n/index.ts";
import type {
  GatewaySecurityPayload,
  TailscalePeerInfo,
  TlsCertInfo,
} from "../../types/network.ts";

export function hasGatewaySecurityContent(
  data: GatewaySecurityPayload | null | undefined,
): boolean {
  if (!data) return false;
  const hasCerts = Array.isArray(data.certs) && data.certs.length > 0;
  const hasAuthelia = Boolean(data.authelia?.configured);
  const hasDns = Boolean(data.dns?.configured);
  const hasTailscale = Boolean(
    data.tailscale?.online ||
      (Array.isArray(data.tailscale?.peers) && data.tailscale.peers.length > 0),
  );
  return hasCerts || hasAuthelia || hasDns || hasTailscale;
}

export function certStatusMeta(cert: TlsCertInfo): {
  text: string;
  tone: "ok" | "warn" | "bad";
} {
  const days = Number.isFinite(cert.daysLeft) ? Math.floor(cert.daysLeft) : 0;
  if (cert.status === "expired" || days <= 0) {
    return { text: tr("已过期"), tone: "bad" };
  }
  if (cert.status === "warn" || days <= 14) {
    return { text: tr("剩余 {0} 天", days), tone: "warn" };
  }
  return { text: tr("剩余 {0} 天", days), tone: "ok" };
}

export function sortTailscalePeers(
  peers: ReadonlyArray<TailscalePeerInfo> | null | undefined,
): TailscalePeerInfo[] {
  if (!Array.isArray(peers) || peers.length === 0) return [];
  return [...peers].sort((a, b) => {
    if (a.online !== b.online) return a.online ? -1 : 1;
    if (a.online && b.online && a.direct !== b.direct) return a.direct ? -1 : 1;
    return (a.hostName || "").localeCompare(b.hostName || "", "en");
  });
}

export function peerLinkMeta(peer: TailscalePeerInfo): {
  label: string;
  tone: "ok" | "warn" | "muted";
} {
  if (!peer.online) return { label: tr("离线"), tone: "muted" };
  if (peer.direct) return { label: tr("直连"), tone: "ok" };
  const relay = (peer.relay || "").trim().toUpperCase();
  return {
    label: relay ? `${tr("中继")} ${relay}` : tr("中继"),
    tone: "warn",
  };
}
