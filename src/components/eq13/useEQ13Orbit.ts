import { useLayoutEffect, useRef, type KeyboardEvent, type PointerEvent } from "react";
import type { Perspective } from "../useChassisOrbit";

export type { Perspective };
export type EQ13Pose = { yaw: number; pitch: number };
type Drag = { id: number; x: number; y: number; start: EQ13Pose; moved: boolean; port?: string; face?: Perspective };

const RAD = Math.PI / 180;
const DEFAULT_TILT = 20;
const THUMB_LENS = 2600;
const clampPitch = (pitch: number) => Math.max(0, Math.min(90, pitch));

/**
 * Real Beelink EQ13 proportions at 5 SVG units = 1 mm, centered at (0, 0, 0).
 * Physical dimensions: 126 x 126 x 39 mm with 11 mm horizontal plan corner radius.
 */
export const eq13Shell = {
  width: 630,
  depth: 630,
  height: 195,
  planCorner: 55,
  flatSpan: 520,
  lidBevel: 8,
} as const;

export const EQ13_LEAD_ORIGIN = {
  cx: eq13Shell.flatSpan / 2,
  cy: eq13Shell.height / 2,
  scaleY: 1,
  halfDepth: eq13Shell.depth / 2,
} as const;

// Analytical worst-case orthographic half-extents across all yaw in [0, 360) and pitch in [0, 90].
const ORTHO_HALF_BODY = 458;
const ORTHO_HALF_U_WIRED = 508;
const ORTHO_HALF_V_WIRED = 524;

export function eq13PresetPose(view: Perspective, yaw: number): EQ13Pose {
  const origin = view === "front" ? 180 : 0;
  const period = view === "top" ? 180 : 360;
  return {
    yaw: origin + Math.round((yaw - origin) / period) * period,
    pitch: view === "top" ? 90 : DEFAULT_TILT,
  };
}

export function eq13VisibleFace({ yaw, pitch }: EQ13Pose): Perspective {
  if (pitch >= 60) return "top";
  return Math.cos(yaw * RAD) >= 0 ? "rear" : "front";
}

export function eq13TappedView(
  face: Perspective,
  pose: EQ13Pose,
  manual: boolean,
  view = eq13VisibleFace(pose),
): Perspective {
  const upright = eq13VisibleFace({ ...pose, pitch: 0 });
  if (face === "top") return view === "top" ? upright : "top";
  if (manual || face !== eq13VisibleFace(pose)) return face;
  return face === "front" ? "rear" : "front";
}

export function eq13DragIntent(dx: number, dy: number, touch: boolean): "tap" | "scroll" | "rotate" {
  if (Math.hypot(dx, dy) < 5) return "tap";
  if (touch && Math.abs(dy) >= Math.abs(dx)) return "scroll";
  return "rotate";
}

export function eq13OrbitPose(start: EQ13Pose, dx: number, dy: number, width: number, height: number): EQ13Pose {
  return {
    yaw: start.yaw + (180 * dx) / Math.max(16, width),
    pitch: clampPitch(start.pitch + (90 * dy) / Math.max(16, height)),
  };
}

/**
 * Constant orthographic scale locked for the stage dimensions so orbiting
 * and pitching never resize or shift the chassis center.
 */
export function stableEQ13OrbitScale(width: number, height: number, withLeads = true): number {
  const margin = withLeads ? 10 : 4;
  const availW = Math.max(16, width - margin);
  const availH = Math.max(16, height - margin);
  if (!withLeads) {
    return Math.max(0.01, Math.min(availW / (2 * ORTHO_HALF_BODY), availH / (2 * ORTHO_HALF_BODY), 0.44));
  }
  return Math.max(0.01, Math.min(availW / (2 * ORTHO_HALF_U_WIRED), availH / (2 * ORTHO_HALF_V_WIRED), 0.44));
}

export interface EQ13FrameOptions {
  withLeads?: boolean;
  fixedScale?: number;
  orthographic?: boolean;
}

/**
 * Compute CSS transform and shared 3D projection for the Beelink EQ13 chassis.
 * Interactive mode uses true fixed orthographic projection (perspective === 0, divisor === 1).
 * Static thumbnails retain subtle fitted perspective (lens = 2600px).
 */
export function frameEQ13Pose(
  { yaw, pitch }: EQ13Pose,
  width: number,
  height: number,
  options: EQ13FrameOptions = {},
) {
  const { withLeads = true, fixedScale, orthographic = typeof fixedScale === "number" } = options;
  const cy = Math.cos(yaw * RAD);
  const sy = Math.sin(yaw * RAD);
  const cp = Math.cos(pitch * RAD);
  const sp = Math.sin(pitch * RAD);
  const hasFixed = typeof fixedScale === "number" && Number.isFinite(fixedScale) && fixedScale > 0;

  const perspective = orthographic
    ? 0
    : Math.min(1, (sy * sy + sp * sp) / Math.sin(DEFAULT_TILT * RAD) ** 2) / THUMB_LENS;

  function project(x: number, y: number, z: number) {
    const depth = z * cy - x * sy;
    const divisor = perspective === 0 ? 1 : 1 - (depth * cp - y * sp) * perspective;
    return { u: (x * cy + z * sy) / divisor, v: (y * cp + depth * sp) / divisor, divisor };
  }

  let left = 0;
  let right = 0;
  let top = 0;
  let bottom = 0;
  function include(x: number, y: number, z: number) {
    const { u, v } = project(x, y, z);
    left = Math.min(left, u);
    right = Math.max(right, u);
    top = Math.min(top, v);
    bottom = Math.max(bottom, v);
  }

  const hw = eq13Shell.width / 2;
  const hh = eq13Shell.height / 2;
  const hd = eq13Shell.depth / 2;
  for (const x of [-hw, hw]) {
    for (const z of [-hd, hd]) {
      for (const y of [-hh, hh]) include(x, y, z);
    }
  }
  if (withLeads) {
    for (const x of [42, 200]) {
      include(x, 35, hd + 64);
      include(x + 18, 145, hd + 130);
    }
  }

  const margin = withLeads ? 10 : 0;
  const fittedScale = Math.max(
    0.01,
    Math.min((width - margin) / Math.max(1, right - left), (height - margin) / Math.max(1, bottom - top), 0.42),
  );
  const scale = hasFixed ? fixedScale : fittedScale;
  const x = hasFixed ? 0 : (-scale * (left + right)) / 2;
  const y = hasFixed ? 0 : (-scale * (top + bottom)) / 2 - (withLeads ? 2 : 0);
  const lensTransform = perspective > 1e-7 ? `perspective(${1 / perspective}px) ` : "";
  const transform = `translate(${x}px,${y}px) scale3d(${scale},${scale},${scale}) ${lensTransform}rotateX(${-pitch}deg) rotateY(${yaw}deg)`;

  return { scale, x, y, width: (right - left) * scale, height: (bottom - top) * scale, transform, project };
}

/** Project a hanging cord into the camera-facing plane through its connector using the shared projection. */
export function projectEQ13Cord(
  project: ReturnType<typeof frameEQ13Pose>["project"],
  x: number,
  y: number,
  z: number,
  side: number,
  spread: number,
) {
  const start = project(x, y, z);
  function point(dx: number, dy: number, dz: number) {
    const p = project(x + dx, y + dy, z + side * dz);
    return [(p.u - start.u) * start.divisor, (p.v - start.v) * start.divisor];
  }
  const a = point(0, 0, 48);
  const b = point(spread, 14, 72);
  const end = point(spread * 1.12, 108, 74);
  return { d: `M0,0C${a} ${b} ${end}`, end };
}

export function useEQ13Orbit(
  view: Perspective,
  manual: boolean,
  onCamera: (v: Perspective, manual: boolean) => void,
  select: (port: string) => void,
  onPitchChange?: (pitch: number) => void,
) {
  const stage = useRef<HTMLDivElement>(null);
  const body = useRef<HTMLDivElement>(null);
  const pose = useRef<EQ13Pose>(eq13PresetPose(view, 0));
  const drag = useRef<Drag | null>(null);
  const frame = useRef(0);
  const size = useRef({ width: 0, height: 0 });
  const pitchCb = useRef(onPitchChange);
  pitchCb.current = onPitchChange;

  function paint(next: EQ13Pose) {
    pose.current = next;
    pitchCb.current?.(next.pitch);
    const { width, height } = size.current;
    if (!body.current || width < 16 || height < 16) return;
    const locked = stableEQ13OrbitScale(width, height, true);
    const { transform, project } = frameEQ13Pose(next, width, height, {
      withLeads: true,
      fixedScale: locked,
      orthographic: true,
    });
    body.current.style.transform = transform;
    for (const cord of body.current.querySelectorAll<SVGSVGElement>(".bk-cord")) {
      const { x, y, z, side, spread } = cord.dataset;
      const { d, end } = projectEQ13Cord(project, Number(x), Number(y), Number(z), Number(side), Number(spread));
      const angle = -next.yaw - (side === "-1" ? 180 : 0);
      cord.style.transform = `translateZ(calc(var(--length) + 1px)) rotateY(${angle}deg) rotateX(${next.pitch}deg)`;
      const pathEl = cord.querySelector("path");
      if (pathEl) pathEl.setAttribute("d", d);
      const fade = cord.querySelector("linearGradient");
      if (fade) {
        fade.setAttribute("x2", String(end[0]));
        fade.setAttribute("y2", String(end[1]));
      }
    }
  }

  useLayoutEffect(() => {
    const el = stage.current;
    if (!el) return;
    function resize() {
      if (!el) return;
      size.current = { width: el.clientWidth, height: el.clientHeight };
      paint(pose.current);
    }
    resize();
    const observer = new ResizeObserver(resize);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  useLayoutEffect(() => {
    if (manual) return;
    const start = pose.current;
    const end = eq13PresetPose(view, start.yaw);
    const distance = Math.max(Math.abs(end.yaw - start.yaw), Math.abs(end.pitch - start.pitch));
    const motion = window.matchMedia("(prefers-reduced-motion: reduce)");
    if (motion.matches || distance < 0.01) {
      paint(end);
      return;
    }
    const duration = 290 + 2 * distance;
    const begin = performance.now();
    function turn(now: number) {
      const t = Math.max(0, Math.min(1, (now - begin) / duration));
      const progress = t * t * t * (10 - 15 * t + 6 * t * t);
      paint({
        yaw: start.yaw + (end.yaw - start.yaw) * progress,
        pitch: start.pitch + (end.pitch - start.pitch) * progress,
      });
      if (t < 1) frame.current = requestAnimationFrame(turn);
    }
    function finish() {
      cancelAnimationFrame(frame.current);
      paint(end);
    }
    frame.current = requestAnimationFrame(turn);
    motion.addEventListener("change", finish);
    return () => {
      cancelAnimationFrame(frame.current);
      motion.removeEventListener("change", finish);
    };
  }, [view, manual]);

  function pointerDown(event: PointerEvent<HTMLDivElement>) {
    if (event.button !== 0 || !event.isPrimary || drag.current) return;
    const target = event.target as Element;
    const port = target.closest("[data-port]")?.getAttribute("data-port") ?? undefined;
    const face = target.closest("[data-face]")?.getAttribute("data-face") as Perspective | null;
    drag.current = {
      id: event.pointerId,
      x: event.clientX,
      y: event.clientY,
      start: pose.current,
      moved: false,
      port,
      face: face ?? (view === "top" ? "top" : undefined),
    };
    event.currentTarget.setPointerCapture(event.pointerId);
  }

  function pointerMove(event: PointerEvent<HTMLDivElement>) {
    const d = drag.current;
    if (!d || d.id !== event.pointerId) return;
    const dx = event.clientX - d.x;
    const dy = event.clientY - d.y;
    if (!d.moved) {
      const intent = eq13DragIntent(dx, dy, event.pointerType === "touch");
      if (intent === "tap") return;
      if (intent === "scroll") {
        drag.current = null;
        return;
      }
      d.moved = true;
      event.currentTarget.dataset.dragging = "true";
      cancelAnimationFrame(frame.current);
      d.start = pose.current;
    }
    const { width, height } = size.current;
    paint(eq13OrbitPose(d.start, dx, event.pointerType === "touch" ? 0 : dy, width, height));
  }

  function pointerEnd(event: PointerEvent<HTMLDivElement>) {
    const d = drag.current;
    if (!d || d.id !== event.pointerId) return;
    drag.current = null;
    delete event.currentTarget.dataset.dragging;
    if (d.moved) {
      onCamera(eq13VisibleFace(pose.current), true);
    } else if (event.type === "pointerup" && Math.hypot(event.clientX - d.x, event.clientY - d.y) < 5) {
      if (d.port) select(d.port);
      else if (d.face) onCamera(eq13TappedView(d.face, d.start, manual, view), false);
    }
  }

  function keyDown(event: KeyboardEvent<HTMLDivElement>) {
    const { yaw, pitch } = pose.current;
    if (event.ctrlKey || event.altKey || event.metaKey || drag.current) return;
    let next: EQ13Pose;
    switch (event.key) {
      case "ArrowLeft":
        next = { yaw: yaw - 15, pitch };
        break;
      case "ArrowRight":
        next = { yaw: yaw + 15, pitch };
        break;
      case "ArrowUp":
        next = { yaw, pitch: clampPitch(pitch + 10) };
        break;
      case "ArrowDown":
        next = { yaw, pitch: clampPitch(pitch - 10) };
        break;
      case "Home":
      case "Enter":
        event.preventDefault();
        onCamera(event.key === "Home" ? "rear" : view === "front" ? "rear" : "front", false);
        return;
      default:
        return;
    }
    event.preventDefault();
    cancelAnimationFrame(frame.current);
    paint(next);
    onCamera(eq13VisibleFace(next), true);
  }

  return {
    stage,
    body,
    controls: {
      onPointerDown: pointerDown,
      onPointerMove: pointerMove,
      onPointerUp: pointerEnd,
      onPointerCancel: pointerEnd,
      onKeyDown: keyDown,
    },
  };
}
