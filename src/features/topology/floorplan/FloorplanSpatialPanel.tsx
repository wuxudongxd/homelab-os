import { tr } from "../../../i18n/index.ts";
import {
  IconExternalLink as ExternalLink,
  IconLock as Lock,
  IconLockOpen as LockOpen,
  IconMusic as Music,
  IconPower as Power,
  IconTriangleAlert as AlertTriangle,
  IconZap as Zap,
} from "../../../components/v5/KubaiIcons";
import type { FloorplanSpatialPayload, SpatialBatteryItem, SpatialDeviceStatus } from "../../../types/network";
import { groupSpatialDevices, type FloorplanLayoutConfig } from "./floorplanCalc";

function roomNameOf(roomId: string | undefined, layout: FloorplanLayoutConfig): string | undefined {
  if (!roomId) return undefined;
  return layout.rooms.find((r) => r.id === roomId)?.name;
}

function formatSpatialStateLabel(state: string | undefined, active: boolean): string {
  const s = (state ?? "").trim().toLowerCase();
  if (!s) return active ? tr("运行中") : tr("待机");
  if (s === "playing") return tr("播放中");
  if (s === "paused") return tr("已暂停");
  if (s === "idle" || s === "standby") return tr("待机");
  if (s === "off" || s === "closed") return tr("已关闭");
  if (s === "on" || s === "running" || s === "active") return tr("运行中");
  if (s === "heating" || s === "heat") return tr("制热中");
  if (s === "cooling" || s === "cool") return tr("制冷中");
  if (s === "auto") return tr("自动");
  return state!.trim();
}

function fmtPowerMetrics(dev: SpatialDeviceStatus): string {
  const parts: string[] = [];
  if (typeof dev.powerW === "number" && Number.isFinite(dev.powerW)) parts.push(`${Math.round(dev.powerW)} W`);
  if (typeof dev.tempC === "number" && Number.isFinite(dev.tempC)) parts.push(`${dev.tempC.toFixed(1)}°C`);
  if (typeof dev.energyKwh === "number" && Number.isFinite(dev.energyKwh)) parts.push(`${dev.energyKwh.toFixed(1)} kWh`);
  return parts.join(" / ");
}

function SectionBlock({
  title,
  countText,
  children,
}: {
  title: string;
  countText?: string;
  children: React.ReactNode;
}) {
  return (
    <div className="border-t border-[var(--u5-hairline)] px-4 py-3 first:border-t-0">
      <div className="mb-2 flex items-center justify-between gap-2">
        <span className="text-[length:var(--u5-fs-xs)] font-semibold uppercase tracking-wide text-[var(--u5-ink-3)]">
          {title}
        </span>
        {countText && (
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{countText}</span>
        )}
      </div>
      <div className="flex flex-col gap-1.5">{children}</div>
    </div>
  );
}

function BatterySummaryBlock({ batteries }: { batteries: SpatialBatteryItem[] }) {
  if (batteries.length === 0) return null;
  const sorted = [...batteries].sort((a, b) => a.batteryPct - b.batteryPct);
  const lowCount = sorted.filter((b) => b.low).length;
  const visible = lowCount > 0 ? sorted.slice(0, Math.max(4, lowCount)) : sorted.slice(0, 6);

  return (
    <SectionBlock
      title={tr("设备电量")}
      countText={lowCount > 0 ? tr("{0} 项低电量", lowCount) : tr("{0} 项正常", sorted.length)}
    >
      <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
        {visible.map((b) => (
          <div
            key={b.id}
            className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)]/65 px-2.5 py-1.5 text-[length:var(--u5-fs-xs)]"
          >
            <span className="min-w-0 truncate text-[var(--u5-ink)]">{b.name}</span>
            <span
              className={`u5-mono shrink-0 font-semibold ${
                b.batteryPct < 10
                  ? "text-[var(--u5-bad)]"
                  : b.low
                    ? "text-[var(--u5-warn)]"
                    : "text-[var(--u5-ok)]"
              }`}
            >
              {Math.round(b.batteryPct)}%
            </span>
          </div>
        ))}
      </div>
    </SectionBlock>
  );
}

/**
 * Read-only whole-home spatial status panel paired with FloorplanSvgCanvas in "空间实景" mode.
 * Displays entry door contact, lighting, high-power climate/plug safety readouts,
 * active appliances/speakers, and battery health with zero actuation controls.
 */
export function FloorplanSpatialPanel({
  spatial,
  layout,
}: {
  spatial: FloorplanSpatialPayload | null;
  layout: FloorplanLayoutConfig;
}) {
  const devices = spatial?.devices ?? [];
  const batteries = spatial?.batteries ?? [];
  const grouped = groupSpatialDevices(devices);
  const activeCount = devices.filter((d) => d.kind !== "router-led" && d.active).length;
  const appliancesAndSpeakers = [...grouped.appliances, ...grouped.speakers].sort(
    (a, b) => Number(b.active) - Number(a.active),
  );
  const isEmpty = devices.length === 0 && batteries.length === 0;

  return (
    <section className="ui-panel overflow-hidden" aria-label={tr("空间实景")}>
      <div className="flex items-center justify-between gap-2 px-4 py-3 ui-hairline-b">
        <div className="flex min-w-0 items-center gap-2">
          <h3 className="truncate text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {tr("空间实景")}
          </h3>
          {!isEmpty && (
            <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("{0} 项活跃", activeCount)}
            </span>
          )}
        </div>
        {spatial?.haUrl && (
          <a
            href={spatial.haUrl}
            target="_blank"
            rel="noopener noreferrer"
            className="u5-btn u5-btn-ghost shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)]"
          >
            <span>Home Assistant</span>
            <ExternalLink size={12} />
          </a>
        )}
      </div>

      {isEmpty ? (
        <div className="px-4 py-6 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {tr("暂无空间传感器数据")}
        </div>
      ) : (
        <div>
          {grouped.doors.length > 0 && (
            <SectionBlock title={tr("门磁状态")}>
              {grouped.doors.map((d) => {
                const room = roomNameOf(d.roomId, layout);
                return (
                  <div
                    key={d.id}
                    className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)]/65 px-2.5 py-2 text-[length:var(--u5-fs-sm)]"
                  >
                    <div className="flex min-w-0 items-center gap-2">
                      {d.active ? (
                        <LockOpen size={14} className="shrink-0 text-[var(--u5-warn)]" />
                      ) : (
                        <Lock size={14} className="shrink-0 text-[var(--u5-ok)]" />
                      )}
                      <span className="truncate font-medium text-[var(--u5-ink)]">{d.name}</span>
                      {room && <span className="shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{room}</span>}
                    </div>
                    <div className="u5-mono flex shrink-0 items-center gap-2 text-[length:var(--u5-fs-xs)]">
                      {d.illumination && <span className="text-[var(--u5-ink-3)]">{d.illumination}</span>}
                      <span className={`font-semibold ${d.active ? "text-[var(--u5-warn)]" : "text-[var(--u5-ok)]"}`}>
                        {d.active ? tr("门未关") : tr("已关闭")}
                      </span>
                    </div>
                  </div>
                );
              })}
            </SectionBlock>
          )}

          {grouped.lights.length > 0 && (
            <SectionBlock
              title={tr("室内照明")}
              countText={`${grouped.lights.filter((l) => l.active).length} / ${grouped.lights.length}`}
            >
              <div className="flex flex-wrap gap-1.5">
                {grouped.lights.map((l) => (
                  <span
                    key={l.id}
                    className={`inline-flex items-center gap-1.5 rounded-[var(--u5-r-xs)] border px-2.5 py-1 text-[length:var(--u5-fs-xs)] font-medium ${
                      l.active
                        ? "border-[var(--u5-warn)]/45 bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                        : "border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 text-[var(--u5-ink-3)]"
                    }`}
                  >
                    <span
                      className={`h-1.5 w-1.5 rounded-full ${
                        l.active ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-border-strong)]"
                      }`}
                    />
                    <span>{l.name}</span>
                  </span>
                ))}
              </div>
            </SectionBlock>
          )}

          {grouped.powerClimates.length > 0 && (
            <SectionBlock title={tr("高功率与空调")}>
              {grouped.powerClimates.map((d) => {
                const warning = Boolean(d.warnPower || d.warnTemp);
                const metricsText = fmtPowerMetrics(d);
                return (
                  <div
                    key={d.id}
                    className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)]/65 px-2.5 py-2 text-[length:var(--u5-fs-sm)]"
                  >
                    <div className="flex min-w-0 items-center gap-2">
                      {warning ? (
                        <AlertTriangle size={14} className="shrink-0 text-[var(--u5-warn)]" />
                      ) : (
                        <Zap size={14} className={`shrink-0 ${d.active ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink-3)]"}`} />
                      )}
                      <span className="truncate font-medium text-[var(--u5-ink)]">{d.name}</span>
                    </div>
                    <span
                      className={`u5-mono shrink-0 text-[length:var(--u5-fs-xs)] font-medium ${
                        warning
                          ? "text-[var(--u5-warn)]"
                          : d.active
                            ? "text-[var(--u5-ink)]"
                            : "text-[var(--u5-ink-3)]"
                      }`}
                    >
                      {metricsText || formatSpatialStateLabel(d.state, d.active)}
                    </span>
                  </div>
                );
              })}
            </SectionBlock>
          )}

          {appliancesAndSpeakers.length > 0 && (
            <SectionBlock title={tr("家电与音箱")}>
              {appliancesAndSpeakers.map((d) => (
                <div
                  key={d.id}
                  className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)]/65 px-2.5 py-1.5 text-[length:var(--u5-fs-xs)]"
                >
                  <div className="flex min-w-0 items-center gap-2">
                    {d.kind === "speaker" ? (
                      <Music size={13} className={d.active ? "shrink-0 text-[var(--u5-blue)]" : "shrink-0 text-[var(--u5-ink-3)]"} />
                    ) : (
                      <Power size={13} className={d.active ? "shrink-0 text-[var(--u5-ok)]" : "shrink-0 text-[var(--u5-ink-3)]"} />
                    )}
                    <span className={`truncate font-medium ${d.active ? "text-[var(--u5-ink)]" : "text-[var(--u5-ink-3)]"}`}>
                      {d.name}
                    </span>
                  </div>
                  <span className={`u5-mono shrink-0 font-medium ${d.active ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink-3)]"}`}>
                    {d.active ? d.leftTime || formatSpatialStateLabel(d.state, true) : tr("待机")}
                  </span>
                </div>
              ))}
            </SectionBlock>
          )}

          <BatterySummaryBlock batteries={batteries} />
        </div>
      )}
    </section>
  );
}
