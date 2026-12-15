"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { createUserMemory, deleteMemory, getUserMemories } from "@/lib/api-client";
import type { CreateMemoryRequest, MemoryRecord } from "@/lib/types";
import { isAbortError, sanitizeTags, validateIdentifier } from "@/lib/validation";

interface UseMemoriesResult {
  memories: MemoryRecord[];
  count: number;
  activeQuery: string;
  loading: boolean;
  creating: boolean;
  deletingId: string | null;
  error: string | null;
  search: (query?: string, limit?: number) => Promise<void>;
  add: (payload: CreateMemoryRequest) => Promise<MemoryRecord | null>;
  remove: (memoryId: string) => Promise<boolean>;
}

export function useMemories(userId: string): UseMemoriesResult {
  const [memories, setMemories] = useState<MemoryRecord[]>([]);
  const [count, setCount] = useState(0);
  const [activeQuery, setActiveQuery] = useState("");
  const [loading, setLoading] = useState(false);
  const [creating, setCreating] = useState(false);
  const [deletingId, setDeletingId] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const listControllerRef = useRef<AbortController | null>(null);
  const mutationControllerRef = useRef<AbortController | null>(null);

  const search = useCallback(
    async (query = "", limit = 20) => {
      const validationError = validateIdentifier(userId, "User ID");
      if (validationError) {
        setError(validationError);
        setMemories([]);
        setCount(0);
        return;
      }

      listControllerRef.current?.abort();
      const controller = new AbortController();
      listControllerRef.current = controller;
      setLoading(true);

      try {
        const data = await getUserMemories(userId.trim(), {
          query,
          limit,
          signal: controller.signal,
        });
        if (controller.signal.aborted) {
          return;
        }
        setMemories(Array.isArray(data.memories) ? data.memories : []);
        setCount(data.count ?? 0);
        setActiveQuery(data.query ?? query);
        setError(null);
      } catch (err) {
        if (isAbortError(err) || controller.signal.aborted) {
          return;
        }
        setError(err instanceof Error ? err.message : "Failed to load memories");
      } finally {
        if (!controller.signal.aborted) {
          setLoading(false);
        }
      }
    },
    [userId]
  );

  const add = useCallback(
    async (payload: CreateMemoryRequest): Promise<MemoryRecord | null> => {
      const validationError = validateIdentifier(userId, "User ID");
      if (validationError) {
        setError(validationError);
        return null;
      }
      const text = payload.text.trim();
      if (!text) {
        setError("Memory text is required");
        return null;
      }

      mutationControllerRef.current?.abort();
      const controller = new AbortController();
      mutationControllerRef.current = controller;
      setCreating(true);

      try {
        const created = await createUserMemory(
          userId.trim(),
          {
            text,
            memoryType: payload.memoryType ?? "semantic",
            topics: sanitizeTags(payload.topics ?? []),
            entities: sanitizeTags(payload.entities ?? []),
          },
          controller.signal
        );
        if (controller.signal.aborted) {
          return null;
        }
        setMemories((prev) => [created, ...prev.filter((item) => item.id !== created.id)]);
        setCount((prev) => prev + 1);
        setError(null);
        return created;
      } catch (err) {
        if (isAbortError(err) || controller.signal.aborted) {
          return null;
        }
        setError(err instanceof Error ? err.message : "Failed to create memory");
        return null;
      } finally {
        if (!controller.signal.aborted) {
          setCreating(false);
        }
      }
    },
    [userId]
  );

  const remove = useCallback(async (memoryId: string): Promise<boolean> => {
    const validationError = validateIdentifier(memoryId, "Memory ID");
    if (validationError) {
      setError(validationError);
      return false;
    }

    mutationControllerRef.current?.abort();
    const controller = new AbortController();
    mutationControllerRef.current = controller;
    setDeletingId(memoryId);

    try {
      await deleteMemory(memoryId.trim(), controller.signal);
      if (controller.signal.aborted) {
        return false;
      }
      setMemories((prev) => prev.filter((item) => item.id !== memoryId));
      setCount((prev) => Math.max(0, prev - 1));
      setError(null);
      return true;
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted) {
        return false;
      }
      setError(err instanceof Error ? err.message : "Failed to delete memory");
      return false;
    } finally {
      if (!controller.signal.aborted) {
        setDeletingId(null);
      }
    }
  }, []);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      void search("");
    }, 0);

    return () => {
      window.clearTimeout(timer);
      listControllerRef.current?.abort();
      listControllerRef.current = null;
      mutationControllerRef.current?.abort();
      mutationControllerRef.current = null;
    };
  }, [search]);

  return {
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
  };
}
