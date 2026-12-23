// Flat semantic container logos (zero gradients)

function LogoBox({ size, bg, children }: { size: number; bg: string; children: React.ReactNode }) {
  return (
    <div style={{ width: size, height: size }} className={`flex shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] ${bg}`}>
      {children}
    </div>
  );
}

/**
 * Automatic crisp vector brand logos for Homelab Docker containers.
 * Matches by container name or image string (works for both mock and live Docker API).
 */
export function ContainerLogo({
  name,
  image,
  size = 36,
}: {
  name: string;
  image: string;
  size?: number;
}) {
  const key = `${name} ${image}`.toLowerCase();

  // OpenList / AList — layered cloud-drive folder mark
  if (key.includes("openlist") || key.includes("alist")) {
    return (
      <div
        style={{ width: size, height: size }}
        className="flex shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-blue)]"
      >
        <svg width={size * 0.62} height={size * 0.62} viewBox="0 0 32 32" fill="none" aria-label="OpenList">
          <path
            d="M5.5 11C5.5 9.62 6.62 8.5 8 8.5H13.1L15.4 10.8H24C25.38 10.8 26.5 11.92 26.5 13.3V21.5C26.5 22.88 25.38 24 24 24H8C6.62 24 5.5 22.88 5.5 21.5V11Z"
            fill="#FFFFFF"
            fillOpacity="0.22"
            stroke="#FFFFFF"
            strokeWidth="1.9"
            strokeLinejoin="round"
          />
          <path d="M10.5 16.5H21.5" stroke="#FFFFFF" strokeWidth="1.9" strokeLinecap="round" />
          <path d="M10.5 20H17.5" stroke="#FFFFFF" strokeWidth="1.9" strokeLinecap="round" opacity="0.82" />
        </svg>
      </div>
    );
  }

  // OpenSpeedTest — precision cobalt LAN speedometer mark
  if (key.includes("speedtest") || key.includes("openspeed")) {
    return (
      <div
        style={{ width: size, height: size }}
        className="flex shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-blue-soft)]"
      >
        <svg width={size * 0.62} height={size * 0.62} viewBox="0 0 32 32" fill="none" aria-label="OpenSpeedTest">
          <path
            d="M7 22.5A10.5 10.5 0 1 1 25 22.5"
            stroke="#006FFF"
            strokeOpacity="0.28"
            strokeWidth="2.8"
            strokeLinecap="round"
          />
          <path
            d="M7 22.5A10.5 10.5 0 0 1 21.5 7.4"
            stroke="#006FFF"
            strokeWidth="2.8"
            strokeLinecap="round"
          />
          <path d="M16 19L22.2 12.2" stroke="#006FFF" strokeWidth="2.4" strokeLinecap="round" />
          <circle cx="16" cy="19" r="2.2" fill="#006FFF" />
        </svg>
      </div>
    );
  }

  // Home Assistant — iconic cyan-blue house with circuit-node branches
  if (key.includes("home-assistant") || key.includes("homeassistant") || key.includes("hass")) {
    return (
      <div
        style={{ width: size, height: size }}
        className="flex shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[#0EA5E9]"
      >
        <svg width={size * 0.64} height={size * 0.64} viewBox="0 0 32 32" fill="none" aria-label="Home Assistant">
          {/* House outer roof & walls */}
          <path
            d="M16 5.5L5.5 15.2H8.5V25.5C8.5 26.05 8.95 26.5 9.5 26.5H22.5C23.05 26.5 23.5 26.05 23.5 25.5V15.2H26.5L16 5.5Z"
            fill="#FFFFFF"
            fillOpacity="0.18"
            stroke="#FFFFFF"
            strokeWidth="1.9"
            strokeLinejoin="round"
          />
          {/* Central stem & 2 side circuit branches */}
          <path d="M16 26V13.8" stroke="#FFFFFF" strokeWidth="1.9" strokeLinecap="round" />
          <path d="M16 21.5L12.2 17.8" stroke="#FFFFFF" strokeWidth="1.8" strokeLinecap="round" />
          <path d="M16 19.6L19.8 16.2" stroke="#FFFFFF" strokeWidth="1.8" strokeLinecap="round" />
          <circle cx="16" cy="12.6" r="1.7" fill="#FFFFFF" />
          <circle cx="11.6" cy="17.2" r="1.5" fill="#FFFFFF" />
          <circle cx="20.4" cy="15.6" r="1.5" fill="#FFFFFF" />
        </svg>
      </div>
    );
  }

  // Immich — iconic 4-petal multi-color gradient flower
  if (key.includes("immich") && !key.includes("postgres") && !key.includes("redis")) {
    return (
      <div
        style={{ width: size, height: size }}
        className="flex shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)]"
      >
        <svg width={size * 0.66} height={size * 0.66} viewBox="0 0 32 32" fill="none" aria-label="Immich">
          {/* Top-left coral/red petal */}
          <path d="M16 4C11.8 4 9.5 7.4 11.4 11.1L16 16V4Z" fill="#FA2921" />
          {/* Top-right amber/yellow petal */}
          <path d="M16 4C20.2 4 22.5 7.4 20.6 11.1L16 16V4Z" fill="#FFB400" />
          {/* Right green petal */}
          <path d="M28 16C28 11.8 24.6 9.5 20.9 11.4L16 16H28Z" fill="#18C249" />
          {/* Bottom-right blue petal */}
          <path d="M28 16C28 20.2 24.6 22.5 20.9 20.6L16 16H28Z" fill="#4250AF" />
          {/* Bottom-left violet petal */}
          <path d="M16 28C20.2 28 22.5 24.6 20.6 20.9L16 16V28Z" fill="#7C3AED" />
          {/* Bottom-left pink petal */}
          <path d="M16 28C11.8 28 9.5 24.6 11.4 20.9L16 16V28Z" fill="#ED79B5" />
          {/* Left sky petal */}
          <path d="M4 16C4 20.2 7.4 22.5 11.1 20.6L16 16H4Z" fill="#0EA5E9" />
          {/* Left orange petal */}
          <path d="M4 16C4 11.8 7.4 9.5 11.1 11.4L16 16H4Z" fill="#FB923C" />
          <circle cx="16" cy="16" r="3.4" fill="var(--u5-surface)" />
        </svg>
      </div>
    );
  }

  // PostgreSQL / pgvecto-rs — iconic Slonik blue elephant silhouette
  if (key.includes("postgres") || key.includes("pgvecto") || key.includes("pg16")) {
    return (
      <div
        style={{ width: size, height: size }}
        className="flex shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-blue-soft)]"
      >
        <svg width={size * 0.64} height={size * 0.64} viewBox="0 0 32 32" fill="none" aria-label="PostgreSQL">
          <path
            d="M23.5 8.2C21.8 6.4 19 6 16.5 6.8C14.8 6.2 12.2 6.2 10.2 7.6C7.5 9.4 6.5 13 7.4 16.4C8.1 19 10.1 20.7 12.1 21.1C12.3 23.6 13.4 26.2 15.8 26.5C17.8 26.7 18.8 25.2 18.8 23.8C18.8 22.8 18.2 22.2 17.5 22.2C16.7 22.2 16.3 22.8 16.3 23.5C16.3 24 15.9 24.3 15.5 24.1C14.7 23.7 14.3 22.1 14.3 20.3C15.8 20.6 17.4 20.4 18.8 19.6C19.5 21.2 21.2 22.4 23 22.1C24.8 21.8 26 20.2 26 18.2V12.5C26 10.8 24.9 9.4 23.5 8.2Z"
            fill="#336791"
          />
          <path
            d="M11 10.6C9.5 11.7 9 14.1 9.8 16.1C10.5 17.7 12 18.6 13.5 18.5"
            stroke="#FFFFFF"
            strokeWidth="1.6"
            strokeLinecap="round"
          />
          <path
            d="M21.4 10.8C22.8 11.8 23.6 13.8 23.3 15.8C23.1 17.4 22.1 18.7 20.9 19.2"
            stroke="#FFFFFF"
            strokeWidth="1.6"
            strokeLinecap="round"
          />
          <circle cx="13.8" cy="13.2" r="1.2" fill="#FFFFFF" />
          <circle cx="19.6" cy="13.2" r="1.2" fill="#FFFFFF" />
        </svg>
      </div>
    );
  }

  // Redis — iconic red isometric database stack
  if (key.includes("redis") || key.includes("valkey")) {
    return (
      <div
        style={{ width: size, height: size }}
        className="flex shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-bad-soft)]"
      >
        <svg width={size * 0.64} height={size * 0.64} viewBox="0 0 32 32" fill="none" aria-label="Redis">
          <path d="M16 25.5L5.5 21V17.4L16 21.9L26.5 17.4V21L16 25.5Z" fill="#A41E11" />
          <path d="M16 20.6L5.5 16.1V12.5L16 17L26.5 12.5V16.1L16 20.6Z" fill="#C62828" />
          <path d="M16 15.8L5.5 11.3L16 6.8L26.5 11.3L16 15.8Z" fill="#DC382D" />
          <ellipse cx="16" cy="10.2" rx="2.4" ry="1.1" fill="#FFFFFF" />
          <path d="M11 11.5L12.6 10.6L13.4 11.9L11 11.5Z" fill="#FFFFFF" />
          <rect x="19.4" y="10.4" width="2.4" height="1.5" rx="0.3" fill="#FFFFFF" />
        </svg>
      </div>
    );
  }

  // Caddy — iconic turquoise/green TLS padlock
  if (key.includes("caddy")) {
    return (
      <div
        style={{ width: size, height: size }}
        className="flex shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-ok-soft)]"
      >
        <svg width={size * 0.62} height={size * 0.62} viewBox="0 0 32 32" fill="none" aria-label="Caddy">
          <path
            d="M11 14.5V11C11 8.24 13.24 6 16 6C18.76 6 21 8.24 21 11V14.5"
            stroke="#0284C7"
            strokeWidth="2.8"
            strokeLinecap="round"
          />
          <rect x="7.5" y="14" width="17" height="12.5" rx="3.5" fill="#10B981" />
          <circle cx="16" cy="19.5" r="2" fill="#FFFFFF" />
          <path d="M16 20.5V23.2" stroke="#FFFFFF" strokeWidth="1.8" strokeLinecap="round" />
        </svg>
      </div>
    );
  }

  // HomeLab Agent / Go BFF — sleek UniFi Blue telemetry cube
  if (key.includes("homelab") || key.includes("hl-home") || key.includes("agent")) {
    return (
      <div
        style={{ width: size, height: size }}
        className="flex shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-blue)]"
      >
        <svg width={size * 0.58} height={size * 0.58} viewBox="0 0 32 32" fill="none" aria-label="HomeLab Agent">
          <path d="M16 5L26 10.8V21.2L16 27L6 21.2V10.8L16 5Z" stroke="#FFFFFF" strokeWidth="2.2" strokeLinejoin="round" />
          <path d="M16 16L26 10.8M16 16L6 10.8M16 16V27" stroke="#FFFFFF" strokeWidth="1.9" strokeLinecap="round" opacity="0.88" />
          <circle cx="16" cy="16" r="2.6" fill="#FFFFFF" />
        </svg>
      </div>
    );
  }

  // Tailscale — iconic 3x3 dot grid
  if (key.includes("tailscale")) {
    return (
      <div
        style={{ width: size, height: size }}
        className="flex shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[#1E293B] shadow-[inset_0_0_0_1px_rgba(255,255,255,0.08)]"
      >
        <svg width={size * 0.56} height={size * 0.56} viewBox="0 0 24 24" fill="none" aria-label="Tailscale">
          {[4, 12, 20].map((y, r) =>
            [4, 12, 20].map((x, c) => {
              const lit = r === 1 || (r === 2 && c === 1);
              return <circle key={`${r}-${c}`} cx={x} cy={y} r="2.5" fill="#FFFFFF" opacity={lit ? 1 : 0.28} />;
            })
          )}
        </svg>
      </div>
    );
  }

  // Authelia — flat cobalt identity shield + keyhole
  if (key.includes("authelia")) {
    return (
      <LogoBox size={size} bg="bg-[#1D4ED8]">
        <svg width={size * 0.6} height={size * 0.6} viewBox="0 0 32 32" fill="none" aria-label="Authelia">
          <path d="M16 4.5L26 9V16.8C26 22.3 21.7 26.2 16 28C10.3 26.2 6 22.3 6 16.8V9L16 4.5Z" fill="#FFFFFF" fillOpacity="0.18" stroke="#FFFFFF" strokeWidth="2" strokeLinejoin="round" />
          <circle cx="16" cy="14.2" r="2.6" fill="#FFFFFF" />
          <path d="M12.2 21.5C12.8 19.3 14.3 18.2 16 18.2C17.7 18.2 19.2 19.3 19.8 21.5" stroke="#FFFFFF" strokeWidth="2" strokeLinecap="round" />
        </svg>
      </LogoBox>
    );
  }

  // qBittorrent — clean dual-letter torrent badge
  if (key.includes("qbittorrent") || key.includes("qbit")) {
    return (
      <LogoBox size={size} bg="bg-[#2563EB]">
        <svg width={size * 0.62} height={size * 0.62} viewBox="0 0 32 32" fill="none" aria-label="qBittorrent">
          <circle cx="11.5" cy="16" r="4.5" stroke="#FFFFFF" strokeWidth="2.3" />
          <path d="M16 11.5V24.5" stroke="#FFFFFF" strokeWidth="2.3" strokeLinecap="round" />
          <circle cx="21.5" cy="16" r="4.5" stroke="#93C5FD" strokeWidth="2.3" />
          <path d="M17 7.5V20.5" stroke="#93C5FD" strokeWidth="2.3" strokeLinecap="round" />
        </svg>
      </LogoBox>
    );
  }

  // Komga / Calibre — flat library book mark
  if (key.includes("komga") || key.includes("calibre")) {
    return (
      <LogoBox size={size} bg="bg-[#0F766E]">
        <svg width={size * 0.6} height={size * 0.6} viewBox="0 0 32 32" fill="none" aria-label="Library">
          <path d="M7 8.5C7 7.4 7.9 6.5 9 6.5H15.5V24.5H9C7.9 24.5 7 23.6 7 22.5V8.5Z" fill="#FFFFFF" fillOpacity="0.22" stroke="#FFFFFF" strokeWidth="1.9" strokeLinejoin="round" />
          <path d="M25 8.5C25 7.4 24.1 6.5 23 6.5H16.5V24.5H23C24.1 24.5 25 23.6 25 22.5V8.5Z" fill="#FFFFFF" fillOpacity="0.14" stroke="#FFFFFF" strokeWidth="1.9" strokeLinejoin="round" />
        </svg>
      </LogoBox>
    );
  }

  // Homepage / Beszel — clean dashboard tiles / telemetry pulse
  if (key.includes("homepage") || key.includes("beszel")) {
    return (
      <LogoBox size={size} bg="bg-[#334155]">
        <svg width={size * 0.58} height={size * 0.58} viewBox="0 0 32 32" fill="none" aria-label="Dashboard">
          <rect x="6" y="6" width="8.5" height="8.5" rx="2" fill="#38BDF8" />
          <rect x="17.5" y="6" width="8.5" height="8.5" rx="2" fill="#FFFFFF" fillOpacity="0.85" />
          <rect x="6" y="17.5" width="8.5" height="8.5" rx="2" fill="#FFFFFF" fillOpacity="0.6" />
          <rect x="17.5" y="17.5" width="8.5" height="8.5" rx="2" fill="#10B981" />
        </svg>
      </LogoBox>
    );
  }

  // Mihomo / MetaCubeXD / Clash / Nikki
  if (key.includes("mihomo") || key.includes("metacubexd") || key.includes("clash") || key.includes("nikki")) {
    return (
      <div
        style={{ width: size, height: size }}
        className="flex shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-blue-soft)]"
      >
        <svg width={size * 0.6} height={size * 0.6} viewBox="0 0 32 32" fill="none" aria-label="Mihomo">
          <path d="M16 5L26 10V17C26 22.5 21.6 26.2 16 28C10.4 26.2 6 22.5 6 17V10L16 5Z" fill="#4F46E5" />
          <path d="M11 16.5L14.5 20L21.5 13" stroke="#FFFFFF" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      </div>
    );
  }

  // Fallback — clean Docker whale badge for any other custom container
  return (
    <div
      style={{ width: size, height: size }}
      className="flex shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-blue-soft)]"
    >
      <svg width={size * 0.62} height={size * 0.62} viewBox="0 0 32 32" fill="none" aria-label="Docker">
        <rect x="8" y="12" width="3.5" height="3.2" rx="0.5" fill="#0EA5E9" />
        <rect x="12.4" y="12" width="3.5" height="3.2" rx="0.5" fill="#0EA5E9" />
        <rect x="16.8" y="12" width="3.5" height="3.2" rx="0.5" fill="#0EA5E9" />
        <rect x="12.4" y="8" width="3.5" height="3.2" rx="0.5" fill="#38BDF8" />
        <rect x="16.8" y="8" width="3.5" height="3.2" rx="0.5" fill="#38BDF8" />
        <path
          d="M5 17H24.5C25.8 15.8 27.6 15.8 28.5 16.6C27.9 18.2 26.5 19.2 24.8 19.4C23.5 23 20 25 14.8 25C9.4 25 5.4 22.1 5 17Z"
          fill="#0284C7"
        />
      </svg>
    </div>
  );
}
