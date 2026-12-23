"use client";

import { useEffect, useState } from "react";
import { Clock, History, Plus, Trash2 } from "lucide-react";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { Card, CardContent, CardHeader } from "@/components/ui/Card";
import { formatDuration } from "@/lib/format";

interface SessionSummaryCardProps {
  sessionId: string;
  savedSessions: string[];
  messageCount: number;
  ttlSeconds: number;
  remainingTtlSeconds: number;
  expiresAt: string | null;
  loading: boolean;
  clearing: boolean;
  onSelectSession: (id: string) => void;
  onCreateSession: () => void;
  onClearSession: () => void;
}

function computeRemainingSeconds(
  expiresAt: string | null,
  fallbackSeconds: number,
  nowMs: number,
  ttlSeconds: number
): number {
  if (expiresAt && nowMs > 0) {
    const targetMs = Date.parse(expiresAt);
    if (!Number.isNaN(targetMs)) {
      const remaining = Math.max(0, Math.floor((targetMs - nowMs) / 1000));
      return ttlSeconds > 0 ? Math.min(ttlSeconds, remaining) : remaining;
    }
  }
  return Math.max(0, fallbackSeconds);
}

export function SessionSummaryCard({
  sessionId,
  savedSessions,
  messageCount,
  ttlSeconds,
  remainingTtlSeconds,
  expiresAt,
  loading,
  clearing,
  onSelectSession,
  onCreateSession,
  onClearSession,
}: SessionSummaryCardProps) {
  const [nowMs, setNowMs] = useState<number>(0);

  useEffect(() => {
    if (!expiresAt) {
      return undefined;
    }

    const initialTimer = window.setTimeout(() => {
      setNowMs(Date.now());
    }, 0);
    const intervalTimer = window.setInterval(() => {
      setNowMs(Date.now());
    }, 30000);

    return () => {
      window.clearTimeout(initialTimer);
      window.clearInterval(intervalTimer);
    };
  }, [expiresAt]);

  const liveRemaining = computeRemainingSeconds(
    expiresAt,
    remainingTtlSeconds,
    nowMs,
    ttlSeconds
  );

  const hasActiveExpiry = liveRemaining > 0;
  const configuredLabel = ttlSeconds > 0 ? formatDuration(ttlSeconds) : null;

  return (
    <Card>
      <CardHeader
        title="Sessions"
        description={
          configuredLabel
            ? `Sessions expire after ${configuredLabel} of inactivity`
            : "Conversation history"
        }
        action={
          <div className="flex items-center gap-1">
            <Button variant="secondary" size="sm" onClick={onCreateSession}>
              <Plus className="h-3.5 w-3.5" />
              New
            </Button>
            <Button
              variant="ghost"
              size="sm"
              onClick={onClearSession}
              loading={clearing}
              disabled={messageCount === 0 && !hasActiveExpiry}
              title="Clear current session"
              aria-label="Clear current session"
            >
              <Trash2 className="h-3.5 w-3.5 text-zinc-400" />
            </Button>
          </div>
        }
      />
      <CardContent className="space-y-3">
        <div className="rounded-lg border border-indigo-500/25 bg-indigo-500/10 px-3 py-2.5">
          <div className="flex items-center justify-between gap-2">
            <span className="inline-flex items-center gap-1.5 text-xs font-medium text-indigo-200">
              <Clock className="h-3.5 w-3.5 text-indigo-400" />
              Session TTL
            </span>
            <Badge tone="accent">
              {loading && !configuredLabel
                ? "Checking..."
                : hasActiveExpiry
                  ? `Expires in ${formatDuration(liveRemaining)}`
                  : configuredLabel
                    ? `${configuredLabel} TTL`
                    : "Unavailable"}
            </Badge>
          </div>
          <p className="mt-1 text-[11px] text-zinc-400">
            {hasActiveExpiry && configuredLabel
              ? `Resets to ${configuredLabel} whenever you send a message.`
              : configuredLabel
                ? `Starts counting down (${configuredLabel}) after your first message.`
                : "Session expiration is managed by the backend."}
          </p>
        </div>

        <div className="space-y-1">
          {savedSessions.map((id) => {
            const active = id === sessionId;
            return (
              <button
                key={id}
                type="button"
                onClick={() => onSelectSession(id)}
                className={`flex w-full items-center justify-between rounded-lg px-3 py-2 text-left transition-colors ${
                  active
                    ? "bg-indigo-500/15 text-indigo-200 ring-1 ring-indigo-500/30"
                    : "text-zinc-400 hover:bg-zinc-800/60 hover:text-zinc-200"
                }`}
              >
                <span className="flex items-center gap-2 truncate font-mono text-xs">
                  <History className="h-3.5 w-3.5 shrink-0" />
                  <span className="truncate">{id}</span>
                </span>
                {active ? <Badge tone="neutral">{messageCount} msgs</Badge> : null}
              </button>
            );
          })}
        </div>
      </CardContent>
    </Card>
  );
}
