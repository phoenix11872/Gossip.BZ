import type { ReactNode } from "react";

export type BadgeTone =
  | "neutral"
  | "ok"
  | "degraded"
  | "unhealthy"
  | "cached"
  | "accent"
  | "info";

const TONE_CLASSES: Record<BadgeTone, string> = {
  neutral: "bg-zinc-800/80 text-zinc-300 border-zinc-700/70",
  ok: "bg-emerald-500/10 text-emerald-300 border-emerald-500/30",
  degraded: "bg-amber-500/10 text-amber-300 border-amber-500/30",
  unhealthy: "bg-rose-500/10 text-rose-300 border-rose-500/30",
  cached: "bg-cyan-500/10 text-cyan-300 border-cyan-500/30",
  accent: "bg-indigo-500/15 text-indigo-300 border-indigo-500/30",
  info: "bg-sky-500/10 text-sky-300 border-sky-500/30",
};

interface BadgeProps {
  children: ReactNode;
  tone?: BadgeTone;
  className?: string;
}

export function Badge({ children, tone = "neutral", className = "" }: BadgeProps) {
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium tracking-tight ${TONE_CLASSES[tone]} ${className}`}
    >
      {children}
    </span>
  );
}
