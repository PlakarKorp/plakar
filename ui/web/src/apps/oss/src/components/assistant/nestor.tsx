import { Illustration, IllustrationType } from "@plakar-ui/ui/components";
import clsx from "clsx";
import { Ref } from "react";
import { Button } from "react-aria-components";

import { NESTOR_SIZE } from "~/hooks/use-assistant-window";

const PANEL_SCALE = 64 / NESTOR_SIZE;

export type NestorState =
  | "idle"
  | "greeting"
  | "thinking"
  | "working"
  | "done"
  | "error"
  | "presenting";

const POSES: Record<NestorState, IllustrationType> = {
  idle: "default",
  greeting: "default",
  thinking: "walking",
  working: "juggles_nuts",
  done: "proud",
  error: "shrug",
  presenting: "default",
};

// For each drawing, the share of its width to push below the ground for all of
// them to stand on the same line.
const DRAWINGS: [IllustrationType, number][] = [
  ["default", 0.085],
  ["walking", 0.045],
  ["juggles_nuts", 0.055],
  ["proud", 0.04],
  ["shrug", 0.086],
];

type NestorProps = {
  state: NestorState;
  isInPanel: boolean;
  // Standing, only his head over the composer, or looking from the corner.
  stance: "up" | "low" | "peek";
  bottom: string;
  // The drawings are heavy: only the first one is loaded before he is called.
  hasAllPoses: boolean;
  badge?: "busy" | "unread";
  /** Makes him hop each time it changes. */
  beat?: number;
  label: string;
  onPress: () => void;
  ref: Ref<HTMLButtonElement>;
};

/** One Nestor for the corner and the panel, so that he moves between them. */
export function Nestor({
  state,
  isInPanel,
  stance,
  bottom,
  hasAllPoses,
  badge,
  beat,
  label,
  onPress,
  ref,
}: NestorProps) {
  const pose = POSES[state];

  return (
    <div
      data-assistant
      className="pointer-events-none fixed origin-bottom-right"
      style={{
        right: isInPanel ? 10 : 0,
        bottom,
        zIndex: isInPanel ? 42 : 40,
        scale: isInPanel ? PANEL_SCALE : 1,
        // On his way out, he stays in front of the panel until it is gone.
        transition: `right 320ms ease-out, bottom 320ms ease-out, scale 320ms ease-out, z-index 0s linear ${isInPanel ? 0 : 300}ms`,
      }}
    >
      <Button
        ref={ref}
        aria-label={label}
        onPress={onPress}
        className="group data-focus-visible:outline-focus pointer-events-auto relative block cursor-pointer overflow-hidden rounded-xl outline-0 transition-[clip-path] duration-450 data-focus-visible:outline-2 data-focus-visible:-outline-offset-2"
        style={{
          width: NESTOR_SIZE,
          height: NESTOR_SIZE * 1.06,
          // What does not show of him must not take the clicks of the page.
          clipPath: {
            up: "inset(2% 4% 0 4%)",
            low: "inset(31% 4% 0 4%)",
            peek: "inset(28% 4% 0 4%)",
          }[stance],
        }}
      >
        <span
          className={clsx(
            "absolute inset-0 transition-transform duration-450 ease-[cubic-bezier(.3,1.35,.5,1)]",
            {
              up: "translate-y-0",
              low: "translate-y-[22%]",
              peek: "translate-y-[33%] group-data-hovered:translate-y-[27%]",
            }[stance]
          )}
        >
          <span
            key={beat}
            className={clsx(
              "absolute inset-0",
              beat !== undefined && "assistant-hop"
            )}
          >
            {DRAWINGS.slice(0, hasAllPoses ? undefined : 1).map(
              ([type, sink]) => (
                <span
                  key={type}
                  className={clsx(
                    "absolute inset-x-0 origin-bottom transition-opacity duration-150",
                    type === pose ? "opacity-100" : "opacity-0",
                    type === pose &&
                      (state === "thinking" || state === "working") &&
                      "assistant-bob"
                  )}
                  style={{ bottom: -sink * NESTOR_SIZE }}
                >
                  <Illustration
                    type={type}
                    alt=""
                    draggable={false}
                    className="assistant-sticker block w-full max-w-none -scale-x-100"
                  />
                </span>
              )
            )}
          </span>
        </span>
        {badge && (
          <span
            className={clsx(
              "border-on-accent absolute top-[36%] right-3 size-3 rounded-full border-2",
              badge === "unread" ? "bg-accent" : "bg-warning animate-pulse"
            )}
          />
        )}
      </Button>
    </div>
  );
}
