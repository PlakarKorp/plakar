import clsx from "clsx";

const isApple =
  typeof navigator !== "undefined" &&
  /Mac|iPhone|iPad/.test(navigator.userAgent);

const GLYPHS: Record<string, string> = {
  Mod: isApple ? "⌘" : "Ctrl",
  Shift: "⇧",
  Alt: isApple ? "⌥" : "Alt",
  Enter: "↵",
  Escape: "Esc",
  ArrowUp: "↑",
  ArrowDown: "↓",
  ArrowLeft: "←",
  ArrowRight: "→",
};

/** The label printed on a key cap, e.g. `Mod` becomes ⌘ on Apple systems. */
function keyLabel(key: string) {
  return GLYPHS[key] ?? key;
}

type KbdProps = {
  /** Keys pressed together, e.g. `["Mod", "K"]`. */
  keys: string[];
  className?: string;
};

/** Key caps of one chord. */
export function Kbd({ keys, className }: KbdProps) {
  return (
    <kbd className={clsx("inline-flex items-center gap-0.5", className)}>
      {keys.map((key) => (
        <span
          key={key}
          className="border-primary bg-secondary text-secondary inline-flex h-5 min-w-5 items-center justify-center rounded border px-1 font-sans text-xs leading-none"
        >
          {keyLabel(key)}
        </span>
      ))}
    </kbd>
  );
}

type KbdSequenceProps = {
  /** Chords pressed one after the other, e.g. `[["G"], ["D"]]`. */
  sequence: string[][];
  className?: string;
};

/** Key caps of a sequence, joined by "then". */
export function KbdSequence({ sequence, className }: KbdSequenceProps) {
  return (
    <span className={clsx("inline-flex items-center gap-1", className)}>
      {sequence.map((chord, index) => (
        <span key={chord.join("+")} className="inline-flex items-center gap-1">
          {index > 0 && <span className="text-tertiary text-xs">then</span>}
          <Kbd keys={chord} />
        </span>
      ))}
    </span>
  );
}
