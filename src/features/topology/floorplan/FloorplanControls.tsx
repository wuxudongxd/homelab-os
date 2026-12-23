import { tr } from "../../../i18n/index.ts";
import {
  IconCrosshair as Crosshair,
  IconRotateCcw as RotateCcw,
  IconTrash as Trash2,
  IconUpload as Upload,
  IconX as X,
} from "../../../components/v5/KubaiIcons";
import { CapsuleSeg, UniFiSelect } from "../../../components/v5/UniFiPrimitives";
import type { FloorplanLayerMode, FloorplanViewMode, HeatBand } from "./floorplanCalc";

export function FloorplanControls({
  viewMode,
  layerMode = "rf",
  onLayerModeChange,
  walkTestEnabled = true,
  heatBand,
  onHeatBandChange,
  isMoved,
  onResetPins,
  onSwitchViewMode,
  onImportLayoutClick,
  hasCustomLayout,
  onClearCustomLayout,
  capturing,
  surveyFeedback,
  surveyCount,
  onClearSurveys,
  needManualClient,
  surveyClientMac,
  onSelectSurveyClient,
  surveyClientOptions,
}: {
  viewMode: FloorplanViewMode;
  layerMode?: FloorplanLayerMode;
  onLayerModeChange?: (mode: FloorplanLayerMode) => void;
  walkTestEnabled?: boolean;
  heatBand: HeatBand;
  onHeatBandChange: (band: HeatBand) => void;
  isMoved: boolean;
  onResetPins: () => void;
  onSwitchViewMode: (mode: FloorplanViewMode) => void;
  onImportLayoutClick?: () => void;
  hasCustomLayout?: boolean;
  onClearCustomLayout?: () => void;
  capturing: boolean;
  surveyFeedback: { tone: "ok" | "error"; text: string } | null;
  surveyCount: number;
  onClearSurveys: () => void;
  needManualClient: boolean;
  surveyClientMac: string;
  onSelectSurveyClient: (mac: string) => void;
  surveyClientOptions: Array<{ value: string; label: string }>;
}) {
  if (viewMode === "browse") {
    return (
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          {onLayerModeChange && (
            <CapsuleSeg<FloorplanLayerMode>
              className="[&>button]:!px-3"
              value={layerMode}
              onChange={onLayerModeChange}
              options={[
                { id: "rf", label: tr("信号热力") },
                { id: "spatial", label: tr("空间实景") },
              ]}
            />
          )}
          {layerMode === "rf" && (
            <CapsuleSeg<HeatBand>
              className="[&>button]:!px-3"
              value={heatBand}
              onChange={onHeatBandChange}
              options={[
                { id: "5g", label: "5G" },
                { id: "2.4g", label: "2.4G" },
                { id: "off", label: tr("平面") },
              ]}
            />
          )}
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          {isMoved && (
            <button
              type="button"
              onClick={onResetPins}
              title={tr("复位路由器位置")}
              aria-label={tr("复位路由器位置")}
              className="u5-btn u5-btn-secondary u5-btn-icon"
            >
              <RotateCcw size={13} />
            </button>
          )}
          {onImportLayoutClick && (
            <button
              type="button"
              onClick={onImportLayoutClick}
              title={tr("导入户型配置 (JSON)")}
              aria-label={tr("导入户型配置 (JSON)")}
              className="u5-btn u5-btn-secondary u5-btn-icon"
            >
              <Upload size={13} />
            </button>
          )}
          {hasCustomLayout && onClearCustomLayout && (
            <button
              type="button"
              onClick={onClearCustomLayout}
              title={tr("清除已导入户型配置")}
              aria-label={tr("清除已导入户型配置")}
              className="u5-btn u5-btn-danger u5-btn-icon"
            >
              <X size={13} />
            </button>
          )}
          {walkTestEnabled && (
            <button type="button" onClick={() => onSwitchViewMode("survey")} className="u5-btn u5-btn-secondary">
              <Crosshair size={13} />
              <span>{tr("点测")}</span>
            </button>
          )}
        </div>
      </div>
    );
  }

  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="min-w-0 flex-1 truncate text-[length:var(--u5-fs-sm)]">
        {capturing ? (
          <span className="font-medium text-[var(--u5-blue)]">{tr("采集中…")}</span>
        ) : surveyFeedback ? (
          <span className={`font-medium ${surveyFeedback.tone === "ok" ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}`}>
            {surveyFeedback.text}
          </span>
        ) : (
          <span className="whitespace-nowrap text-[var(--u5-ink-2)]">{tr("点图采点")}</span>
        )}
      </div>
      <div className="flex shrink-0 items-center gap-2">
        {surveyCount > 0 && (
          <button type="button" onClick={onClearSurveys} className="u5-btn u5-btn-danger">
            <Trash2 size={13} />
            <span>{tr("清空 ({0})", surveyCount)}</span>
          </button>
        )}
        <button
          type="button"
          onClick={() => onSwitchViewMode("browse")}
          className="u5-btn u5-btn-primary"
        >
          {tr("完成")}
        </button>
      </div>
      {needManualClient && (
        <div className="w-full pt-1">
          <UniFiSelect
            pill
            ariaLabel={tr("选择点测设备")}
            value={surveyClientMac}
            onChange={onSelectSurveyClient}
            options={surveyClientOptions}
            className="w-full max-w-[260px]"
          />
        </div>
      )}
    </div>
  );
}
