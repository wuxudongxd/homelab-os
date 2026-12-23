import { memo } from "react";

const repeat = (n: number, draw: (i: number) => string) => Array.from({ length: n }, (_, i) => draw(i));

const StaticEQ13Defs = memo(function StaticEQ13Defs() {
  return (
    <defs>
      {/* Matte anodized navy-slate top lid gradient (theme-aware via --eq13-shell-top-*) */}
      <linearGradient id="eq13-top" x1="0.06" y1="0.04" x2="0.94" y2="0.96">
        <stop offset="0%" stopColor="var(--eq13-shell-top-hi, #334763)" />
        <stop offset="46%" stopColor="var(--eq13-shell-top-mid, #223248)" />
        <stop offset="100%" stopColor="var(--eq13-shell-top-lo, #162233)" />
      </linearGradient>

      {/* Recessed matte-slate front and rear faceplate */}
      <linearGradient id="eq13-face" x1="0" y1="0" x2="0.85" y2="1">
        <stop offset="0%" stopColor="#1e2a3b" />
        <stop offset="45%" stopColor="var(--eq13-face-inset, #111824)" />
        <stop offset="100%" stopColor="#0c121c" />
      </linearGradient>

      {/* Anodized perimeter housing wall */}
      <linearGradient id="eq13-wall" x1="0" y1="0" x2="0" y2="1">
        <stop offset="0%" stopColor="#354965" />
        <stop offset="14%" stopColor="#26374e" />
        <stop offset="82%" stopColor="#1c293c" />
        <stop offset="100%" stopColor="#121c2a" />
      </linearGradient>

      {/* Brushed metallic shield for RJ45 / USB / HDMI ports */}
      <linearGradient id="eq13-metal" x1="0" y1="0" x2="1" y2="1">
        <stop offset="0%" stopColor="#7a8490" />
        <stop offset="22%" stopColor="#dfe5ec" />
        <stop offset="48%" stopColor="#f3f6fa" />
        <stop offset="72%" stopColor="#8d97a4" />
        <stop offset="100%" stopColor="#5d6672" />
      </linearGradient>

      {/* Gold contact pins */}
      <linearGradient id="eq13-gold" x1="0" y1="0" x2="1" y2="1">
        <stop offset="0%" stopColor="#6c4d24" />
        <stop offset="40%" stopColor="#f0ca72" />
        <stop offset="62%" stopColor="#fff3bd" />
        <stop offset="100%" stopColor="#7b5524" />
      </linearGradient>

      {/* Deep port cavity */}
      <linearGradient id="eq13-cavity" x1="0" y1="0" x2="0" y2="1">
        <stop offset="0%" stopColor="#030508" />
        <stop offset="48%" stopColor="#101620" />
        <stop offset="100%" stopColor="#1f2733" />
      </linearGradient>

      {/* Copper heatpipe sheen for top X-Ray & exploded view */}
      <linearGradient id="eq13-copper" x1="0" y1="0" x2="1" y2="1">
        <stop offset="0%" stopColor="#e59a66" />
        <stop offset="45%" stopColor="#b86b3a" />
        <stop offset="100%" stopColor="#754120" />
      </linearGradient>

      {/* Tactile power button satin finish */}
      <radialGradient id="eq13-pwr-btn" cx="0.34" cy="0.28" r="0.8">
        <stop offset="0%" stopColor="#3c506b" />
        <stop offset="55%" stopColor="#243347" />
        <stop offset="100%" stopColor="#151f2d" />
      </radialGradient>

      {/* Soft ice-white LED halo */}
      <radialGradient id="eq13-pwr-glow" cx="0.5" cy="0.5" r="0.5">
        <stop offset="0%" stopColor="#d8f3ff" stopOpacity="0.95" />
        <stop offset="45%" stopColor="#93c5fd" stopOpacity="0.4" />
        <stop offset="100%" stopColor="#93c5fd" stopOpacity="0" />
      </radialGradient>

      {/* Subtle directional anodized micro-grain */}
      <pattern id="eq13-grain" patternUnits="userSpaceOnUse" width="38" height="32">
        <path
          d={repeat(110, (i) => `M${(i * 67.3) % 38} ${(i * i * 0.87) % 32}h.8`).join("")}
          stroke="#ffffff"
          strokeOpacity="0.065"
        />
        <path
          d={repeat(92, (i) => `M${(i * 19.1) % 38} ${(i * i * 1.19) % 32}h1`).join("")}
          stroke="#000000"
          strokeOpacity="0.12"
        />
      </pattern>

      {/* Bottom intake perforation mesh for exploded base */}
      <pattern id="eq13-intake-mesh" patternUnits="userSpaceOnUse" width="12" height="10">
        <circle cx="3" cy="3" r="1.4" fill="#090e16" />
        <circle cx="9" cy="8" r="1.4" fill="#090e16" />
      </pattern>
    </defs>
  );
});

/** Shared SVG gradients and surface patterns for the Beelink EQ13 digital twin. */
export const EQ13Defs = memo(function EQ13Defs() {
  return (
    <svg className="pointer-events-none absolute" aria-hidden="true" width="0" height="0">
      <StaticEQ13Defs />
    </svg>
  );
});
