"use client";

import { useState, type ReactNode } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import {
  Activity,
  Brain,
  FileText,
  Menu,
  MessageSquareText,
  Plus,
  Sparkles,
  User,
  X,
} from "lucide-react";
import { useWorkspace } from "@/context/WorkspaceContext";
import { getApiBaseUrl } from "@/lib/api-client";
import { validateIdentifier } from "@/lib/validation";
import { HealthStatusPill } from "./HealthStatusPill";

interface NavItem {
  href: string;
  label: string;
  caption: string;
  icon: typeof MessageSquareText;
}

const NAV_ITEMS: NavItem[] = [
  {
    href: "/",
    label: "Hybrid RAG Chat",
    caption: "Ask, filter, inspect",
    icon: MessageSquareText,
  },
  {
    href: "/documents",
    label: "Documents",
    caption: "Ingest & chunk corpus",
    icon: FileText,
  },
  {
    href: "/memories",
    label: "User Memories",
    caption: "Semantic & episodic",
    icon: Brain,
  },
  {
    href: "/observability",
    label: "Observability",
    caption: "Cache metrics & health",
    icon: Activity,
  },
];

export function AppShell({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const { userId, sessionId, setUserId, setSessionId, createNewSession } = useWorkspace();
  const [mobileOpen, setMobileOpen] = useState(false);
  const [userDraft, setUserDraft] = useState(userId);
  const [sessionDraft, setSessionDraft] = useState(sessionId);
  const [editingUser, setEditingUser] = useState(false);
  const [editingSession, setEditingSession] = useState(false);
  const [idError, setIdError] = useState<string | null>(null);

  const displayedUser = editingUser ? userDraft : userId;
  const displayedSession = editingSession ? sessionDraft : sessionId;

  const commitUser = () => {
    setEditingUser(false);
    const trimmed = userDraft.trim();
    if (!trimmed) {
      setUserId("");
      setIdError(null);
      return;
    }
    const err = validateIdentifier(trimmed, "User ID");
    if (err) {
      setIdError(err);
      setUserDraft(userId);
      return;
    }
    setIdError(null);
    setUserId(trimmed);
  };

  const commitSession = () => {
    setEditingSession(false);
    const trimmed = sessionDraft.trim();
    const err = validateIdentifier(trimmed, "Session ID");
    if (err) {
      setIdError(err);
      setSessionDraft(sessionId);
      return;
    }
    setIdError(null);
    setSessionId(trimmed);
  };

  const handleNewSession = () => {
    const nextId = createNewSession();
    setSessionDraft(nextId);
    setIdError(null);
  };

  return (
    <div className="flex min-h-screen bg-zinc-950 text-zinc-100">
      <aside
        className={`fixed inset-y-0 left-0 z-40 flex w-64 flex-col border-r border-zinc-800/80 bg-zinc-950/95 backdrop-blur-md transition-transform lg:static lg:translate-x-0 ${
          mobileOpen ? "translate-x-0" : "-translate-x-full"
        }`}
      >
        <div className="flex h-16 items-center justify-between border-b border-zinc-800/80 px-5">
          <Link href="/" className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-indigo-500/20 text-indigo-400 ring-1 ring-indigo-500/40">
              <Sparkles className="h-4 w-4" />
            </div>
            <div>
              <div className="text-sm font-semibold tracking-tight text-zinc-100">
                Gossip.BZ
              </div>
              <div className="text-[11px] text-zinc-500">Hybrid RAG Console</div>
            </div>
          </Link>
          <button
            type="button"
            onClick={() => setMobileOpen(false)}
            aria-label="Close navigation"
            className="rounded-md p-1 text-zinc-400 hover:bg-zinc-800 lg:hidden"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <nav className="flex-1 space-y-1 p-3">
          {NAV_ITEMS.map((item) => {
            const Icon = item.icon;
            const active =
              item.href === "/"
                ? pathname === "/"
                : pathname.startsWith(item.href);
            return (
              <Link
                key={item.href}
                href={item.href}
                onClick={() => setMobileOpen(false)}
                className={`flex items-center gap-3 rounded-lg px-3 py-2.5 transition-colors ${
                  active
                    ? "bg-indigo-500/15 text-indigo-200 ring-1 ring-indigo-500/30"
                    : "text-zinc-400 hover:bg-zinc-900 hover:text-zinc-100"
                }`}
              >
                <Icon className={`h-4 w-4 shrink-0 ${active ? "text-indigo-400" : ""}`} />
                <div className="min-w-0">
                  <div className="truncate text-xs font-medium">{item.label}</div>
                  <div className="truncate text-[11px] text-zinc-500">{item.caption}</div>
                </div>
              </Link>
            );
          })}
        </nav>

        <div className="border-t border-zinc-800/80 p-4">
          <div className="rounded-lg border border-zinc-800/90 bg-zinc-900/60 p-3">
            <div className="text-[11px] font-medium uppercase tracking-wider text-zinc-500">
              Backend Endpoint
            </div>
            <div className="mt-1 truncate font-mono text-xs text-zinc-300">
              {getApiBaseUrl()}
            </div>
          </div>
        </div>
      </aside>

      {mobileOpen ? (
        <div
          onClick={() => setMobileOpen(false)}
          className="fixed inset-0 z-30 bg-black/60 backdrop-blur-xs lg:hidden"
        />
      ) : null}

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-20 border-b border-zinc-800/80 bg-zinc-950/85 backdrop-blur-md">
          <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 lg:px-6">
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => setMobileOpen(true)}
                aria-label="Open navigation"
                className="rounded-lg border border-zinc-800 p-1.5 text-zinc-300 hover:bg-zinc-900 lg:hidden"
              >
                <Menu className="h-4 w-4" />
              </button>

              <div className="flex flex-wrap items-center gap-2">
                <label className="flex items-center gap-1.5 rounded-lg border border-zinc-800 bg-zinc-900/80 px-2.5 py-1.5 text-xs">
                  <User className="h-3.5 w-3.5 text-zinc-400" />
                  <span className="text-zinc-500">User</span>
                  <input
                    type="text"
                    value={displayedUser}
                    onFocus={() => {
                      setUserDraft(userId);
                      setEditingUser(true);
                    }}
                    onChange={(event) => setUserDraft(event.target.value)}
                    onBlur={commitUser}
                    onKeyDown={(event) => {
                      if (event.key === "Enter") {
                        event.currentTarget.blur();
                      }
                    }}
                    placeholder="anonymous"
                    className="w-24 bg-transparent font-mono text-xs text-zinc-100 placeholder:text-zinc-600 focus:outline-none sm:w-28"
                  />
                </label>

                <div className="flex items-center gap-1 rounded-lg border border-zinc-800 bg-zinc-900/80 px-2.5 py-1.5 text-xs">
                  <span className="text-zinc-500">Session</span>
                  <input
                    type="text"
                    value={displayedSession}
                    onFocus={() => {
                      setSessionDraft(sessionId);
                      setEditingSession(true);
                    }}
                    onChange={(event) => setSessionDraft(event.target.value)}
                    onBlur={commitSession}
                    onKeyDown={(event) => {
                      if (event.key === "Enter") {
                        event.currentTarget.blur();
                      }
                    }}
                    className="w-28 bg-transparent font-mono text-xs text-zinc-100 focus:outline-none sm:w-36"
                  />
                  <button
                    type="button"
                    onClick={handleNewSession}
                    title="Start new session"
                    aria-label="Start new session"
                    className="rounded p-0.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
                  >
                    <Plus className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            </div>

            <HealthStatusPill />
          </div>
          {idError ? (
            <div className="border-t border-rose-500/30 bg-rose-500/10 px-6 py-1.5 text-xs text-rose-300">
              {idError}
            </div>
          ) : null}
        </header>

        <main className="mx-auto w-full max-w-7xl flex-1 px-4 py-6 lg:px-6">
          {children}
        </main>
      </div>
    </div>
  );
}
