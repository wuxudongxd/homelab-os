import { tr } from "../../i18n/index.ts";
import { DeviceIcon } from "../DeviceIcon";
import { useEffect, useRef, useState } from "react";
import {
  IconChevronDown as ChevronDown,
} from "../v5/KubaiIcons";
import { pollVisible } from "../../engine/visiblePolling";
import { useCapabilities } from "../../store/telemetryStore";
import { Button } from "../ui/Primitives";
import { useConfirmedAction, useControlStatus } from "./controlHooks";
import { armGuard, controlStore, formatRemaining, modeLabel, releaseDevice, statusChips, trustDevice, type ControlStatus } from "./controlModel";

/**
 * Always-on strip under the top bar. It renders nothing unless a device is
 * paused, LAN only or exempted, a network change awaits confirmation, or an
 * unknown device joined. Lists and the dashboard stay read only.
 */
export function ControlStatusBar({ onOpenDevice }: { onOpenDevice: (mac: string) => boolean }) {
  const status = useControlStatus();
  const caps = useCapabilities();
  const [open, setOpen] = useState(false);
  const [releasing, setReleasing] = useState<string | null>(null);
  const releaseGuard = useRef(armGuard());
  const action = useConfirmedAction();

  useEffect(() => {
    let request: AbortController;
    return pollVisible(() => {
      request = new AbortController();
      return controlStore.refresh(request.signal);
    }, () => request?.abort(), 15_000, true);
  }, []);

  const openDevice = (mac: string) => {
    if (!onOpenDevice(mac)) {
      action.setError(tr("设备暂不在列表中"));
      return;
    }
    action.cancel();
    action.setError(null);
    setReleasing(null);
    setOpen(false);
  };

  const rawChips = statusChips(status);
  const chips = caps.safeOpsRecovery ? rawChips : rawChips.filter((c) => c.key !== "pending");
  if (!status || chips.length === 0) return null;

  const run = async (work: () => Promise<{ status: ControlStatus }>) => {
    action.setError(null);
    try { controlStore.set((await work()).status); }
    catch (e) { action.setError(e instanceof Error ? e.message : tr("操作失败")); }
  };
  const release = (mac: string) => {
    if (releasing !== mac) { releaseGuard.current.arm(); setReleasing(mac); return; }
    if (!releaseGuard.current.ready()) return;
    setReleasing(null);
    void run(() => releaseDevice(mac));
  };
  const limited = status.devices.filter(d => d.mode !== "guard").length;

  return (
    <section className="control-bar" aria-label={tr("活跃控制")}>
      <button type="button" className="control-bar-summary" aria-expanded={open} aria-controls="control-bar-detail" onClick={() => setOpen(!open)}>
        <span className="control-chips">
          {chips.map(c => <span key={c.key} className="control-chip" data-tone={c.tone}>{c.text}</span>)}
        </span>
        <ChevronDown size={14} className={open ? "rotate-180" : ""} aria-hidden="true" />
      </button>
      {open && (
        <div id="control-bar-detail" className="control-bar-detail">
          {action.error && <p role="alert" className="control-error">{action.error}</p>}
          {status.devices.map(d => (
            <div key={d.mac} className="control-row">
              <DeviceIcon mac={d.mac} name={d.name} size={28} />
              <button type="button" className="control-row-name" onClick={() => openDevice(d.mac)}>
                <span className="truncate">{d.name}</span>
                <span className="control-row-state">
                  {d.emergencySec ? tr("临时放行 {0}", formatRemaining(d.emergencySec)) : modeLabel(d.mode) + (d.mode === "guard" ? "" : " / " + formatRemaining(d.remainingSec))}
                </span>
              </button>
              <Button className="control-action" variant={releasing === d.mac ? "primary" : "secondary"} onClick={() => release(d.mac)}>
                {releasing === d.mac ? tr("确认恢复") : tr("恢复")}
              </Button>
            </div>
          ))}
          {status.newDevices.map(d => (
            <div key={"new-" + d.mac} className="control-row">
              <DeviceIcon mac={d.mac} name={d.name} size={28} />
              <button type="button" className="control-row-name" onClick={() => openDevice(d.mac)}>
                <span className="truncate">{d.name}</span>
                <span className="control-row-state u5-mono">{d.mac}{d.randomMac ? tr(" / 随机 MAC") : ""}{d.ssid ? " / " + d.ssid : ""}</span>
              </button>
              <div className="control-actions">
                <Button className="control-action" variant="secondary" onClick={() => void run(() => trustDevice(d.mac))}>{tr("信任")}</Button>
                <Button className="control-action" onClick={() => openDevice(d.mac)}>{tr("高级管控")}</Button>
              </div>
            </div>
          ))}
          {(limited > 0 || Boolean(status.error)) && !action.armed && (
            <div className="control-row justify-end">
              <Button className="control-action" variant="ghost" disabled={action.busy}
                onClick={() => void action.request({ action: "clear" }, tr("解除全部设备限制"))}>
                {tr("解除全部限制")}
              </Button>
            </div>
          )}
          {action.armed && (
            <div className="control-confirm" role="group" aria-label={tr("确认操作")}>
              <span className="control-confirm-text">{action.armed.label}</span>
              <div className="control-actions">
                <Button className="control-action" variant="ghost" onClick={action.cancel}>{tr("取消")}</Button>
                <Button className="control-action" variant="danger-solid" disabled={action.busy} onClick={() => void action.confirm()}>{tr("确认")}</Button>
              </div>
            </div>
          )}
        </div>
      )}
    </section>
  );
}
