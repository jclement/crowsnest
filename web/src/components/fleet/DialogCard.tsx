// DialogCard: answers a terminal dialog from the browser (DESIGN.md section 8.2). A permission
// prompt is read off the screen (lib/promptParse) and shown as one: the tool, the command or diff
// in a code block, any hook or guard note, the question, and one button per numbered option, the
// plain yes-this-once as the primary one (Jeff, 2026-12-09: "Permission prompts should be nicer").
// The raw screen stays one tap away, and is shown instead whenever the screen does not read
// surely. A press sends the option's digit bound to the hash of the screen it was rendered from. If the
// screen changed meanwhile the server answers 409 CONFLICT, nothing is sent, and the card shows
// the new screen with a note to check it again. Options that widen permissions or destroy work
// carry a warning badge: the server's own `warning` on the option, or a match in lib/dialog.ts
// (whichever fires); risky phrases elsewhere in the dialog are shown above the options. A form
// (several questions, or a multi-select list) gets "open terminal" only.
//
// The folder-trust question (DESIGN.md 8.2.1) gets its own card: the agent and the folder named,
// what trusting means, and two buttons, Trust and Don't trust, whatever shape the agent drew its
// menu in (Claude's arrow list, Codex's numbered one); the screen is one tap away. Every answer
// is checked: the server watches the screen and says whether the dialog went (`dialog_gone`), and
// a card whose answer did not take says so instead of a success.
//
// agy's own permission prompt (DESIGN.md 20.2) gets its own card too: allow once and deny only.
// The option that widens agy's permissions is named and left to the terminal.
import { AlertTriangle, FolderLock, MessageSquareWarning, RefreshCw, ShieldAlert, SquareTerminal } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { ApiError } from "../../lib/api";
import { cn } from "../../lib/cn";
import { trustEngineNames, trustRefusals } from "../../lib/decision";
import { riskReason } from "../../lib/dialog";
import { cleanOptionLabel, parsePrompt, safeYesIndex, type ParsedPrompt } from "../../lib/promptParse";
import { useSendKeys } from "../../lib/queries";
import type { AgentScreen, AgyPrompt, DialogOption, KeysResponse, TrustPrompt } from "../../lib/types";
import { Banner } from "../ui/Banner";
import { Button } from "../ui/Button";
import { Card } from "../ui/Card";
import { Chip } from "../ui/Chip";
import { useToast } from "../ui/toast-context";

interface DialogCardProps {
  /** The agent's pane id: the API target for the key press. */
  target: string;
  agentName: string;
  screen: AgentScreen;
  onOpenTerminal: () => void;
}

export function DialogCard({ target, agentName, screen, onOpenTerminal }: DialogCardProps) {
  const sendKeys = useSendKeys(target);
  const toast = useToast();
  const [conflict, setConflict] = useState(false);
  const [stillUp, setStillUp] = useState(false);
  const dialog = screen.dialog;

  const press = (option: DialogOption, success?: string) => {
    setConflict(false);
    setStillUp(false);
    // mutateAsync, not mutate's own callbacks: the hook refetches the fleet before those run, and
    // an answered dialog leaves the fleet's needs-you list, which unmounts this card, and React
    // Query drops the callbacks of an unmounted caller. The confirmation was lost every time the
    // dialog cleared quickly (found by the M9 fixtures run). A promise settles regardless.
    const keys = option.keys && option.keys.length > 0 ? option.keys : [option.key];
    sendKeys.mutateAsync({ keys, screen_hash: screen.screen_hash }).then(
      (result: KeysResponse) => {
        if (result.dialog_gone === false) {
          setStillUp(true);
          toast.show({ tone: "warning", title: `${agentName} is still asking`, description: "The answer was sent, but the same question is still on its screen. Check it here, or open the terminal." });
          return;
        }
        toast.show({ tone: "success", title: success ?? (option.key ? `Sent “${option.key}” to ${agentName}` : `Answered ${agentName}`), description: option.label });
      },
      (error: unknown) => {
        if (error instanceof ApiError && error.status === 409) {
          setConflict(true);
          return;
        }
        toast.show({ tone: "danger", title: "Answer not sent", description: error instanceof Error ? error.message : String(error) });
      },
    );
  };

  if (dialog.present && dialog.agy) {
    return (
      <AgyCard
        agy={dialog.agy}
        agentName={agentName}
        screen={screen}
        pending={sendKeys.isPending}
        conflict={conflict}
        stillUp={stillUp}
        onPress={press}
        onOpenTerminal={onOpenTerminal}
      />
    );
  }

  if (dialog.present && dialog.trust) {
    return (
      <TrustCard
        trust={dialog.trust}
        agentName={agentName}
        screen={screen}
        pending={sendKeys.isPending}
        conflict={conflict}
        stillUp={stillUp}
        onPress={press}
        onOpenTerminal={onOpenTerminal}
      />
    );
  }

  // A permission prompt read off the screen: tool, call, notes, question (lib/promptParse). When
  // the screen does not read surely, the card shows the raw screen instead, as it always did.
  const parsed = dialog.present && !dialog.form && dialog.options.length > 0 ? parsePrompt(screen.text, dialog.options.length) : null;

  return (
    <Card
      aria-label={`Dialog from ${agentName}`}
      tone="danger"
      bodyClassName="flex min-w-0 flex-col gap-3 p-3 md:p-4"
      title={
        <>
          <MessageSquareWarning className="h-4 w-4 shrink-0 text-danger" aria-hidden />
          <span className="truncate">{agentName} is asking</span>
        </>
      }
      actions={
        <Button compact variant="ghost" icon={SquareTerminal} onClick={onOpenTerminal}>
          Open terminal
        </Button>
      }
    >
      {conflict && <ConflictBanner />}
      {stillUp && <StillUpBanner />}
      {parsed ? <PromptBody prompt={parsed} /> : <ScreenText text={screen.text} />}
      {dialog.present && dialog.warnings.length > 0 && (
        <Banner tone="warning" icon={AlertTriangle} className="rounded">
          This dialog mentions something risky: {dialog.warnings.join(", ")}.
        </Banner>
      )}
      {!dialog.present ? (
        <p className="text-xs text-muted">
          The agent is blocked, but no numbered options were recognised on its screen. Answer it in the terminal.
        </p>
      ) : dialog.form ? (
        <Banner tone="info" className="rounded">
          This is a form with several questions. Answer it in the terminal.
        </Banner>
      ) : (
        <OptionList
          options={dialog.options}
          // A recommended answer only when the prompt was read and nothing in it is risky (rm -rf,
          // a force push): on the raw fallback, or a risky call, every option is plain.
          recommend={!!parsed && riskReason([parsed.code, parsed.description, ...parsed.notes].join("\n")) === null}
          disabled={sendKeys.isPending}
          onPress={press}
        />
      )}
      {parsed && (
        <details className="text-2xs text-muted">
          <summary className="inline-flex min-h-11 cursor-pointer select-none items-center md:min-h-0">Show raw screen</summary>
          <ScreenText text={screen.text} className="mt-1.5" />
        </details>
      )}
    </Card>
  );
}

/** The prompt as read: tool and file, the call in a code block, notes, description, question. */
function PromptBody({ prompt }: { prompt: ParsedPrompt }) {
  return (
    <div className="flex min-w-0 flex-col gap-2.5">
      <div className="flex min-w-0 flex-wrap items-center gap-1.5">
        <Chip mono tone="accent" title={prompt.heading || undefined}>
          {prompt.tool}
        </Chip>
        {prompt.file && <code className="min-w-0 break-all font-mono text-xs text-heading">{prompt.file}</code>}
      </div>
      {prompt.code && <PromptCode code={prompt.code} kind={prompt.codeKind} />}
      {prompt.description && <p className="text-xs text-body">{prompt.description}</p>}
      {prompt.notes.map((note, index) => (
        <Banner key={index} tone="warning" icon={ShieldAlert} className="rounded py-1.5">
          <span className="break-words">{note}</span>
        </Banner>
      ))}
      <p className="text-sm font-medium text-heading">{prompt.question}</p>
    </div>
  );
}

/** The command (wrapped) or the diff (scrolls sideways inside its own box, never the card). */
function PromptCode({ code, kind }: { code: string; kind: ParsedPrompt["codeKind"] }) {
  const label = kind === "diff" ? "Diff" : kind === "command" ? "Command" : "Call";
  if (kind === "diff") {
    return (
      <pre aria-label={label} tabIndex={0} className="max-h-72 overflow-auto rounded border border-border bg-surface-sunken py-1.5 font-mono text-2xs leading-snug">
        {code.split("\n").map((line, index) => {
          const sign = /^\s*\d+\s*([-+])/.exec(line)?.[1];
          return (
            <span
              key={index}
              className={cn("block min-w-max px-2.5", sign === "+" ? "bg-success/10 text-success" : sign === "-" ? "bg-danger/10 text-danger" : "text-body")}
            >
              {line || " "}
            </span>
          );
        })}
      </pre>
    );
  }
  return (
    <pre
      aria-label={label}
      tabIndex={0}
      className="max-h-72 overflow-auto whitespace-pre-wrap break-words rounded border border-border bg-surface-sunken px-2.5 py-2 font-mono text-xs leading-snug text-heading [overflow-wrap:anywhere]"
    >
      {code}
    </pre>
  );
}

/**
 * One button per option. When `recommend` is set, the plain "yes, this once" is the primary
 * button. An option that widens permissions or destroys work is outlined in warning and badged;
 * the rest are plain. The digit the terminal takes is a small hint at the right.
 */
function OptionList({
  options,
  recommend,
  disabled,
  onPress,
}: {
  options: DialogOption[];
  recommend: boolean;
  disabled: boolean;
  onPress: (option: DialogOption) => void;
}) {
  const riskOf = (option: DialogOption) => riskReason(option.label) ?? option.warning ?? null;
  const primary = !recommend ? -1 : safeYesIndex(
    options.map((option) => option.label),
    (label) => riskOf(options.find((option) => option.label === label)!) !== null,
  );
  return (
    <ul aria-label="Options" className="flex flex-col gap-2">
      {options.map((option, index) => (
        <li key={option.key || option.label}>
          <OptionButton option={option} risk={riskOf(option)} primary={index === primary} disabled={disabled} onPress={() => onPress(option)} />
        </li>
      ))}
    </ul>
  );
}

function ConflictBanner() {
  return (
    <Banner tone="warning" icon={RefreshCw} className="rounded">
      The screen changed before your answer arrived, so nothing was sent. This is the new screen: check it and answer again.
    </Banner>
  );
}

function StillUpBanner() {
  return (
    <Banner tone="warning" icon={AlertTriangle} className="rounded">
      Your answer was sent, but the same question is still on the agent&apos;s screen a few seconds later. Look at the screen
      below; if it has not moved, answer in the terminal.
    </Banner>
  );
}

interface AgyCardProps {
  agy: AgyPrompt;
  agentName: string;
  screen: AgentScreen;
  pending: boolean;
  conflict: boolean;
  stillUp: boolean;
  onPress: (option: DialogOption, success?: string) => void;
  onOpenTerminal: () => void;
}

/**
 * agy's own permission prompt (DESIGN.md 20.2): what it asks, about what and why, and the two
 * answers the browser may give: allow this once, or deny. The option that widens agy's permissions
 * ("always allow non-workspace access") is named and sent to the terminal, never offered here;
 * the server refuses it anyway. When crowsnest could not read the screen surely, nothing is offered.
 */
function AgyCard({ agy, agentName, screen, pending, conflict, stillUp, onPress, onOpenTerminal }: AgyCardProps) {
  const { allow, deny } = agy;
  return (
    <Card
      aria-label={`agy's prompt for ${agentName}`}
      tone="danger"
      bodyClassName="flex flex-col gap-3 p-3"
      title={
        <>
          <MessageSquareWarning className="h-4 w-4 text-danger" aria-hidden />
          <span className="truncate">
            {agentName}: {agy.question}
          </span>
        </>
      }
      actions={
        <Button compact variant="ghost" icon={SquareTerminal} onClick={onOpenTerminal}>
          Open terminal
        </Button>
      }
    >
      {conflict && <ConflictBanner />}
      {stillUp && <StillUpBanner />}
      {(agy.action || agy.subject) && (
        <div className="flex flex-col gap-1">
          {agy.action && <span className="text-2xs font-medium uppercase tracking-wide text-muted">{agy.action}</span>}
          {agy.subject && <code className="break-all rounded bg-surface-sunken px-2 py-1 font-mono text-xs text-heading">{agy.subject}</code>}
        </div>
      )}
      {agy.reason && <p className="text-xs text-body">agy asks because: {agy.reason}.</p>}
      {allow && deny ? (
        <>
          <div className="flex flex-col gap-1.5 sm:flex-row">
            <Button variant="primary" disabled={pending} onClick={() => onPress(allow, `${agentName} may go ahead, this once`)} className="sm:flex-1">
              {allow.label}
            </Button>
            <Button variant="ghost" disabled={pending} onClick={() => onPress(deny, `${agentName} was told no`)} className="sm:flex-1">
              {deny.label}
            </Button>
          </div>
          <p className="text-2xs text-muted">
            Allow once answers this request only; agy asks again next time. Deny stops agy&apos;s turn: the job waits until you send it a
            message.
          </p>
        </>
      ) : (
        <Banner tone="info" className="rounded">
          crowsnest could not read this prompt surely enough to answer it from here. Answer it in the terminal.
        </Banner>
      )}
      {agy.withheld.length > 0 && (
        <Banner tone="warning" icon={AlertTriangle} className="rounded">
          “{agy.withheld.join("”, “")}” widens agy&apos;s permissions for the rest of its session, so it is not offered here. If you
          want it, give it in the terminal.
        </Banner>
      )}
      <details className="text-2xs text-muted">
        <summary className="cursor-pointer select-none">The screen, as {agentName} shows it</summary>
        <ScreenText text={screen.text} className="mt-1.5" />
      </details>
    </Card>
  );
}

interface TrustCardProps {
  trust: TrustPrompt;
  agentName: string;
  screen: AgentScreen;
  pending: boolean;
  conflict: boolean;
  stillUp: boolean;
  onPress: (option: DialogOption, success?: string) => void;
  onOpenTerminal: () => void;
}

/** The folder-trust question as a decision: who asks, about which folder, what yes means. */
function TrustCard({ trust, agentName, screen, pending, conflict, stillUp, onPress, onOpenTerminal }: TrustCardProps) {
  const engine = trustEngineNames[trust.engine];
  const folder = trust.folder || "its working folder";
  const refusal = trustRefusals[trust.engine];
  return (
    <Card
      aria-label={`Folder trust for ${agentName}`}
      tone="danger"
      bodyClassName="flex flex-col gap-3 p-3"
      title={
        <>
          <FolderLock className="h-4 w-4 text-danger" aria-hidden />
          <span className="truncate">{agentName} asks to trust a folder</span>
        </>
      }
      actions={
        <Button compact variant="ghost" icon={SquareTerminal} onClick={onOpenTerminal}>
          Open terminal
        </Button>
      }
    >
      {conflict && <ConflictBanner />}
      {stillUp && <StillUpBanner />}
      <div className="flex flex-col gap-1">
        <span className="text-2xs font-medium uppercase tracking-wide text-muted">{engine} will work in</span>
        <code className="break-all rounded bg-surface-sunken px-2 py-1 font-mono text-xs text-heading">{folder}</code>
      </div>
      <p className="text-xs text-body">
        Trusting lets {engine} read, edit and run files in this folder, and lets the folder&apos;s own agent settings and
        hooks run. Crowsnest&apos;s guard and approvals still apply. Trust it if you know what is in it: your own
        repository, or one your team works in. {engine} remembers the answer for this folder; trusting a project&apos;s own folder
        (its page offers it) spares every job worktree made from it this question.
      </p>
      <div className="flex flex-col gap-1.5 sm:flex-row">
        <Button variant="primary" disabled={pending} onClick={() => onPress(trust.allow, `${agentName} may work in ${folder}`)} className="sm:flex-1">
          Trust this folder
        </Button>
        <Button variant="ghost" disabled={pending} onClick={() => onPress(trust.deny, `${agentName} was told not to trust ${folder}`)} className="sm:flex-1">
          Don&apos;t trust
        </Button>
      </div>
      <p className="text-2xs text-muted">Don&apos;t trust: {refusal}</p>
      <details className="text-2xs text-muted">
        <summary className="cursor-pointer select-none">The screen, as {agentName} shows it</summary>
        <ScreenText text={screen.text} className="mt-1.5" />
      </details>
    </Card>
  );
}

function OptionButton({
  option,
  risk,
  primary,
  disabled,
  onPress,
}: {
  option: DialogOption;
  risk: string | null;
  primary: boolean;
  disabled: boolean;
  onPress: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onPress}
      disabled={disabled}
      title={option.label}
      className={cn(
        "flex min-h-11 w-full items-center gap-2.5 rounded border px-3 py-2 text-left text-sm transition-colors disabled:opacity-50 md:min-h-9 md:text-xs",
        primary
          ? "border-transparent bg-accent font-medium text-accent-fg hover:brightness-110"
          : risk
            ? "border-warning/60 bg-warning/5 text-heading hover:bg-warning/10"
            : "border-border-strong bg-surface text-heading hover:border-accent hover:bg-hover",
      )}
    >
      <span className="min-w-0 flex-1 break-words">{cleanOptionLabel(option.label)}</span>
      {risk && (
        <Chip tone="warning" title={risk} className="shrink-0">
          <AlertTriangle className="h-3 w-3" aria-hidden />
          <span>Risky</span>
          <span className="sr-only">: {risk}</span>
        </Chip>
      )}
      {option.key && (
        <kbd
          title={`Key ${option.key} in the terminal`}
          className={cn(
            "inline-flex h-5 min-w-5 shrink-0 items-center justify-center rounded border px-1 font-mono text-2xs",
            primary ? "border-accent-fg/40 text-accent-fg/90" : "border-border-strong bg-surface-sunken text-muted",
          )}
        >
          {option.key}
        </kbd>
      )}
    </button>
  );
}

/** The screen, verbatim, scrolled to its bottom (where dialogs are). */
export function ScreenText({ text, className }: { text: string; className?: string }) {
  const ref = useRef<HTMLPreElement>(null);
  useEffect(() => {
    if (ref.current) ref.current.scrollTop = ref.current.scrollHeight;
  }, [text]);
  return (
    <pre
      ref={ref}
      aria-label="Screen text"
      // Focusable so a keyboard can scroll it (axe: scrollable-region-focusable, M9).
      tabIndex={0}
      className={cn(
        "max-h-72 overflow-auto rounded border border-border bg-surface-sunken p-2.5 font-mono text-2xs leading-tight text-heading",
        className,
      )}
    >
      {text}
    </pre>
  );
}
