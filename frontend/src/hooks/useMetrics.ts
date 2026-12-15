"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { getMetrics } from "@/lib/api-client";
import type { MetricsSnapshot } from "@/lib/types";
import { isAbortError } from "@/lib/validation";

interface UseMetricsResult {
  metrics: MetricsSnapshot | null;
  loading: boolean;
  error: string | null;
  lastUpdatedAt: string | null;
  refresh: () => Promise<void>;
}

export function useMetrics(pollIntervalMs = 0): UseMetricsResult {
  const [metrics, setMetrics] = useState<MetricsSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [lastUpdatedAt, setLastUpdatedAt] = useState<string | null>(null);
  const controllerRef = useRef<AbortController | null>(null);

  const refresh = useCallback(async () => {
    controllerRef.current?.abort();
    const controller = new AbortController();
    controllerRef.current = controller;

    try {
      const data = await getMetrics(controller.signal);
      if (controller.signal.aborted) {
        return;
      }
      setMetrics(data);
      setError(null);
      setLastUpdatedAt(new Date().toISOString());
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted) {
        return;
      }
      setError(err instanceof Error ? err.message : "Failed to load cache metrics");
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

  return { metrics, loading, error, lastUpdatedAt, refresh };
}
