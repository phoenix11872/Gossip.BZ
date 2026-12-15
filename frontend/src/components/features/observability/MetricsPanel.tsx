"use client";

import { Coins, Gauge, Layers, Zap } from "lucide-react";
import { Badge } from "@/components/ui/Badge";
import { Card, CardContent, CardHeader } from "@/components/ui/Card";
import {
  formatLatency,
  formatNumber,
  formatPercent,
  formatUsd,
} from "@/lib/format";
import type { MetricsSnapshot } from "@/lib/types";

interface MetricsPanelProps {
  metrics: MetricsSnapshot | null;
  loading: boolean;
}

export function MetricsPanel({ metrics, loading }: MetricsPanelProps) {
  if (!metrics) {
    return (
      <Card>
        <CardHeader
          title="Semantic Cache Metrics"
          description="GET /metrics — Redis-backed cache efficiency, latency speedup, and token savings"
        />
        <CardContent>
          <div className="py-8 text-center text-xs text-zinc-500">
            {loading ? "Loading cache metrics..." : "Metrics unavailable"}
          </div>
        </CardContent>
      </Card>
    );
  }

  const hitPercent = metrics.totalRequests > 0 ? (metrics.hits / metrics.totalRequests) * 100 : 0;
  const maxLatency = Math.max(metrics.avgCachedLatencyMs, metrics.avgUncachedLatencyMs, 1);
  const cachedWidth = (metrics.avgCachedLatencyMs / maxLatency) * 100;
  const uncachedWidth = (metrics.avgUncachedLatencyMs / maxLatency) * 100;

  return (
    <Card>
      <CardHeader
        title="Semantic Cache Metrics"
        description="Persistent Redis metrics tracking hit rate, latency speedup, and LLM cost savings"
        action={
          <Badge tone="cached">
            Threshold d &le; {metrics.similarityThreshold.toFixed(2)}
          </Badge>
        }
      />
      <CardContent className="space-y-6">
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <div className="rounded-xl border border-zinc-800/80 bg-zinc-950/70 p-4">
            <div className="flex items-center justify-between text-xs text-zinc-400">
              <span>Cache Hit Rate</span>
              <Zap className="h-4 w-4 text-cyan-400" />
            </div>
            <div className="mt-2 font-mono text-2xl font-semibold text-zinc-100">
              {formatPercent(metrics.hitRate)}
            </div>
            <div className="mt-1 text-[11px] text-zinc-500">
              {formatNumber(metrics.hits)} hits / {formatNumber(metrics.totalRequests)} requests
            </div>
          </div>

          <div className="rounded-xl border border-zinc-800/80 bg-zinc-950/70 p-4">
            <div className="flex items-center justify-between text-xs text-zinc-400">
              <span>Latency Speedup</span>
              <Gauge className="h-4 w-4 text-indigo-400" />
            </div>
            <div className="mt-2 font-mono text-2xl font-semibold text-zinc-100">
              {metrics.latencySpeedupFactor.toFixed(1)}x
            </div>
            <div className="mt-1 text-[11px] text-zinc-500">
              {formatLatency(metrics.avgCachedLatencyMs)} vs{" "}
              {formatLatency(metrics.avgUncachedLatencyMs)}
            </div>
          </div>

          <div className="rounded-xl border border-zinc-800/80 bg-zinc-950/70 p-4">
            <div className="flex items-center justify-between text-xs text-zinc-400">
              <span>Estimated Savings</span>
              <Coins className="h-4 w-4 text-emerald-400" />
            </div>
            <div className="mt-2 font-mono text-2xl font-semibold text-emerald-300">
              {formatUsd(metrics.estimatedCostSavingsUsd)}
            </div>
            <div className="mt-1 text-[11px] text-zinc-500">
              Total LLM spend: {formatUsd(metrics.totalLlmCostUsd)}
            </div>
          </div>

          <div className="rounded-xl border border-zinc-800/80 bg-zinc-950/70 p-4">
            <div className="flex items-center justify-between text-xs text-zinc-400">
              <span>Tokens Saved</span>
              <Layers className="h-4 w-4 text-sky-400" />
            </div>
            <div className="mt-2 font-mono text-2xl font-semibold text-zinc-100">
              {formatNumber(metrics.savedPromptTokens + metrics.savedCompletionTokens)}
            </div>
            <div className="mt-1 text-[11px] text-zinc-500">
              {formatNumber(metrics.savedPromptTokens)} in /{" "}
              {formatNumber(metrics.savedCompletionTokens)} out
            </div>
          </div>
        </div>

        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <div className="space-y-2.5 rounded-xl border border-zinc-800/80 bg-zinc-950/60 p-4">
            <div className="flex items-center justify-between text-xs">
              <span className="font-medium text-zinc-300">Cache Hits vs Misses</span>
              <span className="font-mono text-zinc-400">
                {formatNumber(metrics.hits)} / {formatNumber(metrics.misses)}
              </span>
            </div>
            <div className="flex h-3 w-full overflow-hidden rounded-full bg-zinc-800">
              <div
                style={{ width: `${hitPercent}%` }}
                className="bg-cyan-400 transition-all"
              />
              <div
                style={{ width: `${100 - hitPercent}%` }}
                className="bg-indigo-500/70 transition-all"
              />
            </div>
            <div className="flex items-center justify-between text-[11px] text-zinc-500">
              <span className="flex items-center gap-1.5">
                <span className="h-2 w-2 rounded-full bg-cyan-400" />
                Hits ({formatNumber(metrics.hits)})
              </span>
              <span className="flex items-center gap-1.5">
                <span className="h-2 w-2 rounded-full bg-indigo-500/70" />
                Misses ({formatNumber(metrics.misses)})
              </span>
            </div>
          </div>

          <div className="space-y-3 rounded-xl border border-zinc-800/80 bg-zinc-950/60 p-4">
            <div className="text-xs font-medium text-zinc-300">
              Average Latency Comparison
            </div>
            <div className="space-y-2">
              <div className="space-y-1">
                <div className="flex justify-between text-[11px]">
                  <span className="text-cyan-300">Cached Hit</span>
                  <span className="font-mono text-zinc-300">
                    {formatLatency(metrics.avgCachedLatencyMs)}
                  </span>
                </div>
                <div className="h-2 w-full overflow-hidden rounded-full bg-zinc-800">
                  <div
                    style={{ width: `${Math.max(cachedWidth, metrics.avgCachedLatencyMs > 0 ? 4 : 0)}%` }}
                    className="h-full rounded-full bg-cyan-400"
                  />
                </div>
              </div>

              <div className="space-y-1">
                <div className="flex justify-between text-[11px]">
                  <span className="text-indigo-300">Uncached RAG</span>
                  <span className="font-mono text-zinc-300">
                    {formatLatency(metrics.avgUncachedLatencyMs)}
                  </span>
                </div>
                <div className="h-2 w-full overflow-hidden rounded-full bg-zinc-800">
                  <div
                    style={{ width: `${Math.max(uncachedWidth, metrics.avgUncachedLatencyMs > 0 ? 4 : 0)}%` }}
                    className="h-full rounded-full bg-indigo-400"
                  />
                </div>
              </div>
            </div>
          </div>
        </div>
      </CardContent>
    </Card>
  );
}
