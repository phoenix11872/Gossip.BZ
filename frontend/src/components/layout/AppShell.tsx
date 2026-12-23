"use client";

import type { ReactNode } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { Activity, ArrowLeft, LogOut, Sparkles, User } from "lucide-react";
import { useAuth } from "@/context/AuthContext";
import { useHealth } from "@/hooks/useHealth";
import { Button } from "@/components/ui/Button";

export function AppShell({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const { user, submitting, logout } = useAuth();
  const { report, error } = useHealth(30000);
  const online = !error && (report?.status === "ok" || report?.status === "degraded");
  const checking = !report && !error;
  const onMetrics = pathname === "/observability";

  return (
    <div className="flex min-h-screen flex-col bg-zinc-950 text-zinc-100">
      <header className="sticky top-0 z-20 border-b border-zinc-800/80 bg-zinc-950/90 backdrop-blur-md">
        <div className="mx-auto flex h-14 w-full max-w-6xl items-center justify-between px-4 lg:px-6">
          <Link href="/" className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-indigo-500/20 text-indigo-400 ring-1 ring-indigo-500/40">
              <Sparkles className="h-4 w-4" />
            </div>
            <span className="text-sm font-semibold tracking-tight text-zinc-100">
              Gossip.BZ
            </span>
          </Link>

          <div className="flex items-center gap-3">
            {user ? (
              <Link
                href={onMetrics ? "/" : "/observability"}
                className="inline-flex h-8 items-center justify-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-900/80 px-2.5 text-xs font-medium text-zinc-200 transition-colors hover:border-zinc-700 hover:bg-zinc-800"
              >
                {onMetrics ? (
                  <>
                    <ArrowLeft className="h-3.5 w-3.5 text-indigo-400" />
                    Back to Chat
                  </>
                ) : (
                  <>
                    <Activity className="h-3.5 w-3.5 text-indigo-400" />
                    Metrics
                  </>
                )}
              </Link>
            ) : null}

            <div className="flex items-center gap-2 text-xs text-zinc-400">
              <span
                className={`h-2 w-2 rounded-full ${
                  checking
                    ? "bg-zinc-500"
                    : online
                      ? "bg-emerald-400"
                      : "bg-rose-400"
                }`}
              />
              <span>{checking ? "Connecting..." : online ? "Ready" : "Offline"}</span>
            </div>

            {user ? (
              <div className="flex items-center gap-2 border-l border-zinc-800 pl-3">
                <span className="inline-flex items-center gap-1.5 rounded-md border border-zinc-800 bg-zinc-900/80 px-2.5 py-1 text-xs text-zinc-200">
                  <User className="h-3.5 w-3.5 text-indigo-400" />
                  <span className="font-mono">{user.username}</span>
                </span>
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={submitting}
                  onClick={() => {
                    void logout();
                  }}
                >
                  <LogOut className="h-3.5 w-3.5" />
                  Sign out
                </Button>
              </div>
            ) : null}
          </div>
        </div>
      </header>

      <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-6 lg:px-6">
        {children}
      </main>
    </div>
  );
}
