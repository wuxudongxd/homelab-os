/**
 * Pure client classification helpers shared across Overview, Clients, Policy,
 * Topology, Network Access, and Radio views.
 */

export interface ClientIdentityLike {
  ip?: string;
  mac?: string;
  band?: string;
  kind?: string;
}

export interface RouterApSnapshotLike {
  router?: { gatewayIp?: string };
  gatewayRouter?: { ip?: string; mac?: string; wanMac?: string };
  apNodes?: ReadonlyArray<{ ip?: string; mac?: string }>;
}

export interface InfrastructureSnapshotLike extends RouterApSnapshotLike {
  router?: { gatewayIp?: string; hostIp?: string };
  specialNodes?: ReadonlyArray<{ ip?: string; mac?: string }>;
}

function normIp(v?: string): string {
  return typeof v === "string" ? v.trim() : "";
}

function normMac(v?: string): string {
  return typeof v === "string" ? v.trim().toUpperCase() : "";
}

/**
 * Returns true if the entry represents the main router or a wireless AP/Mesh node
 * rather than an end-user LAN client.
 */
export function isRouterOrApClient(
  c: ClientIdentityLike,
  snap: RouterApSnapshotLike,
): boolean {
  if (c.kind === "router-ap" || c.kind === "mesh-ap" || c.kind === "router" || c.kind === "ap") return true;
  const ip = normIp(c.ip);
  const mac = normMac(c.mac);
  const gwIp = normIp(snap.gatewayRouter?.ip);
  const routerGwIp = normIp(snap.router?.gatewayIp);
  if (ip && ((gwIp && ip === gwIp) || (routerGwIp && ip === routerGwIp))) {
    return true;
  }
  const gwMac = normMac(snap.gatewayRouter?.mac);
  const gwWanMac = normMac(snap.gatewayRouter?.wanMac);
  if (mac && ((gwMac && mac === gwMac) || (gwWanMac && mac === gwWanMac))) {
    return true;
  }
  if (Array.isArray(snap.apNodes)) {
    for (const ap of snap.apNodes) {
      const apIp = normIp(ap.ip);
      const apMac = normMac(ap.mac);
      if ((ip && apIp && ip === apIp) || (mac && apMac && mac === apMac)) {
        return true;
      }
    }
  }
  return false;
}

/**
 * Returns true if the entry is network/server infrastructure (router, AP, NAS host,
 * or auxiliary topology special node) that must never be exposed to internet-pause
 * or Wake-on-LAN controls.
 */
export function isInfrastructureClient(
  c: ClientIdentityLike,
  snap: InfrastructureSnapshotLike,
): boolean {
  if (isRouterOrApClient(c, snap)) return true;
  const ip = normIp(c.ip);
  const mac = normMac(c.mac);
  const hostIp = normIp(snap.router?.hostIp);
  if (ip && hostIp && ip === hostIp) return true;
  if (Array.isArray(snap.specialNodes)) {
    for (const node of snap.specialNodes) {
      const nIp = normIp(node.ip);
      const nMac = normMac(node.mac);
      if ((ip && nIp && ip === nIp) || (mac && nMac && mac === nMac)) {
        return true;
      }
    }
  }
  return false;
}
