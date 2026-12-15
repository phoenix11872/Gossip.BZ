"use client";

import { useState, type FormEvent } from "react";
import { Plus } from "lucide-react";
import { Button } from "@/components/ui/Button";
import { Card, CardContent, CardHeader } from "@/components/ui/Card";
import { TagInput } from "@/components/ui/TagInput";
import type { CreateMemoryRequest, MemoryRecord, MemoryType } from "@/lib/types";

interface MemoryCreateFormProps {
  userId: string;
  creating: boolean;
  onCreate: (payload: CreateMemoryRequest) => Promise<MemoryRecord | null>;
}

export function MemoryCreateForm({
  userId,
  creating,
  onCreate,
}: MemoryCreateFormProps) {
  const [text, setText] = useState("");
  const [memoryType, setMemoryType] = useState<MemoryType>("semantic");
  const [topics, setTopics] = useState<string[]>([]);
  const [entities, setEntities] = useState<string[]>([]);

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault();
    if (!text.trim() || !userId.trim()) {
      return;
    }
    const created = await onCreate({ text, memoryType, topics, entities });
    if (created) {
      setText("");
      setTopics([]);
      setEntities([]);
    }
  };

  return (
    <Card>
      <CardHeader
        title="Add Long-Term Memory"
        description={`Store a durable preference or context fact for "${userId || "user"}" to drive automatic section boosting.`}
      />
      <CardContent>
        <form onSubmit={handleSubmit} className="space-y-4">
          <label className="block space-y-1.5">
            <span className="text-xs font-medium text-zinc-300">Memory Text</span>
            <textarea
              rows={3}
              required
              value={text}
              onChange={(event) => setText(event.target.value)}
              placeholder="e.g. User is working on cache eviction and stampede mitigation"
              className="w-full rounded-lg border border-zinc-800 bg-zinc-950/80 px-3 py-2 text-xs text-zinc-100 placeholder:text-zinc-500 focus:border-indigo-500/70 focus:outline-none"
            />
          </label>

          <div className="space-y-1.5">
            <span className="block text-xs font-medium text-zinc-300">Memory Type</span>
            <div className="grid grid-cols-2 gap-2">
              {(["semantic", "episodic"] as const).map((kind) => (
                <button
                  key={kind}
                  type="button"
                  onClick={() => setMemoryType(kind)}
                  className={`rounded-lg border px-3 py-2 text-xs font-medium capitalize transition-colors ${
                    memoryType === kind
                      ? "border-indigo-500/50 bg-indigo-500/15 text-indigo-200"
                      : "border-zinc-800 bg-zinc-950 text-zinc-400 hover:border-zinc-700 hover:text-zinc-200"
                  }`}
                >
                  {kind}
                </button>
              ))}
            </div>
          </div>

          <TagInput
            label="Topics (used for hybrid section boost)"
            placeholder="eviction, stampedes..."
            values={topics}
            onChange={setTopics}
          />

          <TagInput
            label="Entities"
            placeholder="Redis, HNSW..."
            values={entities}
            onChange={setEntities}
          />

          <Button
            type="submit"
            loading={creating}
            disabled={!text.trim() || !userId.trim()}
            className="w-full"
          >
            <Plus className="h-4 w-4" />
            Store Memory
          </Button>
        </form>
      </CardContent>
    </Card>
  );
}
