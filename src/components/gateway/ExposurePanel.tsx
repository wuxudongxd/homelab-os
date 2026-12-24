import { tr } from "../../i18n/index.ts";
import { GatewayPanel, GatewayRow, unknownSources, useGatewayData } from "./GatewayTable";

const sources = { static: tr("静态"), upnp: "UPnP", kernel: tr("仅内核") };
type ExposureKind = "input" | "forward" | "dnat";
interface Exposure {
  kind: ExposureKind; source: keyof typeof sources; consistency: "match" | "mismatch" | "unknown";
  protocol: string; externalPort?: string; target?: string; internalPort?: string; family: string; name?: string;
}

// Stock firewall allowances (ping, DHCP client, IPsec passthrough) are not what
// "exposed" means to a reader. They stay available behind one line.
const SYSTEM_UDP = new Set(["68", "546", "500", "4500"]);
const isSystem = (r: Exposure) => r.kind !== "dnat" && r.source === "static" &&
  (!/^(tcp|udp|any)$/.test(r.protocol) || (r.protocol === "udp" && SYSTEM_UDP.has(r.externalPort ?? "") && r.consistency !== "mismatch"));

function Row({ r }: { r: Exposure }) {
  const target = r.target || (r.kind === "input" ? tr("网关") : r.kind === "forward" ? tr("内网") : tr("未知"));
  const dest = r.internalPort ? (target.includes(":") ? "[" + target + "]" : target) + ":" + r.internalPort : target;
  const port = r.externalPort === "unknown" ? tr("未知") : r.externalPort;
  return (
    <GatewayRow
      name={<span className="u5-mono">{r.protocol === "any" ? tr("全部") : r.protocol.toUpperCase()}{port ? " " + port : ""}</span>}
      detail={(r.name ? r.name + " / " : "") + "→ " + dest}
      value={r.consistency === "mismatch"
        ? <span className="font-medium text-[var(--u5-warn)]">{tr("与内核不一致")}</span>
        : sources[r.source] + (r.family === "ipv6" ? " / IPv6" : "")}
    />
  );
}

export function ExposurePanel({
  dualNode = false,
  wanIsPrivate = false,
}: {
  dualNode?: boolean;
  wanIsPrivate?: boolean;
} = {}) {
  const { data, status } = useGatewayData<{ entries: Exposure[]; sources: Record<string, boolean> }>("/api/v1/gateway/exposure");
  const sourceLabels: Record<string, string> = dualNode
    ? { static: tr("主路由转发"), upnp: tr("UPnP 租约") }
    : { static: tr("防火墙配置"), upnp: tr("UPnP 租约"), kernel: tr("内核规则") };
  const unknown = data && unknownSources(data.sources, sourceLabels);
  const open = data?.entries.filter(r => !isSystem(r)) ?? [];
  const system = data?.entries.filter(isSystem) ?? [];
  return (
    <GatewayPanel title={tr("对外暴露")} status={status || unknown || ""}
      action={data && (
        <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {wanIsPrivate && open.length > 0
            ? tr("{0} 个主路由转发（光猫 NAT 后）", open.length)
            : tr("{0} 个入口", open.length)}
        </span>
      )}>
      {open.length > 0 && <div className="divide-y divide-[var(--u5-hairline)]">{open.map((r, i) => <Row key={i} r={r} />)}</div>}
      {system.length > 0 && (
        <details className="ui-hairline-t">
          <summary className="flex min-h-11 cursor-pointer items-center px-4 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-2)]">{tr("系统默认放行 {0} 项", system.length)}</summary>
          <div className="divide-y divide-[var(--u5-hairline)] ui-hairline-t">{system.map((r, i) => <Row key={i} r={r} />)}</div>
        </details>
      )}
    </GatewayPanel>
  );
}
