"use client";

import { useCallback, useSyncExternalStore } from "react";

const storageKey = "hexta.sidebar.collapsed";
const changeEvent = "hexta:sidebar-collapsed";

function subscribe(onChange: () => void) {
  window.addEventListener(changeEvent, onChange);
  window.addEventListener("storage", onChange);
  return () => {
    window.removeEventListener(changeEvent, onChange);
    window.removeEventListener("storage", onChange);
  };
}

const read = () => window.localStorage.getItem(storageKey) === "1";

/** Whether the workspace sidebar is collapsed to an icon rail; remembered in this browser. */
export function useSidebarCollapsed() {
  const collapsed = useSyncExternalStore(subscribe, read, () => false);
  const toggle = useCallback(() => {
    window.localStorage.setItem(storageKey, read() ? "0" : "1");
    window.dispatchEvent(new Event(changeEvent));
  }, []);
  return { collapsed, toggle };
}
