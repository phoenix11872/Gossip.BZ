"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { deleteSession, getSession } from "@/lib/api-client";
import type { SessionMessage } from "@/lib/types";
import { isAbortError, validateIdentifier } from "@/lib/validation";

interface UseSessionResult {
  summary: string;
  messages: SessionMessage[];
  count: number;
  ttlSeconds: number;
  remainingTtlSeconds: number;
  expiresAt: string | null;
  loading: boolean;
  clearing: boolean;
  error: string | null;
  refresh: () => Promise<void>;
  clear: () => Promise<boolean>;
}

export function useSession(sessionId: string): UseSessionResult {
  const [summary, setSummary] = useState("");
  const [messages, setMessages] = useState<SessionMessage[]>([]);
  const [count, setCount] = useState(0);
  const [ttlSeconds, setTtlSeconds] = useState(0);
  const [remainingTtlSeconds, setRemainingTtlSeconds] = useState(0);
  const [expiresAt, setExpiresAt] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [clearing, setClearing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const fetchControllerRef = useRef<AbortController | null>(null);
  const deleteControllerRef = useRef<AbortController | null>(null);

  const refresh = useCallback(async () => {
    const validationError = validateIdentifier(sessionId, "Session ID");
    if (validationError) {
      setError(validationError);
      setSummary("");
      setMessages([]);
      setCount(0);
      setRemainingTtlSeconds(0);
      setExpiresAt(null);
      return;
    }

    fetchControllerRef.current?.abort();
    const controller = new AbortController();
    fetchControllerRef.current = controller;
    setLoading(true);

    try {
      const data = await getSession(sessionId.trim(), controller.signal);
      if (controller.signal.aborted) {
        return;
      }
      setSummary(data.summary ?? "");
      setMessages(Array.isArray(data.messages) ? data.messages : []);
      setCount(data.count ?? 0);
      setTtlSeconds(typeof data.ttlSeconds === "number" ? data.ttlSeconds : 0);
      setRemainingTtlSeconds(
        typeof data.remainingTtlSeconds === "number" ? data.remainingTtlSeconds : 0
      );
      setExpiresAt(data.expiresAt ?? null);
      setError(null);
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted) {
        return;
      }
      setError(err instanceof Error ? err.message : "Failed to load session history");
    } finally {
      if (!controller.signal.aborted) {
        setLoading(false);
      }
    }
  }, [sessionId]);

  const clear = useCallback(async (): Promise<boolean> => {
    const validationError = validateIdentifier(sessionId, "Session ID");
    if (validationError) {
      setError(validationError);
      return false;
    }

    deleteControllerRef.current?.abort();
    const controller = new AbortController();
    deleteControllerRef.current = controller;
    setClearing(true);

    try {
      await deleteSession(sessionId.trim(), controller.signal);
      if (controller.signal.aborted) {
        return false;
      }
      setSummary("");
      setMessages([]);
      setCount(0);
      setRemainingTtlSeconds(0);
      setExpiresAt(null);
      setError(null);
      return true;
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted) {
        return false;
      }
      setError(err instanceof Error ? err.message : "Failed to clear session");
      return false;
    } finally {
      if (!controller.signal.aborted) {
        setClearing(false);
      }
    }
  }, [sessionId]);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      void refresh();
    }, 0);

    return () => {
      window.clearTimeout(timer);
      fetchControllerRef.current?.abort();
      fetchControllerRef.current = null;
      deleteControllerRef.current?.abort();
      deleteControllerRef.current = null;
    };
  }, [refresh]);

  return {
    summary,
    messages,
    count,
    ttlSeconds,
    remainingTtlSeconds,
    expiresAt,
    loading,
    clearing,
    error,
    refresh,
    clear,
  };
}
