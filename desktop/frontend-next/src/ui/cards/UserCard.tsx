import { createElement, useEffect, useMemo, useRef, useState } from "react";
import type { AgentPort, Checkpoint, RewindPlan, RewindResult, RewindScope } from "../../port/port";
import type { Item } from "../../state/session";
import { RewindControl } from "./RewindControl";
import { SkillPinView } from "./SkillPinView";
import { parseSkillPin } from "./skillpin";
import { CopyButton } from "../CopyButton";
import { reason } from "../../i18n/kernel";
import { t } from "../../i18n";
import { clock } from "../../i18n/format";
import { StudioIcon } from "../StudioIcon";
import { messageSource } from "../source";
import { useSendShortcut } from "../../state/prefs";
import { sendAria, sendHint, sendsOnKey } from "../sendkey";
import { useIme } from "../ime";
import { touchKeyboard } from "../touchKeyboard";
import { useFitHeight } from "../fitHeight";
import { useViewer } from "../../state/viewer";
import { ImagePreview } from "../ImagePreview";
import { parseMessageRefs, type MessageRef, type RefSource } from "../refdisplay";
import { fileAppearance } from "../document/FileTypeIcon";
import { glyphTone } from "../composerChips";
import type { LocalRefs } from "../Markdown";

function SavedImage({ path, src }: { path: string; src: string }) {
  const [failed, setFailed] = useState(false);
  const name = path.split("/").at(-1) ?? path;
  return <div className="user-image">
    {failed ? <span>{t("chat.image_unavailable")}</span> : <ImagePreview src={src} name={name} className="user-image-trigger">
      <img src={src} alt={name} loading="lazy" width={240} height={160} onError={() => setFailed(true)} />
    </ImagePreview>}
  </div>;
}

function sourceLabel(source: RefSource): string {
  switch (source) {
    case "external": return t("chat.reference_external");
    case "workspace": return t("chat.reference_workspace");
    case "attachment": return t("chat.reference_attachment");
    case "session": return t("chat.reference_session");
  }
}

// What the message referenced, drawn as the documents themselves rather than
// the opaque @token the kernel resolved into the turn.
function UserRefs({ refs, files }: { refs: MessageRef[]; files?: LocalRefs }) {
  return (
    <div className="user-refs" role="group" aria-label={t("chat.referenced_documents")}>
      {refs.map((ref) => {
        const session = ref.kind === "session";
        const appearance = session || ref.kind === "folder" ? null : fileAppearance(ref.path);
        const open = session || ref.kind === "folder" ? null : files?.reference?.(ref.token) ?? null;
        const badge = appearance?.badge ?? (!session && ref.kind !== "folder" && ref.name.includes(".") ? ref.name.split(".").at(-1)!.toUpperCase() : "");
        const name = session ? sourceLabel(ref.source) : ref.name;
        const meta = session ? ref.name : [badge, sourceLabel(ref.source)].filter(Boolean).join(" · ");
        const icon = session
          ? <StudioIcon name="history" />
          : ref.kind === "folder"
            ? <StudioIcon name="folder" />
            : createElement(appearance!.icon, { size: 15, strokeWidth: 1.8 });
        const body = (
          <>
            <span className="user-ref-icon" aria-hidden="true" style={appearance ? glyphTone(appearance.tone) : undefined}>{icon}</span>
            <span className="user-ref-info">
              <span className="user-ref-name">{name}</span>
              {meta && <span className="user-ref-meta">{meta}</span>}
            </span>
          </>
        );
        return open ? (
          <button type="button" className="user-ref" key={ref.token} title={ref.path} aria-label={t("chat.open_reference", { name })} onClick={open}>{body}</button>
        ) : (
          <span className="user-ref" key={ref.token} title={ref.path}>{body}</span>
        );
      })}
    </div>
  );
}

export function UserCard({
  item,
  port,
  cp,
  files,
  onResend,
  onWithdraw,
  onPrepareRewind,
  onCommitRewind,
}: {
  item: Extract<Item, { t: "user" }>;
  port?: Pick<AgentPort, "workspaceImageURL">;
  cp?: Checkpoint;
  files?: LocalRefs;
  onResend?: (turn: number, text: string) => Promise<void>;
  onWithdraw?: (itemId: string) => void | Promise<void>;
  onPrepareRewind?: (turn: number, scope: RewindScope) => Promise<RewindPlan>;
  onCommitRewind?: (planId: string, text?: string) => Promise<RewindResult>;
}) {
  // A rewind needs a turn the kernel claimed, and a queued line has not
  // happened yet — there is nothing behind it to take back.
  const shortcut = useSendShortcut();
  const ime = useIme();
  const editable = !!onResend && !!cp && !item.pending;
  const [draft, setDraft] = useState<string | null>(null);
  const [sending, setSending] = useState(false);
  const [failed, setFailed] = useState("");
  const box = useRef<HTMLTextAreaElement>(null);
  const source = messageSource(item.via, useViewer());
  const reopen = editable && draft === null;
  const rewind = !!(cp && onPrepareRewind && onCommitRewind);
  const pin = useMemo(() => parseSkillPin(item.text), [item.text]);
  const images = useMemo(() => [...new Set((item.attachments ?? []).map((a) => a.path))], [item.attachments]);
  // What the person referenced is read off the same @tokens the kernel
  // resolved, so the bubble draws the documents rather than the raw paths.
  const parsed = useMemo(() => parseMessageRefs(item.text), [item.text]);
  const refs = useMemo(
    () => parsed.refs.filter((r) => !(r.kind === "image" && r.source === "attachment" && images.includes(r.path))),
    [parsed, images],
  );

  useEffect(() => {
    const el = box.current;
    if (draft === null || !el) return;
    el.focus();
    el.setSelectionRange(el.value.length, el.value.length);
  }, [draft === null]);

  useFitHeight(box, draft ?? "");

  const resend = () => {
    const text = (draft ?? "").trim();
    if (!editable || !text || sending) return;
    setSending(true);
    setFailed("");
    onResend!(cp!.turn, text)
      .then(() => setDraft(null))
      .catch((e) => setFailed(reason(e)))
      .finally(() => setSending(false));
  };

  if (item.pending && item.queued === "steer" && item.itemId && onWithdraw) {
    const itemId = item.itemId;
    return (
      <div className="steerwait" data-pending="">
        <div className="sw-hd">
          {t("composer.steer_waiting")}
          <button type="button" className="sw-undo" data-action="steer.withdraw" data-target={itemId} onClick={() => void onWithdraw(itemId)}>
            {t("composer.withdraw")}
          </button>
        </div>
        <div className="sw-txt" dir="auto">{item.text}</div>
      </div>
    );
  }

  return (
    <div className="call" data-k="me" data-pending={item.pending ? "" : undefined}>
      <div className="g">
        <span className="sym"><StudioIcon name="user" /><span className="sr-only">{t("chat.you")}</span></span>
      </div>
      <div className="c">
        {(item.steer || source) && <div className="hl user-hl">
          {/* It reached the model inside a turn already running, which is why
              there is no checkpoint on this row to rewind to. */}
          {item.steer && <span className="steermark">{t("common.steer")}</span>}
          {source && <span className="viamark">{source}</span>}
        </div>}
        <div className="out">
          {draft === null ? (
            <>
              {refs.length > 0 && <UserRefs refs={refs} files={files} />}
              {port && images.length > 0 && <div className="user-images">{images.map((path) => {
                const src = port.workspaceImageURL(path);
                return <SavedImage key={src} path={path} src={src} />;
              })}</div>}
              {pin ? <SkillPinView pin={pin} /> : parsed.text ? <div className="txt" dir="auto">{parsed.text}</div> : null}
            </>
          ) : (
            <div className="reask">
              <textarea
                ref={box}
                dir="auto"
                data-action-change="turn.edit"
                data-action-keydown="turn.resend"
                data-target={item.id}
                value={draft}
                rows={1}
                readOnly={sending}
                {...ime.handlers}
                aria-keyshortcuts={sendAria(shortcut, touchKeyboard())}
                title={sendHint(shortcut, false, touchKeyboard())}
                aria-label={t("chat.rewrite_this_message")}
                onChange={(ev) => setDraft(ev.target.value)}
                onKeyDown={(ev) => {
                  if (ime.isIme(ev.nativeEvent)) {
                    if (ev.key === "Enter") ev.preventDefault();
                    if (ev.key === "Escape") ev.stopPropagation();
                    return;
                  }
                  if (ev.key === "Escape") {
                    ev.preventDefault();
                    ev.stopPropagation();
                    setDraft(null);
                  } else if (sendsOnKey(ev, shortcut, touchKeyboard())) {
                    ev.preventDefault();
                    resend();
                  }
                }}
              />
              {failed && <div className="txt bad">{failed}</div>}
              <div className="reask-ft">
                <button
                  className="btn"
                  data-action="turn.resend"
                  data-target={item.id}
                  disabled={sending || !draft.trim()}
                  onClick={resend}
                >
                  {sending ? t("chat.sending") : t("chat.send_the_edit")}
                </button>
                <button className="dismiss" data-action="turn.edit" data-value="cancel" onClick={() => setDraft(null)}>
                  {t("common.cancel")}
                </button>
                <span className="hint">{t("chat.everything_after_this_turn_is")}</span>
              </div>
            </div>
          )}
        </div>
        <div className="user-acts">
          {item.at && <time className="user-time" dateTime={new Date(item.at).toISOString()} title={new Date(item.at).toLocaleString()}>{clock(item.at)}</time>}
          <CopyButton text={item.text} iconOnly showFeedback label={t("common.copy")} />
          {reopen && (
            <button type="button" className="reask-open" data-action="turn.edit" data-target={item.id}
              title={t("chat.rewrite_this_message_and_send")} aria-label={t("chat.rewrite")}
              onClick={() => setDraft(item.text)}>
              <StudioIcon name="edit" />
            </button>
          )}
          {rewind && (
            <RewindControl cp={cp!} compact onPrepare={onPrepareRewind!} onCommit={(planId) => onCommitRewind!(planId, item.text)} />
          )}
        </div>
      </div>
    </div>
  );
}
