import type { Metadata } from "next";
import Link from "next/link";
import { Logo } from "@/components/logo";
import { LoginForm } from "./login-form";

export const metadata: Metadata = { title: "Sign in" };

export default function LoginPage() {
  return (
    <div className="flex min-h-screen flex-col">
      <header className="mx-auto flex h-14 w-full max-w-6xl items-center px-5">
        <Link href="/" aria-label="PulseGate home">
          <Logo />
        </Link>
      </header>
      <main className="flex flex-1 items-center justify-center px-5 pb-24">
        <div className="w-full max-w-sm">
          <h1 className="text-[22px] font-semibold tracking-[-0.01em]">Sign in to PulseGate</h1>
          <p className="mt-1 text-ink-2">Use the admin account from your .env file.</p>
          <div className="mt-6 rounded-lg border border-line bg-surface p-6">
            <LoginForm />
          </div>
        </div>
      </main>
    </div>
  );
}
