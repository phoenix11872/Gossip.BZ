"use client";

import { Filter, RotateCcw } from "lucide-react";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import type { AskFilter, StoredDocument } from "@/lib/types";

interface FilterBarProps {
  filters: AskFilter;
  topK: number;
  documents: StoredDocument[];
  onFiltersChange: (next: AskFilter) => void;
  onTopKChange: (nextTopK: number) => void;
  onReset: () => void;
}

export function FilterBar({
  filters,
  topK,
  documents,
  onFiltersChange,
  onTopKChange,
  onReset,
}: FilterBarProps) {
  const activeCount = [filters.fileName, filters.documentUid, filters.section].filter(
    (v) => v && v.trim().length > 0
  ).length;

  return (
    <div className="rounded-xl border border-zinc-800/90 bg-zinc-900/70 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Filter className="h-4 w-4 text-indigo-400" />
          <span className="text-xs font-semibold text-zinc-200">
            Hybrid Search Filters
          </span>
          {activeCount > 0 ? (
            <Badge tone="accent">{activeCount} active</Badge>
          ) : (
            <span className="text-[11px] text-zinc-500">
              Leave blank for automatic NL &amp; memory-boosted routing
            </span>
          )}
        </div>
        {activeCount > 0 || topK !== 5 ? (
          <Button variant="ghost" size="sm" onClick={onReset}>
            <RotateCcw className="h-3.5 w-3.5" />
            Reset
          </Button>
        ) : null}
      </div>

      <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <label className="space-y-1">
          <span className="block text-[11px] font-medium text-zinc-400">
            File Name
          </span>
          <input
            type="text"
            value={filters.fileName ?? ""}
            onChange={(event) =>
              onFiltersChange({ ...filters, fileName: event.target.value })
            }
            placeholder="e.g. sample.md"
            className="w-full rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-indigo-500/70 focus:outline-none"
          />
        </label>

        <label className="space-y-1">
          <span className="block text-[11px] font-medium text-zinc-400">
            Section Heading
          </span>
          <input
            type="text"
            value={filters.section ?? ""}
            onChange={(event) =>
              onFiltersChange({ ...filters, section: event.target.value })
            }
            placeholder="e.g. Handling Cache Stampedes"
            className="w-full rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-1.5 text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-indigo-500/70 focus:outline-none"
          />
        </label>

        <label className="space-y-1">
          <span className="block text-[11px] font-medium text-zinc-400">
            Document UID
          </span>
          <input
            type="text"
            value={filters.documentUid ?? ""}
            onChange={(event) =>
              onFiltersChange({ ...filters, documentUid: event.target.value })
            }
            placeholder="optional UUID"
            className="w-full rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:border-indigo-500/70 focus:outline-none"
          />
        </label>

        <label className="space-y-1">
          <span className="block text-[11px] font-medium text-zinc-400">
            Top K Chunks ({topK})
          </span>
          <div className="flex h-[30px] items-center gap-2 rounded-lg border border-zinc-800 bg-zinc-950 px-3">
            <input
              type="range"
              min={1}
              max={15}
              value={topK}
              onChange={(event) => onTopKChange(Number(event.target.value))}
              className="w-full accent-indigo-500"
            />
            <span className="w-5 text-right font-mono text-xs text-zinc-300">
              {topK}
            </span>
          </div>
        </label>
      </div>

      {documents.length > 0 ? (
        <div className="mt-3 flex flex-wrap items-center gap-1.5 border-t border-zinc-800/70 pt-2.5">
          <span className="text-[11px] text-zinc-500">Quick scope:</span>
          {documents.slice(0, 6).map((doc) => {
            const selected = filters.fileName === doc.fileName;
            return (
              <button
                key={doc.documentUid}
                type="button"
                onClick={() =>
                  onFiltersChange({
                    ...filters,
                    fileName: selected ? "" : doc.fileName,
                    documentUid: selected ? "" : doc.documentUid,
                  })
                }
                className={`rounded-md border px-2 py-0.5 font-mono text-[11px] transition-colors ${
                  selected
                    ? "border-indigo-500/50 bg-indigo-500/20 text-indigo-200"
                    : "border-zinc-800 bg-zinc-950 text-zinc-400 hover:border-zinc-700 hover:text-zinc-200"
                }`}
              >
                {doc.fileName}
              </button>
            );
          })}
        </div>
      ) : null}
    </div>
  );
}
