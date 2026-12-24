import { tr } from "../../i18n/index.ts";
import { useEffect, useState } from "react";
import { Button } from "../ui/Primitives";
import { useConfirmedAction, useControlStatus } from "./controlHooks";
import {
  DURATION_OPTIONS, controlStore, deviceControl, durationLabel, formatRemaining, isPaused, modeLabel,
  releaseDevice, sameMac, wakeDevice, type ControlDuration, type ControlStatus,
} from "./controlModel";

/**
 * Pause, resume and wake for one device. Every restriction needs a second
 * press backed by a gateway ticket. Shared by the detail drawer and the quick view.
 */
export function DevicePauseControls({
  mac,
  name,
  wired,
  pauseEnabled = true,
  familyProtected = false,
  infraDevice = false,
}: {
  mac: string;
  name: string;
  wired: boolean;
  pauseEnabled?: boolean;
  familyProtected?: boolean;
  infraDevice?: boolean;
}) {
  const status = useControlStatus();
  const [note, setNote] = useState<string | null>(null);
  const action = useConfirmedAction();
  useEffect(() => {
    if (!infraDevice) void controlStore.refresh();
  }, [infraDevice]);

  if (infraDevice) {
    return (
      <p className="control-note py-2">
        {tr("核心网络或主机设备受保护，不支持暂停上网与远程唤醒")}
      </p>
    );
  }

  const entry = deviceControl(status, mac);
  const self = sameMac(status?.operator?.mac, mac);
  const writable = pauseEnabled && !familyProtected && Boolean(status?.available && status.armed) && !self;
  const blocked = !pauseEnabled
    ? null
    : familyProtected
      ? tr("米家家人保护中，请先在米家调整后再操作")
      : !status
        ? tr("正在读取管控状态")
        : !status.available
          ? tr("仅在网关上可用")
          : self
            ? tr("当前操作设备不可限制")
            : !status.armed
              ? tr("管控写入尚未开放")
              : null;

  const run = async (work: () => Promise<{ status?: ControlStatus }>, done?: string) => {
    action.setError(null);
    setNote(null);
    try {
      const result = await work();
      if (result.status) controlStore.set(result.status);
      if (done) setNote(done);
    } catch (e) {
      action.setError(e instanceof Error ? e.message : tr("操作失败"));
    }
  };
  const pause = (duration: ControlDuration) =>
    void action.request({ action: "pause", mac, duration }, tr("暂停 {0} 上网 {1}", name, durationLabel(duration)));

  return (
    <>
      {action.error && <p role="alert" className="control-error">{action.error}</p>}
      {note && <p role="status" className="control-note">{note}</p>}
      {blocked && <p className="control-note">{blocked}</p>}

      {pauseEnabled && (entry ? (
        <div className="control-field">
          <span className="control-label">
            {entry.emergencySec ? tr("临时放行 / {0}", formatRemaining(entry.emergencySec))
              : modeLabel(entry.mode) + (entry.mode === "guard" ? "" : " / " + formatRemaining(entry.remainingSec))}
          </span>
          <div className="control-actions">
            <Button className="control-action" variant="primary" disabled={familyProtected} onClick={() => void run(() => releaseDevice(mac), tr("已恢复"))}>{tr("恢复")}</Button>
            {isPaused(entry.mode) && !entry.emergencySec && (
              <Button className="control-action" disabled={action.busy || !writable}
                onClick={() => void action.request({ action: "emergency", mac }, tr("临时放行 {0} 1 小时", name))}>
                {tr("临时放行 1 小时")}
              </Button>
            )}
          </div>
        </div>
      ) : (
        <div className="control-field">
          <span className="control-label">{tr("暂停上网")}</span>
          <div className="control-actions">
            {DURATION_OPTIONS.map(o => (
              <Button key={o.value} className="control-action" variant="danger" disabled={action.busy || !writable}
                onClick={() => pause(o.value)}>{o.label}</Button>
            ))}
          </div>
        </div>
      ))}

      {wired && (
        <div className="control-field">
          <span className="control-label">{tr("网络唤醒")}</span>
          <div className="control-actions">
            <Button className="control-action" disabled={!status?.available}
              onClick={() => void run(async () => { await wakeDevice(mac); return {}; }, tr("唤醒包已发送"))}>{tr("唤醒")}</Button>
          </div>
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
    </>
  );
}
