"use client";

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";
import {
  ApiError,
  getCurrentUser,
  loginUser,
  logoutUser,
  onUnauthorized,
  registerUser,
} from "@/lib/api-client";
import type { AuthUser } from "@/lib/types";
import { isAbortError } from "@/lib/validation";
import { useWorkspace } from "./WorkspaceContext";

interface AuthContextValue {
  user: AuthUser | null;
  loading: boolean;
  submitting: boolean;
  error: string | null;
  login: (username: string, password: string) => Promise<boolean>;
  register: (username: string, password: string) => Promise<boolean>;
  logout: () => Promise<void>;
  clearError: () => void;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const { setUserId } = useWorkspace();
  const [user, setUser] = useState<AuthUser | null>(null);
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const controller = new AbortController();

    async function loadSession() {
      try {
        const res = await getCurrentUser(controller.signal);
        if (controller.signal.aborted) {
          return;
        }
        setUser(res.user);
        setUserId(res.user.username);
      } catch (err) {
        if (isAbortError(err) || controller.signal.aborted) {
          return;
        }
        setUser(null);
        setUserId("");
        if (!(err instanceof ApiError && err.status === 401)) {
          setError(err instanceof Error ? err.message : "Failed to verify session");
        }
      } finally {
        if (!controller.signal.aborted) {
          setLoading(false);
        }
      }
    }

    void loadSession();

    const unsubscribe = onUnauthorized(() => {
      setUser(null);
      setUserId("");
    });

    return () => {
      controller.abort();
      unsubscribe();
    };
  }, [setUserId]);

  const login = useCallback(
    async (username: string, password: string) => {
      setSubmitting(true);
      setError(null);
      try {
        const res = await loginUser({ username, password });
        setUser(res.user);
        setUserId(res.user.username);
        return true;
      } catch (err) {
        setError(err instanceof Error ? err.message : "Failed to sign in");
        return false;
      } finally {
        setSubmitting(false);
      }
    },
    [setUserId]
  );

  const register = useCallback(
    async (username: string, password: string) => {
      setSubmitting(true);
      setError(null);
      try {
        const res = await registerUser({ username, password });
        setUser(res.user);
        setUserId(res.user.username);
        return true;
      } catch (err) {
        setError(err instanceof Error ? err.message : "Failed to create account");
        return false;
      } finally {
        setSubmitting(false);
      }
    },
    [setUserId]
  );

  const logout = useCallback(async () => {
    setSubmitting(true);
    setError(null);
    try {
      await logoutUser();
    } catch {
      // Clear local auth state even if network call fails
    } finally {
      setUser(null);
      setUserId("");
      setSubmitting(false);
    }
  }, [setUserId]);

  const clearError = useCallback(() => {
    setError(null);
  }, []);

  const value = useMemo<AuthContextValue>(
    () => ({
      user,
      loading,
      submitting,
      error,
      login,
      register,
      logout,
      clearError,
    }),
    [user, loading, submitting, error, login, register, logout, clearError]
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error("useAuth must be used within AuthProvider");
  }
  return ctx;
}
