import type { Metadata } from "next";
import { Inter, JetBrains_Mono } from "next/font/google";
import type { ReactNode } from "react";
import { AuthProvider } from "@/context/AuthContext";
import { WorkspaceProvider } from "@/context/WorkspaceContext";
import { AppShell } from "@/components/layout/AppShell";
import { AuthGate } from "@/components/features/auth/AuthGate";
import "./globals.css";

const inter = Inter({
  variable: "--font-inter",
  subsets: ["latin"],
});

const jetbrainsMono = JetBrains_Mono({
  variable: "--font-jetbrains-mono",
  subsets: ["latin"],
});

export const metadata: Metadata = {
  title: "Gossip.BZ | Document Assistant",
  description:
    "Upload your documents and ask questions with automatic session tracking.",
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="en" className="dark">
      <body
        className={`${inter.variable} ${jetbrainsMono.variable} antialiased`}
      >
        <WorkspaceProvider>
          <AuthProvider>
            <AppShell>
              <AuthGate>{children}</AuthGate>
            </AppShell>
          </AuthProvider>
        </WorkspaceProvider>
      </body>
    </html>
  );
}
