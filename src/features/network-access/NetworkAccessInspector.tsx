import { tr } from "../../i18n/index.ts";
import { IconX } from "../../components/v5/KubaiIcons";
import type {
  NetworkAccessInspectTarget,
  NetworkAccessPayload,
  NetworkSnapshot,
} from "../../types/network";
import {
  DerpInspectorPanel,
  GatewayInspectorPanel,
  MihomoInspectorPanel,
  RouterInspectorPanel,
  TailscaleInspectorPanel,
} from "./NetworkAccessInspectorPanels";

interface NetworkAccessInspectorProps {
  snap: NetworkSnapshot;
  access: NetworkAccessPayload;
  loaded: boolean;
  target: NetworkAccessInspectTarget;
  onSwitchInspect: (target: NetworkAccessInspectTarget) => void;
  onClose: () => void;
  onOpenProxy?: () => void;
  onOpenHardware?: () => void;
}

function inspectorHeaderTitle(target: NetworkAccessInspectTarget): string {
  if (target === "tailscale") return tr("Tailscale 远程网关");
  if (target === "derp") return tr("DERP 中继与 NAT 穿透");
  if (target === "gateway") return tr("反代网关与单点登录");
  if (target === "router") return tr("光猫与家庭主路由");
  return tr("NAS 代理出站");
}

export function NetworkAccessInspector({
  snap,
  access,
  loaded,
  target,
  onSwitchInspect,
  onClose,
  onOpenProxy,
  onOpenHardware,
}: NetworkAccessInspectorProps) {
  const title = inspectorHeaderTitle(target);

  return (
    <aside className="na-inspector" aria-label={tr("网络节点检视面板")}>
      <div className="na-insp-head">
        <div className="na-insp-title min-w-0 truncate">{title}</div>
        <button
          type="button"
          onClick={onClose}
          className="u5-close"
          aria-label={tr("收起检视面板")}
        >
          <IconX size={14} />
        </button>
      </div>

      <div className="na-insp-body u5-pane-scroll">
        {target === "tailscale" && (
          <TailscaleInspectorPanel
            access={access}
            loaded={loaded}
            onSwitchInspect={onSwitchInspect}
          />
        )}
        {target === "derp" && <DerpInspectorPanel access={access} loaded={loaded} />}
        {target === "gateway" && <GatewayInspectorPanel access={access} loaded={loaded} />}
        {target === "router" && (
          <RouterInspectorPanel
            snap={snap}
            access={access}
            loaded={loaded}
            onOpenHardware={onOpenHardware}
          />
        )}
        {target === "mihomo" && (
          <MihomoInspectorPanel
            snap={snap}
            access={access}
            onOpenProxy={onOpenProxy}
          />
        )}
      </div>
    </aside>
  );
}
