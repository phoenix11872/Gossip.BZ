"use client";

import { useState, type FormEvent, type ReactNode } from "react";
import { Loader2, Lock } from "lucide-react";
import { useAuth } from "@/context/AuthContext";
import { Button } from "@/components/ui/Button";
import { Card, CardContent, CardHeader } from "@/components/ui/Card";
import { ErrorBanner } from "@/components/ui/ErrorBanner";

const USERNAME_PATTERN = /^[a-zA-Z0-9_-]{3,64}$/;

export function AuthGate({ children }: { children: ReactNode }) {
  const { user, loading, submitting, error, login, register, clearError } = useAuth();
  const [mode, setMode] = useState<"login" | "register">("login");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [localError, setLocalError] = useState<string | null>(null);

  if (loading) {
    return (
      <div className="flex min-h-[60vh] flex-col items-center justify-center gap-3 text-zinc-400">
        <Loader2 className="h-6 w-6 animate-spin text-indigo-400" />
        <p className="text-xs">Checking session...</p>
      </div>
    );
  }

  if (user) {
    return <>{children}</>;
  }

  const switchMode = (next: "login" | "register") => {
    setMode(next);
    setLocalError(null);
    clearError();
  };

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault();
    setLocalError(null);
    clearError();

    const trimmedUsername = username.trim();
    if (!trimmedUsername || !password) {
      setLocalError("Username and password are required.");
      return;
    }

    if (mode === "register") {
      if (!USERNAME_PATTERN.test(trimmedUsername)) {
        setLocalError(
          "Username must be 3-64 characters using letters, numbers, underscores, or hyphens."
        );
        return;
      }
      if (password.length < 8) {
        setLocalError("Password must be at least 8 characters.");
        return;
      }
      if (new TextEncoder().encode(password).length > 72) {
        setLocalError("Password must not exceed 72 bytes.");
        return;
      }
      const ok = await register(trimmedUsername, password);
      if (ok) {
        setPassword("");
      }
      return;
    }

    const ok = await login(trimmedUsername, password);
    if (ok) {
      setPassword("");
    }
  };

  const activeError = localError ?? error;

  return (
    <div className="mx-auto flex min-h-[70vh] w-full max-w-md items-center justify-center py-10">
      <Card className="w-full">
        <CardHeader
          title={mode === "login" ? "Sign in to Gossip.BZ" : "Create your account"}
          description={
            mode === "login"
              ? "Sign in with your username and password to access your documents and chats."
              : "Register a username and password to start using Gossip.BZ."
          }
          action={
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-indigo-500/15 text-indigo-400 ring-1 ring-indigo-500/30">
              <Lock className="h-4 w-4" />
            </div>
          }
        />
        <CardContent className="space-y-4">
          <div className="grid grid-cols-2 gap-1 rounded-lg border border-zinc-800 bg-zinc-950 p-1">
            <button
              type="button"
              onClick={() => switchMode("login")}
              className={`rounded-md px-3 py-1.5 text-xs font-medium transition-colors ${
                mode === "login"
                  ? "bg-indigo-500/20 text-indigo-200 ring-1 ring-indigo-500/40"
                  : "text-zinc-400 hover:text-zinc-200"
              }`}
            >
              Sign In
            </button>
            <button
              type="button"
              onClick={() => switchMode("register")}
              className={`rounded-md px-3 py-1.5 text-xs font-medium transition-colors ${
                mode === "register"
                  ? "bg-indigo-500/20 text-indigo-200 ring-1 ring-indigo-500/40"
                  : "text-zinc-400 hover:text-zinc-200"
              }`}
            >
              Create Account
            </button>
          </div>

          {activeError ? (
            <ErrorBanner
              message={activeError}
              onDismiss={() => {
                setLocalError(null);
                clearError();
              }}
            />
          ) : null}

          <form onSubmit={handleSubmit} className="space-y-3.5">
            <div className="space-y-1.5">
              <label
                htmlFor="auth-username"
                className="block text-xs font-medium text-zinc-300"
              >
                Username
              </label>
              <input
                id="auth-username"
                type="text"
                autoComplete="username"
                value={username}
                onChange={(event) => setUsername(event.target.value)}
                placeholder="e.g. alice"
                disabled={submitting}
                className="w-full rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 placeholder:text-zinc-500 focus:border-indigo-500/70 focus:outline-none"
              />
            </div>

            <div className="space-y-1.5">
              <label
                htmlFor="auth-password"
                className="block text-xs font-medium text-zinc-300"
              >
                Password
              </label>
              <input
                id="auth-password"
                type="password"
                autoComplete={mode === "login" ? "current-password" : "new-password"}
                value={password}
                onChange={(event) => setPassword(event.target.value)}
                placeholder={mode === "register" ? "At least 8 characters" : "Enter password"}
                disabled={submitting}
                className="w-full rounded-lg border border-zinc-800 bg-zinc-950 px-3 py-2 text-sm text-zinc-100 placeholder:text-zinc-500 focus:border-indigo-500/70 focus:outline-none"
              />
            </div>

            <Button type="submit" loading={submitting} className="w-full">
              {mode === "login" ? "Sign In" : "Create Account"}
            </Button>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}
