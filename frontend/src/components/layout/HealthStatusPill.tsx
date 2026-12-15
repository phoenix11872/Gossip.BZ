"use client";

import Link from "next/link";
import { Activity, RefreshCw } from "lucide-react";
import { useHealth } from "@/hooks/useHealth";
import { Badge, type BadgeTone } from "@/components/ui/Badge";

function statusToTone(status?: string, hasError?: boolean): BadgeTone {
  if (hasError || status === "unhealthy") {
    return "unhealthy";
  }
  if (status === "degraded") {
    return "degraded";
  }
  if (status === "ok") {
    return "ok";
  }
  return "neutral";
}

function statusLabel(status?: string, loading?: boolean, hasError?: boolean): string {
  if (loading && !status && !hasError) {
    return "Checking";
  }
  if (hasError) {
    return "Offline";
  }
  if (status === "ok") {
    return "Healthy";
  }
  if (status === "degraded") {
    return "Degraded";
  }
  if (status === "unhealthy") {
    return "Unhealthy";
  }
  return "Unknown";
}

export function HealthStatusPill() {
  const { report, loading, error, refresh } = useHealth(15000);
  const tone = statusToTone(report?.status, Boolean(error));
  const label = statusLabel(report?.status, loading, Boolean(error));

  return (
    <div className="flex items-center gap-1.5">
      <Link href="/observability" className="transition-opacity hover:opacity-85">
        <Badge tone={tone}>
          <Activity className="h-3 w-3" />
          <span>{label}</span>
        </Badge>
      </Link>
      <button
        type="button"
        onClick={() => {
          void refresh();
        }}
        title="Refresh backend health"
        aria-label="Refresh backend health"
        className="rounded-md p-1 text-zinc-400 transition-colors hover:bg-zinc-800 hover:text-zinc-200"
      >
        <RefreshCw className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`} />
      </button>
    </div>
  );
}
