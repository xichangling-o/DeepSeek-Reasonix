import { useEffect, useRef, useState } from "react";
import { t } from "../i18n";
import type { SettingEntry } from "./prefsnav";

/** What a page holds, as a row of tabs under its title. Several pages carry
 *  others folded into them, and a setting that lives there has no other sign
 *  of it until someone scrolls past it. The selected tab follows both a click
 *  and the reader's scroll position, so the row is a map, not a list of links. */
export function PageIndex({ items, onGo }: { items: readonly SettingEntry[]; onGo: (entry: SettingEntry) => void }) {
  const nav = useRef<HTMLElement>(null);
  const [active, setActive] = useState(() => items[0]?.anchor ?? "");

  useEffect(() => {
    setActive((cur) => (items.some((e) => e.anchor === cur) ? cur : items[0]?.anchor ?? ""));
    if (items.length < 3) return;
    const panel = nav.current?.closest<HTMLElement>(".prefs-main");
    if (!panel) return;

    let frame = 0;
    const measure = () => {
      frame = 0;
      // The landing scroll stops a small gutter below the tab row; count a
      // section that starts there as already at the top of the reading area.
      const limit = (nav.current?.getBoundingClientRect().bottom ?? 0) + 32;
      let best = "";
      let bestTop = -Infinity;
      let nextBelow = "";
      let nextBelowTop = Infinity;
      let bottom = "";
      let bottomTop = -Infinity;
      for (const e of items) {
        const target = panel.querySelector<HTMLElement>(`#set-${CSS.escape(e.anchor)}`) ?? panel.querySelector<HTMLElement>(`[data-setting="${CSS.escape(e.anchor)}"]`);
        if (!target) continue;
        const top = target.getBoundingClientRect().top;
        if (top > bottomTop) {
          bottom = e.anchor;
          bottomTop = top;
        }
        if (top <= limit) {
          if (top > bestTop) {
            best = e.anchor;
            bestTop = top;
          }
        } else if (top < nextBelowTop) {
          nextBelow = e.anchor;
          nextBelowTop = top;
        }
      }
      if (panel.scrollTop + panel.clientHeight >= panel.scrollHeight - 2) best = bottom || best;
      else best = best || nextBelow || items[0]?.anchor || "";
      setActive((cur) => (cur === best ? cur : best));
    };
    const onScroll = () => {
      if (!frame) frame = requestAnimationFrame(measure);
    };
    measure();
    panel.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("resize", onScroll, { passive: true });
    return () => {
      if (frame) cancelAnimationFrame(frame);
      panel.removeEventListener("scroll", onScroll);
      window.removeEventListener("resize", onScroll);
    };
  }, [items]);

  if (items.length < 3) return null;
  return (
    <nav className="page-index" aria-label={t("settings.on_this_page")} ref={nav}>
      <span className="pi-label" aria-hidden="true">{t("settings.on_this_page")}</span>
      {items.map((e) => (
        <button
          key={e.anchor}
          type="button"
          className="spill"
          data-action="settings.page-index"
          data-target={e.anchor}
          data-on={active === e.anchor ? "" : undefined}
          aria-current={active === e.anchor ? "true" : undefined}
          onClick={() => {
            setActive(e.anchor);
            onGo(e);
          }}
        >
          {t(e.title)}
        </button>
      ))}
    </nav>
  );
}
