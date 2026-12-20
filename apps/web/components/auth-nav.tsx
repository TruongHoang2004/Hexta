"use client";

import { useEffect, useState, useSyncExternalStore } from "react";
import Link from "next/link";
import { Button, ThemeToggle } from "@hexta/ui";
import { useAuthStore } from "@/store/useAuthStore";
import { sdk } from "@/lib/sdk";
import { useRouter } from "next/navigation";
import { User, LogOut, LayoutDashboard, Languages } from "lucide-react";
import { useLocale, useSetLocale, useT } from "@/lib/i18n/provider";


const emptySubscribe = () => () => {};

function useIsClient() {
  return useSyncExternalStore(
    emptySubscribe,
    () => true,
    () => false
  );
}

/** Server-side sign-out; local state is cleared only after the API confirms. */
export function useSignOut() {
  const logout = useAuthStore((state) => state.logout);
  const router = useRouter();
  const [signingOut, setSigningOut] = useState(false);
  const [error, setError] = useState("");
  const t = useT();
  const signOut = async () => {
    setSigningOut(true);
    setError("");
    try {
      await sdk.identity.logout();
      logout();
      sessionStorage.removeItem("hexta.workspace");
      router.push("/");
    } catch {
      setError(t("auth.signOutFailed"));
    } finally {
      setSigningOut(false);
    }
  };
  return { signOut, signingOut, error };
}

export function AuthNav() {
  const { isAuthenticated, user, initialize } = useAuthStore();
  const isClient = useIsClient();
  const { signOut: handleLogout, signingOut, error: logoutError } = useSignOut();
  const t = useT();

  useEffect(() => {
    initialize();
  }, [initialize]);

  if (!isClient) {
    return (
      <div className="flex items-center gap-4">
        <div className="w-9 h-9 animate-pulse bg-muted/20 rounded-full" />
        <div className="w-20 h-9 animate-pulse bg-muted/20 rounded-md" />
        <div className="w-28 h-9 animate-pulse bg-muted/20 rounded-full" />
      </div>
    );
  }

  if (isAuthenticated) {
    return (
      <div className="flex flex-wrap items-center gap-3">
        <LocaleSwitch />
        <ThemeToggle />
        <div className="flex items-center gap-2 text-sm text-foreground bg-muted/10 px-3 py-1.5 rounded-full border border-border">
          <User className="w-4 h-4 text-primary" />
          <span className="font-medium truncate max-w-[150px]">
            {user?.email || t("auth.account")}
          </span>
        </div>
        
        <Button asChild variant="ghost" size="sm" className="hover:text-primary transition-colors text-muted hidden sm:flex">
          <Link href="/tenants">
            <LayoutDashboard className="w-4 h-4 mr-2" />
            {t("auth.myWorkspaces")}
          </Link>
        </Button>

        <Button onClick={handleLogout} disabled={signingOut} variant="outline" size="sm" className="rounded-full shadow-sm hover:bg-destructive/10 hover:text-destructive hover:border-destructive/30 transition-all">
          <LogOut className="w-4 h-4 sm:mr-2" />
          <span className="hidden sm:inline">{signingOut ? t("auth.signingOut") : t("auth.signOut")}</span>
        </Button>
        {logoutError && <p role="alert" className="max-w-48 text-sm text-destructive">{logoutError}</p>}
      </div>
    );
  }

  return (
    <div className="flex flex-wrap items-center gap-3">
      <LocaleSwitch />
      <ThemeToggle />
      <Button asChild variant="ghost" className="hover:text-primary transition-colors text-muted">
        <Link href="/login">{t("auth.signIn")}</Link>
      </Button>
      <Button asChild className="rounded-full shadow-lg shadow-primary/25 transition-all">
        <Link href="/register">{t("auth.getStarted")}</Link>
      </Button>
    </div>
  );
}


/** Toggles the UI language between Vietnamese and English. */
export function LocaleSwitch() {
  const locale = useLocale();
  const setLocale = useSetLocale();
  const t = useT();
  const next = locale === "vi" ? "en" : "vi";
  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      onClick={() => setLocale(next)}
      aria-label={t("locale.switchTo", { language: t(`locale.${next}`) })}
      className="text-muted hover:text-primary"
    >
      <Languages className="h-4 w-4" aria-hidden="true" />
      <span className="ml-1 uppercase">{locale}</span>
    </Button>
  );
}
