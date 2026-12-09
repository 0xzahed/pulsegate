import Link from "next/link";
import { Logo } from "@/components/logo";
import { ButtonLink } from "@/components/ui/button";

export function LandingNav() {
  return (
    <header className="sticky top-0 z-30 border-b border-line/70 bg-paper/90 backdrop-blur">
      <div className="mx-auto flex h-14 max-w-6xl items-center justify-between px-5">
        <Link href="/" aria-label="PulseGate home">
          <Logo />
        </Link>
        <nav className="hidden items-center gap-7 text-[13.5px] text-ink-2 md:flex">
          <a href="#how" className="hover:text-ink">
            How it works
          </a>
          <a href="#features" className="hover:text-ink">
            Features
          </a>
          <a href="#results" className="hover:text-ink">
            Results
          </a>
          <Link href="/status/demo" className="hover:text-ink">
            Live status
          </Link>
        </nav>
        <div className="flex items-center gap-2">
          <ButtonLink href="/login" variant="ghost" size="sm" className="hidden sm:inline-flex">
            Sign in
          </ButtonLink>
          <ButtonLink href="/dashboard" variant="primary" size="sm">
            Open dashboard
          </ButtonLink>
        </div>
      </div>
    </header>
  );
}
