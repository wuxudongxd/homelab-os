export type SimScenario =
  | "normal"
  | "burst_1370m"
  | "us5_failover"
  | "dual_wan_failover";

export type PlatformMode = "openwrt" | "fnos-linux";
export type ChassisProfile = "n150-6port" | "beelink-eq13";
export type TopologyMode = "all-in-one" | "dual-node";
export type AuthMode = "local" | "authelia" | "hybrid";
export type ConntrackScope = "gateway" | "host" | "none";

export interface PlatformCapabilities {
  platformMode: PlatformMode;
  chassisProfile: ChassisProfile;
  topologyMode: TopologyMode;
  authMode: AuthMode;
  conntrackScope: ConntrackScope;

  // Companion router & network controls
  gatewayRouter: boolean;
  devicePause: boolean;
  deviceQos: boolean;
  deviceSchedules: boolean;
  deviceQuotas: boolean;
  zoneFirewall: boolean;
  sqm: boolean;
  wanReconnect: boolean;
  wanAddressHistory: boolean;
  staticDhcpRead: boolean;
  staticDhcpWrite: boolean;
  portForwardsRead: boolean;
  portForwardsWrite: boolean;
  upnpRead: boolean;
  upnpRevoke: boolean;
  gatewayExposure: boolean;
  dnsQueryStream: boolean;
  dnsRewrites: boolean;
  mihomoDnsSync: boolean;
  mihomoRuleProviders: boolean;
  nikkiRules: boolean;
  nikkiAction: boolean;
  rescueEndpoint: boolean;
  safeOpsRecovery: boolean;
  otaCheck: boolean;

  // Wireless, RF & Bluetooth gates
  radioTelemetry: boolean;
  radioNeighborScan: boolean;
  radioPerClientRssi: boolean;
  wifiWalkTest: boolean;
  bluetoothGateway: boolean;
  bluetoothRssi: boolean;

  // Host hardware & storage
  fanControl: boolean;
  cpuFreqControl: boolean;
  hdIdle: boolean;
  diskWakeTrace: boolean;
  sambaSharesRead: boolean;
  sambaSharesWrite: boolean;
  sambaSessions: boolean;
  crontabRead: boolean;
  crontabWrite: boolean;
  systemBackup: boolean;
  hostReboot: boolean;

  // Diagnostics & services
  packetCapture: boolean;
  traceroute: boolean;
  mdns: boolean;
  caddyRoutes: boolean;
  docker: boolean;
  tailscale: boolean;
}

/** Linux hwmon thermal sensor reading (coretemp, i915, spd5118, iwlwifi, nvme, acpitz). */
export interface ThermalSensor {
  id: string;
  label: string;
  driver: string;
  tempC: number;
  maxC?: number;
  critC?: number;
  subTemps?: number[];
}

export interface BluetoothAdapterTelemetry {
  present: boolean;
  hci: string;
  vendorId: string;
  productId: string;
  name: string;
  powered: boolean;
}

export interface WiFiAdapterTelemetry {
  iface: string;
  driver: string;
  operstate: string;
  tempC?: number;
}

/** Companion main router physical RJ45 port telemetry. */
export interface GatewayRouterPort {
  index: number;
  label: string;
  role: "wan" | "lan";
  maxSpeedMbps: number;
  speedMbps?: number;
  linkUp: boolean;
  peerName?: string;
}

/** Companion main router telemetry in dual-node mode (omitted in all-in-one gateway mode). */
export interface GatewayRouterTelemetry {
  provider: string;
  model: string;
  hardware?: string;
  romVersion?: string;
  name?: string;
  locale?: string;
  ip: string;
  mac?: string;
  wanMac?: string;
  online: boolean;
  authenticated: boolean;
  authState: "ok" | "unconfigured" | "auth_failed" | "unreachable";
  degraded?: boolean;
  lastError?: string;
  uptimeSec?: number;
  cpuCores?: number;
  cpuHz?: string;
  cpuLoadPct?: number;
  memUsedPct?: number;
  memTotalMb?: number;
  tempC?: number;
  onlineClients?: number;
  totalClients?: number;
  wifiClients?: number;
  wiredClients?: number;
  wanProto?: "dhcp" | "pppoe" | "static";
  wanIp?: string;
  wanGateway?: string;
  wanIpv6?: string;
  wanUptimeSec?: number;
  wanDownMbps?: number;
  wanUpMbps?: number;
  wanDownTotalBytes?: number;
  wanUpTotalBytes?: number;
  ipv6Enabled: boolean;
  mloSupport?: boolean;
  mloEnabled?: boolean;
  ports?: GatewayRouterPort[];
  portForwards?: number;
  dmzEnabled?: boolean;
  upnpEnabled?: boolean;
  qosEnabled?: boolean;
  wanIsPrivate?: boolean;
  ledOn?: boolean;
  guestWifiEnabled?: boolean;
  guestWifiSsid?: string;
}

/** Read-only auxiliary topology branch node (e.g. game accelerator side-router or bridge). */
export interface SpecialNodeTelemetry {
  id: string;
  name: string;
  role: "game-accelerator" | "bridge" | "nas";
  label?: string;
  ip: string;
  mac?: string;
  online: boolean;
  latencyMs?: number;
}

/** Tailscale peer node status from `tailscale status --json`. */
export interface TailscalePeerInfo {
  hostName: string;
  os?: string;
  ip?: string;
  online: boolean;
  active?: boolean;
  direct: boolean;
  relay?: string;
  homeRelay?: string;
  curAddr?: string;
  linkType?: "lan-direct" | "wan-direct" | "derp" | "offline";
  isDerpNode?: boolean;
  rxBytes?: number;
  txBytes?: number;
  lastSeen?: string;
}

export type NetworkAccessInspectTarget = "tailscale" | "derp" | "gateway" | "router" | "mihomo";

export interface TailscaleServeEntry {
  proto: "tcp" | "https" | "http";
  listenPort: number;
  target: string;
  tailnetOnly: boolean;
  label?: string;
}

export interface DerpRegionLatency {
  id: number;
  name: string;
  latencyMs: number;
  preferred?: boolean;
  custom?: boolean;
}

export interface TailscaleNetcheck {
  available: boolean;
  udp: boolean;
  ipv4: boolean;
  ipv6: boolean;
  mappingVariesByDestIp?: boolean;
  natType: "cone" | "symmetric" | "unknown";
  preferredDerp?: number;
  preferredDerpName?: string;
  preferredLatencyMs?: number;
  publicEndpointMasked?: string;
  publicEndpoint?: string;
  regions: DerpRegionLatency[];
  updatedAt?: number;
}

export interface CaddyAccessRoute {
  host: string;
  label?: string;
  upstream: string;
  auth: "sso" | "mixed" | "public" | "tailnet" | "sso-portal" | "app-auth";
  scope?: string;
}

export interface NetworkAccessVisitor {
  via: "lan" | "tailscale" | "local" | "unknown";
  clientIp?: string;
  targetHost?: string;
  user?: string;
}

export interface NetworkAccessArchitecture {
  subnetRouting: boolean;
  publicExposedPorts: number;
  tailnetLock: boolean;
  tailnetLockSigned?: boolean;
  tailnetLockTrustedKeys?: number;
  wanIsPrivate?: boolean;
  routerPortForwards?: number;
  gatewayModeLabel?: string;
  publicDnsProvider?: string;
  publicDnsDomain?: string;
  publicDnsTarget?: string;
  inboundRelayContainer?: string;
  inboundRelayRunning?: boolean;
  inboundRelayProto?: string;
  relayContainer?: string;
  relayRunning?: boolean;
  mihomoScope?: "explicit-proxy" | "gateway-transparent";
  mihomoProxy24hGb?: number;
  mihomoDirect24hGb?: number;
}

export type SpatialDeviceKind =
  | "door"
  | "light"
  | "climate"
  | "power-plug"
  | "appliance"
  | "speaker"
  | "router-led";

export interface SpatialDeviceStatus {
  id: string;
  name: string;
  kind: SpatialDeviceKind;
  roomId?: string;
  xMm?: number;
  yMm?: number;
  state: string;
  active: boolean;
  powerW?: number;
  energyKwh?: number;
  tempC?: number;
  batteryPct?: number;
  illumination?: string;
  leftTime?: string;
  warnPower?: boolean;
  warnTemp?: boolean;
  updatedAt?: number;
}

export interface SpatialBatteryItem {
  id: string;
  entityId: string;
  name: string;
  batteryPct: number;
  low: boolean;
  updatedAt?: number;
}

export interface FloorplanSpatialPayload {
  ok: boolean;
  source: string;
  updatedAt: number;
  haUrl?: string;
  devices: SpatialDeviceStatus[];
  batteries: SpatialBatteryItem[];
  routerLedOn?: boolean;
}

export type AttentionCategory =
  | "battery"
  | "power"
  | "thermal"
  | "storage"
  | "container"
  | "cert"
  | "cron";

export interface AttentionItem {
  id: string;
  category: AttentionCategory;
  severity: "warn" | "bad";
  title: string;
  detail: string;
  targetTab?: "overview" | "topology" | "clients" | "hardware" | "policy" | "docker" | "settings";
  targetSubTab?: string;
}

export interface AttentionAlertsPayload {
  ok: boolean;
  updatedAt: number;
  items: AttentionItem[];
}

export interface TlsCertInfo {
  domain: string;
  issuer: string;
  notBefore: number;
  notAfter: number;
  daysLeft: number;
  status: "ok" | "warn" | "expired";
  orphaned?: boolean;
}

export interface Authelia24hSummary {
  configured: boolean;
  containerName?: string;
  running: boolean;
  health?: string;
  loginSuccess24h: number;
  loginFailed24h: number;
  blocked24h: number;
  unauthRedirects24h?: number;
  lastLoginAt?: number;
  source?: "sqlite+logs" | "logs";
  updatedAt: number;
}

export interface SplitDnsSummary {
  configured: boolean;
  containerName?: string;
  running: boolean;
  health?: string;
  domain?: string;
  targetIp?: string;
}

export interface GatewaySecurityPayload {
  ok: boolean;
  updatedAt: number;
  certs: TlsCertInfo[];
  authelia: Authelia24hSummary;
  dns: SplitDnsSummary;
  tailscale: {
    online: boolean;
    ip?: string;
    version?: string;
    selfHostName?: string;
    selfRelay?: string;
    directPeers: number;
    relayPeers: number;
    peers: TailscalePeerInfo[];
  };
}

export interface NetworkAccessPayload {
  ok: boolean;
  updatedAt: number;
  visitor: NetworkAccessVisitor;
  architecture: NetworkAccessArchitecture;
  tailscale: {
    online: boolean;
    ip?: string;
    ipv6?: string;
    version?: string;
    selfHostName?: string;
    selfRelay?: string;
    magicDnsSuffix?: string;
    directPeers: number;
    relayPeers: number;
    peers: TailscalePeerInfo[];
    serves: TailscaleServeEntry[];
  };
  netcheck: TailscaleNetcheck;
  caddy: {
    configured: boolean;
    running: boolean;
    totalRoutes: number;
    routes: CaddyAccessRoute[];
  };
  certs: TlsCertInfo[];
  authelia: Authelia24hSummary;
  dns: SplitDnsSummary;
}

export interface HardwareHistoryPoint {
  ts: number;
  cpuTempC?: number;
  nvme1TempC?: number;
  nvme2TempC?: number;
  cpuPct?: number;
  memPct?: number;
  diskReadMBs?: number;
  diskWriteMBs?: number;
}

export interface HardwareHistoryPayload {
  ok: boolean;
  stepSec: number;
  points: HardwareHistoryPoint[];
}

/** Wireless band radio telemetry entry from /api/v1/radios. */
export interface RadioTelemetry {
  iface: string;
  ssid: string;
  band: "5 GHz" | "2.4 GHz";
  channel: number;
  freqGhz: string;
  widthMhz?: number;
  txPowerDbm: number;
  txPowerMode?: "max" | "mid" | "min";
  noiseFloorDbm: number;
  maxRateMbps: number;
  coChannelExternal: number;
  strongNeighbors: number;
  strongestDbm: number;
  clientsCount: number;
  scanAvailable?: boolean;
  mloEnabled?: boolean;
}

/** Console authentication gate state. */
export type AuthStatus = "checking" | "locked" | "forbidden" | "authenticated" | "offline";

/** Typed payload from GET /api/v1/auth/status (including 200, 401, and 403 responses). */
export interface AuthSessionInfo {
  ok?: boolean;
  authenticated: boolean;
  authEnabled: boolean;
  forbidden?: boolean;
  authMode: AuthMode;
  method: string;
  user?: string;
  displayName?: string;
  email?: string;
  groups?: string[];
  logoutUrl?: string;
  loginUrl?: string;
  error?: string;
  passwordChangeSupported: boolean;
}

/** Typed payload from POST /api/v1/auth/logout. */
export interface AuthLogoutResponse {
  ok: boolean;
  redirectUrl?: string;
  error?: string;
}

export type MihomoMode = "rule" | "global" | "direct";

export type VendorId =
  | "apple"
  | "xiaomi"
  | "huawei"
  | "microsoft"
  | "sony"
  | "nintendo"
  | "intel"
  | "midea"
  | "toshiba"
  | "tuya"
  | "xgimi"
  | "realtek"
  | "unknown";

export type DeviceKind =
  | "mac-mini"
  | "macbook"
  | "ipad"
  | "watch"
  | "iphone"
  | "apple-tv"
  | "homepod"
  | "router-ap"
  | "mesh-ap"
  | "pc-tower"
  | "laptop"
  | "ethernet-adapter"
  | "tv"
  | "phone"
  | "phone-xiaomi"
  | "phone-huawei"
  | "phone-samsung"
  | "phone-oppo"
  | "phone-vivo"
  | "phone-pixel"
  | "camera"
  | "projector"
  | "speaker"
  | "speaker-screen"
  | "ceiling-light"
  | "ceiling-fan"
  | "vacuum"
  | "ac"
  | "curtain"
  | "kettle"
  | "water-purifier"
  | "range-hood"
  | "clothes-airer"
  | "towel-warmer"
  | "smart-plug"
  | "washer"
  | "dryer"
  | "refrigerator"
  | "pedestal-fan"
  | "air-purifier"
  | "blender"
  | "wall-switch"
  | "wireless-switch"
  | "light-strip"
  | "downlight"
  | "door-lock"
  | "smart-toilet"
  | "smart-scale"
  | "window-sensor"
  | "water-leak"
  | "temp-sensor"
  | "presence-sensor"
  | "appliance"
  | "smart-hub"
  | "console"
  | "iot";

export type ConnectionType = "wired-2.5g" | "wired-1g" | "wifi-7" | "wifi-6" | "tailscale" | "iot";

export type AccessBand = "wired" | "5g" | "2.4g" | "iot" | "vpn";

export type ProxyPolicy = "rule" | "direct" | "hk" | "jp" | "sg" | "tw" | "us-clean";

export type SecurityZoneId = "internal" | "iot" | "vpn" | "external" | "gateway";

export interface ClientDevice {
  id: string;
  name: string;
  alias?: string;
  hostname: string;
  model: string;
  mac: string;
  ip: string;
  fixedIp: boolean;
  localDns: string;
  zone: "internal" | "iot" | "vpn";
  band?: AccessBand;
  ssid?: string;
  experiencePct?: number;
  dnsLatencyMs?: number;
  kind: DeviceKind;
  connection?: ConnectionType;
  uplinkLabel?: string;
  uplinkNodeId?: string;
  signalDbm?: number;
  linkSpeedMbps?: number;
  online: boolean;
  uptimeSec?: number;
  rxMbps?: number;
  txMbps?: number;
  totalRxGb?: number;
  totalTxGb?: number;
  historyRx: number[];
  historyTx?: number[];
  policy: ProxyPolicy;
  internetPaused?: boolean;
  familyProtected?: boolean;
  haName?: string;
  haRoom?: string;
  scheduleEnabled?: boolean;
  scheduleWindow?: string;
  topApps: Array<{ appId: string; mb: number }>;
  blockedAdsToday: number;
}

export interface ApRadioNode {
  id: string;
  name: string;
  model: string;
  location: string;
  ip: string;
  mac: string;
  backhaul: string;
  /** Measured backhaul link rate. Absent when the gateway did not report it. */
  backhaulSpeedMbps?: number;
  backhaulSignalDbm?: number;
  channel5g: string;
  channel24g: string;
  clients5g: number;
  clients24g: number;
  clientsIot: number;
  clientsWired: number;
  online: boolean;
}

export type MeshNode = ApRadioNode;

export interface FanTelemetry {
  available: boolean;
  chip: string;
  hwmonName: string;
  rpm: number;
  mode: "auto" | "manual" | "full";
  pwm: number;
  dutyPct: number;
  cpuPeciC: number;
  boardTempC: number;
  vrmTempC: number;
  autoStartC: number;
  autoStopC: number;
  autoRampC: number;
  autoFullC: number;
  autoStartPct: number;
  thermalGuard?: boolean;
}

export type FanCommand = Pick<FanTelemetry, "mode"> &
  Partial<Pick<FanTelemetry, "dutyPct" | "autoStartC" | "autoRampC" | "autoFullC" | "autoStartPct">>;

export interface HardwareUSBDevice {
  bus: number;
  devPath: string;
  portLabel?: string;
  name: string;
  vendorId: string;
  productId: string;
  speedMbps?: number;
  maxPowerMa?: number;
  deviceClass: "storage" | "network" | "modem" | "serial" | "hid" | "other";
  blockDevice?: string;
  readMBs?: number;
  writeMBs?: number;
}

export interface USBSlot {
  portLabel: string;
  state: "connected" | "empty" | "unknown";
}
export interface HardwareIOTelemetry {
  usb2Slots: [USBSlot, USBSlot];
  usb3Slots: [USBSlot, USBSlot];
  /** Dynamic per-chassis USB slots (front and rear ports). */
  usbSlots?: USBSlot[];
  usbDevices: HardwareUSBDevice[];
  hdmi: "connected" | "disconnected" | "unknown";
  hdmi2?: "connected" | "disconnected" | "unknown";
  dp: "connected" | "disconnected" | "unknown";
  console: string;
  consoleActive?: boolean;
  diskActiveMBs?: number;
  lanPorts?: Record<string,string>;
  bluetooth?: BluetoothAdapterTelemetry;
  wifiAdapter?: WiFiAdapterTelemetry;
}

export interface EthernetPort {
  ratesValid?: boolean;
  id: string;
  nicName?: string;
  role: "WAN1" | "WAN2" | "LAN" | "MGMT" | "UPLINK";
  label: string;
  connectedTo?: string;
  zone: SecurityZoneId;
  vlanLabel: string;
  status: "up-2.5g" | "up-1g" | "down" | "standby";
  speedMbps: number;
  duplex: "Full" | "Half" | "--";
  rxMbps?: number;
  txMbps?: number;
  crcErrors: number;
  linkFlaps: number;
  cableNote?: string;
}

export interface UsNode {
  id: string;
  name: string;
  provider: string;
  region: string;
  countryCode: string;
  asn: string;
  latencyMs?: number;
  lossPct?: number;
  status: "healthy" | "degraded" | "tripped" | "unknown";
  role: string;
  probeMode: string;
  uptimePct?: number;
  trafficGb: number;
  connections: number;
}

export interface ProxyGroup {
  id: string;
  name: string;
  icon: string;
  selected: string;
  options: string[];
  mode: "select" | "fallback" | "url-test" | "load-balance";
}

export interface RegionPool {
  id: string;
  name: string;
  code: string;
  mode: "smart" | "url-test" | "fallback" | "select" | "load-balance";
  availableCount: number;
  totalCount: number;
  bestNode: string;
  latencyMs?: number;
  status: "healthy" | "degraded" | "tripped" | "unknown";
  note?: string;
}

export interface DomainStat {
  id: string;
  domain: string;
  appId: string;
  country: string;
  countryCode: string;
  asn: string;
  rule: string;
  egress: string;
  isProxy: boolean;
  downGb: number;
  upGb: number;
  connections: number;
  durationMin: number;
  lastSeen: string;
}

export interface RuleProvider {
  id: string;
  name: string;
  behavior: "domain" | "ipcidr" | "classical";
  target: string;
  ruleCount: number;
  hits: number;
  trafficGb: number;
  updatedAt: string;
  enabled: boolean;
}

export interface AppTrafficItem {
  id: string;
  name: string;
  category: "AI" | "Media" | "Dev" | "Social" | "Apple" | "Gaming";
  route: string;
  downloadGb: number;
  uploadGb: number;
  liveMbps: number;
  connections: number;
}

export interface LiveFlow {
  source?: "mihomo" | "gateway";
  controllable?: boolean;
  id: string;
  time: string;
  clientId: string;
  clientName: string;
  clientIp: string;
  destination: string;
  port: number;
  protocol: "TCP/TLS" | "QUIC/UDP" | "DNS/DoH" | "SMB3" | "WG/UDP";
  appId: string;
  ruleMatched: string;
  action: "proxy" | "allow" | "block";
  egress: string;
  rateMbps: number;
  totalMb: number;
}

export interface ZoneFirewallRule {
  id: string;
  src: SecurityZoneId;
  dst: SecurityZoneId;
  name: string;
  action: "allow" | "return-only" | "block";
  nftExpr: string;
  hits: number;
  enabled: boolean;
  description: string;
}

export interface BlockedAdEvent {
  id: string;
  time: string;
  domain: string;
  clientName: string;
  clientIp: string;
  ruleSet: string;
  whitelisted?: boolean;
}

export interface SystemEvent {
  id: string;
  time: string;
  severity: "info" | "warning" | "critical";
  source: "mwan3" | "mihomo" | "fw4" | "dhcp" | "sqm" | "storage" | "wol";
  message: string;
  backendApi: string;
}

export interface StorageDrive {
  id: string;
  name: string;
  model: string;
  busType: "Built-in" | "External";
  interface: "M.2 NVMe" | "Internal SATA 3.0" | "USB 3.0 (nofail)";
  smartId?: string;
  physicalDev?: string;
  driveBus?: "nvme" | "sata" | "usb";
  backingChain?: string[];
  system?: boolean;
  mountPoint: string;
  filesystem: string;
  role: string;
  totalGb: number;
  usedGb: number;
  tempC?: number;
  sensorTemps?: number[];
  healthPct?: number;
  powerOnHours?: number;
  tbwTb?: number;
  readMBs?: number;
  writeMBs?: number;
  state: "active" | "standby" | "syncing" | "unknown";
}

export interface RawSyncRun {
  id: string;
  time: string;
  addedFiles: number;
  sizeGb: number;
  durationSec: number;
  checksumOk: boolean;
  target: string;
}

export interface DockerContainer {
  id: string;
  name: string;
  image: string;
  stack: string;
  role: string;
  status: "running" | "stopped" | "restarting";
  cpuPct?: number;
  memMb?: number;
  memLimitMb?: number;
  ports: string;
  webUrl?: string;
  network: string;
  volumes: string[];
  uptime: string;
  protection?: "" | "locked" | "guarded";
  updateAvailable?: boolean;
  logs: string[];
}

export interface SystemPlugin {
  id: string;
  name: string;
  pkg: string;
  version: string;
  category: "Routing" | "Proxy" | "VPN" | "Storage" | "Utility";
  summary: string;
  enabled: boolean;
  status: "running" | "standby" | "stopped";
}

export interface IspHealthSlot {
  hourLabel: string;
  status: "healthy" | "minor" | "degraded" | "outage" | "unknown";
  latencyMs?: number;
  wanUsed: "WAN1" | "WAN2";
  samples?: number;
  offlineSamples?: number;
}

export interface RateSample { at: number; up: number; down: number }

/** Applications with live connections, grouped by the gateway from its 2 s connection poll. */
export interface ActiveAppsSummary {
  ts: number;
  apps: Array<{ id: string; label: string; color: string; conns: number; bytes?: number }>;
}

export type SnapshotFreshness = "connecting" | "live" | "paused" | "stale";

export interface NetworkSnapshot {
  freshness: SnapshotFreshness;
  flowsFreshness?: "live" | "stale";
  platformMode?: PlatformMode;
  capabilities?: PlatformCapabilities;
  gatewayRouter?: GatewayRouterTelemetry;
  activeApps?: ActiveAppsSummary;
  sampledAt: number;
  wanRates: RateSample[];
  traffic24h?: { total: number; proxy: number };
  wanUptime: number | null;
  wanOnline: boolean;
  tick: number;
  scenario: SimScenario;
  router: {
    model: string;
    cpuModel: string;
    osVersion: string;
    kernelVersion: string;
    gatewayIp?: string;
    hostIp?: string;
    uptimeSec?: number;
    cpuLoadPct?: number;
    cpuCores?: [number, number, number, number];
    load1?: number;
    conntrackCount?: number;
    memUsedGb?: number;
    memTotalGb?: number;
    tempC?: number;
    thermalSensors?: ThermalSensor[];
    fanRpm?: number;
    fan?: FanTelemetry;
    hardwareIo?: HardwareIOTelemetry;
    cpuPowerW?: number;
    powerWatts?: number;
    wanActive: "WAN1" | "WAN2";
    wanProto?: "dhcp" | "pppoe" | "static";
    wanIp?: string;
    wanGateway?: string;
    wanAddress?: {
      ipv6Prefix?: string;
      since: number;
      redials: number;
      ipv4Changes: number;
      prefixChanges: number;
    };
    wan1DownMbps?: number;
    wan1UpMbps?: number;
    wan1LatencyMs?: number;
    /** Router to the carrier gateway, absent when it does not answer */
    carrierHopMs?: number;
    wan2LatencyMs?: number;
    ispName: string;
    ispDisplay?: string;
    modemLabel?: string;
    ispAsn?: string;
    ispCarrierId?: "telecom" | "unicom" | "mobile" | "other";
    ispPeakMbps: number;
    publicState: string;
  };
  apNodes: ApRadioNode[];
  specialNodes?: SpecialNodeTelemetry[];
  mihomo: {
    rates: RateSample[];
    proxyRates: RateSample[];
    proxyRatePending?: boolean;
    path: string[];
    memorySource?: string;
    online: boolean;
    version: string;
    mode: MihomoMode;
    tunStack: string;
    memoryMb?: number;
    activeConnections?: number;
    proxyTrafficGb?: number;
    directTrafficGb?: number;
    proxyRateMbps?: number;
    directRateMbps?: number;
  };
  sqm: {
    enabled: boolean;
    qdisc: "CAKE (piece_of_cake.qos)";
    downLimitMbps: number;
    upLimitMbps: number;
    /** Only set from a real bufferbloat test. */
    bufferbloatGrade?: "A+" | "B" | "C";
    loadedLatencyDeltaMs: number;
    hwOffloadDisabled: boolean;
  };
  dns: {
    mode: "Fake-IP (198.18.0.1/16) + DoH/DoT";
    upstreamCn: string;
    upstreamGlobal: string;
    cacheHitPct: number;
    avgResolveMs: number;
    localRecordCount: number;
  };
  throughputHistory: Array<{
    time: string;
    downMbps: number;
    upMbps: number;
    latencyMs?: number;
    proxyMbps?: number;
    directMbps?: number;
  }>;
  ispTimeline: IspHealthSlot[];
  ports: EthernetPort[];
  clients: ClientDevice[];
  usNodes: UsNode[];
  regionPools: RegionPool[];
  proxyGroups: ProxyGroup[];
  domainStats: DomainStat[];
  ruleProviders: RuleProvider[];
  appTraffic: AppTrafficItem[];
  flows: LiveFlow[];
  firewallRules: ZoneFirewallRule[];
  systemEvents: SystemEvent[];
  adBlock: {
    blockedToday: number;
    totalQueriesToday: number;
    recentEvents: BlockedAdEvent[];
  };
  tailscale: {
    online: boolean;
    version: string;
    subnet: string;
    ip?: string;
    ipv6?: string;
    magicDnsSuffix?: string;
    selfHostName?: string;
    selfRelay?: string;
    peersOnline?: number;
    directPeers?: number;
    relayPeers?: number;
    peers?: TailscalePeerInfo[];
    rxMbps?: number;
    txMbps?: number;
  };
  storage: StorageDrive[];
  docker: DockerContainer[];
  plugins: SystemPlugin[];
  historyDb: {
    retentionDays: 7 | 30 | 90 | 365;
    sizeMb: number;
    dnsLogCount: number;
    flowRecordCount: number;
    lastVacuum: string;
  };
  immich: {
    totalPhotos: number;
    rawFiles: number;
    videoFiles: number;
    usedGb: number;
    lastSyncTime: string;
    syncProgressPct: number | null;
    history: RawSyncRun[];
  };
}

export type SystemStatus = NetworkSnapshot["router"];
