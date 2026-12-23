import { tr } from "../../i18n/index.ts";
import React, { useEffect, useRef, useState } from "react";
import { HomeLabBrandH } from "./UniFiPrimitives";
import { expectObject, httpRaw } from "../../lib/http";
import type { AuthSessionInfo } from "../../types/network";

interface SsoReauthGateProps {
  authInfo?: AuthSessionInfo | null;
  onRetry?: () => void;
}

/**
 * Authelia SSO mid-session re-authentication gate (401 expiry).
 * Never shows a local password field when authMode === "authelia".
 */
export function SsoReauthGate({ authInfo, onRetry }: SsoReauthGateProps) {
  const [redirecting, setRedirecting] = useState(false);

  const handleReauth = () => {
    setRedirecting(true);
    if (authInfo?.loginUrl) {
      window.location.assign(authInfo.loginUrl);
      return;
    }
    window.location.reload();
  };

  return (
    <div className="fixed inset-0 flex flex-col items-center justify-center bg-[var(--u5-canvas)] px-6 text-center text-[var(--u5-ink)] select-none">
      <div className="-mt-10 flex w-full max-w-[300px] flex-col items-center">
        <div className="mb-7 opacity-95">
          <HomeLabBrandH size={48} />
        </div>
        <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
          {tr("会话已过期")}
        </h1>
        <div className="mt-6 flex w-full flex-col gap-2.5">
          <button
            type="button"
            disabled={redirecting}
            onClick={handleReauth}
            className="u5-btn u5-btn-primary !min-h-[44px] w-full justify-center"
          >
            {redirecting ? tr("正在跳转认证…") : tr("重新登录 Authelia")}
          </button>
          {onRetry && (
            <button
              type="button"
              disabled={redirecting}
              onClick={onRetry}
              className="u5-btn u5-btn-secondary !min-h-[44px] w-full justify-center"
            >
              {tr("重试连接")}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}

interface SsoForbiddenGateProps {
  authInfo?: AuthSessionInfo | null;
  onLogout?: () => Promise<void> | void;
}

/**
 * Authelia SSO group permission denied gate (HTTP 403 JSON).
 * Displays authenticated identity + denial reason and logs out cleanly via server logoutUrl.
 */
export function SsoForbiddenGate({ authInfo, onLogout }: SsoForbiddenGateProps) {
  const [loggingOut, setLoggingOut] = useState(false);
  const identity =
    authInfo?.displayName && authInfo.user && authInfo.displayName !== authInfo.user
      ? `${authInfo.displayName} (${authInfo.user})`
      : authInfo?.displayName || authInfo?.user || "";
  const reason = authInfo?.error || tr("当前账号所在用户组无权访问此控制台");

  const handleLogout = async () => {
    if (loggingOut) return;
    setLoggingOut(true);
    try {
      if (onLogout) {
        await onLogout();
      } else if (authInfo?.logoutUrl) {
        window.location.assign(authInfo.logoutUrl);
      }
    } catch (err) {
      console.warn("[SsoForbiddenGate] logout failed:", err);
      if (authInfo?.logoutUrl) {
        window.location.assign(authInfo.logoutUrl);
      } else {
        setLoggingOut(false);
      }
    }
  };

  return (
    <div className="fixed inset-0 flex flex-col items-center justify-center bg-[var(--u5-canvas)] px-6 text-center text-[var(--u5-ink)] select-none">
      <div className="-mt-10 flex w-full max-w-[320px] flex-col items-center">
        <div className="mb-7 opacity-95">
          <HomeLabBrandH size={48} />
        </div>
        <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
          {tr("无权访问控制台")}
        </h1>
        {identity && (
          <div className="mt-2.5 text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink-2)]">
            {identity}
          </div>
        )}
        <div className="mt-1.5 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]" role="alert">
          {reason}
        </div>
        <div className="mt-6 flex w-full flex-col gap-2.5">
          <button
            type="button"
            disabled={loggingOut}
            onClick={() => void handleLogout()}
            className="u5-btn u5-btn-secondary !min-h-[44px] w-full justify-center"
          >
            {loggingOut ? tr("正在退出…") : tr("退出并切换账号")}
          </button>
        </div>
      </div>
    </div>
  );
}

interface AuthGateProps {
  onUnlocked: () => void;
  authInfo?: AuthSessionInfo | null;
  onRetry?: () => void;
  onLogout?: () => Promise<void> | void;
}

/**
 * Access gate:
 * - In Authelia SSO mode, dispatches cleanly to SsoForbiddenGate (403) or SsoReauthGate (401).
 * - In local / hybrid mode, renders the minimalist single-pill password input.
 */
export function AuthGate({ onUnlocked, authInfo, onRetry, onLogout }: AuthGateProps) {
  const [password, setPassword] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const [shakeSeq, setShakeSeq] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  const isAuthelia = authInfo?.authMode === "authelia";

  useEffect(() => {
    if (isAuthelia) return;
    const id = window.setTimeout(() => {
      inputRef.current?.focus();
    }, 60);
    return () => window.clearTimeout(id);
  }, [isAuthelia]);

  if (isAuthelia) {
    if (authInfo.forbidden) {
      return <SsoForbiddenGate authInfo={authInfo} onLogout={onLogout} />;
    }
    return <SsoReauthGate authInfo={authInfo} onRetry={onRetry} />;
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (submitting || !password) return;
    setSubmitting(true);
    setError("");
    try {
      const res = await httpRaw("/api/v1/auth/login", {
        method: "POST",
        credentials: "same-origin",
        body: { password },
        ignoreUnauthorized: true,
      });
      let data: { ok?: boolean; authenticated?: boolean; error?: string } = {};
      try {
        data = expectObject<{ ok?: boolean; authenticated?: boolean; error?: string }>(await res.json(), tr("登录响应"));
      } catch (err) {
        console.warn("[AuthGate]", err);
      }
      if (res.ok && data.ok && data.authenticated) {
        onUnlocked();
        return;
      }
      setError(data.error || tr("密码错误"));
      setShakeSeq((n) => n + 1);
      setPassword("");
      window.requestAnimationFrame(() => inputRef.current?.focus());
    } catch (err) {
      console.warn("[AuthGate]", err);
      setError(tr("无法连接路由器"));
      setShakeSeq((n) => n + 1);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="fixed inset-0 flex flex-col items-center justify-center bg-[var(--u5-canvas)] px-6 text-[var(--u5-ink)] select-none">
      <style>{`
        @keyframes hlAuthShake {
          0%, 100% { transform: translateX(0); }
          20% { transform: translateX(-6px); }
          40% { transform: translateX(6px); }
          60% { transform: translateX(-4px); }
          80% { transform: translateX(4px); }
        }
      `}</style>
      <div className="-mt-10 flex w-full max-w-[272px] flex-col items-center">
        <div className="mb-8 opacity-95">
          <HomeLabBrandH size={48} />
        </div>
        <form
          onSubmit={handleSubmit}
          key={shakeSeq}
          style={shakeSeq > 0 ? { animation: "hlAuthShake 320ms cubic-bezier(0.36, 0.07, 0.19, 0.97)" } : undefined}
          className="relative w-full"
        >
          <input
            ref={inputRef}
            type="password"
            value={password}
            disabled={submitting}
            onChange={(e) => {
              setPassword(e.target.value);
              if (error) setError("");
            }}
            placeholder={tr("输入访问密码")}
            aria-label={tr("访问密码")}
            autoComplete="current-password"
            enterKeyHint="go"
            className={`h-12 w-full rounded-full border bg-[var(--u5-surface)] px-5 text-center text-[length:var(--u5-fs-lg)] tracking-[0.14em] text-[var(--u5-ink)] shadow-[0_2px_10px_rgba(15,23,42,0.04)] !outline-none focus:!outline-none focus-visible:!outline-none transition-all placeholder:text-[length:var(--u5-fs-md)] placeholder:tracking-normal placeholder:text-[var(--u5-ink-3)] ${
              error
                ? "border-[var(--u5-bad)]/80 focus:border-[var(--u5-bad)] focus:ring-4 focus:ring-[var(--u5-bad)]/12"
                : "border-[var(--u5-border)] focus:border-[var(--u5-blue)] focus:ring-4 focus:ring-[var(--u5-blue)]/12"
            } ${submitting ? "opacity-70" : ""}`}
          />
          {submitting && (
            <span
              aria-hidden="true"
              className="pointer-events-none absolute right-4 top-1/2 h-4 w-4 -translate-y-1/2 animate-spin rounded-full border-2 border-[var(--u5-ink-3)]/30 border-t-[var(--u5-blue)]"
            />
          )}
        </form>
        <div className="mt-3 h-5 text-center text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-bad)]" role="alert">
          {error}
        </div>
      </div>
    </div>
  );
}
