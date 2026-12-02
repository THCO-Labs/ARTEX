"use client";

/*
 * Embedded mode bridge.
 *
 * When the DoomzDay console frames this app (?embed=1), the console owns the
 * navigation, the watermark and the light/dark switch. This component makes that
 * true at runtime instead of at parse time:
 *
 *  - It marks <html data-embed="1"> AFTER hydration. The inline pre-hydration
 *    marker in the root layout is still useful for the first paint, but React
 *    reconciles the <html> element and drops attributes it did not render, so the
 *    attribute has to be re-applied on mount or the embed CSS stops matching.
 *  - It takes the palette from ?theme=light|dark so the frame matches the console
 *    on first paint.
 *  - It listens for postMessage from the console, so flipping the console's theme
 *    switch updates the frame live instead of on the next reload.
 */
import { useEffect } from "react";

function applyTheme(theme: string | null | undefined) {
  if (theme !== "light" && theme !== "dark") return;
  const root = document.documentElement;
  root.dataset.themeMode = theme;
  root.classList.toggle("dark", theme === "dark");
}

function setEmbed(embed: boolean) {
  const root = document.documentElement;
  if (embed) root.dataset.embed = "1";
  else delete root.dataset.embed;
}

export function EmbedBridge() {
  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    setEmbed(params.get("embed") === "1");
    applyTheme(params.get("theme"));

    function onMessage(event: MessageEvent) {
      const data = event.data;
      if (!data || typeof data !== "object") return;
      if (data.type === "dday-theme") applyTheme(data.theme);
      if (data.type === "dday-embed") setEmbed(data.embed === true);
    }

    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, []);

  return null;
}
