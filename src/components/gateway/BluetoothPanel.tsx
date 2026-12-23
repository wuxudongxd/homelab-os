import { tr } from "../../i18n/index.ts";
import { useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { AliasForm } from "../v5/AliasForm";
import { httpGet, httpRaw } from "../../lib/http";
import { LiveRefresh, pollVisible } from "../../engine/visiblePolling";
import { Button } from "../ui/Primitives";
import { useCompactLayout } from "../../hooks/useCompactLayout";
import { useCapabilities } from "../../store/telemetryStore";
import { CapsuleSeg, OutlineSeg } from "../v5/UniFiPrimitives";
import { IconSearch as Search } from "../v5/KubaiIcons";
import {
  BluetoothDesktopTable,
  BluetoothMobileRow,
  bluetoothLabel,
  computeBluetoothCounts,
  filterBluetoothDevices,
  type BluetoothDevice,
  type BluetoothSnapshot,
  type BtFilter,
  type BtSort,
} from "../../features/clients/BluetoothDeviceRow";

export { bluetoothLabel };

function BluetoothAliasEditor({ device, saved }: { device: BluetoothDevice; saved: () => void }) {
  const [editing, setEditing] = useState(false);
  if (!editing) {
    return (
      <Button
        variant="ghost"
        className="justify-self-start"
        aria-label={tr("编辑 {0} 的别名", bluetoothLabel(device))}
        onClick={(e) => {
          e.stopPropagation();
          setEditing(true);
        }}
      >
        {device.alias ? tr("改别名") : tr("添加别名")}
      </Button>
    );
  }
  return (
    <div onClick={(e) => e.stopPropagation()}>
      <AliasForm
        initial={device.alias ?? ""}
        close={() => setEditing(false)}
        save={async (alias) => {
          const res = await httpRaw("/api/v1/bluetooth/alias", {
            timeoutMs: 10_000,
            method: "POST",
            body: { did: device.did, alias },
          });
          const ok = res.ok && (await res.json()).ok === true;
          if (ok) saved();
          return ok;
        }}
      />
    </div>
  );
}

export function BluetoothPanel() {
  const compact = useCompactLayout();
  const caps = useCapabilities();
  const hasBtRssi = caps.bluetoothRssi;
  const liveRefresh = useContext(LiveRefresh);
  const [feed, setFeed] = useState<{ snapshot?: BluetoothSnapshot; error: string }>({ error: "" });
  const [filter, setFilter] = useState<BtFilter>("all");
  const [gatewayFilter, setGatewayFilter] = useState<string>("all");
  const [search, setSearch] = useState("");
  const [sortBy, setSortBy] = useState<BtSort>("active");
  const [openId, setOpenId] = useState<string>();

  const requestRef = useRef<AbortController | undefined>(undefined);
  const refresh = useCallback(async () => {
    requestRef.current?.abort();
    const ctrl = new AbortController();
    requestRef.current = ctrl;
    try {
      const data = await httpGet<BluetoothSnapshot>("/api/v1/bluetooth/devices", {
        cache: "no-store",
        signal: ctrl.signal,
      });
      if (!ctrl.signal.aborted) setFeed({ snapshot: data, error: "" });
    } catch (err) {
      if (!ctrl.signal.aborted) {
        console.warn("[BluetoothPanel]", err);
        setFeed({ snapshot: undefined, error: tr("蓝牙网关不可用") });
      }
    }
  }, []);

  useEffect(() => {
    return pollVisible(() => refresh(), () => requestRef.current?.abort(), 6000, liveRefresh);
  }, [refresh, liveRefresh]);

  const { snapshot, error } = feed;
  const gateways = useMemo(() => snapshot?.gateways ?? [], [snapshot]);
  const allDevices = useMemo(() => snapshot?.devices ?? [], [snapshot]);

  const gatewayName = useCallback(
    (did?: string) => {
      if (!did) return "—";
      const g = gateways.find((x) => x.did === did);
      return g ? bluetoothLabel(g) : did;
    },
    [gateways],
  );

  const counts = useMemo(() => computeBluetoothCounts(allDevices), [allDevices]);

  const effectiveFilter: BtFilter = !hasBtRssi && filter === "weak" ? "all" : filter;
  const effectiveSort: BtSort = !hasBtRssi && sortBy === "signal" ? "active" : sortBy;

  const filtered = useMemo(
    () => filterBluetoothDevices(allDevices, effectiveFilter, gatewayFilter, search, effectiveSort, gatewayName),
    [allDevices, effectiveFilter, gatewayFilter, search, effectiveSort, gatewayName],
  );

  const cycleSort = () => {
    setSortBy((prev) => {
      if (!hasBtRssi) return prev === "active" ? "name" : "active";
      return prev === "active" ? "signal" : prev === "signal" ? "name" : "active";
    });
  };

  return (
    <section className="flex flex-col gap-3 md:gap-4">
      {!compact ? (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="sr-only">{tr("蓝牙中枢")}</h2>
            <CapsuleSeg<BtFilter>
              value={effectiveFilter}
              onChange={setFilter}
              options={[
                { id: "all", label: tr("全部 {0}", counts.total) },
                { id: "mesh", label: `Mesh ${counts.mesh}` },
                { id: "ble", label: `BLE ${counts.ble}` },
                ...(hasBtRssi && counts.weak > 0 ? [{ id: "weak" as const, label: tr("弱信号 {0}", counts.weak) }] : []),
              ]}
            />

            <div className="u5-search w-[220px]">
              <Search size={13.5} />
              <input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={tr("搜索设备 / 型号 / 网关")}
                aria-label={tr("搜索蓝牙设备")}
              />
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2 text-[length:var(--u5-fs-sm)]">
            {gateways.length > 0 && (
              <div className="flex flex-wrap items-center gap-1.5">
                {gateways.map((gw) => {
                  const active = gatewayFilter === gw.did;
                  const gwCount = counts.byGw[gw.did] ?? 0;
                  const isEmpty = gwCount === 0 && !active;
                  return (
                    <button
                      key={gw.did}
                      type="button"
                      onClick={() => setGatewayFilter(active ? "all" : gw.did)}
                      title={gw.firmware ? `${bluetoothLabel(gw)} (${gw.firmware})` : bluetoothLabel(gw)}
                      aria-pressed={active}
                      className={`u5-btn u5-btn-ghost ${isEmpty ? "opacity-60" : ""}`}
                    >
                      <span>{bluetoothLabel(gw)}</span>
                      <span className="u5-mono text-[length:var(--u5-fs-xs)] opacity-75">{gwCount}</span>
                    </button>
                  );
                })}
              </div>
            )}

            <button
              type="button"
              onClick={cycleSort}
              className="ml-1 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] hover:underline"
            >
              {effectiveSort === "active" ? tr("按最近活跃 ▾") : effectiveSort === "signal" ? tr("按信号强弱 ▾") : tr("按名称排序 ▾")}
            </button>
          </div>
        </div>
      ) : (
        <div className="flex flex-col gap-3">
          <h2 className="sr-only">{tr("蓝牙中枢")}</h2>
          <div className="u5-search u5-search-raised w-full">
            <Search size={15} className="shrink-0" />
            <input
                type="search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={tr("搜索蓝牙设备 / 型号 / 网关")}
                aria-label={tr("搜索蓝牙设备")}
            />
            {snapshot?.available && (
              <span className="u5-mono shrink-0 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                {tr("{0} 网关", gateways.length)}
              </span>
            )}
          </div>
          <OutlineSeg<BtFilter>
            ariaLabel={tr("蓝牙设备筛选")}
            value={effectiveFilter}
            onChange={setFilter}
            options={[
              { id: "all", label: tr("全部 ({0})", counts.total) },
              { id: "mesh", label: `Mesh (${counts.mesh})` },
              { id: "ble", label: `BLE (${counts.ble})` },
              ...(hasBtRssi ? [{ id: "weak" as const, label: tr("弱信号 ({0})", counts.weak) }] : []),
            ]}
          />
        </div>
      )}

      {!snapshot && (
        <p role="status" className="py-6 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {error || tr("读取中…")}
        </p>
      )}
      {snapshot && !snapshot.available && (
        <p role="status" className="py-6 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {snapshot.reason || tr("蓝牙网关不可用")}
        </p>
      )}
      {snapshot?.available && filtered.length === 0 && (
        <div
          className={
            compact
              ? "u5-m-card py-10 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]"
              : "py-10 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]"
          }
        >
          {tr("无匹配的蓝牙设备")}
        </div>
      )}

      {!compact && filtered.length > 0 && (
        <BluetoothDesktopTable
          devices={filtered}
          openId={openId}
          gatewayName={gatewayName}
          showRssi={hasBtRssi}
          onToggleId={(did) => setOpenId(openId === did ? undefined : did)}
          renderAlias={(d) => <BluetoothAliasEditor device={d} saved={() => void refresh()} />}
        />
      )}

      {compact && filtered.length > 0 && (
        <div className="u5-m-card divide-y divide-[var(--u5-hairline)]">
          {filtered.map((d) => (
            <BluetoothMobileRow
              key={d.did}
              device={d}
              open={openId === d.did}
              gatewayLabel={gatewayName(d.gateway)}
              showRssi={hasBtRssi}
              onToggle={() => setOpenId(openId === d.did ? undefined : d.did)}
              aliasSlot={<BluetoothAliasEditor device={d} saved={() => void refresh()} />}
            />
          ))}
        </div>
      )}
    </section>
  );
}
