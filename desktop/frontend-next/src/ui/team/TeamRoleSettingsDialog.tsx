// The independent role-settings dialog: preset role switches, custom role
// add/edit/delete and one explicit save. Draft changes live here until the
// footer save writes the project template, so cancelling never mutates the
// template the next run reads.

import { useEffect, useId, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { t } from "../../i18n";
import { reason } from "../../i18n/kernel";
import type { TeamProfile, TeamRole, TeamTemplate } from "../../port/team";
import { StudioIcon } from "../StudioIcon";
import { listenAction } from "../listen";
import { useModalFocus } from "../useModalFocus";
import { PROFILE_IDS, isPresetRole, profileLabel, roleDescription, roleIsWrite, roleName } from "./roles";

const ROLE_ID = /^[A-Za-z0-9_.-]+$/;

interface RoleForm {
  mode: "new" | "edit";
  originalId?: string;
  id: string;
  name: string;
  profile: string;
  grant: "read" | "write";
  description: string;
}

export interface TeamRoleSettingsDialogProps {
  template: TeamTemplate;
  // The catalog the header's template picker offers; a new template saved here
  // joins it through onSave. Absent (an older shell), the dialog edits the one
  // template it was given.
  templates?: TeamTemplate[];
  profiles: TeamProfile[];
  onSave: (template: TeamTemplate) => Promise<void> | void;
  onClose: () => void;
}

function cloneRoles(roles: TeamRole[]): TeamRole[] {
  return roles.map((role) => ({ ...role }));
}

export function TeamRoleSettingsDialog({ template, templates = [], profiles, onSave, onClose }: TeamRoleSettingsDialogProps) {
  const sheet = useRef<HTMLDivElement>(null);
  const titleId = useId();
  useModalFocus(sheet);
  // Which template this dialog edits. Switching loads that roster into the
  // draft; creating a template starts from the draft the reader just shaped.
  const [tmplId, setTmplId] = useState(template.id);
  const [tmplDesc, setTmplDesc] = useState(template.description ?? "");
  const [roles, setRoles] = useState<TeamRole[]>(() => cloneRoles(template.roles));
  const [enabled, setEnabled] = useState<Set<string>>(
    () => new Set(template.roles.filter((role) => !role.disabled).map((role) => role.id)),
  );
  const [formOpen, setFormOpen] = useState(false);
  const [form, setForm] = useState<RoleForm>({ mode: "new", id: "", name: "", profile: "explore", grant: "read", description: "" });
  const [formError, setFormError] = useState("");
  const [newOpen, setNewOpen] = useState(false);
  const [newDraft, setNewDraft] = useState({ id: "", description: "" });
  const [newError, setNewError] = useState("");
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState("");

  const catalog = templates.length > 0 ? templates : [template];

  const profileOptions = useMemo<TeamProfile[]>(() => {
    const known: TeamProfile[] = profiles.length > 0 ? profiles : PROFILE_IDS.map((id) => ({ id }));
    const seen = new Set(known.map((p) => p.id));
    const extra: TeamProfile[] = PROFILE_IDS.filter((id) => !seen.has(id)).map((id) => ({ id }));
    return [...known, ...extra];
  }, [profiles]);

  const presetRoles = roles.filter((role) => isPresetRole(role.id));
  const customRoles = roles.filter((role) => !isPresetRole(role.id));
  const enabledCount = roles.filter((role) => enabled.has(role.id)).length;
  const allEnabled = roles.length > 0 && enabledCount === roles.length;

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || saving) return;
      e.stopPropagation();
      onClose();
    };
    return listenAction(window, "keydown", { action: "team.roles-cancel", listener: onKey as EventListener });
  }, [onClose, saving]);

  useEffect(() => {
    sheet.current?.querySelector<HTMLElement>('input[type="checkbox"]')?.focus();
  }, []);

  const toggle = (id: string, on: boolean) => {
    setEnabled((prev) => {
      const next = new Set(prev);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  };

  const toggleAll = () => {
    setEnabled(allEnabled ? new Set() : new Set(roles.map((role) => role.id)));
  };

  const defaultGrant = (profile: string): "read" | "write" =>
    profileOptions.find((p) => p.id === profile)?.defaultGrant === "write" ? "write" : "read";

  const startNew = () => {
    if (formOpen && form.mode === "new") {
      setFormOpen(false);
      setFormError("");
      return;
    }
    const profile = profileOptions[0]?.id ?? "explore";
    setForm({ mode: "new", id: "", name: "", profile, grant: defaultGrant(profile), description: "" });
    setFormError("");
    setFormOpen(true);
  };

  const switchTemplate = (id: string) => {
    const next = catalog.find((tpl) => tpl.id === id);
    if (!next || id === tmplId) return;
    setTmplId(next.id);
    setTmplDesc(next.description ?? "");
    setRoles(cloneRoles(next.roles));
    setEnabled(new Set(next.roles.filter((role) => !role.disabled).map((role) => role.id)));
    setFormOpen(false);
    setNewOpen(false);
    setFormError("");
    setNewError("");
  };

  const startNewTemplate = () => {
    if (newOpen) {
      setNewOpen(false);
      setNewError("");
      return;
    }
    setNewDraft({ id: "", description: "" });
    setNewError("");
    setNewOpen(true);
  };

  const createTemplate = () => {
    const id = newDraft.id.trim();
    if (!id) {
      setNewError(t("team.roles.error.id_required"));
      return;
    }
    if (!ROLE_ID.test(id)) {
      setNewError(t("team.roles.error.id_invalid"));
      return;
    }
    if (catalog.some((tpl) => tpl.id === id)) {
      setNewError(t("team.roles.error.template_exists"));
      return;
    }
    // The draft roster is what the new template starts from: the reader shaped
    // these roles, so a copy is a better blank slate than an empty template
    // (the kernel refuses a template with no roles anyway).
    setTmplId(id);
    setTmplDesc(newDraft.description.trim());
    setNewOpen(false);
    setNewError("");
  };

  const startEdit = (role: TeamRole) => {
    setForm({
      mode: "edit",
      originalId: role.id,
      id: role.id,
      name: role.name?.trim() || roleName(role),
      profile: role.profile,
      grant: roleIsWrite(role) ? "write" : "read",
      description: role.description?.trim() || "",
    });
    setFormError("");
    setFormOpen(true);
  };

  const cancelForm = () => {
    setFormOpen(false);
    setFormError("");
  };

  const saveForm = () => {
    const id = form.id.trim();
    const name = form.name.trim();
    const profile = form.profile.trim();
    if (!id) {
      setFormError(t("team.roles.error.id_required"));
      return;
    }
    if (!ROLE_ID.test(id)) {
      setFormError(t("team.roles.error.id_invalid"));
      return;
    }
    if (roles.some((role) => role.id === id && role.id !== form.originalId)) {
      setFormError(t("team.roles.error.id_duplicate"));
      return;
    }
    if (!name) {
      setFormError(t("team.roles.error.name_required"));
      return;
    }
    if (!profile) {
      setFormError(t("team.roles.error.profile_required"));
      return;
    }
    const updated: TeamRole = {
      id,
      name,
      description: form.description.trim() || undefined,
      profile,
      grant: form.grant,
    };
    const originalId = form.originalId;
    setRoles((prev) => {
      if (form.mode === "edit" && originalId) {
        return prev.map((role) => (role.id === originalId ? { ...role, ...updated, writes: form.grant === "write" ? role.writes : undefined } : role));
      }
      return [...prev, updated];
    });
    setEnabled((prev) => {
      const next = new Set(prev);
      if (form.mode === "edit" && originalId && originalId !== id) {
        trackRenamed(next, originalId, id);
      } else if (form.mode === "new") {
        next.add(id);
      }
      return next;
    });
    setFormOpen(false);
    setFormError("");
  };

  const removeRole = (id: string) => {
    setRoles((prev) => prev.filter((role) => role.id !== id));
    setEnabled((prev) => {
      const next = new Set(prev);
      next.delete(id);
      return next;
    });
    if (form.originalId === id) {
      setFormOpen(false);
      setFormError("");
    }
  };

  const saveTemplate = async () => {
    if (saving) return;
    setSaving(true);
    setSaveError("");
    const next: TeamTemplate = {
      id: tmplId,
      description: tmplDesc.trim() || undefined,
      roles: roles.map((role) => ({ ...role, disabled: !enabled.has(role.id) })),
    };
    try {
      await onSave(next);
    } catch (e) {
      setSaveError(t("team.roles.error.save_failed", { detail: reason(e) }));
    } finally {
      setSaving(false);
    }
  };

  return createPortal(
    <div ref={sheet} className="pickveil team-role-veil" role="dialog" aria-modal="true" aria-labelledby={titleId}>
      <form
        className="pickcard team-role-dialog" data-action="team.roles-save"
        onSubmit={(e) => { e.preventDefault(); void saveTemplate(); }}
      >
        <header>
          <div>
            <h2 id={titleId}>{t("team.roles.title")}</h2>
            <p>{t("team.roles.subtitle")}</p>
          </div>
          <button type="button" className="iconbtn" data-action="team.roles-close" aria-label={t("team.roles.close")} title={t("team.roles.close")} disabled={saving} onClick={onClose}>
            <StudioIcon name="close" />
          </button>
        </header>

        <div className="team-tpl-row">
          <label className="team-field team-tpl-pick">
            <span>{t("team.roles.template_label")}</span>
            <select data-action="team.roles-template" value={tmplId} disabled={saving} onChange={(e) => switchTemplate(e.target.value)}>
              {!catalog.some((tpl) => tpl.id === tmplId) && <option value={tmplId}>{tmplId}</option>}
              {catalog.map((tpl) => (
                <option key={tpl.id} value={tpl.id}>{tpl.id}</option>
              ))}
            </select>
          </label>
          <button type="button" className="act" data-weak="" data-action="team.roles-template-new" aria-expanded={newOpen} onClick={startNewTemplate} disabled={saving}>
            <StudioIcon name="plus" />{t("team.roles.template_new")}
          </button>
        </div>
        {newOpen && (
          <div
            className="team-role-form" data-testid="team-template-form" data-action="team.roles-form-key"
            onKeyDown={(e) => {
              if (e.key !== "Enter" || saving) return;
              if (e.target instanceof HTMLInputElement) {
                e.preventDefault();
                createTemplate();
              }
            }}
          >
            <h4>{t("team.roles.template_new")}</h4>
            <div className="team-role-form-grid">
              <label className="team-field">
                <span>{t("team.roles.template_id_label")}</span>
                <input
                  data-action="team.roles-field" value={newDraft.id} placeholder={t("team.roles.field_id_placeholder")}
                  spellCheck={false} disabled={saving}
                  onChange={(e) => setNewDraft({ ...newDraft, id: e.target.value })}
                />
              </label>
              <label className="team-field">
                <span>{t("team.roles.template_desc_label")}</span>
                <input
                  data-action="team.roles-field" value={newDraft.description} disabled={saving}
                  onChange={(e) => setNewDraft({ ...newDraft, description: e.target.value })}
                />
              </label>
            </div>
            {newError && <p className="team-role-error" role="alert">{newError}</p>}
            <div className="team-role-form-ft">
              <span className="hint">{t("team.roles.template_hint")}</span>
              <button type="button" className="act" data-weak="" data-action="team.roles-form-cancel" disabled={saving} onClick={() => { setNewOpen(false); setNewError(""); }}>
                {t("team.roles.form_cancel")}
              </button>
              <button type="button" className="act" data-primary="" data-action="team.roles-template-create" disabled={saving} onClick={createTemplate}>
                {t("team.roles.template_create")}
              </button>
            </div>
          </div>
        )}

        <div className="team-role-dialog-body">
          <section className="team-role-section">
            <div className="team-role-group">
              {t("team.roles.preset")} <i>{presetRoles.length}</i>
              <button type="button" className="act" data-weak="" data-action="team.roles-all" onClick={toggleAll} disabled={saving}>
                {allEnabled ? t("team.roles.clear_all") : t("team.roles.select_all")}
              </button>
            </div>
            <div className="team-role-grid">
              {presetRoles.map((role) => (
                <label key={role.id} className="team-role" data-on={enabled.has(role.id) ? "" : undefined}>
                  <input
                    type="checkbox" data-action="team.roles-toggle"
                    checked={enabled.has(role.id)}
                    disabled={saving}
                    aria-label={enabled.has(role.id)
                      ? t("team.roles.enabled_sr", { name: roleName(role) })
                      : t("team.roles.enable", { name: roleName(role) })}
                    onChange={(e) => toggle(role.id, e.target.checked)}
                  />
                  <span className="team-role-body">
                    <span className="team-role-line">
                      <b className="team-role-name">{roleName(role)}</b>
                      <code className="team-role-id">{role.id}</code>
                      <span className="team-role-tag" data-kind={roleIsWrite(role) ? "write" : undefined}>
                        {roleIsWrite(role) ? t("team.roles.writable") : t("team.roles.readonly")}
                      </span>
                    </span>
                    <span className="team-role-desc">{roleDescription(role)}</span>
                  </span>
                </label>
              ))}
            </div>
          </section>

          <section className="team-role-section">
            <div className="team-role-group">
              {t("team.roles.custom")} <i>{customRoles.length}</i>
              <button
                type="button" className="act" data-weak="" data-action="team.roles-new" aria-expanded={formOpen}
                onClick={startNew} disabled={saving}
              >
                <StudioIcon name="plus" />
                {t("team.roles.new")}
              </button>
            </div>
            {customRoles.length > 0 && (
              <div className="team-role-grid">
                {customRoles.map((role) => (
                  <div key={role.id} className="team-role" data-on={enabled.has(role.id) ? "" : undefined} data-custom="">
                    <input
                      id={`team-role-${role.id}`}
                      type="checkbox" data-action="team.roles-toggle"
                      checked={enabled.has(role.id)}
                      disabled={saving}
                      aria-label={enabled.has(role.id)
                        ? t("team.roles.enabled_sr", { name: roleName(role) })
                        : t("team.roles.enable", { name: roleName(role) })}
                      onChange={(e) => toggle(role.id, e.target.checked)}
                    />
                    <label className="team-role-body" htmlFor={`team-role-${role.id}`}>
                      <span className="team-role-line">
                        <b className="team-role-name">{roleName(role)}</b>
                        <code className="team-role-id">{role.id}</code>
                        <span className="team-role-tag" data-kind="custom">{t("team.roles.custom_tag")}</span>
                      </span>
                      <span className="team-role-desc">
                        {roleDescription(role) || t("team.roles.profile_note", { profile: profileLabel(role.profile, profiles) })}
                      </span>
                    </label>
                    <span className="team-role-actions">
                      <button
                        type="button" className="iconbtn" data-size="sm" data-action="team.roles-edit"
                        aria-label={t("team.roles.edit", { name: roleName(role) })} title={t("team.roles.edit", { name: roleName(role) })}
                        disabled={saving} onClick={() => startEdit(role)}
                      >
                        <StudioIcon name="edit" />
                      </button>
                      <button
                        type="button" className="iconbtn" data-size="sm" data-danger="" data-action="team.roles-delete"
                        aria-label={t("team.roles.delete", { name: roleName(role) })} title={t("team.roles.delete", { name: roleName(role) })}
                        disabled={saving} onClick={() => removeRole(role.id)}
                      >
                        <StudioIcon name="trash" />
                      </button>
                    </span>
                  </div>
                ))}
              </div>
            )}

            {formOpen && (
              <div
                className="team-role-form" data-testid="team-role-form" data-action="team.roles-form-key"
                onKeyDown={(e) => {
                  if (e.key !== "Enter" || saving) return;
                  if (e.target instanceof HTMLInputElement) {
                    e.preventDefault();
                    saveForm();
                  }
                }}
              >
                <h4>{form.mode === "edit" ? t("team.roles.form_edit") : t("team.roles.form_new")}</h4>
                <div className="team-role-form-grid">
                  <label className="team-field">
                    <span>{t("team.roles.field_id")}</span>
                    <input
                      data-action="team.roles-field" value={form.id} placeholder={t("team.roles.field_id_placeholder")}
                      spellCheck={false} disabled={saving}
                      onChange={(e) => setForm({ ...form, id: e.target.value })}
                    />
                  </label>
                  <label className="team-field">
                    <span>{t("team.roles.field_name")}</span>
                    <input
                      data-action="team.roles-field" value={form.name} placeholder={t("team.roles.field_name_placeholder")}
                      disabled={saving}
                      onChange={(e) => setForm({ ...form, name: e.target.value })}
                    />
                  </label>
                  <label className="team-field">
                    <span>{t("team.roles.field_profile")}</span>
                    <select
                      data-action="team.roles-field" value={form.profile} disabled={saving}
                      onChange={(e) => {
                        const profile = e.target.value;
                        setForm({ ...form, profile, grant: defaultGrant(profile) });
                      }}
                    >
                      {profileOptions.map((profile) => (
                        <option key={profile.id} value={profile.id}>
                          {profileLabel(profile.id, profileOptions)}（{profile.id}）
                        </option>
                      ))}
                    </select>
                  </label>
                  <div className="team-field">
                    <span>{t("team.roles.field_grant")}</span>
                    <div className="seg" role="group" aria-label={t("team.roles.field_grant")}>
                      <button
                        type="button" data-action="team.roles-grant" aria-pressed={form.grant !== "write"} disabled={saving}
                        onClick={() => setForm({ ...form, grant: "read" })}
                      >
                        {t("team.roles.readonly")}
                      </button>
                      <button
                        type="button" data-action="team.roles-grant" aria-pressed={form.grant === "write"} disabled={saving}
                        onClick={() => setForm({ ...form, grant: "write" })}
                      >
                        {t("team.roles.writable")}
                      </button>
                    </div>
                  </div>
                </div>
                <label className="team-field">
                  <span>{t("team.roles.field_description")}</span>
                  <input
                    data-action="team.roles-field" value={form.description} placeholder={t("team.roles.field_description_placeholder")}
                    disabled={saving}
                    onChange={(e) => setForm({ ...form, description: e.target.value })}
                  />
                </label>
                {formError && <p className="team-role-error" role="alert">{formError}</p>}
                <div className="team-role-form-ft">
                  <span className="hint">{t("team.roles.form_hint")}</span>
                  <button type="button" className="act" data-weak="" data-action="team.roles-form-cancel" disabled={saving} onClick={cancelForm}>
                    {t("team.roles.form_cancel")}
                  </button>
                  <button type="submit" className="act" data-primary="" data-action="team.roles-form-save" disabled={saving} onClick={(e) => { e.preventDefault(); saveForm(); }}>
                    {t("team.roles.form_save")}
                  </button>
                </div>
              </div>
            )}
          </section>
        </div>

        {saveError && <p className="team-role-error" role="alert">{saveError}</p>}
        <footer>
          <span className="hint">
            {t("team.roles.footer_count", { on: enabledCount, total: roles.length })}
          </span>
          <button type="button" className="btn" data-weak="" data-action="team.roles-cancel" disabled={saving} onClick={onClose}>
            {t("team.roles.cancel")}
          </button>
          <button type="submit" className="btn" data-primary="" disabled={saving}>
            {saving ? t("team.roles.saving") : t("team.roles.save")}
          </button>
        </footer>
      </form>
    </div>,
    document.body,
  );
}

function trackRenamed(set: Set<string>, from: string, to: string) {
  if (!set.has(from)) return;
  set.delete(from);
  set.add(to);
}
