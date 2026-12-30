import Greet from "@plakar-ui/ui/assets/nestor/greet.webm";
import Hide from "@plakar-ui/ui/assets/nestor/hide.webm";
import Peek from "@plakar-ui/ui/assets/nestor/peek.webm";
import Rise from "@plakar-ui/ui/assets/nestor/rise.webm";
import Stand from "@plakar-ui/ui/assets/nestor/stand.webm";
import { Illustration, IllustrationType } from "@plakar-ui/ui/components";
import clsx from "clsx";
import { Ref, useEffect, useRef, useState } from "react";
import { Button } from "react-aria-components";

import { isMotionReduced } from "./assistant.utils";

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
  done: "default",
  error: "shrug",
  presenting: "default",
};

// For each drawing, the share of its width to push below the ground for all of
// them to stand on the same line.
const DRAWINGS: [IllustrationType, number][] = [
  ["default", 0.085],
  ["walking", 0.045],
  ["juggles_nuts", 0.055],
  ["shrug", 0.086],
];

// He hides, rises and stands in these clips. The other poses stay drawings.
type Clip = "peek" | "rise" | "greet" | "stand" | "hide";

const CLIPS: [Clip, string, boolean][] = [
  ["peek", Peek, true],
  ["rise", Rise, false],
  ["greet", Greet, false],
  ["stand", Stand, true],
  ["hide", Hide, false],
];

// What does not show of him must not take the clicks of the page.
const INSETS = {
  up: "inset(2% 0 0 0)",
  low: "inset(31% 0 0 0)",
  peek: "inset(28% 0 0 0)",
};

let alphaSupport: Promise<boolean> | undefined;

// Safari plays the clips with a black background: it keeps the drawings.
function supportsAlpha() {
  alphaSupport ??= new Promise((resolve) => {
    const video = document.createElement("video");
    video.muted = true;
    video.onerror = () => resolve(false);
    video.onloadeddata = () => {
      const canvas = document.createElement("canvas");
      canvas.width = canvas.height = 1;
      const context = canvas.getContext("2d");
      context?.drawImage(video, 0, 0, 1, 1, 0, 0, 1, 1);
      resolve(context?.getImageData(0, 0, 1, 1).data[3] === 0);
      video.removeAttribute("src");
      video.load();
    };
    video.src = Peek;
  });
  return alphaSupport;
}

function useHasClips() {
  const [hasClips, setHasClips] = useState(false);
  useEffect(() => {
    void supportsAlpha().then(setHasClips);
  }, []);
  return hasClips;
}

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
  const hasClips = useHasClips();
  // Until the clip can show its first frame, the drawing stays.
  const [isLoaded, setIsLoaded] = useState(false);
  const isClipShown = hasClips && isLoaded && pose === "default";

  // He greets the first time he rises, and only rises after.
  const isUp = stance !== "peek";
  const [wasUp, setWasUp] = useState(isUp);
  const [hasGreeted, setHasGreeted] = useState(false);
  const [clip, setClip] = useState<Clip>(isUp ? "stand" : "peek");
  if (isUp !== wasUp) {
    setWasUp(isUp);
    // Behind a drawing, a clip would play later, out of turn.
    if (isMotionReduced() || !isClipShown) {
      setClip(isUp ? "stand" : "peek");
    } else if (isUp) {
      setClip(hasGreeted ? "rise" : "greet");
      setHasGreeted(true);
    } else {
      setClip("hide");
    }
  }
  // A drawing ends the clip it hides.
  if (!isClipShown && !CLIPS.find(([name]) => name === clip)?.[2]) {
    setClip(isUp ? "stand" : "peek");
  }

  // Remounting him to hop again would stop the clips.
  const hop = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (beat === undefined || isMotionReduced()) {
      return;
    }
    hop.current?.animate(
      [
        { transform: "none" },
        { transform: "translateY(-9px) rotate(-1.5deg)", offset: 0.4 },
        { transform: "none" },
      ],
      { duration: 300, easing: "ease-out" }
    );
  }, [beat]);

  const videos = useRef(new Map<Clip, HTMLVideoElement>());
  useEffect(() => {
    for (const [name, video] of videos.current) {
      if (name !== clip) {
        video.pause();
        // Ready on its first frame for the next time.
        if (video.currentTime) {
          video.currentTime = 0;
        }
      } else if (isClipShown && !isMotionReduced()) {
        void video.play().catch(() => {});
      } else {
        video.pause();
      }
    }
  }, [clip, isClipShown]);

  const inset = clip === "hide" ? "up" : stance;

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
          // He rises faster than the transition: the area opens at once, and
          // closes only once he is hidden.
          transition: inset === "up" ? "none" : undefined,
          clipPath: INSETS[inset],
        }}
      >
        <span ref={hop} className="absolute inset-0 origin-bottom">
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
            {DRAWINGS.slice(0, hasAllPoses ? undefined : 1).map(
              ([type, sink]) => (
                <span
                  key={type}
                  className={clsx(
                    "absolute inset-x-0 origin-bottom transition-opacity duration-150",
                    type === pose && !isClipShown ? "opacity-100" : "opacity-0",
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
          {hasClips && (
            <span
              className={clsx(
                "absolute inset-0 transition-[translate,opacity] duration-[450ms,150ms] ease-[cubic-bezier(.3,1.35,.5,1)]",
                {
                  up: "translate-y-0",
                  low: "translate-y-[22%]",
                  // His body ends with the clip: he never rises above it.
                  peek: "translate-y-[5%] group-data-hovered:translate-y-0",
                }[stance],
                !isClipShown && "opacity-0"
              )}
            >
              {CLIPS.map(([name, src, isLoop]) => (
                <video
                  key={name}
                  ref={(video) => {
                    if (video) {
                      videos.current.set(name, video);
                    } else {
                      videos.current.delete(name);
                    }
                  }}
                  src={src}
                  muted
                  playsInline
                  preload="auto"
                  loop={isLoop}
                  onLoadedData={() => name === clip && setIsLoaded(true)}
                  onEnded={() => setClip(name === "hide" ? "peek" : "stand")}
                  className={clsx(
                    "assistant-sticker absolute inset-x-0 bottom-0 w-full -scale-x-100",
                    name !== clip && "opacity-0"
                  )}
                />
              ))}
            </span>
          )}
        </span>
        {badge && (
          <span
            className={clsx(
              "border-on-accent absolute size-3 rounded-full border-2",
              // On his ear.
              isClipShown ? "top-[66%] right-[16%]" : "top-[36%] right-3",
              badge === "unread" ? "bg-accent" : "bg-warning animate-pulse"
            )}
          />
        )}
      </Button>
    </div>
  );
}
