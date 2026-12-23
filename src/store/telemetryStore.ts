/**
 * External telemetry store powered by useSyncExternalStore.
 * - Single visibility-aware polling loop (via pollVisible)
 * - Single AbortController + monotonic sequence ID (eliminates polling vs manual refresh race)
 * - Explicit snapshot freshness ("connecting" | "live" | "paused" | "stale")
 * - Fine-grained slice selectors so components only re-render when their data changes
 */

import { useCallback, useRef, useSyncExternalStore } from "react";
import type {
  NetworkSnapshot,
  PlatformCapabilities,
  PlatformMode,
  SnapshotFreshness,
} from "../types/network";
import {
  createLiveBaseSnapshot,
  fetchLiveTelemetry,
  mergeLiveTelemetry,
  resolveCapabilities,
} from "../engine/liveAdapter";
import { pollVisible } from "../engine/visiblePolling";

export interface TelemetryState {
  snap: NetworkSnapshot;
  liveReady: boolean;
  liveOffline: boolean;
  live: boolean;
  pausedForSpeed: boolean;
}

type Listener = () => void;

const HISTORY_RECOVERY_HIDDEN_MS = 20_000;

class TelemetryStore {
  private state: TelemetryState = {
    snap: createLiveBaseSnapshot(),
    liveReady: false,
    liveOffline: false,
    live: true,
    pausedForSpeed: false,
  };

  private listeners = new Set<Listener>();
  private seq = 0;
  private activeAbort: AbortController | null = null;
  private activePromise: Promise<void> | null = null;
  private activeManual = false;
  private activeFull = false;
  private activeHistory = false;
  private stopLoop: (() => void) | null = null;
  private isFirstLive = true;
  private failStreak = 0;
  private needsFull = false;
  private pendingHistoryRecovery = false;

  getState = (): TelemetryState => this.state;

  getSnapshot = (): NetworkSnapshot => this.state.snap;

  subscribe = (listener: Listener): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  private emit(patch: Partial<TelemetryState>): void {
    this.state = { ...this.state, ...patch };
    for (const listener of this.listeners) {
      listener();
    }
  }

  private setFreshness(freshness: SnapshotFreshness): void {
    if (this.state.snap.freshness === freshness) return;
    this.emit({ snap: { ...this.state.snap, freshness } });
  }

  private clearActive(ctl?: AbortController): void {
    if (ctl && this.activeAbort !== ctl) return;
    this.activeAbort = null;
    this.activePromise = null;
    this.activeManual = false;
    this.activeFull = false;
    this.activeHistory = false;
  }

  private recordFailure(): void {
    this.failStreak += 1;
    if (this.failStreak >= 2) {
      if (!this.state.live || this.state.pausedForSpeed) {
        this.emit({ liveOffline: true });
        return;
      }
      this.emit({
        liveOffline: true,
        snap: this.state.snap.freshness === "stale" ? this.state.snap : { ...this.state.snap, freshness: "stale" },
      });
    }
  }

  setNeedsFull(full: boolean): void {
    const prev = this.needsFull;
    this.needsFull = full;
    if (full && !prev && this.state.liveReady && this.state.live && !this.state.pausedForSpeed) {
      void this.refreshNow(true);
    }
  }

  setLive(next: boolean): void {
    if (this.state.live === next) return;
    this.emit({ live: next });
    if (!next) {
      this.activeAbort?.abort();
      this.clearActive();
      this.setFreshness("paused");
    }
  }

  toggleLive = (): void => {
    this.setLive(!this.state.live);
  };

  setPausedForSpeed(paused: boolean): void {
    if (this.state.pausedForSpeed === paused) return;
    this.emit({ pausedForSpeed: paused });
    if (paused) {
      this.activeAbort?.abort();
      this.clearActive();
      this.setFreshness("paused");
    }
  }

  private runFetch(forceFull: boolean, includeHistory: boolean, isManual: boolean): Promise<void> {
    const compact = !(forceFull || this.needsFull);
    const wantHistory = includeHistory || this.isFirstLive || this.failStreak > 0 || this.pendingHistoryRecovery;

    if (this.activePromise && this.activeAbort && !this.activeAbort.signal.aborted) {
      const activeIsStronger =
        (!isManual && (this.activeManual || this.activeFull)) ||
        (compact && this.activeFull && !includeHistory);
      if (activeIsStronger && (!wantHistory || this.activeHistory)) {
        return this.activePromise;
      }
    }

    this.activeAbort?.abort();
    const ctl = new AbortController();
    const reqSeq = ++this.seq;
    this.activeAbort = ctl;
    this.activeManual = isManual;
    this.activeFull = !compact;
    this.activeHistory = wantHistory;

    const task = (async () => {
      try {
        const data = await fetchLiveTelemetry(compact, ctl.signal, wantHistory);
        if (ctl.signal.aborted || reqSeq !== this.seq) return;
        if (data) {
          const reset = this.isFirstLive;
          let nextSnap: NetworkSnapshot;
          try {
            nextSnap = mergeLiveTelemetry(this.state.snap, data, reset);
          } catch (err) {
            console.warn("[telemetryStore] normalize failed:", err);
            this.recordFailure();
            return;
          }
          this.isFirstLive = false;
          this.failStreak = 0;
          if (wantHistory) this.pendingHistoryRecovery = false;
          const isPaused = !this.state.live || this.state.pausedForSpeed;
          const finalSnap =
            isPaused && nextSnap.freshness !== "paused"
              ? { ...nextSnap, freshness: "paused" as const }
              : nextSnap;
          this.emit({
            snap: finalSnap,
            liveReady: true,
            liveOffline: false,
          });
        } else {
          this.recordFailure();
        }
      } catch (err) {
        if (ctl.signal.aborted || reqSeq !== this.seq) return;
        console.warn("[telemetryStore] refresh failed:", err);
        this.recordFailure();
      } finally {
        this.clearActive(ctl);
      }
    })();

    this.activePromise = task;
    return task;
  }

  /**
   * Single serialized fetch path shared by both periodic polling and manual refresh.
   * Aborts superseded requests while protecting in-flight manual/full refreshes from background compact polls.
   */
  refreshNow = async (forceFull = false, includeHistory = false): Promise<void> => {
    return this.runFetch(forceFull, includeHistory, true);
  };

  startPolling(enabled: boolean): () => void {
    this.stopLoop?.();
    this.stopLoop = null;
    if (!enabled) {
      this.activeAbort?.abort();
      this.clearActive();
      return () => {};
    }
    const stop = pollVisible(
      async (_silent, hiddenDurationMs = 0) => {
        if (hiddenDurationMs >= HISTORY_RECOVERY_HIDDEN_MS) {
          this.pendingHistoryRecovery = true;
        }
        if (!this.state.live || this.state.pausedForSpeed) return;
        await this.runFetch(false, this.pendingHistoryRecovery, false);
      },
      () => {
        this.activeAbort?.abort();
        this.clearActive();
      },
      2000,
      true,
    );
    this.stopLoop = stop;
    return () => {
      stop();
      if (this.stopLoop === stop) this.stopLoop = null;
    };
  }

  /** Test helper to reset store between unit test cases. */
  resetForTests(initial?: Partial<TelemetryState>): void {
    this.stopLoop?.();
    this.stopLoop = null;
    this.activeAbort?.abort();
    this.clearActive();
    this.seq = 0;
    this.isFirstLive = true;
    this.failStreak = 0;
    this.needsFull = false;
    this.pendingHistoryRecovery = false;
    this.state = {
      snap: createLiveBaseSnapshot(),
      liveReady: false,
      liveOffline: false,
      live: true,
      pausedForSpeed: false,
      ...initial,
    };
    for (const listener of this.listeners) {
      listener();
    }
  }
}

export const telemetryStore = new TelemetryStore();

export interface TelemetryControlSlice {
  liveReady: boolean;
  liveOffline: boolean;
  live: boolean;
  pausedForSpeed: boolean;
  freshness: SnapshotFreshness;
}

export interface ShellTelemetrySlice {
  routerTempC: number | undefined;
  powerWatts: number | undefined;
  unreadAlarms: number;
  freshness: SnapshotFreshness;
  platformMode: PlatformMode | undefined;
  capabilities: PlatformCapabilities;
}

export function shallowEqual<T>(a: T, b: T): boolean {
  if (Object.is(a, b)) return true;
  if (typeof a !== "object" || a === null || typeof b !== "object" || b === null) {
    return false;
  }
  const recA = a as Record<string, unknown>;
  const recB = b as Record<string, unknown>;
  const keysA = Object.keys(recA);
  const keysB = Object.keys(recB);
  if (keysA.length !== keysB.length) return false;
  for (const key of keysA) {
    if (!Object.prototype.hasOwnProperty.call(recB, key) || !Object.is(recA[key], recB[key])) {
      return false;
    }
  }
  return true;
}

export function useTelemetrySlice<T>(
  selector: (state: TelemetryState) => T,
  isEqual: (a: T, b: T) => boolean = Object.is,
): T {
  const lastRef = useRef<{ initialized: boolean; value: T }>({ initialized: false, value: undefined as T });
  const getSnapshot = useCallback(() => {
    const next = selector(telemetryStore.getState());
    if (lastRef.current.initialized && isEqual(lastRef.current.value, next)) {
      return lastRef.current.value;
    }
    lastRef.current = { initialized: true, value: next };
    return next;
  }, [selector, isEqual]);

  return useSyncExternalStore(telemetryStore.subscribe, getSnapshot, getSnapshot);
}

const selectTelemetryControl = (state: TelemetryState): TelemetryControlSlice => ({
  liveReady: state.liveReady,
  liveOffline: state.liveOffline,
  live: state.live,
  pausedForSpeed: state.pausedForSpeed,
  freshness: state.snap.freshness,
});

const selectShellTelemetry = (state: TelemetryState): ShellTelemetrySlice => {
  const rawTemp = state.snap.router.tempC;
  const routerTempC =
    typeof rawTemp === "number" && Number.isFinite(rawTemp) && rawTemp > 0 ? Math.round(rawTemp) : undefined;
  const rawPower = state.snap.router.cpuPowerW;
  const powerWatts =
    typeof rawPower === "number" && Number.isFinite(rawPower) && rawPower > 0
      ? Math.round(rawPower * 10) / 10
      : undefined;
  let unreadAlarms = 0;
  for (const event of state.snap.systemEvents) {
    if (event.severity === "warning" || event.severity === "critical") {
      unreadAlarms += 1;
    }
  }
  return {
    routerTempC,
    powerWatts,
    unreadAlarms,
    freshness: state.snap.freshness,
    platformMode: state.snap.platformMode,
    capabilities: resolveCapabilities(state.snap),
  };
};

const selectCapabilities = (state: TelemetryState): PlatformCapabilities =>
  resolveCapabilities(state.snap);

export function useTelemetryControl(): TelemetryControlSlice {
  return useTelemetrySlice(selectTelemetryControl, shallowEqual);
}

export function useShellTelemetry(): ShellTelemetrySlice {
  return useTelemetrySlice(selectShellTelemetry, shallowEqual);
}

export function useCapabilities(): PlatformCapabilities {
  return useTelemetrySlice(selectCapabilities, shallowEqual);
}
