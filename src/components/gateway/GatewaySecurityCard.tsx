import { tr } from "../../i18n/index.ts";
import { useEffect, useMemo, useState } from "react";
import type {
  Authelia24hSummary,
  GatewaySecurityPayload,
  SplitDnsSummary,
  TailscalePeerInfo,
  TlsCertInfo,
} from "../../types/network";
import { fetchGatewaySecurity } from "../../engine/api/phase2Api";
import { pollVisible } from "../../engine/visiblePolling";
import { IconShieldCheck } from "../v5/KubaiIcons";
import {
  certStatusMeta,
  hasGatewaySecurityContent,
  peerLinkMeta,
  sortTailscalePeers,
} from "./gatewaySecurityModel";

const TONE_BADGE_CLASS = {
  ok: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]",
  warn: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]",
  bad: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]",
  muted: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]",
} as const;

function CertsBlock({ certs }: { certs: TlsCertInfo[] }) {
  if (certs.length === 0) return null;
  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-2)]">
          {tr("TLS 证书")}
        </span>
        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("{0} 张", certs.length)}
        </span>
      </div>
      <div className="divide-y divide-[var(--u5-hairline)] rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] px-3">
        {certs.map((cert) => {
          const meta = certStatusMeta(cert);
          return (
            <div key={`${cert.domain}-${cert.notAfter}`} className="flex items-center justify-between gap-3 py-2.5">
              <div className="min-w-0 flex-1">
                <div className="u5-mono truncate text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                  {cert.domain}
                </div>
                {cert.issuer && (
                  <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {cert.issuer}
                  </div>
                )}
              </div>
              <span className={`u5-badge u5-mono shrink-0 ${TONE_BADGE_CLASS[meta.tone]}`}>
                {meta.text}
              </span>
            </div>
          );
        })}
      </div>
    </div>
  );
}

function AutheliaBlock({ authelia }: { authelia: Authelia24hSummary }) {
  if (!authelia.configured) return null;
  const statusTone = authelia.running ? "ok" : "bad";
  const statusText = authelia.running ? tr("运行中") : tr("已停止");
  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-2)]">
          {tr("Authelia SSO (24 小时)")}
        </span>
        <span className={`u5-badge shrink-0 ${TONE_BADGE_CLASS[statusTone]}`}>
          {authelia.health ? `${statusText} / ${authelia.health}` : statusText}
        </span>
      </div>
      <div className="grid grid-cols-3 gap-2">
        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-3 py-2">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("登录成功")}</div>
          <div className={`u5-mono mt-0.5 text-[length:var(--u5-fs-md)] font-semibold ${authelia.loginSuccess24h > 0 ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink)]"}`}>
            {authelia.loginSuccess24h}
          </div>
        </div>
        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-3 py-2">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("登录失败")}</div>
          <div className={`u5-mono mt-0.5 text-[length:var(--u5-fs-md)] font-semibold ${authelia.loginFailed24h > 0 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-2)]"}`}>
            {authelia.loginFailed24h}
          </div>
        </div>
        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-3 py-2">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("拦截封禁")}</div>
          <div className={`u5-mono mt-0.5 text-[length:var(--u5-fs-md)] font-semibold ${authelia.blocked24h > 0 ? "text-[var(--u5-bad)]" : "text-[var(--u5-ink-2)]"}`}>
            {authelia.blocked24h}
          </div>
        </div>
      </div>
    </div>
  );
}

function SplitDnsBlock({ dns }: { dns: SplitDnsSummary }) {
  if (!dns.configured) return null;
  const statusTone = dns.running ? "ok" : "bad";
  const mapping = [dns.domain, dns.targetIp].filter(Boolean).join(" -> ");
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] px-3 py-2.5">
      <div className="min-w-0 flex-1">
        <div className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
          {tr("内网分流解析 (Split DNS)")}
        </div>
        {mapping && (
          <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {mapping}
          </div>
        )}
      </div>
      <span className={`u5-badge shrink-0 ${TONE_BADGE_CLASS[statusTone]}`}>
        {dns.running ? tr("运行中") : tr("已停止")}
      </span>
    </div>
  );
}

function TailscalePeersBlock({
  tailscale,
}: {
  tailscale: GatewaySecurityPayload["tailscale"];
}) {
  const [expanded, setExpanded] = useState(false);
  const peers = useMemo(() => sortTailscalePeers(tailscale.peers), [tailscale.peers]);
  if (!tailscale.online && peers.length === 0) return null;

  const limit = 6;
  const visiblePeers: TailscalePeerInfo[] = expanded ? peers : peers.slice(0, limit);
  const selfMeta = [
    tailscale.selfHostName,
    tailscale.ip,
    tailscale.selfRelay ? `DERP ${tailscale.selfRelay.toUpperCase()}` : "",
  ]
    .filter(Boolean)
    .join(" / ");

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-2)]">
          {tr("Tailscale 对端明细")}
        </span>
        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("直连 {0}", tailscale.directPeers)} / {tr("中继 {0}", tailscale.relayPeers)}
        </span>
      </div>
      {selfMeta && (
        <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("本机")}: {selfMeta}
        </div>
      )}
      {visiblePeers.length > 0 && (
        <div className="divide-y divide-[var(--u5-hairline)] rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] px-3">
          {visiblePeers.map((peer) => {
            const link = peerLinkMeta(peer);
            const sub = [peer.ip, peer.os].filter(Boolean).join(" / ");
            return (
              <div key={`${peer.hostName}-${peer.ip ?? ""}`} className="flex items-center justify-between gap-3 py-2">
                <div className="flex min-w-0 flex-1 items-center gap-2">
                  <span
                    className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                      peer.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-border-strong)]"
                    }`}
                    aria-hidden="true"
                  />
                  <div className="min-w-0 flex-1">
                    <div className={`truncate text-[length:var(--u5-fs-sm)] font-medium ${peer.online ? "text-[var(--u5-ink)]" : "text-[var(--u5-ink-3)]"}`}>
                      {peer.hostName}
                    </div>
                    {sub && (
                      <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                        {sub}
                      </div>
                    )}
                  </div>
                </div>
                <span className={`u5-badge u5-mono shrink-0 ${TONE_BADGE_CLASS[link.tone]}`}>
                  {link.label}
                </span>
              </div>
            );
          })}
        </div>
      )}
      {peers.length > limit && (
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="self-start text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline"
        >
          {expanded ? tr("收起对端列表") : tr("展开全部对端 ({0})", peers.length)}
        </button>
      )}
    </div>
  );
}

/**
 * Self-contained Gateway Security & Remote Access card polling GET /api/v1/gateway/security.
 * Renders nothing when no TLS certs, Authelia, Split DNS, or Tailscale data are configured.
 */
export function GatewaySecurityCard({ className = "" }: { className?: string }) {
  const [data, setData] = useState<GatewaySecurityPayload | null>(null);

  useEffect(() => {
    let request: AbortController | null = null;
    return pollVisible(
      async () => {
        request = new AbortController();
        const res = await fetchGatewaySecurity(request.signal);
        if (request.signal.aborted) return;
        if (res && res.ok) setData(res);
      },
      () => request?.abort(),
      60_000,
      true,
    );
  }, []);

  if (!hasGatewaySecurityContent(data) || !data) return null;

  return (
    <section
      className={`u5-m-card flex flex-col gap-4 p-4 md:border md:border-[var(--u5-hairline)] md:p-5 md:shadow-none ${className}`.trim()}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <IconShieldCheck size={16} className="shrink-0 text-[var(--u5-blue)]" />
          <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {tr("网关安全与远程访问")}
          </span>
        </div>
        {data.tailscale.version && (
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            Tailscale {data.tailscale.version}
          </span>
        )}
      </div>

      <CertsBlock certs={data.certs} />
      <AutheliaBlock authelia={data.authelia} />
      <SplitDnsBlock dns={data.dns} />
      <TailscalePeersBlock tailscale={data.tailscale} />
    </section>
  );
}
