import { useEffect, useState } from "react";

/** Counts the times the window comes back into view: focused again, or its
 *  page made visible. Disk changes made in another application announce
 *  nothing to this one, and coming back is when somebody can have made one. */
export function useGlance() {
  const [view, setView] = useState(() => ({ glance: 0, pageVisible: document.visibilityState !== "hidden" }));
  useEffect(() => {
    const back = () => {
      const pageVisible = document.visibilityState !== "hidden";
      setView((prev) => ({ glance: pageVisible ? prev.glance + 1 : prev.glance, pageVisible }));
    };
    addEventListener("focus", back);
    document.addEventListener("visibilitychange", back);
    return () => {
      removeEventListener("focus", back);
      document.removeEventListener("visibilitychange", back);
    };
  }, []);
  return view;
}
