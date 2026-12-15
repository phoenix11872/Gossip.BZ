"use client";

import { History, Plus, RefreshCw, Sparkles, Trash2 } from "lucide-react";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { Card, CardContent, CardHeader } from "@/components/ui/Card";

interface SessionSummaryCardProps {
  sessionId: string;
  savedSessions: string[];
  summary: string;
  messageCount: number;
  loading: boolean;
  clearing: boolean;
  onSelectSession: (id: string) => void;
  onCreateSession: () => void;
  onRefresh: () => void;
  onClearSession: () => void;
}

export function SessionSummaryCard({
  sessionId,
  savedSessions,
  summary,
  messageCount,
  loading,
  clearing,
  onSelectSession,
  onCreateSession,
  onRefresh,
  onClearSession,
}: SessionSummaryCardProps) {
  return (
    <div className="space-y-4">
      <Card>
        <CardHeader
          title="Session Inspector"
          description="Rolling summarization & verbatim window"
          action={
            <div className="flex items-center gap-1">
              <Button
                variant="ghost"
                size="sm"
                onClick={onRefresh}
                disabled={loading}
                aria-label="Refresh session"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`} />
              </Button>
              <Button
                variant="danger"
                size="sm"
                onClick={onClearSession}
                loading={clearing}
                title="Clear session messages and summary"
              >
                <Trash2 className="h-3.5 w-3.5" />
                Clear
              </Button>
            </div>
          }
        />
        <CardContent className="space-y-4">
          <div className="flex items-center justify-between rounded-lg border border-zinc-800/80 bg-zinc-950/70 px-3 py-2">
            <div>
              <div className="text-[11px] text-zinc-500">Active Session</div>
              <div className="font-mono text-xs text-zinc-200">{sessionId}</div>
            </div>
            <Badge tone="neutral">{messageCount} msgs</Badge>
          </div>

          <div className="space-y-1.5">
            <div className="flex items-center gap-1.5 text-xs font-medium text-zinc-300">
              <Sparkles className="h-3.5 w-3.5 text-indigo-400" />
              Rolling Conversation Summary
            </div>
            {summary ? (
              <div className="rounded-lg border border-indigo-500/25 bg-indigo-500/5 p-3 text-xs leading-relaxed text-zinc-200">
                {summary}
              </div>
            ) : (
              <div className="rounded-lg border border-dashed border-zinc-800 bg-zinc-950/40 p-3 text-xs leading-relaxed text-zinc-500">
                No rolling summary yet. Older turns compact automatically once
                conversation tokens exceed the configured threshold.
              </div>
            )}
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader
          title="Recent Sessions"
          action={
            <Button variant="secondary" size="sm" onClick={onCreateSession}>
              <Plus className="h-3.5 w-3.5" />
              New
            </Button>
          }
        />
        <CardContent className="space-y-1.5 p-3">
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
                {active ? <Badge tone="accent">Active</Badge> : null}
              </button>
            );
          })}
        </CardContent>
      </Card>
    </div>
  );
}
