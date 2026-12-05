"use client";

import { useEffect, useRef, useState, type CSSProperties } from "react";
import { useInView, useReducedMotion, wait } from "@/lib/motion";

type Stage = "quiz" | "missed" | "passed";

/** One frame of the replay: which comment is showing and which boxes are ticked. */
type Frame = {
  stage: Stage;
  /** Ticked choice per question id. */
  ticks: Record<string, number>;
  submit: boolean;
  /** The run is working on the last tick. */
  working?: boolean;
  pause: number;
};

const questions = [
  {
    id: "q1",
    question: "A request arrives with an expired session. What happens now?",
    choices: ["The page renders, then redirects", "A 401, before the handler runs", "The database query fails"],
    correct: 2,
  },
  {
    id: "q2",
    question: "A signed-in request comes in. Does anything change for it?",
    choices: ["No, the handler runs as before", "It's checked twice", "It skips the handler"],
    correct: 1,
  },
];

/** The author misses Q1, gets it back with Q2 marked done, then clears it. */
const frames: Frame[] = [
  { stage: "quiz", ticks: {}, submit: false, pause: 1400 },
  { stage: "quiz", ticks: { q1: 1 }, submit: false, pause: 700 },
  { stage: "quiz", ticks: { q1: 1, q2: 1 }, submit: false, pause: 700 },
  { stage: "quiz", ticks: { q1: 1, q2: 1 }, submit: true, working: true, pause: 1600 },
  { stage: "missed", ticks: {}, submit: false, pause: 2200 },
  { stage: "missed", ticks: { q1: 2 }, submit: false, pause: 700 },
  { stage: "missed", ticks: { q1: 2 }, submit: true, working: true, pause: 1600 },
  { stage: "passed", ticks: {}, submit: false, pause: 4200 },
];

const headings: Record<Stage, string> = {
  quiz: "🚢 ShipQuiz · Quick Check 📋",
  missed: "🚢 ShipQuiz · Not Quite Yet 🙅‍♂️",
  passed: "🚢 ShipQuiz · Cleared to Ship 🫡 ✅",
};

/** Ocean blues and blue-greens for the splash. */
const splashColors = ["#13506e", "#1d6f99", "#2a9d8f", "#3fb6c6", "#7fd1d9", "#b8e6ea"];

/** Fixed drops, so every replay splashes the same way. */
const drops = (() => {
  let seed = 7;
  const next = () => {
    seed = (seed * 16807) % 2147483647;
    return seed / 2147483647;
  };
  return Array.from({ length: 80 }, (_, i) => {
    const size = 6 + next() * 12;
    return {
      left: `${50 + (next() - 0.5) * 80}%`,
      width: size,
      height: size * (1.1 + next() * 0.5),
      color: splashColors[i % splashColors.length],
      dx: `${(next() - 0.5) * 320}px`,
      h: `${260 + next() * 300}px`,
      dur: `${1.5 + next() * 0.8}s`,
      delay: `${next() * 0.45}s`,
    };
  });
})();

/** A burst of water drops from the bottom of the comment. */
function Splash() {
  return (
    <div className="pointer-events-none absolute inset-0 overflow-hidden">
      {drops.map((drop, i) => (
        <span
          key={i}
          className="splash-drop"
          style={
            {
              left: drop.left,
              width: drop.width,
              height: drop.height,
              background: drop.color,
              "--dx": drop.dx,
              "--h": drop.h,
              "--dur": drop.dur,
              "--delay": drop.delay,
            } as CSSProperties
          }
        />
      ))}
    </div>
  );
}

/** A GitHub-style task list box. */
function Box({ checked }: { checked: boolean }) {
  return (
    <span
      className={`mt-[3px] inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-[3px] border transition-colors ${
        checked ? "border-stamp bg-stamp text-paper" : "border-muted/60 bg-card"
      }`}
    >
      {checked ? (
        <svg viewBox="0 0 16 16" className="h-3 w-3" aria-hidden="true">
          <path d="M3 8.2 6.2 11.5 13 4.5" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      ) : null}
    </span>
  );
}

function Choice({ text, checked }: { text: string; checked: boolean }) {
  return (
    <p className="flex gap-2">
      <Box checked={checked} />
      <span className={checked ? "font-bold" : undefined}>{text}</span>
    </p>
  );
}

/** The quiz comment for one frame. */
function Comment({ frame }: { frame: Frame }) {
  const { stage } = frame;
  if (stage === "passed") {
    return (
      <div className="flex h-full flex-col items-center justify-center pb-16 text-center">
        <h3 className="text-xl font-bold">{headings.passed}</h3>
        <p className="mt-2">
          <strong>2 of 2</strong> · Cleared to ship.
        </p>
      </div>
    );
  }
  return (
    <>
      <h3 className="font-bold">{headings[stage]}</h3>
      {stage === "quiz" ? (
        <p className="mt-3">
          2 questions about this change. Tick an answer for each.
        </p>
      ) : (
        <p className="mt-3">
          <strong>1 of 2</strong> · Have another go at Q1.
        </p>
      )}
      {questions.map((q, index) => {
        const done = stage === "missed" && q.id === "q2";
        const missed = stage === "missed" && !done;
        return (
          <div key={q.id} className="mt-4">
            <p className="font-bold">
              Q{index + 1}
              {done ? " ✅" : missed ? " ❌" : ""}
            </p>
            <p className="mt-1">{q.question}</p>
            {done ? (
              <p className="mt-1.5">✅ {q.choices[q.correct - 1]}</p>
            ) : (
              <div className="mt-1.5 space-y-1">
                {q.choices.map((choice, c) => (
                  <Choice key={choice} text={choice} checked={frame.ticks[q.id] === c + 1} />
                ))}
              </div>
            )}
          </div>
        );
      })}
      <div className="mt-4 border-t border-line pt-3">
        <Choice text="Final answer, lock it in, I'm ready to ship!" checked={frame.submit} />
      </div>
    </>
  );
}

/** The check row under the conversation. */
function CheckRow({ frame }: { frame: Frame }) {
  const passed = frame.stage === "passed";
  const label = frame.working ? "In progress" : passed ? "Successful" : "Action required";
  return (
    <div className="flex items-center gap-2 border-t border-line px-4 py-2.5 text-xs">
      <span
        className={`inline-flex h-4 w-4 items-center justify-center rounded-full text-[10px] font-bold ${
          passed ? "bg-add text-paper" : frame.working ? "bg-sky text-mark" : "bg-del/15 text-del"
        }`}
      >
        {passed ? "✓" : frame.working ? "…" : "!"}
      </span>
      <span className="font-mono">shipquiz</span>
      <span className="text-muted">— {label}</span>
    </div>
  );
}

/** A looping replay of the quiz comment on a pull request. */
export function PRDemo() {
  const rootRef = useRef<HTMLDivElement>(null);
  const [step, setStep] = useState(0);
  const reduced = useReducedMotion();
  const visible = useInView(rootRef);
  // With reduced motion, show the most telling frame: the miss, asked again.
  const frame = reduced ? frames[4] : frames[step];

  useEffect(() => {
    if (reduced || !visible) return;
    let cancelled = false;
    const timers: number[] = [];

    async function play() {
      while (!cancelled) {
        for (let i = 0; i < frames.length; i++) {
          if (cancelled) return;
          setStep(i);
          await wait(frames[i].pause, timers);
        }
      }
    }

    void play();
    return () => {
      cancelled = true;
      for (const id of timers) window.clearTimeout(id);
    };
  }, [reduced, visible]);

  return (
    <div ref={rootRef} className="border border-line border-t-[3px] border-t-mark bg-card" aria-hidden="true">
      <div className="bg-ink px-4 py-2 text-[11px] font-bold tracking-[0.07em] text-white uppercase">
        pull request · conversation
      </div>
      <div className="relative h-[36rem] overflow-hidden sm:h-[34rem]">
        <div className="flex items-center gap-2 border-b border-line px-4 py-2 text-xs text-muted">
          <span className="inline-flex h-5 w-5 items-center justify-center rounded-full bg-ink text-[10px] text-paper">
            ⚙
          </span>
          <span className="font-bold text-ink">github-actions</span> bot
          {frame.stage === "quiz" ? " commented" : " edited"}
        </div>
        <div
          className={`px-4 py-3 text-sm leading-relaxed text-ink ${
            frame.stage === "passed" ? "relative z-10 h-[calc(100%-2.6rem)]" : ""
          }`}
        >
          <Comment frame={frame} />
        </div>
        {frame.stage === "passed" && !reduced ? <Splash /> : null}
      </div>
      <CheckRow frame={frame} />
    </div>
  );
}
