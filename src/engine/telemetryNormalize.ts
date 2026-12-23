/**
 * Telemetry normalization barrel.
 * Re-exports base snapshot, device/port/AP normalizers (including laptop matchers such as lenovo|联想),
 * and live telemetry merger with explicit .ts extensions for direct Node test runs.
 */
export {
  ACTIVE_APPS_MAX,
  ACTIVE_APPS_MAX_AGE_MS,
  activeAppsOf,
  canCloseFlow,
  createLiveBaseSnapshot,
  dataVolumes,
  type LiveTelemetryPayload,
} from "./normalize/baseSnapshot.ts";

export {
  inferBluetoothKind,
  inferDeviceKind,
} from "./normalize/clientsAndPorts.ts";

export { mergeLiveTelemetry } from "./normalize/mergeTelemetry.ts";

export {
  DEFAULT_FNOS_CAPABILITIES,
  DEFAULT_OPENWRT_CAPABILITIES,
  getVisibleModuleTabs,
  getVisiblePolicyTabs,
  hasDevicePolicyRules,
  isDriveSectionVisible,
  isDualNodeMode,
  isFnosMode,
  isSettingSectionVisible,
  normalizeCapabilities,
  resolveCapabilities,
  resolvePolicyTab,
  txPowerModeLabel,
} from "./capabilities.ts";
