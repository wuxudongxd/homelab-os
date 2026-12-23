import React, { createContext, useContext } from "react";
import { postAuthLogout } from "../engine/api/telemetryApi.ts";
import type { UseAuthResult } from "../hooks/useAuth.ts";

const defaultAuthValue: UseAuthResult = {
  authState: "authenticated",
  authInfo: null,
  unlock: () => {},
  retry: () => {},
  logout: async () => {
    const res = await postAuthLogout();
    if (res.redirectUrl && typeof window !== "undefined") {
      window.location.assign(res.redirectUrl);
    }
  },
};

const AuthContext = createContext<UseAuthResult>(defaultAuthValue);

export function AuthProvider({
  value,
  children,
}: {
  value: UseAuthResult;
  children: React.ReactNode;
}) {
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuthSession(): UseAuthResult {
  return useContext(AuthContext);
}
