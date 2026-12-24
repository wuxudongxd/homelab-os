import { tr } from "./i18n/index.ts";
import { Suspense, lazy, memo, useCallback, useEffect, useState, type ReactNode } from "react";
import { keepPageFor } from "./engine/pageUpdate.ts";
import { LiveRefresh } from "./engine/visiblePolling";
import type { MihomoMode, NetworkAccessInspectTarget } from "./types/network";
import {
  closeLiveMihomoConnection,
  sendLiveClientAlias,
  sendLiveDhcpStatic,
  sendLiveDockerAction,
  sendLiveMihomoDelay,
  sendLiveMihomoMode,
  sendLiveMihomoSelect,
  updateLiveMihomoRules,
} from "./engine/liveAdapter";
import { ErrorBoundary } from "./components/ErrorBoundary";
import { StatusPulseDot } from "./components/ui/Primitives";
import { ControlStatusBar } from "./components/control/ControlStatusBar";
import { N150Defs } from "./components/N150Defs";
import type { SearchTarget } from "./components/GlobalSearch";
import { UniFiShell, type V5Module } from "./components/v5/UniFiShell";
import { AuthGate, SsoForbiddenGate } from "./components/v5/AuthGate";
import { AuthProvider } from "./context/AuthContext";
import { CapsuleSeg, OutlineSeg } from "./components/v5/UniFiPrimitives";
import { getVisibleModuleTabs, isDualNodeMode, isFnosMode, resolvePolicyTab } from "./engine/capabilities";
import type { TopologySubTab } from "./components/v5/TopologyV5";
import type { ClientsSubTab } from "./components/v5/ClientsV5";
import type { HardwareSubTab } from "./components/v5/HardwareRadioV5";
import type { ProxySubTab } from "./components/v5/ProxyV5";
import type { PolicySubTab } from "./components/v5/PolicyV5";
import type { SpeedMode } from "./components/v5/SpeedV5";
import type { DockerV5Props } from "./components/v5/DockerDriveV5";
import type { ConsoleDestination } from "./components/v5/MobileConsoleV6";
import { useCompactLayout } from "./hooks/useCompactLayout";
import { useAuth } from "./hooks/useAuth";
import { useTheme } from "./hooks/useTheme";
import { useRouter, type AppRoute } from "./hooks/useRouter";
import type { DriveSection } from "./features/drive/DriveView";
import type { SettingKey } from "./features/settings/SettingsNavConfig";
import { telemetryStore, useCapabilities, useTelemetryControl } from "./store/telemetryStore";
import type { ThemePreference } from "./utils/theme";

// Route-level code splitting for every heavy console module
const loadOverview = () => import("./components/v5/OverviewV5");
const loadTopology = () => import("./components/v5/TopologyV5");
const loadClients = () => import("./components/v5/ClientsV5");
const loadHardware = () => import("./components/v5/HardwareRadioV5");
const loadTimeline = () => import("./features/timeline/TimelineView");
const loadProxy = () => import("./components/v5/ProxyV5");
const loadPolicy = () => import("./components/v5/PolicyV5");
const loadConsole = () => import("./components/v5/MobileConsoleV6");
const loadSpeed = () => import("./components/v5/SpeedV5");
const loadDocker = () => import("./features/docker/DockerView");
const loadDrive = () => import("./features/drive/DriveView");
const loadSettings = () => import("./components/v5/SettingsV5");

const MODULE_PRELOADERS: Record<V5Module, () => Promise<unknown>> = {
  overview: loadOverview,
  topology: loadTopology,
  clients: loadClients,
  hardware: loadHardware,
  timeline: loadTimeline,
  proxy: loadProxy,
  policy: loadPolicy,
  console: loadConsole,
  speed: loadSpeed,
  docker: loadDocker,
  drive: loadDrive,
  settings: loadSettings,
};

const OverviewV5 = lazy(() => loadOverview().then((m) => ({ default: m.OverviewV5 })));
const TopologyV5 = lazy(() => loadTopology().then((m) => ({ default: m.TopologyV5 })));
const ClientsV5 = lazy(() => loadClients().then((m) => ({ default: m.ClientsV5 })));
const HardwareRadioV5 = lazy(() => loadHardware().then((m) => ({ default: m.HardwareRadioV5 })));
const TimelineView = lazy(() => loadTimeline().then((m) => ({ default: m.TimelineView })));
const ProxyV5 = lazy(() => loadProxy().then((m) => ({ default: m.ProxyV5 })));
const PolicyV5 = lazy(() => loadPolicy().then((m) => ({ default: m.PolicyV5 })));
const MobileConsoleV6 = lazy(() => loadConsole().then((m) => ({ default: m.MobileConsoleV6 })));
const SpeedV5 = lazy(() => loadSpeed().then((m) => ({ default: m.SpeedV5 })));
const DockerV5 = lazy(() => loadDocker().then((m) => ({ default: m.DockerV5 })));
const DriveV5 = lazy(() => loadDrive().then((m) => ({ default: m.DriveV5 })));
const SettingsV5 = lazy(() => loadSettings().then((m) => ({ default: m.SettingsV5 })));

const SPEED_MODE_OPTIONS: Array<{ id: SpeedMode; label: string }> = [
  { id: "wan", label: tr("外网") },
  { id: "lan", label: tr("内网") },
  { id: "proxy", label: tr("代理") },
];

interface ActiveModuleViewProps {
  route: AppRoute;
  liveActive: boolean;
  flowInitialQuery: string;
  networkAccessInspect: NetworkAccessInspectTarget | null;
  speedMode: SpeedMode;
  speedModes: ReactNode;
  themePref: ThemePreference;
  onChangeThemePref: (pref: ThemePreference) => void;
  onNavigate: (next: Partial<AppRoute>) => void;
  onSelectModule: (mod: V5Module, tab?: string) => void;
  onSelectTab: (tab: string) => void;
  onOpenClient: (id: string) => void;
  onCloseClient: () => void;
  onCloseSettingsSection: () => void;
  onOpenDevicePolicy: (mac: string) => void;
  onOpenTimeline: (mac?: string) => void;
  onOpenNetworkAccess: (inspect?: NetworkAccessInspectTarget) => void;
  onSetFlowInitialQuery: (q: string) => void;
  onMobileConsoleNav: (dest: ConsoleDestination) => void;
  onSpeedRunningChange: (running: boolean) => void;
  onDockerAction: DockerV5Props["onDockerAction"];
}

const ActiveModuleView = memo(function ActiveModuleView({
  route,
  liveActive,
  flowInitialQuery,
  networkAccessInspect,
  speedMode,
  speedModes,
  themePref,
  onChangeThemePref,
  onNavigate,
  onSelectModule,
  onSelectTab,
  onOpenClient,
  onCloseClient,
  onCloseSettingsSection,
  onOpenDevicePolicy,
  onOpenTimeline,
  onOpenNetworkAccess,
  onSetFlowInitialQuery,
  onMobileConsoleNav,
  onSpeedRunningChange,
  onDockerAction,
}: ActiveModuleViewProps) {
  const activeModule = route.module;
  const capabilities = useCapabilities();

  switch (activeModule) {
    case "overview":
      return (
        <OverviewV5
          onOpenClients={() => onSelectModule("clients")}
          onOpenClientDetail={onOpenClient}
          onOpenTopology={() => onSelectModule("topology", "flow")}
          onOpenFloorplan={() => onSelectModule("topology", "floorplan")}
          onOpenHardware={() => onSelectModule("hardware", "ports")}
          onOpenRadio={() => onSelectModule("hardware", "radio")}
          onOpenProxy={() => onSelectModule("proxy")}
          onOpenPolicy={() => onSelectModule("policy", capabilities.zoneFirewall ? "zones" : "device")}
          onOpenSpeed={() => onSelectModule("speed")}
          onOpenDocker={() => onSelectModule("docker")}
          onOpenDrive={() => onSelectModule("drive")}
          onOpenEvents={() => onOpenTimeline()}
          onOpenNetworkAccess={onOpenNetworkAccess}
        />
      );
    case "topology":
      return (
        <TopologyV5
          subTab={route.tab as TopologySubTab}
          initialInspect={networkAccessInspect}
          onSubTabChange={(t) => onSelectTab(t)}
          onSelectClient={onOpenClient}
          onOpenProxy={() => onSelectModule("proxy")}
          onOpenHardware={() => onSelectModule("hardware", "ports")}
        />
      );
    case "clients":
      return (
        <ClientsV5
          live={liveActive}
          subTab={route.tab as ClientsSubTab}
          onSubTabChange={(t) => onSelectTab(t)}
          selectedClientId={route.clientId}
          onSelectClient={onOpenClient}
          onCloseClient={onCloseClient}
          onOpenPolicy={onOpenDevicePolicy}
          onOpenTimeline={onOpenTimeline}
          onToggleFixedIp={(id) => {
            const target = telemetryStore.getSnapshot().clients.find((c) => c.id === id);
            if (target) {
              void sendLiveDhcpStatic(target.mac, target.ip, target.name, !target.fixedIp).then((ok) => {
                if (ok) void telemetryStore.refreshNow();
              });
            }
          }}
          onUpdateAlias={async (id, alias) => {
            const target = telemetryStore.getSnapshot().clients.find((c) => c.id === id);
            if (!target?.mac) return false;
            const ok = await sendLiveClientAlias(target.mac, alias);
            if (ok) void telemetryStore.refreshNow();
            return ok;
          }}
          onOpenFlows={(clientQuery?: string) => {
            onSetFlowInitialQuery(clientQuery ?? "");
            onNavigate({ module: "proxy", tab: "flows", clientId: null });
          }}
        />
      );
    case "hardware":
      return (
        <HardwareRadioV5
          subTab={route.tab as HardwareSubTab}
          onSubTabChange={(t) => onSelectTab(t)}
          onSelectClient={onOpenClient}
          onNavigateMobileHub={(dest) => {
            if (dest === "radio") onSelectTab("radio");
            else onSelectModule(dest);
          }}
        />
      );
    case "timeline":
      return (
        <TimelineView
          mac={route.policyMac}
          onSelectMac={onOpenTimeline}
          onSelectClient={onOpenClient}
          onBack={() => onSelectModule("console")}
        />
      );
    case "proxy":
      return (
        <ProxyV5
          subTab={route.tab as ProxySubTab}
          initialFlowQuery={flowInitialQuery}
          onSubTabChange={(t) => onSelectTab(t)}
          onChangeMode={async (mode: MihomoMode) => {
            const ok = await keepPageFor(sendLiveMihomoMode(mode));
            if (ok) await telemetryStore.refreshNow(true);
          }}
          onSelectProxy={async (group, node) => {
            const ok = await keepPageFor(sendLiveMihomoSelect(group, node));
            if (ok) await telemetryStore.refreshNow(true);
          }}
          onTestDelay={async (node) => {
            const result = await keepPageFor(sendLiveMihomoDelay(node));
            if (result !== "failed") await telemetryStore.refreshNow(true);
          }}
          onUpdateRules={async () => {
            const ok = await keepPageFor(updateLiveMihomoRules());
            if (ok) await telemetryStore.refreshNow(true);
          }}
          onTerminateFlow={async (id) => {
            const ok = await keepPageFor(closeLiveMihomoConnection(id));
            if (ok) await telemetryStore.refreshNow(true);
          }}
        />
      );
    case "policy":
      return (
        <PolicyV5
          subTab={resolvePolicyTab(route.tab as PolicySubTab, capabilities)}
          initialMac={route.policyMac}
          onSubTabChange={(t) => onSelectTab(t)}
          onOpenNetworkAccess={onOpenNetworkAccess}
        />
      );
    case "console":
      return <MobileConsoleV6 onNavigate={onMobileConsoleNav} />;
    case "speed":
      return (
        <SpeedV5
          mode={speedMode}
          modePicker={speedModes}
          onRunningChange={onSpeedRunningChange}
        />
      );
    case "docker":
      return <DockerV5 onDockerAction={onDockerAction} />;
    case "drive":
      return <DriveV5 section={route.tab as DriveSection} onSelectSection={onSelectTab} />;
    case "settings":
      return (
        <SettingsV5
          section={route.tab as SettingKey | "main"}
          onSelectSection={onSelectTab}
          onCloseSection={onCloseSettingsSection}
          onOpenNetworkAccess={onOpenNetworkAccess}
          live={liveActive}
          themePref={themePref}
          onChangeThemePref={onChangeThemePref}
        />
      );
  }
});

export function App() {
  const compact = useCompactLayout();
  const auth = useAuth(true);
  const { authState, authInfo, unlock, retry, logout } = auth;
  const { route, routeKey, navigate, selectModule, selectTab, openClient, closeClient, closeSettingsSection, openDevicePolicy, openTimeline } = useRouter();
  const { liveReady, liveOffline, live, pausedForSpeed, freshness } = useTelemetryControl();
  const capabilities = useCapabilities();
  const [flowInitialQuery, setFlowInitialQuery] = useState("");
  const [networkAccessInspect, setNetworkAccessInspect] = useState<NetworkAccessInspectTarget | null>(null);

  const activeModule = route.module;
  const { themePref, setThemePref, dark, toggleTheme } = useTheme();

  const needsFullTelemetry = activeModule === "proxy" || activeModule === "clients";
  useEffect(() => {
    telemetryStore.setNeedsFull(needsFullTelemetry);
  }, [needsFullTelemetry]);

  useEffect(() => {
    return telemetryStore.startPolling(authState === "authenticated" && live && !pausedForSpeed);
  }, [authState, live, pausedForSpeed]);

  useEffect(() => {
    if (authState !== "authenticated") return;
    const preload = async () => {
      try {
        await MODULE_PRELOADERS[activeModule]();
      } catch (err) {
        void err;
      }
    };
    void preload();
  }, [authState, activeModule]);

  const goToSearchTarget = useCallback(
    (target: SearchTarget) => {
      if (target.kind === "device") {
        openClient(target.clientId);
        return;
      }
      selectModule(target.module, target.tab);
    },
    [openClient, selectModule],
  );

  const handleMobileConsoleNav = useCallback(
    (dest: ConsoleDestination) => {
      if (dest === "access") {
        setNetworkAccessInspect(null);
        selectModule("topology", "access");
      } else if (dest === "floorplan") selectModule("topology", "floorplan");
      else if (dest === "hardware") selectModule("hardware", "ports");
      else if (dest === "radio") selectModule("hardware", "radio");
      else if (dest === "policy-zones") selectModule("policy", capabilities.zoneFirewall ? "zones" : "device");
      else if (dest === "policy-device") selectModule("policy", "device");
      else selectModule(dest);
    },
    [capabilities.zoneFirewall, selectModule],
  );

  const handleOpenDeviceByMac = useCallback(
    (mac: string) => {
      const hit = telemetryStore
        .getSnapshot()
        .clients.find((c) => c.mac.toUpperCase() === mac.toUpperCase());
      if (!hit) return false;
      openClient(hit.id);
      return true;
    },
    [openClient],
  );

  const openNetworkAccess = useCallback(
    (inspect?: NetworkAccessInspectTarget) => {
      setNetworkAccessInspect(inspect ?? null);
      selectModule("topology", "access");
    },
    [selectModule],
  );

  const handleSpeedRunningChange = useCallback((running: boolean) => {
    telemetryStore.setPausedForSpeed(running);
  }, []);

  const handleDockerAction: DockerV5Props["onDockerAction"] = useCallback(async (id, action, token) => {
    const ok = await keepPageFor(sendLiveDockerAction(id, action, token));
    if (ok) void telemetryStore.refreshNow();
    return ok;
  }, []);

  const speedMode = (route.module === "speed" ? route.tab : "wan") as SpeedMode;
  const dualNodeSpeed = isDualNodeMode(capabilities);
  const speedModeOptions: Array<{ id: SpeedMode; label: string }> = dualNodeSpeed
    ? [
        { id: "wan", label: compact ? tr("外网") : tr("全网 WAN") },
        { id: "lan", label: tr("内网") },
        { id: "proxy", label: tr("NAS 代理") },
      ]
    : SPEED_MODE_OPTIONS;
  const speedModes =
    activeModule === "speed" &&
    (compact ? (
      <OutlineSeg<SpeedMode>
        ariaLabel={tr("测速模式")}
        className="u5-speed-modes"
        value={speedMode}
        onChange={(m) => selectTab(m)}
        options={speedModeOptions}
      />
    ) : (
      <CapsuleSeg<SpeedMode>
        className="u5-speed-modes"
        value={speedMode}
        onChange={(m) => selectTab(m)}
        options={speedModeOptions}
      />
    ));

  if (authState === "checking") {
    return <div className="min-h-dvh w-full bg-[var(--u5-canvas)]" />;
  }
  if (authState === "forbidden") {
    return (
      <AuthProvider value={auth}>
        <SsoForbiddenGate authInfo={authInfo} onLogout={logout} />
      </AuthProvider>
    );
  }
  if (authState === "locked") {
    return (
      <AuthProvider value={auth}>
        <AuthGate onUnlocked={unlock} authInfo={authInfo} onRetry={retry} onLogout={logout} />
      </AuthProvider>
    );
  }
  if (authState === "offline") {
    return (
      <div className="flex min-h-dvh w-full flex-col items-center justify-center gap-3 bg-[var(--u5-canvas)] px-6 text-center text-[var(--u5-ink)]">
        <div className="text-[length:var(--u5-fs-md)] font-semibold">{tr("无法连接网关")}</div>
        <button type="button" onClick={retry} className="u5-btn u5-btn-primary">
          {tr("重试连接")}
        </button>
      </div>
    );
  }

  const liveActive = live && !liveOffline && !pausedForSpeed;
  const activeTabs = getVisibleModuleTabs(activeModule, capabilities);
  const resolvedActiveTab =
    activeTabs.length === 1
      ? activeTabs[0].id
      : activeTabs.some((t) => t.id === route.tab)
        ? route.tab
        : activeTabs[0].id;
  const fnosMode = isFnosMode(capabilities);

  return (
    <AuthProvider value={auth}>
      <N150Defs />
      <UniFiShell
        activeModule={activeModule}
        onSelectModule={(mod) => selectModule(mod)}
        tabs={activeTabs}
        activeTab={resolvedActiveTab}
        onSelectTab={(tab) => selectTab(tab)}
        live={live}
        liveOffline={liveOffline}
        freshness={freshness}
        pausedForSpeed={pausedForSpeed}
        onToggleLive={telemetryStore.toggleLive}
        dark={dark}
        onToggleTheme={toggleTheme}
        onSearchGo={goToSearchTarget}
        statusBar={
          <ControlStatusBar
            onOpenDevice={handleOpenDeviceByMac}
            onNavigateTab={(tab, subTab) => selectModule(tab, subTab)}
          />
        }
      >
        {!liveReady ? (
          <div className="flex min-h-[60vh] flex-col items-center justify-center gap-2 p-8 text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">
            <StatusPulseDot tone={liveOffline ? "amber" : "green"} pulse={!liveOffline} />
            <span>
              {liveOffline
                ? fnosMode
                  ? tr("无法连接服务器，正在重试…")
                  : tr("无法连接主路由，正在重试…")
                : tr("正在读取实时遥测…")}
            </span>
          </div>
        ) : (
          <LiveRefresh.Provider value={liveActive}>
            <ErrorBoundary key={activeModule} resetKey={routeKey}>
              <Suspense
                fallback={
                  <div className="flex min-h-[40vh] items-center justify-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">
                    {tr("加载中…")}
                  </div>
                }
              >
                <div
                  role="tabpanel"
                  aria-label={activeTabs.find((t) => t.id === resolvedActiveTab)?.label ?? activeTabs[0].label}
                  className="flex min-h-0 min-w-0 flex-1 flex-col"
                >
                  <ActiveModuleView
                    route={route}
                    liveActive={liveActive}
                    flowInitialQuery={flowInitialQuery}
                    networkAccessInspect={networkAccessInspect}
                    speedMode={speedMode}
                    speedModes={speedModes}
                    themePref={themePref}
                    onChangeThemePref={setThemePref}
                    onNavigate={navigate}
                    onSelectModule={selectModule}
                    onSelectTab={selectTab}
                    onOpenClient={openClient}
                    onCloseClient={closeClient}
                    onCloseSettingsSection={closeSettingsSection}
                    onOpenDevicePolicy={openDevicePolicy}
                    onOpenTimeline={openTimeline}
                    onOpenNetworkAccess={openNetworkAccess}
                    onSetFlowInitialQuery={setFlowInitialQuery}
                    onMobileConsoleNav={handleMobileConsoleNav}
                    onSpeedRunningChange={handleSpeedRunningChange}
                    onDockerAction={handleDockerAction}
                  />
                </div>
              </Suspense>
            </ErrorBoundary>
          </LiveRefresh.Provider>
        )}
      </UniFiShell>
    </AuthProvider>
  );
}

export default App;
