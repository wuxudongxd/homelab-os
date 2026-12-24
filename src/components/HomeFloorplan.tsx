import { tr } from "../i18n/index.ts";
import React, { useContext, useEffect, useMemo, useRef, useState } from "react";
import {
  IconMap as MapIcon,
  IconUpload as Upload,
} from "./v5/KubaiIcons";
import { InspectorDialog } from "./clients/ClientUi";
import { resolveCapabilities } from "../engine/capabilities";
import type { FloorplanSpatialPayload, NetworkSnapshot } from "../types/network";
import {
  captureFloorplanSurvey,
  deleteFloorplanSurvey,
  fetchFloorplanConfig,
  fetchFloorplanLayout,
  fetchFloorplanPresence,
  fetchFloorplanSpatial,
  saveFloorplanPins,
  type FloorplanPresenceSensor,
  type FloorplanSurveyRecord,
} from "../engine/liveAdapter";
import {
  buildCalibratedBandField,
  computeDownlinkOffsetDb,
  type ApCoordsMap,
  type ApNodePin,
} from "../engine/rfCalibration";
import { LiveRefresh, pollVisible } from "../engine/visiblePolling";
import { isWeakWifiRssi } from "../lib/signalTone";
import {
  HOST_PIN_KEY,
  MODEM_PIN_KEY,
  STORAGE_PINS_KEY,
  STORAGE_SURVEY_CLIENT_KEY,
  buildSurveyClientOptions,
  buildWirePinsPayload,
  clearStoredLayout,
  computeDefaultPinsForLayout,
  computeRoomCoverage,
  computeStageMetrics,
  getPrimaryApNode,
  loadPinsMap,
  loadStoredLayout,
  loadSurveyClientMac,
  parseFloorplanLayoutFile,
  resolveApPinsForLayout,
  type FloorplanLayerMode,
  type FloorplanLayoutConfig,
  type FloorplanViewMode,
  type HeatBand,
} from "../features/topology/floorplan/floorplanCalc";
import { FloorplanControls } from "../features/topology/floorplan/FloorplanControls";
import {
  FloorplanCoverageMatrix,
  FloorplanLegend,
  FloorplanPresencePanel,
  FloorplanWeakClientsList,
} from "../features/topology/floorplan/FloorplanLegend";
import { FloorplanSpatialPanel } from "../features/topology/floorplan/FloorplanSpatialPanel";
import { FloorplanSvgCanvas } from "../features/topology/floorplan/FloorplanSvgCanvas";

function FloorplanEmptyState({
  loading,
  error,
  onImportClick,
}: {
  loading: boolean;
  error: string | null;
  onImportClick: () => void;
}) {
  return (
    <div className="min-h-0 flex-1 px-4 pt-2 pb-4 md:overflow-y-auto md:p-[var(--u5-gutter)] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
      <div className="mx-auto flex max-w-[1440px] flex-col items-center justify-center py-12">
        <section className="ui-panel flex w-full max-w-[440px] flex-col items-center px-6 py-10 text-center">
          <div className="flex h-12 w-12 items-center justify-center rounded-full bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
            <MapIcon size={22} />
          </div>
          <h3 className="mt-4 text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {loading ? tr("正在加载户型配置…") : tr("未配置户型图")}
          </h3>
          {!loading && (
            <>
              <p className="mt-1.5 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                {tr("可导入 JSON 户型配置文件，或在站点根目录部署 floorplan-layout.json")}
              </p>
              <button
                type="button"
                onClick={onImportClick}
                className="u5-btn u5-btn-primary mt-5"
              >
                <Upload size={14} />
                <span>{tr("导入户型配置 (JSON)")}</span>
              </button>
              {error && <p className="mt-3 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-bad)]">{error}</p>}
            </>
          )}
        </section>
      </div>
    </div>
  );
}

function FloorplanRightColumn({
  layerMode,
  spatial,
  layout,
  sensors,
  nowSec,
  roomCoverage,
  calMode,
  calBadgeText,
  apNodes,
  radioPerClientRssi,
  weakClients,
  onSelectClient,
}: {
  layerMode: FloorplanLayerMode;
  spatial: FloorplanSpatialPayload | null;
  layout: FloorplanLayoutConfig;
  sensors: FloorplanPresenceSensor[];
  nowSec: number;
  roomCoverage: ReturnType<typeof computeRoomCoverage>;
  calMode: Parameters<typeof FloorplanCoverageMatrix>[0]["calMode"];
  calBadgeText: string;
  apNodes: NetworkSnapshot["apNodes"];
  radioPerClientRssi: boolean;
  weakClients: Parameters<typeof FloorplanWeakClientsList>[0]["weakClients"];
  onSelectClient: (clientId: string) => void;
}) {
  return (
    <div className="space-y-4 lg:col-span-5">
      {layerMode === "spatial" ? (
        <>
          <FloorplanSpatialPanel spatial={spatial} layout={layout} />
          <FloorplanPresencePanel sensors={sensors} nowSec={nowSec} />
        </>
      ) : (
        <>
          <FloorplanCoverageMatrix roomCoverage={roomCoverage} calMode={calMode} calBadgeText={calBadgeText} apNodes={apNodes} />
          <FloorplanPresencePanel sensors={sensors} nowSec={nowSec} />
          {radioPerClientRssi && (
            <section className="ui-panel overflow-hidden">
              <div className="flex items-center justify-between gap-2 px-4 py-3 ui-hairline-b">
                <h3 className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
                  {tr("弱信号设备")}{" "}<span className="whitespace-nowrap">(&lt;-65 dBm)</span>
                </h3>
                <span className="shrink-0 whitespace-nowrap u5-mono text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-warn)]">
                  {tr("{0} 台", weakClients.length)}
                </span>
              </div>
              <FloorplanWeakClientsList weakClients={weakClients} onSelectClient={onSelectClient} />
            </section>
          )}
        </>
      )}
    </div>
  );
}

export function HomeFloorplan({
  snap,
  settingsOpen,
  closeSettings,
  toolbar,
  onSelectClient,
}: {
  snap: NetworkSnapshot;
  onSelectClient: (clientId: string) => void;
  toolbar?: (extra: React.ReactNode) => React.ReactNode;
  settingsOpen?: boolean;
  closeSettings?: () => void;
}) {
  const live = useContext(LiveRefresh);
  const caps = resolveCapabilities(snap);
  const walkTestEnabled = caps.wifiWalkTest;
  const fileInputRef = useRef<HTMLInputElement>(null);
  const noticeTimerRef = useRef<number | null>(null);

  const [layoutState, setLayoutState] = useState<{
    custom: FloorplanLayoutConfig | null;
    server: FloorplanLayoutConfig | null;
    loading: boolean;
    error: string | null;
  }>(() => {
    const stored = loadStoredLayout();
    return { custom: stored, server: null, loading: !stored, error: null };
  });
  const [ui, setUi] = useState<{
    layerMode: FloorplanLayerMode;
    heatBand: HeatBand;
    viewMode: FloorplanViewMode;
    savedNotice: string | null;
  }>({
    layerMode: "rf",
    heatBand: "5g",
    viewMode: "browse",
    savedNotice: null,
  });
  const [spatial, setSpatial] = useState<FloorplanSpatialPayload | null>(null);
  const [pinState, setPinState] = useState<{ local: ApCoordsMap; remote: ApCoordsMap | null }>(() => ({
    local: loadPinsMap(),
    remote: null,
  }));
  const [rf, setRf] = useState<{ surveys: FloorplanSurveyRecord[]; txPower5g: number; txPower24g: number }>({
    surveys: [],
    txPower5g: 31,
    txPower24g: 28,
  });
  const [surveyUi, setSurveyUi] = useState<{
    clientMac: string;
    needManualClient: boolean;
    capturingAt: { x: number; y: number } | null;
    feedback: { tone: "ok" | "error"; text: string } | null;
  }>(() => ({ clientMac: loadSurveyClientMac(), needManualClient: false, capturingAt: null, feedback: null }));
  const [presence, setPresence] = useState<{ sensors: FloorplanPresenceSensor[]; nowSec: number }>(() => ({
    sensors: [],
    nowSec: Math.floor(Date.now() / 1000),
  }));

  useEffect(() => {
    let active = true;
    void fetchFloorplanLayout().then((remoteLayout) => {
      if (active) setLayoutState((prev) => ({ ...prev, server: remoteLayout, loading: false }));
    });
    void fetchFloorplanConfig().then((remote) => {
      if (!active || !remote) return;
      setPinState((prev) => ({
        local: Object.keys(remote.pins).length > 0 ? { ...prev.local, ...remote.pins } : prev.local,
        remote: remote.pins,
      }));
      setRf({ surveys: remote.surveys, txPower5g: remote.txPower5gDbm, txPower24g: remote.txPower24gDbm });
      if (Object.keys(remote.pins).length > 0) {
        try { localStorage.setItem(STORAGE_PINS_KEY, JSON.stringify(remote.pins)); } catch (err) { void err; }
      }
    });
    return () => { active = false; };
  }, []);

  useEffect(() => {
    let activeCtrl: AbortController | null = null;
    return pollVisible(
      async () => {
        activeCtrl?.abort();
        const ctrl = new AbortController();
        activeCtrl = ctrl;
        const res = await fetchFloorplanPresence(ctrl.signal);
        if (!ctrl.signal.aborted && res) {
          setPresence({ sensors: res.sensors, nowSec: res.updatedAt || Math.floor(Date.now() / 1000) });
        }
      },
      () => {
        activeCtrl?.abort();
        activeCtrl = null;
      },
      4000,
      live,
    );
  }, [live]);

  useEffect(() => {
    if (ui.layerMode !== "spatial") return;
    let activeCtrl: AbortController | null = null;
    return pollVisible(
      async () => {
        activeCtrl?.abort();
        const ctrl = new AbortController();
        activeCtrl = ctrl;
        const res = await fetchFloorplanSpatial(ctrl.signal);
        if (!ctrl.signal.aborted && res) setSpatial(res);
      },
      () => {
        activeCtrl?.abort();
        activeCtrl = null;
      },
      5000,
      live,
    );
  }, [live, ui.layerMode]);

  useEffect(
    () => () => {
      if (noticeTimerRef.current !== null) {
        window.clearTimeout(noticeTimerRef.current);
        noticeTimerRef.current = null;
      }
    },
    [],
  );

  const layout = layoutState.custom ?? layoutState.server;
  const metrics = useMemo(() => (layout ? computeStageMetrics(layout) : null), [layout]);
  const primaryApId = getPrimaryApNode(snap.apNodes)?.id;
  const defaultPins = useMemo(() => (layout ? computeDefaultPinsForLayout(snap.apNodes, layout) : {}), [snap.apNodes, layout]);
  const resolvedPins = useMemo(
    () => (layout ? resolveApPinsForLayout(snap.apNodes, layout, pinState.local, pinState.remote) : {}),
    [snap.apNodes, layout, pinState.local, pinState.remote],
  );
  const apPinsKey = useMemo(() => {
    if (!layout) return "";
    return snap.apNodes
      .flatMap((ap) => {
        const coord = resolvedPins[ap.id];
        if (!coord) return [];
        const txBoost = ap.id === primaryApId ? 2 : 0;
        return [`${ap.id}\t${coord.x}\t${coord.y}\t${txBoost}`];
      })
      .sort()
      .join("\n");
  }, [layout, snap.apNodes, resolvedPins, primaryApId]);
  const apPinList = useMemo<ApNodePin[]>(() => {
    if (!apPinsKey) return [];
    return apPinsKey.split("\n").map((row) => {
      const [id, xStr, yStr, boostStr] = row.split("\t");
      return { id, x: Number(xStr), y: Number(yStr), txBoost: Number(boostStr) };
    });
  }, [apPinsKey]);
  const presenceByRoom = useMemo(() => {
    const map: Record<string, FloorplanPresenceSensor> = {};
    for (const s of presence.sensors) {
      if (s && s.roomId && (!map[s.roomId] || s.occupied)) map[s.roomId] = s;
    }
    return map;
  }, [presence.sensors]);

  const field5g = useMemo(
    () => (layout ? buildCalibratedBandField("5g", apPinList, layout.walls, layout.rooms, rf.surveys, rf.txPower5g, primaryApId, { widthMm: layout.widthMm, heightMm: layout.heightMm }) : null),
    [layout, apPinList, rf.surveys, rf.txPower5g, primaryApId],
  );
  const field24g = useMemo(
    () => (layout ? buildCalibratedBandField("2.4g", apPinList, layout.walls, layout.rooms, rf.surveys, rf.txPower24g, primaryApId, { widthMm: layout.widthMm, heightMm: layout.heightMm }) : null),
    [layout, apPinList, rf.surveys, rf.txPower24g, primaryApId],
  );
  const roomCoverage = useMemo(
    () => (layout && field5g && field24g ? computeRoomCoverage(layout.rooms, field5g, field24g) : []),
    [layout, field5g, field24g],
  );
  const surveyClientOptions = useMemo(() => buildSurveyClientOptions(snap.clients), [snap.clients]);
  const weakClients = useMemo(
    () =>
      snap.clients
        .filter((c): c is typeof c & { signalDbm: number } => c.online && isWeakWifiRssi(c.signalDbm))
        .sort((a, b) => a.signalDbm - b.signalDbm),
    [snap.clients],
  );

  const showNotice = (msg: string) => {
    if (noticeTimerRef.current !== null) window.clearTimeout(noticeTimerRef.current);
    setUi((prev) => ({ ...prev, savedNotice: msg }));
    noticeTimerRef.current = window.setTimeout(() => {
      noticeTimerRef.current = null;
      setUi((prev) => ({ ...prev, savedNotice: null }));
    }, 2200);
  };

  const persistPins = (next: ApCoordsMap) => {
    try { localStorage.setItem(STORAGE_PINS_KEY, JSON.stringify(next)); } catch (err) { void err; }
    void saveFloorplanPins(buildWirePinsPayload(next, snap.apNodes)).then((ok) => {
      if (ok) showNotice(tr("点位已同步"));
    });
  };

  const handleLayoutFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = "";
    if (!file) return;
    const res = await parseFloorplanLayoutFile(file);
    if (res.ok) {
      setLayoutState((prev) => ({ ...prev, custom: res.layout, loading: false, error: null }));
      showNotice(tr("已导入户型配置"));
    } else {
      setLayoutState((prev) => ({ ...prev, error: res.error }));
    }
  };

  const handleCapturePoint = async (pt: { x: number; y: number }) => {
    if (!walkTestEnabled) return;
    setSurveyUi((prev) => ({ ...prev, capturingAt: pt, feedback: null }));
    const res = await captureFloorplanSurvey({ x: pt.x, y: pt.y, clientMac: surveyUi.clientMac || undefined });
    if (res.ok && res.survey) {
      const saved = res.survey;
      setRf((prev) => ({ ...prev, surveys: [...prev.surveys, saved] }));
      const bandKey = saved.band === "2.4g" ? "2.4g" : "5g";
      const dlEst = Math.max(-95, Math.min(-28, saved.rssiDbm + computeDownlinkOffsetDb(saved.txPowerDbm, bandKey)));
      setSurveyUi((prev) => ({ ...prev, capturingAt: null, needManualClient: false, feedback: { tone: "ok", text: `${saved.clientName} ${bandKey.toUpperCase()} ${dlEst} dBm` } }));
    } else {
      setSurveyUi((prev) => ({ ...prev, capturingAt: null, needManualClient: res.code === "select_client" ? true : prev.needManualClient, feedback: { tone: "error", text: res.error || tr("点测失败，请重试") } }));
    }
  };

  const handleRemoveSurvey = async (id: string, e: React.MouseEvent) => {
    e.stopPropagation();
    if (await deleteFloorplanSurvey(id)) setRf((prev) => ({ ...prev, surveys: prev.surveys.filter((s) => s.id !== id) }));
  };

  const handleClearSurveys = async () => {
    if (await deleteFloorplanSurvey()) {
      setRf((prev) => ({ ...prev, surveys: [] }));
      setSurveyUi((prev) => ({ ...prev, feedback: { tone: "ok", text: tr("已清空全部实测点") } }));
    }
  };

  const hiddenFileInput = (
    <input ref={fileInputRef} type="file" accept=".json,application/json" className="hidden" onChange={(e) => void handleLayoutFileChange(e)} />
  );

  if (!layout || !metrics || !field5g || !field24g) {
    return (
      <>
        {hiddenFileInput}
        {toolbar?.(null)}
        <FloorplanEmptyState loading={layoutState.loading} error={layoutState.error} onImportClick={() => fileInputRef.current?.click()} />
      </>
    );
  }

  const isMoved = [...snap.apNodes.map((ap) => ap.id), HOST_PIN_KEY, MODEM_PIN_KEY].some((key) => {
    const cur = resolvedPins[key];
    const def = defaultPins[key];
    return Boolean(cur && def && (cur.x !== def.x || cur.y !== def.y));
  });
  const activeSurveys = rf.surveys.filter((s) => !s.stale);
  const activeCalSummary = ui.heatBand === "2.4g" ? field24g.summary : field5g.summary;
  const calBadgeText = activeCalSummary.mode === "calibrated" ? tr("实测校准 {0} 点", activeCalSummary.activeCount) : tr("模型推演");

  const effectiveViewMode: FloorplanViewMode = walkTestEnabled ? ui.viewMode : "browse";
  const primaryApIsBe3600 = Boolean(snap.gatewayRouter) || caps.topologyMode === "dual-node";
  const controls = (
    <FloorplanControls
      viewMode={effectiveViewMode}
      layerMode={ui.layerMode}
      onLayerModeChange={(layerMode) => setUi((prev) => ({ ...prev, layerMode }))}
      walkTestEnabled={walkTestEnabled}
      heatBand={ui.heatBand}
      onHeatBandChange={(heatBand) => setUi((prev) => ({ ...prev, heatBand }))}
      isMoved={isMoved}
      onResetPins={() => { setPinState({ local: defaultPins, remote: defaultPins }); persistPins(defaultPins); }}
      onSwitchViewMode={(next) => {
        if (next === "survey" && !walkTestEnabled) return;
        setUi((prev) => ({ ...prev, viewMode: next, heatBand: next === "survey" && prev.heatBand === "off" ? "5g" : prev.heatBand }));
        setSurveyUi((prev) => ({ ...prev, feedback: null, needManualClient: next === "browse" ? false : prev.needManualClient }));
      }}
      onImportLayoutClick={() => fileInputRef.current?.click()}
      hasCustomLayout={Boolean(layoutState.custom)}
      onClearCustomLayout={() => { clearStoredLayout(); setLayoutState((prev) => ({ ...prev, custom: null, error: null })); }}
      capturing={Boolean(surveyUi.capturingAt)}
      surveyFeedback={surveyUi.feedback}
      surveyCount={rf.surveys.length}
      onClearSurveys={() => void handleClearSurveys()}
      needManualClient={surveyUi.needManualClient}
      surveyClientMac={surveyUi.clientMac}
      onSelectSurveyClient={(mac) => {
        setSurveyUi((prev) => ({ ...prev, clientMac: mac }));
        try {
          if (mac) localStorage.setItem(STORAGE_SURVEY_CLIENT_KEY, mac);
          else localStorage.removeItem(STORAGE_SURVEY_CLIENT_KEY);
        } catch (err) { void err; }
      }}
      surveyClientOptions={surveyClientOptions}
    />
  );

  return (
    <>
      {hiddenFileInput}
      {toolbar?.(
        <div className="hidden min-w-0 flex-1 items-center gap-3 md:flex">
          <div className="min-w-0 flex-1">{controls}</div>
        </div>,
      )}
      <div className="min-h-0 flex-1 px-4 pt-2 pb-4 md:overflow-y-auto md:p-[var(--u5-gutter)] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
        <div className="mx-auto max-w-[1440px] space-y-3">
          {settingsOpen && closeSettings && (
            <InspectorDialog label={tr("户型图设置")} historyKey="floorplan-settings" onClose={closeSettings} header={<h2 className="text-[length:var(--u5-fs-md)] font-semibold">{tr("户型图设置")}</h2>}>
              <div className="p-4">{controls}</div>
            </InspectorDialog>
          )}
          {!toolbar && (
            <div className="flex items-center justify-between gap-3">
              <div className="min-w-0 flex-1">{controls}</div>
            </div>
          )}
          {layoutState.error && (
            <div className="ui-panel px-4 py-2 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-bad)]">{layoutState.error}</div>
          )}
          <div className="grid gap-4 lg:grid-cols-12">
            <FloorplanSvgCanvas
              layout={layout} metrics={metrics} ports={snap.ports} apNodes={snap.apNodes} primaryApId={primaryApId}
              primaryApIsBe3600={primaryApIsBe3600} layerMode={ui.layerMode} spatial={spatial}
              pins={resolvedPins} heatBand={ui.heatBand} viewMode={effectiveViewMode} field5g={field5g} field24g={field24g}
              presenceByRoom={presenceByRoom} activeSurveys={activeSurveys} capturingAt={surveyUi.capturingAt} savedNotice={ui.savedNotice}
              footer={effectiveViewMode === "browse" && ui.layerMode === "rf" ? <FloorplanLegend /> : undefined}
              onPinsChange={(next) => setPinState((prev) => ({ ...prev, local: next }))} onPinsCommit={persistPins}
              onCapturePoint={(pt) => void handleCapturePoint(pt)} onRemoveSurvey={(id, e) => void handleRemoveSurvey(id, e)}
            />
            <FloorplanRightColumn
              layerMode={ui.layerMode}
              spatial={spatial}
              layout={layout}
              sensors={presence.sensors}
              nowSec={presence.nowSec}
              roomCoverage={roomCoverage}
              calMode={activeCalSummary.mode}
              calBadgeText={calBadgeText}
              apNodes={snap.apNodes}
              radioPerClientRssi={caps.radioPerClientRssi}
              weakClients={weakClients}
              onSelectClient={onSelectClient}
            />
          </div>
        </div>
      </div>
    </>
  );
}
