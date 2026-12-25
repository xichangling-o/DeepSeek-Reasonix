import { useEffect, useState } from "react";
import { usePageVisible, useShown } from "./shown";
import { jobElapsed } from "./panels/jobElapsed";

export function RunClock({ since }: { since: number }) {
  const shown = useShown();
  const visible = usePageVisible();
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    setNow(Date.now());
    if (!shown || !visible) return;
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, [since, shown, visible]);
  return <span className="studio-runclock" aria-hidden="true">{jobElapsed(Math.max(0, now - since))}</span>;
}
