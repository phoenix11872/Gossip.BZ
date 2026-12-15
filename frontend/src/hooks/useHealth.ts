"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { getHealth } from "@/lib/api-client";
import type { HealthReport } from "@/lib/types";
import { isAbortError } from "@/lib/validation";

interface UseHealthResult {
  report: HealthReport | null;
  loading: boolean;
  error: string | null;
  lastCheckedAt: string | null;
  refresh: () => Promise<void>;
}

export function useHealth(pollIntervalMs = 15000): UseHealthResult {
  const [report, setReport] = useState<HealthReport | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [lastCheckedAt, setLastCheckedAt] = useState<string | null>(null);
  const controllerRef = useRef<AbortController | null>(null);

  const refresh = useCallback(async () => {
    controllerRef.current?.abort();
    const controller = new AbortController();
    controllerRef.current = controller;

    try {
      const data = await getHealth(controller.signal);
      if (controller.signal.aborted) {
        return;
      }
      setReport(data);
      setError(null);
      setLastCheckedAt(new Date().toISOString());
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted) {
        return;
      }
      setError(err instanceof Error ? err.message : "Failed to check backend health");
    } finally {
      if (!controller.signal.aborted) {
        setLoading(false);
      }
    }
  }, []);

  useEffect(() => {
    const initialTimer = window.setTimeout(() => {
      void refresh();
    }, 0);

    let pollTimer: number | null = null;
    if (pollIntervalMs > 0) {
      pollTimer = window.setInterval(() => {
        void refresh();
      }, pollIntervalMs);
    }

    return () => {
      window.clearTimeout(initialTimer);
      if (pollTimer !== null) {
        window.clearInterval(pollTimer);
      }
      controllerRef.current?.abort();
      controllerRef.current = null;
    };
  }, [pollIntervalMs, refresh]);

  return { report, loading, error, lastCheckedAt, refresh };
}
