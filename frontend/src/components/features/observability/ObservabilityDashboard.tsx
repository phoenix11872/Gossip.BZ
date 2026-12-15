"use client";

import { useState } from "react";
import { RefreshCw } from "lucide-react";
import { useHealth } from "@/hooks/useHealth";
import { useMetrics } from "@/hooks/useMetrics";
import { Button } from "@/components/ui/Button";
import { ErrorBanner } from "@/components/ui/ErrorBanner";
import { formatTimestamp } from "@/lib/format";
import { HealthPanel } from "./HealthPanel";
import { MetricsPanel } from "./MetricsPanel";

export function ObservabilityDashboard() {
  const [autoPoll, setAutoPoll] = useState(true);
  const pollMs = autoPoll ? 10000 : 0;

  const health = useHealth(pollMs);
  const metrics = useMetrics(pollMs);

  const handleRefreshAll = () => {
    void health.refresh();
    void metrics.refresh();
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-zinc-100">
            Observability &amp; Resilience
          </h1>
          <p className="mt-1 text-xs text-zinc-400">
            Live telemetry from <span className="font-mono">/metrics</span> and{" "}
            <span className="font-mono">/health</span> showing semantic cache ROI and
            circuit-breaker resilience states.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {health.lastCheckedAt ? (
            <span className="text-[11px] text-zinc-500">
              Updated {formatTimestamp(health.lastCheckedAt)}
            </span>
          ) : null}
          <Button
            variant={autoPoll ? "secondary" : "ghost"}
            size="sm"
            onClick={() => setAutoPoll((prev) => !prev)}
          >
            Auto-poll: {autoPoll ? "10s" : "Off"}
          </Button>
          <Button
            variant="primary"
            size="sm"
            onClick={handleRefreshAll}
            loading={health.loading || metrics.loading}
          >
            <RefreshCw className="h-3.5 w-3.5" />
            Refresh
          </Button>
        </div>
      </div>

      {health.error ? <ErrorBanner message={health.error} /> : null}
      {metrics.error ? <ErrorBanner message={metrics.error} /> : null}

      <MetricsPanel metrics={metrics.metrics} loading={metrics.loading} />
      <HealthPanel report={health.report} loading={health.loading} />
    </div>
  );
}
