"use client";

import { useEffect, useRef } from "react";
import { FileUp, MessageSquareText } from "lucide-react";
import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import type { ChatTurn } from "@/lib/types";
import { MessageBubble } from "./MessageBubble";

interface MessageListProps {
  turns: ChatTurn[];
  hasDocuments: boolean;
  onUploadClick: () => void;
}

export function MessageList({
  turns,
  hasDocuments,
  onUploadClick,
}: MessageListProps) {
  const bottomRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth", block: "end" });
  }, [turns.length]);

  if (turns.length === 0) {
    return (
      <EmptyState
        icon={<MessageSquareText className="h-5 w-5" />}
        title={hasDocuments ? "Ready for your questions" : "Upload a document to get started"}
        description={
          hasDocuments
            ? "Ask anything about your uploaded documents below."
            : "Upload a Markdown or text file from the Documents panel, then ask questions about it here."
        }
        action={
          !hasDocuments ? (
            <Button variant="secondary" size="sm" onClick={onUploadClick}>
              <FileUp className="h-3.5 w-3.5" />
              Upload Document
            </Button>
          ) : undefined
        }
      />
    );
  }

  return (
    <div className="space-y-4">
      {turns.map((turn) => (
        <MessageBubble key={turn.id} turn={turn} />
      ))}
      <div ref={bottomRef} />
    </div>
  );
}
