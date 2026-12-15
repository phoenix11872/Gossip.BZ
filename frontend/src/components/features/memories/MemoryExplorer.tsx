"use client";

import { useState, type FormEvent } from "react";
import { Brain, RefreshCw, Search } from "lucide-react";
import { useWorkspace } from "@/context/WorkspaceContext";
import { useMemories } from "@/hooks/useMemories";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { Card, CardContent, CardHeader } from "@/components/ui/Card";
import { EmptyState } from "@/components/ui/EmptyState";
import { ErrorBanner } from "@/components/ui/ErrorBanner";
import { MemoryCard } from "./MemoryCard";
import { MemoryCreateForm } from "./MemoryCreateForm";

export function MemoryExplorer() {
  const { userId } = useWorkspace();
  const [queryDraft, setQueryDraft] = useState("");
  const [limit, setLimit] = useState(20);
  const {
    memories,
    count,
    activeQuery,
    loading,
    creating,
    deletingId,
    error,
    search,
    add,
    remove,
  } = useMemories(userId);

  const handleSearch = (event: FormEvent) => {
    event.preventDefault();
    void search(queryDraft, limit);
  };

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-semibold tracking-tight text-zinc-100">
          Long-Term User Memories
        </h1>
        <p className="mt-1 text-xs text-zinc-400">
          Inspect, semantically search, create, and delete user memories stored in Redis
          Agent Memory Server. Active user:{" "}
          <span className="font-mono text-zinc-200">{userId || "(none set)"}</span>
        </p>
      </div>

      {!userId.trim() ? (
        <ErrorBanner message="Set a User ID in the top header bar to view or manage long-term user memories." />
      ) : null}

      {error ? <ErrorBanner message={error} /> : null}

      <div className="grid grid-cols-1 gap-6 xl:grid-cols-12">
        <div className="xl:col-span-4">
          <MemoryCreateForm userId={userId} creating={creating} onCreate={add} />
        </div>

        <div className="xl:col-span-8">
          <Card>
            <CardHeader
              title="Memory Store"
              description={
                activeQuery
                  ? `Showing semantic search results for "${activeQuery}"`
                  : "All recalled long-term memories for the active user"
              }
              action={
                <div className="flex items-center gap-2">
                  <Badge tone="neutral">{count} memories</Badge>
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => {
                      void search(queryDraft, limit);
                    }}
                    disabled={loading}
                    aria-label="Refresh memories"
                  >
                    <RefreshCw className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`} />
                  </Button>
                </div>
              }
            />
            <CardContent className="space-y-4">
              <form
                onSubmit={handleSearch}
                className="flex flex-wrap items-center gap-2"
              >
                <div className="relative min-w-[200px] flex-1">
                  <Search className="pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2 text-zinc-500" />
                  <input
                    type="text"
                    value={queryDraft}
                    onChange={(event) => setQueryDraft(event.target.value)}
                    placeholder="Semantic search memories (leave empty to list)..."
                    className="w-full rounded-lg border border-zinc-800 bg-zinc-950 py-2 pr-3 pl-9 text-xs text-zinc-100 placeholder:text-zinc-500 focus:border-indigo-500/70 focus:outline-none"
                  />
                </div>
                <select
                  value={limit}
                  onChange={(event) => setLimit(Number(event.target.value))}
                  aria-label="Result limit"
                  className="rounded-lg border border-zinc-800 bg-zinc-950 px-2.5 py-2 text-xs text-zinc-200 focus:border-indigo-500/70 focus:outline-none"
                >
                  <option value={5}>Top 5</option>
                  <option value={10}>Top 10</option>
                  <option value={20}>Top 20</option>
                  <option value={50}>Top 50</option>
                </select>
                <Button type="submit" size="sm" loading={loading}>
                  Search
                </Button>
              </form>

              {memories.length === 0 ? (
                <EmptyState
                  icon={<Brain className="h-5 w-5" />}
                  title="No memories found"
                  description="Create a memory on the left or ask questions in Chat with this User ID to trigger asynchronous background memory extraction."
                />
              ) : (
                <div className="space-y-3">
                  {memories.map((record) => (
                    <MemoryCard
                      key={record.id}
                      record={record}
                      deleting={deletingId === record.id}
                      onDelete={(id) => {
                        void remove(id);
                      }}
                    />
                  ))}
                </div>
              )}
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  );
}
