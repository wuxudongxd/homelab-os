import { tr } from "../../i18n/index.ts";
import type { ThermalSensor } from "../../types/network";

function tempTone(s: ThermalSensor): { text: string; bar: string } {
  const isNvme = s.driver.toLowerCase().includes("nvme") || s.id.toLowerCase().includes("nvme");
  const warnAt = isNvme ? 55 : s.maxC && s.maxC > 0 ? Math.min(s.maxC, 70) : 70;
  const badAt = isNvme ? 68 : s.critC && s.critC > 0 ? Math.min(s.critC, 82) : 82;
  if (s.tempC >= badAt) return { text: "text-[var(--u5-bad)]", bar: "bg-[var(--u5-bad)]" };
  if (s.tempC >= warnAt) return { text: "text-[var(--u5-warn)]", bar: "bg-[var(--u5-warn)]" };
  return { text: "text-[var(--u5-ok)]", bar: "bg-[var(--u5-ok)]" };
}

function sensorBarPct(tempC: number): number {
  return Math.max(4, Math.min(100, ((tempC - 20) / 70) * 100));
}

/**
 * Multi-zone hwmon thermal readout matrix for Beelink EQ13
 * (coretemp, i915, spd5118, iwlwifi_1, nvme0, nvme1, acpitz).
 * Omits missing sensors cleanly with zero fabricated readings.
 */
export function EQ13ThermalZones({ sensors }: { sensors: ThermalSensor[] }) {
  const valid = sensors.filter((s) => typeof s.tempC === "number" && Number.isFinite(s.tempC) && s.tempC > 0);
  if (valid.length === 0) {
    return (
      <div className="rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)] px-3 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
        {tr("暂无传感器")}
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-2" role="list" aria-label={tr("算力与传感器")}>
      {valid.map((s) => {
        const tone = tempTone(s);
        const subText =
          s.subTemps && s.subTemps.length > 0
            ? s.subTemps
                .filter((t) => Number.isFinite(t) && t > 0)
                .map((t, idx) => (s.driver === "coretemp" ? `C${idx} ${Math.round(t)}°` : `S${idx + 1} ${Math.round(t)}°`))
                .join(" ")
            : undefined;
        return (
          <div
            key={s.id}
            role="listitem"
            title={subText}
            className="grid grid-cols-[minmax(0,1fr)_auto_minmax(76px,38%)] items-center gap-3 py-0.5"
          >
            <div className="flex min-w-0 items-baseline gap-2">
              <span className="truncate text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                {s.label}
              </span>
              {subText && (
                <span className="u5-mono hidden truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] sm:inline">
                  {subText}
                </span>
              )}
            </div>
            <span className={`u5-mono text-right text-[length:var(--u5-fs-sm)] font-semibold ${tone.text}`}>
              {Math.round(s.tempC)}°C
            </span>
            <div className="h-[5px] w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
              <div
                className={`h-full rounded-full transition-[width] duration-300 ${tone.bar}`}
                style={{ width: `${sensorBarPct(s.tempC).toFixed(1)}%` }}
              />
            </div>
          </div>
        );
      })}
    </div>
  );
}
