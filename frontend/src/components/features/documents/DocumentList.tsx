"use client";

import { useRouter } from "next/navigation";
import { FileText, Layers, MessageSquareText, Trash2 } from "lucide-react";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { Card, CardContent, CardHeader } from "@/components/ui/Card";
import { EmptyState } from "@/components/ui/EmptyState";
import { formatTimestamp } from "@/lib/format";
import type { AskFilter, StoredDocument } from "@/lib/types";

interface DocumentListProps {
  documents: StoredDocument[];
  onQueryDocument: (filter: AskFilter) => void;
  onRemoveDocument: (documentUid: string) => void;
}

export function DocumentList({
  documents,
  onQueryDocument,
  onRemoveDocument,
}: DocumentListProps) {
  const router = useRouter();

  const handleQuery = (doc: StoredDocument) => {
    onQueryDocument({ fileName: doc.fileName, documentUid: doc.documentUid });
    router.push("/");
  };

  return (
    <Card>
      <CardHeader
        title="Ingested Corpus History"
        description="Documents uploaded from this browser session. Click Query to pre-fill hybrid metadata filters in Chat."
        action={<Badge tone="neutral">{documents.length} tracked</Badge>}
      />
      <CardContent>
        {documents.length === 0 ? (
          <EmptyState
            icon={<FileText className="h-5 w-5" />}
            title="No documents ingested yet"
            description="Upload a Markdown document (such as Gossip.BZ/testing/sample.md) above to index section-tagged vector chunks."
          />
        ) : (
          <div className="divide-y divide-zinc-800/80">
            {documents.map((doc) => (
              <div
                key={doc.documentUid}
                className="flex flex-wrap items-center justify-between gap-4 py-3.5 first:pt-0 last:pb-0"
              >
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <FileText className="h-4 w-4 shrink-0 text-indigo-400" />
                    <span className="truncate font-mono text-sm font-medium text-zinc-100">
                      {doc.fileName}
                    </span>
                    <Badge tone="accent">
                      <Layers className="h-3 w-3" />
                      {doc.chunkCount} chunks
                    </Badge>
                    <Badge tone="neutral">{doc.chunker}</Badge>
                  </div>
                  <div className="mt-1 flex flex-wrap items-center gap-3 text-[11px] text-zinc-500">
                    <span className="font-mono">uid: {doc.documentUid}</span>
                    <span>Uploaded {formatTimestamp(doc.uploadedAt)}</span>
                  </div>
                </div>

                <div className="flex items-center gap-2">
                  <Button
                    variant="secondary"
                    size="sm"
                    onClick={() => handleQuery(doc)}
                  >
                    <MessageSquareText className="h-3.5 w-3.5" />
                    Query
                  </Button>
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => onRemoveDocument(doc.documentUid)}
                    aria-label={`Remove ${doc.fileName} from local list`}
                  >
                    <Trash2 className="h-3.5 w-3.5 text-zinc-400" />
                  </Button>
                </div>
              </div>
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  );
}
