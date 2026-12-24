import { tr } from "../../i18n/index.ts";
import type { GatewayRouterPort, GatewayRouterTelemetry } from "../../types/network";
import { HardwareGlyph } from "../HardwareGlyph";
import { PortSocketSvg, fmtCompactRate, fmtUptimeZh } from "../v5/UniFiPrimitives";

function portSpeedLabel(p: GatewayRouterPort): string {
  if (!p.linkUp) return tr("未连接");
  const spd = p.speedMbps ?? p.maxSpeedMbps;
  return spd >= 2500 ? "2.5G" : spd >= 1000 ? "1G" : `${spd}M`;
}

function authNotice(router: GatewayRouterTelemetry): string | null {
  if (router.authenticated && router.online && !router.degraded) return null;
  if (router.lastError) return router.lastError;
  switch (router.authState) {
    case "unconfigured":
      return `${tr("未配置")} / ${tr("降级")}`;
    case "auth_failed":
      return tr("配置异常");
    case "unreachable":
      return tr("不可达");
    default:
      return tr("降级");
  }
}

/**
 * Companion main router hardware card for dual-node topology (snap.gatewayRouter).
 * Displays measured status, WAN/LAN KPIs, and physical RJ45 port strip with honest em-dash gaps.
 */
export function GatewayRouterCard({
  router,
  onSelectUplinkPort,
}: {
  router: GatewayRouterTelemetry;
  onSelectUplinkPort?: () => void;
}) {
  const notice = authNotice(router);
  const healthy = router.online && router.authenticated && !router.degraded;
  const ports = router.ports ?? [];
  const wanProto = router.wanProto ? router.wanProto.toUpperCase() : "WAN";
  const hasRates = typeof router.wanUpMbps === "number" || typeof router.wanDownMbps === "number";

  return (
    <section className="u5-m-card flex flex-col gap-3.5 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2.5">
          <HardwareGlyph kind="router-be3600" size="md" />
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <span className="truncate text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
                {router.model || router.name || tr("主路由")}
              </span>
              <span
                className={`h-2 w-2 shrink-0 rounded-full ${
                  healthy ? "bg-[var(--u5-ok)]" : router.online ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-bad)]"
                }`}
                aria-label={healthy ? tr("在线") : router.online ? tr("降级") : tr("离线")}
              />
            </div>
            <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {router.ip}
              {router.romVersion ? ` / ${router.romVersion}` : ""}
              {router.locale ? ` / ${router.locale}` : ""}
            </div>
          </div>
        </div>
        {hasRates && (
          <div className="u5-mono flex items-center gap-2.5 text-[length:var(--u5-fs-sm)]">
            <span className="text-[var(--rate-up)]">↑ {fmtCompactRate(router.wanUpMbps)}</span>
            <span className="text-[var(--rate-down)]">↓ {fmtCompactRate(router.wanDownMbps)}</span>
          </div>
        )}
      </div>

      {notice && (
        <div className="rounded-[var(--u5-r-ctrl)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          {notice}
        </div>
      )}

      {(typeof router.ledOn === "boolean" || typeof router.guestWifiEnabled === "boolean") && (
        <div className="flex flex-wrap items-center gap-2">
          {typeof router.ledOn === "boolean" && (
            <span className="inline-flex items-center gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/65 px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">
              <span
                className={`h-1.5 w-1.5 rounded-full ${
                  router.ledOn ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]"
                }`}
              />
              <span>{tr("指示灯")}</span>
              <span className={router.ledOn ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}>
                {router.ledOn ? tr("开启") : tr("关闭")}
              </span>
            </span>
          )}
          {typeof router.guestWifiEnabled === "boolean" && (
            <span className="inline-flex items-center gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/65 px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">
              <span
                className={`h-1.5 w-1.5 rounded-full ${
                  router.guestWifiEnabled ? "bg-[var(--u5-blue)]" : "bg-[var(--u5-ink-3)]"
                }`}
              />
              <span>{tr("访客 Wi-Fi")}</span>
              <span className={router.guestWifiEnabled ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink-3)]"}>
                {router.guestWifiEnabled
                  ? router.guestWifiSsid
                    ? `${tr("开启")} (${router.guestWifiSsid})`
                    : tr("开启")
                  : tr("关闭")}
              </span>
            </span>
          )}
        </div>
      )}

      <div className="grid grid-cols-2 divide-x divide-[var(--u5-border)] py-1 text-center sm:grid-cols-4">
        <div className="px-2">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{wanProto}</div>
          <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {router.wanIp || "—"}
          </div>
        </div>
        <div className="px-2">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("内存占用")}</div>
          <div className="u5-mono mt-0.5 whitespace-nowrap text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {typeof router.memUsedPct === "number"
              ? `${Math.round(router.memUsedPct)}%${router.memTotalMb ? ` / ${router.memTotalMb}M` : ""}`
              : "—"}
          </div>
        </div>
        <div className="px-2">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("在线终端")}</div>
          <div className="u5-mono mt-0.5 whitespace-nowrap text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {typeof router.onlineClients === "number"
              ? `${router.onlineClients}${typeof router.totalClients === "number" ? ` / ${router.totalClients}` : ""}`
              : "—"}
          </div>
        </div>
        <div className="px-2">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("运行时长")}</div>
          <div className="u5-mono mt-0.5 whitespace-nowrap text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {fmtUptimeZh(router.uptimeSec)}
          </div>
        </div>
      </div>

      {ports.length > 0 && (
        <div
          className="grid grid-cols-4 gap-2 border-t border-[var(--u5-hairline)] pt-3"
          role="group"
          aria-label={tr("以太网端口")}
        >
          {ports.map((p) => {
            const hasNamedHostLan = ports.some((port) => port.role === "lan" && port.linkUp && Boolean(port.peerName));
            const isHostUplink =
              p.role === "lan" &&
              p.linkUp &&
              (hasNamedHostLan ? Boolean(p.peerName) : p.maxSpeedMbps >= 2500);
            const clickable = isHostUplink && Boolean(onSelectUplinkPort);
            const inner = (
              <>
                <span className="u5-mono text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                  P{p.index} {p.role.toUpperCase()}
                </span>
                <PortSocketSvg up={p.linkUp} speedMbps={p.speedMbps ?? p.maxSpeedMbps} selected={false} />
                <span
                  className={`u5-mono text-[length:var(--u5-fs-xs)] font-medium ${
                    p.linkUp ? "text-[var(--u5-ink)]" : "text-[var(--u5-ink-3)]"
                  }`}
                >
                  {portSpeedLabel(p)}
                </span>
                <span className="w-full truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {p.peerName || (p.maxSpeedMbps >= 2500 ? "2.5G" : "1G")}
                </span>
              </>
            );
            return clickable ? (
              <button
                key={p.index}
                type="button"
                onClick={onSelectUplinkPort}
                className="flex flex-col items-center gap-1 rounded-[var(--u5-r-ctrl)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 px-1.5 py-2 text-center transition hover:bg-[var(--u5-hover)]"
              >
                {inner}
              </button>
            ) : (
              <div
                key={p.index}
                className="flex flex-col items-center gap-1 rounded-[var(--u5-r-ctrl)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/40 px-1.5 py-2 text-center"
              >
                {inner}
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}
