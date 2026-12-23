import { tr } from "../../i18n/index.ts";
import type { ClientDevice } from "../../types/network.ts";

export type ClientSortKey = "traffic" | "rate" | "uptime" | "name";

export function nextClientSort(current: ClientSortKey): ClientSortKey {
  if (current === "traffic") return "rate";
  if (current === "rate") return "uptime";
  if (current === "uptime") return "name";
  return "traffic";
}

export function clientSortLabel(sortBy: ClientSortKey): string {
  switch (sortBy) {
    case "traffic":
      return tr("按累计流量 ▾");
    case "rate":
      return tr("按实时速率 ▾");
    case "uptime":
      return tr("按在线时长 ▾");
    case "name":
      return tr("按名称排序 ▾");
  }
}

/**
 * Formats client uptime compactly ("29天" / "14小时" / "18分" / "<1分").
 * Returns empty string for missing, non-finite, or non-positive durations so
 * callers never render fabricated zeros.
 */
export function formatCompactClientUptime(uptimeSec?: number): string {
  if (typeof uptimeSec !== "number" || !Number.isFinite(uptimeSec) || uptimeSec <= 0) {
    return "";
  }
  if (uptimeSec >= 86_400) {
    return tr("{0}天", Math.floor(uptimeSec / 86_400));
  }
  if (uptimeSec >= 3_600) {
    return tr("{0}小时", Math.floor(uptimeSec / 3_600));
  }
  if (uptimeSec >= 60) {
    return tr("{0}分", Math.floor(uptimeSec / 60));
  }
  return tr("<1分");
}

export function sortClientsList(
  clients: ReadonlyArray<ClientDevice>,
  sortBy: ClientSortKey,
): ClientDevice[] {
  return [...clients].sort((a, b) => {
    if (a.online !== b.online) return a.online ? -1 : 1;
    if (sortBy === "rate") {
      const score = (x: ClientDevice) =>
        typeof x.rxMbps === "number" || typeof x.txMbps === "number"
          ? (typeof x.rxMbps === "number" ? x.rxMbps : 0) + (typeof x.txMbps === "number" ? x.txMbps : 0)
          : -1;
      const diff = score(b) - score(a);
      if (diff !== 0) return diff;
    }
    if (sortBy === "uptime") {
      const uptime = (x: ClientDevice) =>
        x.online && typeof x.uptimeSec === "number" && Number.isFinite(x.uptimeSec) && x.uptimeSec > 0
          ? x.uptimeSec
          : -1;
      const diff = uptime(b) - uptime(a);
      if (diff !== 0) return diff;
      return (a.alias || a.name).localeCompare(b.alias || b.name, "zh-CN");
    }
    if (sortBy === "name") {
      return (a.alias || a.name).localeCompare(b.alias || b.name, "zh-CN");
    }
    const traffic = (x: ClientDevice) =>
      typeof x.totalRxGb === "number" || typeof x.totalTxGb === "number"
        ? (typeof x.totalRxGb === "number" ? x.totalRxGb : 0) + (typeof x.totalTxGb === "number" ? x.totalTxGb : 0)
        : -1;
    return traffic(b) - traffic(a);
  });
}
