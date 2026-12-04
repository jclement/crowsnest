// Settings → Account, a section of the Settings view: who is signed in and where that login comes
// from, changing the password (it needs the current one and signs every other browser out), and
// the instance name and its highlight colour. A login set by --username/CROWSNEST_PASSWORD, or a name set by --name, is
// managed outside crowsnest and shown read-only with where to change it.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { ApiError, endpoints, queryKeys, type Account } from "../../lib/api";
import {
  defaultCustomColor,
  highlightSwatches,
  isHighlightColor,
  textOn,
} from "../../lib/highlight";
import { passwordStrength } from "../../lib/password";
import { StrengthMeter } from "../../routes/SetupForm";
import { Button } from "../ui/Button";
import { Chip } from "../ui/Chip";
import { useToast } from "../ui/toast-context";

const inputClass =
  "h-11 w-full rounded border border-border bg-surface px-3 text-sm font-normal text-heading md:h-9";
const labelClass = "flex flex-col gap-1 text-xs font-medium text-heading";

/** The account section: loads the account, then its body. */
export function AccountSection() {
  const account = useQuery({
    queryKey: queryKeys.account,
    queryFn: endpoints.account,
  });
  return (
    <div className="flex flex-col gap-5">
      {account.isPending && <p className="text-xs text-muted">Loading…</p>}
      {account.isError && (
        <p className="text-xs text-danger">
          Could not load the account. {(account.error as Error).message}
        </p>
      )}
      {account.data && <AccountBody account={account.data} />}
    </div>
  );
}

const sourceLabels: Record<Account["source"], string> = {
  database: "Chosen at setup",
  config: "Managed outside crowsnest",
  none: "Login off",
};

export function AccountBody({ account }: { account: Account }) {
  return (
    <>
      <section className="flex flex-col gap-1">
        <h3 className="text-2xs uppercase tracking-wide text-muted">Login</h3>
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-sm font-medium text-heading">
            {account.source === "none"
              ? "Nobody (--no-auth)"
              : account.username}
          </span>
          <Chip>{sourceLabels[account.source]}</Chip>
        </div>
      </section>
      <section className="flex flex-col gap-2">
        <h3 className="text-2xs uppercase tracking-wide text-muted">
          Password
        </h3>
        {account.source === "database" && (
          <PasswordForm
            username={account.username}
            minLength={account.min_password_length}
          />
        )}
        {account.source === "config" && (
          <p className="text-xs text-muted">
            This login is set by <code>--username</code> and{" "}
            <code>CROWSNEST_PASSWORD</code> (or a password file). Change it
            there and restart crowsnest.
          </p>
        )}
        {account.source === "none" && (
          <p className="text-xs text-muted">
            Crowsnest runs with --no-auth, so there is no password.
          </p>
        )}
      </section>
      <section className="flex flex-col gap-2">
        <h3 className="text-2xs uppercase tracking-wide text-muted">
          Instance name
        </h3>
        <NameForm account={account} />
      </section>
      <section className="flex flex-col gap-2">
        <h3 className="text-2xs uppercase tracking-wide text-muted">
          Highlight colour
        </h3>
        <ColorForm account={account} />
      </section>
    </>
  );
}

function PasswordForm({
  username,
  minLength,
}: {
  username: string;
  minLength: number;
}) {
  const toast = useToast();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState<string | null>(null);
  const change = useMutation({
    mutationFn: () => endpoints.changePassword(current, next),
  });
  const strength = passwordStrength(next, username, minLength);
  const mismatch = confirm !== "" && confirm !== next;
  const ready =
    current !== "" &&
    strength.strength !== "short" &&
    confirm === next &&
    !change.isPending;

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!ready) return;
    setError(null);
    // mutateAsync(...).then, not mutate's callbacks (DESIGN.md decision 51).
    change
      .mutateAsync()
      .then(() => {
        setCurrent("");
        setNext("");
        setConfirm("");
        toast.show({
          tone: "success",
          title: "Password changed",
          description: "Every other browser is signed out.",
        });
      })
      .catch((caught: unknown) => {
        setError(
          caught instanceof ApiError
            ? caught.message
            : "Could not change the password. Try again.",
        );
        setCurrent("");
      });
  };

  return (
    <form onSubmit={submit} className="flex flex-col gap-3">
      <label className={labelClass}>
        Current password
        <input
          type="password"
          name="current-password"
          autoComplete="current-password"
          value={current}
          onChange={(e) => setCurrent(e.target.value)}
          className={inputClass}
        />
      </label>
      <label className={labelClass}>
        New password
        <input
          type="password"
          name="new-password"
          autoComplete="new-password"
          value={next}
          onChange={(e) => setNext(e.target.value)}
          aria-describedby="account-strength"
          className={inputClass}
        />
      </label>
      <StrengthMeter
        id="account-strength"
        score={strength.score}
        label={next ? strength.label : ""}
        hint={strength.hint}
      />
      <label className={labelClass}>
        New password again
        <input
          type="password"
          name="confirm-password"
          autoComplete="new-password"
          value={confirm}
          onChange={(e) => setConfirm(e.target.value)}
          aria-invalid={mismatch}
          className={inputClass}
        />
      </label>
      {mismatch && (
        <p className="-mt-2 text-2xs text-danger">The two passwords differ.</p>
      )}
      {error && (
        <p
          role="alert"
          className="rounded border border-danger/40 bg-danger/10 px-3 py-2 text-xs text-danger"
        >
          {error}
        </p>
      )}
      <p className="text-2xs text-muted">
        Changing it signs every other browser out; this one stays signed in.
      </p>
      <div>
        <Button type="submit" variant="primary" disabled={!ready}>
          {change.isPending ? "Changing…" : "Change password"}
        </Button>
      </div>
    </form>
  );
}

function NameForm({ account }: { account: Account }) {
  const toast = useToast();
  const queryClient = useQueryClient();
  const [name, setName] = useState(account.name);
  const [error, setError] = useState<string | null>(null);
  const save = useMutation({
    mutationFn: () => endpoints.setName(name.trim()),
  });

  if (account.name_managed) {
    return (
      <p className="text-xs text-muted">
        <span className="font-medium text-heading">{account.name}</span>, set by{" "}
        <code>--name</code> or <code>CROWSNEST_NAME</code>. Change it there and
        restart crowsnest.
      </p>
    );
  }
  const submit = (event: FormEvent) => {
    event.preventDefault();
    setError(null);
    save
      .mutateAsync()
      .then(() => {
        void queryClient.invalidateQueries({ queryKey: queryKeys.me });
        void queryClient.invalidateQueries({ queryKey: queryKeys.account });
        toast.show({
          tone: "success",
          title: "Name saved",
          description:
            "Notifications and Remote Control use it from the next start.",
        });
      })
      .catch((caught: unknown) =>
        setError(
          caught instanceof ApiError
            ? caught.message
            : "Could not save the name.",
        ),
      );
  };
  return (
    <form onSubmit={submit} className="flex flex-col gap-2">
      <label className={labelClass}>
        Name
        <input
          name="instance-name"
          maxLength={32}
          autoCapitalize="none"
          spellCheck={false}
          value={name}
          onChange={(e) => setName(e.target.value)}
          className={inputClass}
        />
      </label>
      {error && (
        <p role="alert" className="text-xs text-danger">
          {error}
        </p>
      )}
      <div>
        <Button
          type="submit"
          disabled={
            save.isPending || name.trim() === "" || name.trim() === account.name
          }
        >
          {save.isPending ? "Saving…" : "Save name"}
        </Button>
      </div>
    </form>
  );
}

/** The highlight colour: the header's name badge and a ring around the tab icon. */
function ColorForm({ account }: { account: Account }) {
  const toast = useToast();
  const queryClient = useQueryClient();
  const [error, setError] = useState<string | null>(null);
  const save = useMutation({
    mutationFn: (color: string) => endpoints.setColor(color),
  });
  // The picker's choice, saved with Use: its input event fires on every drag of the picker.
  const [pick, setPick] = useState<string | null>(null);

  if (account.color_managed) {
    return (
      <p className="flex items-center gap-2 text-xs text-muted">
        <span
          aria-hidden
          className="h-4 w-4 rounded border border-border"
          style={{ backgroundColor: account.color }}
        />
        <span>
          <span className="font-mono text-heading">{account.color}</span>, set
          by <code>--color</code> or <code>CROWSNEST_COLOR</code>. Change it
          there and restart crowsnest.
        </span>
      </p>
    );
  }
  const choose = (color: string) => {
    setError(null);
    save
      .mutateAsync(color)
      .then(() => {
        void queryClient.invalidateQueries({ queryKey: queryKeys.me });
        void queryClient.invalidateQueries({ queryKey: queryKeys.account });
        toast.show({
          tone: "success",
          title: color ? "Colour saved" : "Colour cleared",
        });
      })
      .catch((caught: unknown) =>
        setError(
          caught instanceof ApiError
            ? caught.message
            : "Could not save the colour.",
        ),
      );
  };
  const current = account.color;
  const custom =
    pick ?? (isHighlightColor(current) ? current : defaultCustomColor);
  return (
    <div className="flex flex-col gap-2">
      <p className="text-xs text-muted">
        Colours the name in the header and rings the tab icon, so this
        crowsnest's tabs stand out from another's.
      </p>
      <div
        role="radiogroup"
        aria-label="Highlight colour"
        className="flex flex-wrap items-center gap-1.5"
      >
        <button
          type="button"
          role="radio"
          aria-checked={current === ""}
          aria-label="None"
          title="None"
          disabled={save.isPending}
          onClick={() => choose("")}
          className="inline-flex h-11 min-w-11 items-center justify-center rounded border border-border px-2 text-xs text-muted aria-checked:ring-2 aria-checked:ring-accent md:h-8 md:min-w-8"
        >
          None
        </button>
        {highlightSwatches.map((swatch) => (
          <button
            key={swatch}
            type="button"
            role="radio"
            aria-checked={current === swatch}
            aria-label={swatch}
            title={swatch}
            disabled={save.isPending}
            onClick={() => choose(swatch)}
            className="h-11 w-11 rounded border border-border aria-checked:ring-2 aria-checked:ring-accent aria-checked:ring-offset-2 aria-checked:ring-offset-surface md:h-8 md:w-8"
            style={{ backgroundColor: swatch }}
          />
        ))}
        <label className="inline-flex h-11 items-center gap-1.5 rounded border border-border px-2 text-xs text-muted md:h-8">
          Other
          <input
            type="color"
            aria-label="Other colour"
            value={custom}
            disabled={save.isPending}
            onChange={(event) => setPick(event.target.value)}
            className="h-11 w-11 cursor-pointer border-0 bg-transparent p-0 md:h-6 md:w-8"
          />
        </label>
        {pick !== null && pick !== current && (
          <Button
            compact
            disabled={save.isPending}
            onClick={() => {
              choose(pick);
              setPick(null);
            }}
          >
            Use {pick}
          </Button>
        )}
      </div>
      {isHighlightColor(current) && (
        <p className="text-xs text-muted">
          Now:{" "}
          <span
            className="rounded px-1.5 py-0.5 text-sm font-semibold"
            style={{ backgroundColor: current, color: textOn(current) }}
          >
            {account.name}
          </span>
        </p>
      )}
      {error && (
        <p role="alert" className="text-xs text-danger">
          {error}
        </p>
      )}
    </div>
  );
}
