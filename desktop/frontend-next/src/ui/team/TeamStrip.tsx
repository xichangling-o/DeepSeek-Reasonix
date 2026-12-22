// The composer's compact team strip: one tinted bar above the input with the
// template summary and the entry into the independent role-settings dialog.
// The full role panel never renders inline here.

import { t } from "../../i18n";
import { StudioIcon } from "../StudioIcon";

export interface TeamComposerInfo {
  templateId: string;
  enabled: number;
  total: number;
  onOpenSettings: () => void;
}

export function TeamStrip({ team, onExit }: { team?: TeamComposerInfo | null; onExit: () => void }) {
  return (
    <div className="teamstrip" data-testid="team-strip">
      <StudioIcon name="team" />
      <span>{t("team.mode_label")}</span>
      {team ? (
        <>
          <button type="button" className="tpl" data-action="team.roles" aria-haspopup="dialog" onClick={team.onOpenSettings}>
            {t("team.mode_template_count", { id: team.templateId, on: team.enabled, total: team.total })}
            <StudioIcon name="down" />
          </button>
          <span className="hint">
            {team.enabled === 0 ? t("team.strip_min_roles") : t("team.mode_hint_roles")}
          </span>
          <button type="button" className="act" data-weak="" data-action="team.roles" aria-haspopup="dialog" onClick={team.onOpenSettings}>
            <StudioIcon name="team" />
            {t("team.strip_roles")}
          </button>
        </>
      ) : (
        <span className="hint">{t("team.mode_hint")}</span>
      )}
      <button
        type="button" className="iconbtn x" data-size="xs" data-action="composer.team-mode"
        aria-label={t("team.mode_exit")} title={t("team.mode_exit")}
        onClick={onExit}
      >
        <StudioIcon name="close" />
      </button>
    </div>
  );
}
