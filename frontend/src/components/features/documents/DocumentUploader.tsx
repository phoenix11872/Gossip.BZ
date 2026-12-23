"use client";

import { useRef, useState, type ChangeEvent, type DragEvent } from "react";
import { CheckCircle2, FileUp, Layers, UploadCloud } from "lucide-react";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { Card, CardContent, CardHeader } from "@/components/ui/Card";
import { ErrorBanner } from "@/components/ui/ErrorBanner";
import { formatBytes } from "@/lib/format";
import type { IngestResult } from "@/lib/types";

interface DocumentUploaderProps {
  uploading: boolean;
  error: string | null;
  lastResult: IngestResult | null;
  onUpload: (file: File) => Promise<IngestResult | null>;
  onDismissError: () => void;
}

export function DocumentUploader({
  uploading,
  error,
  lastResult,
  onUpload,
  onDismissError,
}: DocumentUploaderProps) {
  const inputRef = useRef<HTMLInputElement | null>(null);
  const [dragging, setDragging] = useState(false);
  const [selectedFile, setSelectedFile] = useState<File | null>(null);

  const handleFilePicked = (file: File | undefined) => {
    if (!file) {
      return;
    }
    onDismissError();
    setSelectedFile(file);
  };

  const handleInputChange = (event: ChangeEvent<HTMLInputElement>) => {
    handleFilePicked(event.target.files?.[0]);
    event.target.value = "";
  };

  const handleDrop = (event: DragEvent<HTMLDivElement>) => {
    event.preventDefault();
    setDragging(false);
    handleFilePicked(event.dataTransfer.files?.[0]);
  };

  const handleSubmit = async () => {
    if (!selectedFile) {
      return;
    }
    const result = await onUpload(selectedFile);
    if (result) {
      setSelectedFile(null);
    }
  };

  return (
    <Card>
      <CardHeader
        title="Ingest Markdown or Text Document"
        description="Extracts ATX section headings, chunks content, embeds vectors, and performs O(1) semantic cache invalidation."
      />
      <CardContent className="space-y-4">
        {error ? <ErrorBanner message={error} onDismiss={onDismissError} /> : null}

        <div
          onDragOver={(event) => {
            event.preventDefault();
            setDragging(true);
          }}
          onDragLeave={() => setDragging(false)}
          onDrop={handleDrop}
          className={`flex flex-col items-center justify-center rounded-xl border-2 border-dashed px-6 py-10 text-center transition-colors ${
            dragging
              ? "border-indigo-400 bg-indigo-500/10"
              : "border-zinc-800 bg-zinc-950/60 hover:border-zinc-700"
          }`}
        >
          <div className="flex h-12 w-12 items-center justify-center rounded-xl border border-zinc-800 bg-zinc-900 text-indigo-400">
            <UploadCloud className="h-6 w-6" />
          </div>
          <p className="mt-3 text-sm font-medium text-zinc-200">
            Drag and drop a UTF-8 `.md` or `.txt` file here
          </p>
          <p className="mt-1 text-xs text-zinc-500">
            Maximum file size: 20 MB &middot; POST /api/v1/documents
          </p>

          <input
            ref={inputRef}
            type="file"
            accept=".md,.markdown,.txt,.mdx,.rst,.csv,.json,.yaml,.yml,text/*"
            onChange={handleInputChange}
            className="hidden"
          />

          <div className="mt-4 flex flex-wrap items-center justify-center gap-2">
            <Button
              variant="secondary"
              size="sm"
              onClick={() => inputRef.current?.click()}
              disabled={uploading}
            >
              <FileUp className="h-3.5 w-3.5" />
              Choose File
            </Button>
            {selectedFile ? (
              <Button
                variant="primary"
                size="sm"
                loading={uploading}
                onClick={() => {
                  void handleSubmit();
                }}
              >
                Ingest &ldquo;{selectedFile.name}&rdquo; ({formatBytes(selectedFile.size)})
              </Button>
            ) : null}
          </div>
        </div>

        {lastResult ? (
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-3 text-xs">
            <div className="flex items-center gap-2.5 text-emerald-200">
              <CheckCircle2 className="h-4 w-4 shrink-0 text-emerald-400" />
              <div>
                <div className="font-medium">
                  Indexed <span className="font-mono">{lastResult.fileName}</span>
                </div>
                <div className="mt-0.5 font-mono text-[11px] text-emerald-300/80">
                  UID: {lastResult.documentUid}
                </div>
              </div>
            </div>
            <div className="flex items-center gap-2">
              <Badge tone="ok">
                <Layers className="h-3 w-3" />
                {lastResult.chunkCount} chunks
              </Badge>
              <Badge tone="neutral">{lastResult.chunker}</Badge>
            </div>
          </div>
        ) : null}
      </CardContent>
    </Card>
  );
}
