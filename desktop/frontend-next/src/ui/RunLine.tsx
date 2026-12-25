import type { ReactNode } from "react";
import { t } from "../i18n";
import { RunClock } from "./RunClock";
import { RunTokens } from "./RunTokens";
import { StudioIcon } from "./StudioIcon";
import { useShowsCompositionPicker } from "../state/compositionPicker";

export function RunLine({
  label,
  running,
  blocked,
  since,
  sent,
  received,
  estimated,
  children,
}: {
  label: string;
  running: boolean;
  blocked: boolean;
  since?: number;
  sent: number;
  received: number;
  estimated: boolean;
  children?: ReactNode;
}) {
  const showsPicker = useShowsCompositionPicker();
  const word = t(label);
  const status = (
    <div
      className="studio-runstate"
      role="status"
      aria-live="polite"
      data-running={running && !blocked ? "" : undefined}
      data-waiting={blocked ? "" : undefined}
      data-idle={running || blocked ? undefined : ""}
    >
      <span className="studio-runlabel">
        <StudioIcon name="clock" className="studio-runicon" />
        {running ? (
          <>
            <span className="studio-runword">{word}</span>
            {since !== undefined && (
              <>
                <span className="studio-runsep" aria-hidden="true">·</span>
                <span className="studio-runworked">{t("composer.worked_for")} <RunClock since={since} /></span>
              </>
            )}
          </>
        ) : (
          <span className="sr-only">{word}</span>
        )}
      </span>
      <RunTokens sent={sent} received={received} estimated={estimated} />
    </div>
  );
  return showsPicker && children ? (
    <div className="compose-context">
      {children}
      {status}
    </div>
  ) : (
    status
  );
}
