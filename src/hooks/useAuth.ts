import { useCallback, useEffect, useRef, useState } from "react";
import { subscribeUnauthorized } from "../lib/http.ts";
import {
  fetchAuthStatus,
  postAuthLogout,
  type AuthStatusResult,
} from "../engine/api/telemetryApi.ts";
import type { AuthSessionInfo, AuthStatus } from "../types/network.ts";

export type { AuthSessionInfo, AuthStatus };

export interface AuthStateTransition {
  authState: Exclude<AuthStatus, "checking">;
  authInfo: AuthSessionInfo | null;
}

/**
 * Pure state transition resolver for GET /api/v1/auth/status (200 / 401 / 403 / offline).
 * Preserves known Authelia metadata across mid-session 401 expiry so the UI renders
 * SsoReauthGate instead of falling back to a dead local password prompt.
 */
export function resolveAuthTransition(
  prevSession: AuthSessionInfo | null,
  result: AuthStatusResult,
): AuthStateTransition {
  if (result.state === "authenticated" && result.session) {
    return {
      authState: "authenticated",
      authInfo: result.session,
    };
  }
  if (result.state === "forbidden") {
    const nextSession: AuthSessionInfo | null = result.session
      ? { ...result.session, authenticated: false, forbidden: true }
      : prevSession
        ? { ...prevSession, authenticated: false, forbidden: true }
        : null;
    return {
      authState: "forbidden",
      authInfo: nextSession,
    };
  }
  if (result.state === "locked") {
    const nextSession: AuthSessionInfo | null = result.session
      ? {
          ...(prevSession && result.session.authMode === "local" && prevSession.authMode === "authelia"
            ? {
                authMode: prevSession.authMode,
                logoutUrl: prevSession.logoutUrl,
                loginUrl: prevSession.loginUrl,
              }
            : {}),
          ...result.session,
          authenticated: false,
        }
      : prevSession
        ? { ...prevSession, authenticated: false, forbidden: undefined }
        : null;
    return {
      authState: "locked",
      authInfo: nextSession,
    };
  }
  return {
    authState: "offline",
    authInfo: prevSession,
  };
}

/** Resolve mid-session 401 broadcast from any protected API call without clobbering SSO mode. */
export function resolveMidSessionUnauthorized(
  prevSession: AuthSessionInfo | null,
): AuthStateTransition {
  return {
    authState: "locked",
    authInfo: prevSession ? { ...prevSession, authenticated: false, forbidden: undefined } : null,
  };
}

export interface UseAuthResult {
  authState: AuthStatus;
  authInfo: AuthSessionInfo | null;
  unlock: () => void;
  retry: () => void;
  logout: () => Promise<void>;
}

export function useAuth(enabled = true): UseAuthResult {
  const [authState, setAuthState] = useState<AuthStatus>(enabled ? "checking" : "authenticated");
  const [authInfo, setAuthInfo] = useState<AuthSessionInfo | null>(null);
  const [retrySeq, setRetrySeq] = useState(0);
  const authInfoRef = useRef<AuthSessionInfo | null>(null);
  authInfoRef.current = authInfo;

  useEffect(() => {
    if (!enabled) return;
    const ctrl = new AbortController();
    let alive = true;
    const check = async () => {
      const result = await fetchAuthStatus(ctrl.signal);
      if (!alive || ctrl.signal.aborted) return;
      const next = resolveAuthTransition(authInfoRef.current, result);
      authInfoRef.current = next.authInfo;
      setAuthInfo(next.authInfo);
      setAuthState(next.authState);
    };
    void check();
    const unsub = subscribeUnauthorized(() => {
      if (!alive) return;
      const next = resolveMidSessionUnauthorized(authInfoRef.current);
      authInfoRef.current = next.authInfo;
      setAuthInfo(next.authInfo);
      setAuthState(next.authState);
    });
    return () => {
      alive = false;
      ctrl.abort();
      unsub();
    };
  }, [enabled, retrySeq]);

  const unlock = useCallback(() => {
    setAuthState("authenticated");
    setAuthInfo((prev) => (prev ? { ...prev, authenticated: true, forbidden: undefined } : prev));
  }, []);

  const retry = useCallback(() => {
    setAuthState("checking");
    setRetrySeq((n) => n + 1);
  }, []);

  const logout = useCallback(async () => {
    const res = await postAuthLogout();
    const redirectUrl = res.redirectUrl || authInfoRef.current?.logoutUrl;
    if (redirectUrl && typeof window !== "undefined") {
      window.location.assign(redirectUrl);
      return;
    }
    const next = resolveMidSessionUnauthorized(authInfoRef.current);
    authInfoRef.current = next.authInfo;
    setAuthInfo(next.authInfo);
    setAuthState("locked");
  }, []);

  return { authState, authInfo, unlock, retry, logout };
}
