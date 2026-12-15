"use client";

import { type FormEvent, type KeyboardEvent } from "react";
import { SendHorizontal, Square } from "lucide-react";
import { Button } from "@/components/ui/Button";

interface ChatComposerProps {
  value: string;
  isAsking: boolean;
  onChange: (nextValue: string) => void;
  onSubmit: () => void;
  onCancel: () => void;
}

export function ChatComposer({
  value,
  isAsking,
  onChange,
  onSubmit,
  onCancel,
}: ChatComposerProps) {
  const handleFormSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (!isAsking && value.trim()) {
      onSubmit();
    }
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      if (!isAsking && value.trim()) {
        onSubmit();
      }
    }
  };

  return (
    <form
      onSubmit={handleFormSubmit}
      className="rounded-xl border border-zinc-800/90 bg-zinc-900/80 p-3 focus-within:border-indigo-500/60"
    >
      <textarea
        rows={3}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        onKeyDown={handleKeyDown}
        placeholder="Ask a question about your documents... (Enter to send, Shift+Enter for new line)"
        className="w-full resize-none bg-transparent text-sm text-zinc-100 placeholder:text-zinc-500 focus:outline-none"
      />
      <div className="mt-2 flex items-center justify-between gap-2 border-t border-zinc-800/70 pt-2.5">
        <span className="text-[11px] text-zinc-500">
          Supports explicit filters, auto NL document detection, and memory boosting
        </span>
        <div className="flex items-center gap-2">
          {isAsking ? (
            <Button variant="danger" size="sm" onClick={onCancel}>
              <Square className="h-3 w-3 fill-current" />
              Cancel
            </Button>
          ) : null}
          <Button
            type="submit"
            size="sm"
            disabled={!value.trim() || isAsking}
            loading={isAsking}
          >
            <SendHorizontal className="h-3.5 w-3.5" />
            Ask
          </Button>
        </div>
      </div>
    </form>
  );
}
