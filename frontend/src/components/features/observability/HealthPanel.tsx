"use client";

import { ShieldAlert, ShieldCheck, ShieldOff } from "lucide-react";
import { Badge, type BadgeTone } from "@/components/ui/Badge";
import { Card, CardContent, CardHeader } from "@/components/ui/Card";
import { formatTimestamp } from "@/lib/format";
import type { BreakerState, ComponentHealth, ComponentStatus, HealthReport } from "@/lib/types";

interface HealthPanelProps {
  report: HealthReport | null;
  loading: boolean;
}

const COMPONENT_LABELS: Record<string, string> = {
  vectorStore: "Redis Vector Store",
  llm: "Gemini LLM & Embeddings",
  semanticCache: "Semantic Cache",
  sessions: "Session Store",
  metrics: "Metrics Store",
  longTermMemory: "Long-Term Memory Server",
};

function statusTone(status: ComponentStatus): BadgeTone {
  switch (status) {
    case "ok":
      return "ok";
    case "degraded":
      return "degraded";
    case "unhealthy":
      return "unhealthy";
    default:
      return "neutral";
  }
}

function breakerTone(state: BreakerState): BadgeTone {
  switch (state) {
    case "closed":
      return "ok";
    case "half_open":
      return "degraded";
    case "open":
      return "unhealthy";
  }
}

function ComponentRow({
  name,
  health,
}: {
  name: string;
  health: ComponentHealth;
}) {
  return (
    <div className="rounded-xl border border-zinc-800/80 bg-zinc-950/70 p-4">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <div className="flex items-center gap-2">
            <span className="text-sm font-medium text-zinc-100">
              {COMPONENT_LABELS[name] ?? name}
            </span>
            <Badge tone={health.essential ? "accent" : "neutral"}>
              {health.essential ? "Essential" : "Non-critical"}
            </Badge>
          </div>
          <div className="mt-0.5 font-mono text-[11px] text-zinc-500">{name}</div>
        </div>
        <Badge tone={statusTone(health.status)}>{health.status}</Badge>
      </div>

      {health.message ? (
        <p className="mt-2.5 rounded-lg border border-amber-500/20 bg-amber-500/5 px-3 py-2 font-mono text-[11px] text-amber-200">
          {health.message}
        </p>
      ) : null}

      {health.breaker ? (
        <div className="mt-3 flex flex-wrap items-center justify-between gap-2 border-t border-zinc-800/70 pt-2.5 text-xs">
          <div className="flex items-center gap-2">
            <span className="text-zinc-400">Circuit Breaker:</span>
            <Badge tone={breakerTone(health.breaker.state)}>
              {health.breaker.state}
            </Badge>
          </div>
          <div className="flex flex-wrap items-center gap-3 font-mono text-[11px] text-zinc-400">
            <span>failures: {health.breaker.consecutiveFailures}</span>
            {health.breaker.lastFailure ? (
              <span>last: {formatTimestamp(health.breaker.lastFailure)}</span>
            ) : null}
          </div>
          {health.breaker.lastError ? (
            <div className="w-full truncate font-mono text-[11px] text-rose-300">
              {health.breaker.lastError}
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}

export function HealthPanel({ report, loading }: HealthPanelProps) {
  if (!report) {
    return (
      <Card>
        <CardHeader
          title="System Health & Circuit Breakers"
          description="GET /health — Essential vs. non-critical components and 3-state circuit breakers"
        />
        <CardContent>
          <div className="py-8 text-center text-xs text-zinc-500">
            {loading ? "Probing component health..." : "Health report unavailable"}
          </div>
        </CardContent>
      </Card>
    );
  }

  const entries = Object.entries(report.components);
  const essential = entries.filter(([, item]) => item.essential);
  const nonCritical = entries.filter(([, item]) => !item.essential);

  const OverallIcon =
    report.status === "ok"
      ? ShieldCheck
      : report.status === "degraded"
        ? ShieldAlert
        : ShieldOff;

  return (
    <Card>
      <CardHeader
        title="System Health & Circuit Breakers"
        description="Graceful degradation matrix: HTTP 200 (ok/degraded) while essentials are up, HTTP 503 only when an essential fails."
        action={
          <Badge tone={statusTone(report.status)}>
            <OverallIcon className="h-3.5 w-3.5" />
            Overall: {report.status}
          </Badge>
        }
      />
      <CardContent className="space-y-5">
        <div className="space-y-2.5">
          <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
            Essential Dependencies ({essential.length})
          </h3>
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            {essential.map(([name, health]) => (
              <ComponentRow key={name} name={name} health={health} />
            ))}
          </div>
        </div>

        <div className="space-y-2.5">
          <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
            Non-Critical Dependencies ({nonCritical.length})
          </h3>
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            {nonCritical.map(([name, health]) => (
              <ComponentRow key={name} name={name} health={health} />
            ))}
          </div>
        </div>
      </CardContent>
    </Card>
  );
}
