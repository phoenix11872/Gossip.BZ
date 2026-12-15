"use client";

import { Brain, Tag, Trash2, Users } from "lucide-react";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { formatSimilarity, formatTimestamp } from "@/lib/format";
import type { MemoryRecord } from "@/lib/types";

interface MemoryCardProps {
  record: MemoryRecord;
  deleting: boolean;
  onDelete: (id: string) => void;
}

export function MemoryCard({ record, deleting, onDelete }: MemoryCardProps) {
  const isEpisodic = record.memoryType?.toLowerCase() === "episodic";

  return (
    <div className="rounded-xl border border-zinc-800/90 bg-zinc-950/60 p-4 transition-colors hover:border-zinc-700/80">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0 flex-1 space-y-2">
          <div className="flex flex-wrap items-center gap-1.5">
            <Badge tone={isEpisodic ? "info" : "accent"}>
              <Brain className="h-3 w-3" />
              {record.memoryType || "semantic"}
            </Badge>
            {typeof record.distance === "number" ? (
              <Badge tone="ok">
                <span className="font-mono">{formatSimilarity(record.distance)} match</span>
              </Badge>
            ) : null}
            {record.createdAt ? (
              <span className="text-[11px] text-zinc-500">
                {formatTimestamp(record.createdAt)}
              </span>
            ) : null}
          </div>

          <p className="text-sm leading-relaxed text-zinc-100">{record.text}</p>

          <div className="flex flex-wrap items-center gap-1.5">
            {record.topics?.map((topic) => (
              <Badge key={`topic-${topic}`} tone="neutral">
                <Tag className="h-2.5 w-2.5 text-indigo-400" />
                {topic}
              </Badge>
            ))}
            {record.entities?.map((entity) => (
              <Badge key={`entity-${entity}`} tone="neutral">
                <Users className="h-2.5 w-2.5 text-emerald-400" />
                {entity}
              </Badge>
            ))}
          </div>

          <div className="font-mono text-[11px] text-zinc-600">id: {record.id}</div>
        </div>

        <Button
          variant="danger"
          size="sm"
          loading={deleting}
          onClick={() => onDelete(record.id)}
          aria-label="Delete memory"
        >
          <Trash2 className="h-3.5 w-3.5" />
        </Button>
      </div>
    </div>
  );
}
