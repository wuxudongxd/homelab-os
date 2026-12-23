import { tr } from "../../i18n/index.ts";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { useEffect, useState } from "react";
import { CapsuleSeg } from "../v5/UniFiPrimitives";
import { errorText, getJSON, postJSON } from "../tools/toolsApi";

interface CpuFreqStatus {
  available: boolean;
  writable?: boolean;
  governor?: string;
  governors?: string[];
  curMhz?: number;
  minMhz?: number;
  maxMhz?: number;
}

const GOV_LABELS: Record<string, string> = {
  powersave: tr("节能"),
  performance: tr("性能"),
  ondemand: tr("按需"),
  schedutil: tr("动态"),
};

/** Compact CPU governor & live clock row embedded in Hardware card. */
export function CpuFreqRow() {
  const [st, setSt] = useState<CpuFreqStatus | null>(null);
  const [busy, setBusy] = useState(false);
  useDeferPageUpdate(busy);
  const [err, setErr] = useState("");

  useEffect(() => {
    const ctrl = new AbortController();
    getJSON<CpuFreqStatus>("/api/v1/system/cpufreq", ctrl.signal)
      .then((res) => { if (!ctrl.signal.aborted) setSt(res); })
      .catch((err: unknown) => {
        if (!ctrl.signal.aborted && !(err instanceof DOMException && err.name === "AbortError")) {
          console.warn("[CpuFreqRow] load failed:", err);
        }
      });
    return () => ctrl.abort();
  }, []);

  if (!st || !st.available) return null;

  const canWrite = st.writable !== false && Array.isArray(st.governors) && st.governors.length > 0;
  const activeGov = st.governor ?? st.governors?.[0] ?? "";
  const activeGovLabel = activeGov ? (GOV_LABELS[activeGov] ?? activeGov) : "";
  if (!canWrite && st.curMhz == null && !activeGovLabel) return null;

  const options = (st.governors ?? []).map((g) => ({ value: g, label: GOV_LABELS[g] ?? g }));
  const switchGov = async (gov: string) => {
    if (!canWrite || busy || gov === st.governor) return;
    setBusy(true);
    setErr("");
    try {
      const res = await postJSON<{ ok: boolean; cpufreq: CpuFreqStatus; warning?: string }>("/api/v1/system/cpufreq", { governor: gov });
      if (res.cpufreq) setSt(res.cpufreq);
      if (res.warning) setErr(res.warning);
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-1.5 border-t border-[var(--u5-hairline)] pt-3">
      <div className="flex flex-wrap items-center justify-between gap-2 text-[length:var(--u5-fs-sm)]">
        <div className="flex items-center gap-2">
          <span className="text-[var(--u5-ink-2)]">{tr("CPU 调频")}</span>
          <span className="u5-mono font-medium text-[var(--u5-ink)]">
            {st.curMhz != null ? `${st.curMhz} MHz` : "—"}
          </span>
        </div>
        {canWrite ? (
          <CapsuleSeg
            className="[&>button]:!px-3.5"
            value={activeGov}
            onChange={(v) => void switchGov(v)}
            options={options.map((o) => ({ id: o.value, label: o.label }))}
          />
        ) : activeGovLabel ? (
          <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
            {activeGovLabel}
          </span>
        ) : null}
      </div>
      {err && <div role="alert" className="text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)]">{err}</div>}
    </div>
  );
}
