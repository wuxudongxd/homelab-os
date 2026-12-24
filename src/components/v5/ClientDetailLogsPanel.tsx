import { tr } from "../../i18n/index.ts";
import { useEffect, useMemo, useState } from "react";
import type { ApRadioNode, ClientDevice, LiveFlow } from "../../types/network";
import {
  fetchLiveClientAudit,
  type LiveClientAuditEvent,
  type LiveClientAuditResponse,
} from "../../engine/liveAdapter";
import { ConnectionLogList } from "./ConnectionLogList";
import {
  aggregateClientDomains,
  matchesClientAuditIdentity,
  summarizeTimelineSlots,
  useClientDnsStream,
  type AuditWindow,
} from "../../features/clients/useClientLogs";
import { ClientTimelineSection } from "../../features/clients/ClientTimelineSection";
import { ClientEventLogSection } from "../../features/clients/ClientEventLogSection";
import { ClientFlowLogSection } from "../../features/clients/ClientFlowLogSection";

export type ClientModalTab = "overview" | "timeline" | "events" | "live";

export function ClientDetailLogsPanel({
  client,
  apNodes,
  tab,
  flows,
  showDnsStream = true,
  windowKey: controlledWindow,
  onWindowChange,
  onOpenFlows,
}: {
  client: ClientDevice;
  apNodes?: ApRadioNode[];
  tab: Exclude<ClientModalTab, "overview">;
  flows: LiveFlow[];
  showDnsStream?: boolean;
  windowKey?: AuditWindow;
  onWindowChange?: (next: AuditWindow) => void;
  onOpenFlows?: (query: string) => void;
}) {
  const [localWindows, setLocalWindows] = useState<{ audit: AuditWindow; event: AuditWindow }>({
    audit: "24h",
    event: "7d",
  });
  const [domainQuery, setDomainQuery] = useState("");
  const [timelineView, setTimelineView] = useState<"slots" | "domains">("slots");
  const [eventFilter, setEventFilter] = useState<"all" | LiveClientAuditEvent["kind"]>("all");
  const [auditState, setAuditState] = useState<{
    result: { client: string; query: string; data: LiveClientAuditResponse } | null;
    loading: boolean;
    error: string | null;
  }>({ result: null, loading: false, error: null });
  const [visibleLimit, setVisibleLimit] = useState(80);

  const isControlled = controlledWindow !== undefined;
  const auditWindow = controlledWindow ?? localWindows.audit;
  const eventWindow: AuditWindow =
    controlledWindow !== undefined
      ? controlledWindow === "1h" || controlledWindow === "6h"
        ? "24h"
        : controlledWindow
      : localWindows.event;

  const setAuditWindow = (next: AuditWindow) => {
    if (onWindowChange) onWindowChange(next);
    else setLocalWindows((prev) => ({ ...prev, audit: next }));
  };

  const setEventWindow = (next: AuditWindow) => {
    if (onWindowChange) onWindowChange(next);
    else setLocalWindows((prev) => ({ ...prev, event: next }));
  };

  const dnsStream = useClientDnsStream(tab === "live" && showDnsStream, client.ip || "", client.mac || "");

  useEffect(() => {
    setAuditState({ result: null, loading: false, error: null });
    setDomainQuery("");
    setVisibleLimit(80);
  }, [client.mac, client.ip]);

  const effectiveWindow: AuditWindow = tab === "events" ? eventWindow : auditWindow;
  const query = tab === "timeline" ? domainQuery.trim() : "";
  const clientKey = JSON.stringify([client.mac, client.ip]);
  const { result, loading: auditLoading, error: auditError } = auditState;
  // The last answer for this device stays visible while another period loads.
  const previous = result?.client === clientKey && result.query === query ? result.data : null;
  const previousRows = tab === "events"
      ? previous?.events?.filter((e) => eventFilter === "all" || e.kind === eventFilter)
      : previous?.timeline;
  // An empty old answer must not read as "nothing in the new period".
  const audit = previous && (previous.window === effectiveWindow || previousRows?.length) ? previous : null;
  const refreshing = audit != null && audit.window !== effectiveWindow;

  useEffect(() => {
    setVisibleLimit(80);
  }, [tab, timelineView, effectiveWindow, domainQuery, eventFilter]);

  useEffect(() => {
    if (tab !== "timeline" && tab !== "events") return;
    const ctrl = new AbortController();
    setAuditState((prev) => ({ ...prev, loading: true, error: null }));
    const timer = window.setTimeout(async () => {
      const res = await fetchLiveClientAudit(client.mac, client.ip, effectiveWindow, query, ctrl.signal);
      if (ctrl.signal.aborted) return;
      if (
        !res?.ok ||
        res.window !== effectiveWindow ||
        !matchesClientAuditIdentity(res, client.mac, client.ip)
      ) {
        setAuditState({
          result: null,
          loading: false,
          error: tr("未能读取该设备的归档日志，请稍后重试"),
        });
      } else {
        setAuditState({ result: { client: clientKey, query, data: res }, loading: false, error: null });
      }
    }, query ? 220 : 0);
    return () => {
      window.clearTimeout(timer);
      ctrl.abort();
    };
  }, [tab, client.mac, client.ip, effectiveWindow, query, clientKey]);

  const timelineSlots = useMemo(
    () => [...(audit?.timeline ?? [])].sort((a, b) => b.ts - a.ts),
    [audit],
  );
  const aggregatedDomains = useMemo(() => aggregateClientDomains(timelineSlots), [timelineSlots]);
  const timelineSummary = useMemo(
    () => summarizeTimelineSlots(timelineSlots, aggregatedDomains.length),
    [timelineSlots, aggregatedDomains.length],
  );
  const filteredEvents = useMemo(() => {
    const list = [...(audit?.events ?? [])].sort((a, b) => b.ts - a.ts);
    return eventFilter === "all" ? list : list.filter((e) => e.kind === eventFilter);
  }, [audit, eventFilter]);

  const deviceLiveFlows = useMemo(() => {
    const ip = (client.ip || "").trim();
    const id = client.id;
    return flows
      .filter((f) => (ip && f.clientIp === ip) || f.clientId === id)
      .sort((a, b) => b.rateMbps - a.rateMbps || b.totalMb - a.totalMb);
  }, [flows, client.ip, client.id]);

  if (tab === "timeline") {
    return (
      <div aria-busy={refreshing} className="u5-swap">
        <ClientTimelineSection
          isControlled={isControlled}
          auditWindow={auditWindow}
          onAuditWindowChange={setAuditWindow}
          domainQuery={domainQuery}
          onDomainQueryChange={setDomainQuery}
          timelineView={timelineView}
          onTimelineViewChange={setTimelineView}
          audit={audit}
          auditLoading={auditLoading}
          auditError={auditError}
          timelineSlots={timelineSlots}
          aggregatedDomains={aggregatedDomains}
          timelineSummary={timelineSummary}
          visibleLimit={visibleLimit}
          onLoadMore={() => setVisibleLimit((n) => n + 100)}
        />
      </div>
    );
  }

  if (tab === "events") {
    return (
      <div aria-busy={refreshing} className="u5-swap">
        <ClientEventLogSection
          isControlled={isControlled}
          effectiveWindow={effectiveWindow}
          eventWindow={eventWindow}
          onEventWindowChange={setEventWindow}
          eventFilter={eventFilter}
          onEventFilterChange={setEventFilter}
          audit={audit}
          auditLoading={auditLoading}
          auditError={auditError}
          filteredEvents={filteredEvents}
          visibleLimit={visibleLimit}
          onLoadMore={() => setVisibleLimit((n) => n + 100)}
          renderEventList={(events) => (
            <ConnectionLogList items={events.map((event) => ({ event }))} hideDate apNodes={apNodes} />
          )}
        />
      </div>
    );
  }

  return (
    <ClientFlowLogSection
      client={client}
      deviceLiveFlows={deviceLiveFlows}
      showDnsStream={showDnsStream}
      dnsRowsCount={dnsStream.dnsRows.length}
      filteredDnsRows={dnsStream.filteredDnsRows}
      dnsPaused={dnsStream.dnsPaused}
      dnsReady={dnsStream.dnsReady}
      dnsFilter={dnsStream.dnsFilter}
      onToggleDnsPaused={() => dnsStream.setDnsPaused((v) => !v)}
      onClearDnsRows={dnsStream.clearDnsRows}
      onDnsFilterChange={dnsStream.setDnsFilter}
      onOpenFlows={onOpenFlows}
    />
  );
}
