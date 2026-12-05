"use client";

import { useEffect, useState } from "react";
import { ShipWheel } from "@/components/ship-wheel";
import { useReducedMotion, wait } from "@/lib/motion";

/** Example questions ShipQuiz might ask about a change. */
const deck: {
  question: string;
  choices: string[];
  correct: number;
}[] = [
  {
    question: "maxRetries is 3, and a call just failed for the third time. What happens now?",
    choices: ["It tries once more", "It gives up, same as before", "It retries until it works"],
    correct: 1,
  },
  {
    question: "A request arrives with an expired session. What does it get now?",
    choices: ["The page, then a redirect", "A 401, before the handler runs", "A database error"],
    correct: 2,
  },
  {
    question: "Someone changes their display name. When do other pages show it?",
    choices: ["Right away", "Only after a restart", "Within about a minute"],
    correct: 3,
  },
];

/** How long the stamp stays up before the next card flips in. */
const holdMs = 3200;
const chooseMs = 1600;
/** Delay after the choice lands before the stamp appears. */
const markMs = 500;

/** A white check, drawn heavy enough to read inside the stamp. */
function CheckMark() {
  return (
    <svg viewBox="0 0 16 16" className="h-4 w-4" aria-hidden="true">
      <path
        d="M3 8.2 6.2 11.5 13 4.5"
        fill="none"
        stroke="currentColor"
        strokeWidth="2.2"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

/** The stamp that lands on the right choice. */
function CorrectMark() {
  return (
    <p className="inline-flex items-center gap-2 text-sm font-bold tracking-[0.08em] text-stamp uppercase">
      <span className="inline-flex h-7 w-7 items-center justify-center bg-stamp text-paper">
        <CheckMark />
      </span>
      Cleared to ship
    </p>
  );
}

/** One card: a question, three choices, and the pick. */
function QuizCard({
  example,
  index,
  selected,
  marked,
}: {
  example: (typeof deck)[number];
  index: number;
  selected: number | null;
  marked: boolean;
}) {
  return (
    <div className="quiz-card h-full p-6 text-ink">
      <p className="text-xs tracking-[0.07em] text-muted">
        Example {index + 1}/{deck.length}
      </p>
      <p className="mt-3 min-h-[3.5rem] font-sans text-xl leading-snug">{example.question}</p>
      <div className="mt-4 space-y-2 font-mono text-sm">
        {example.choices.map((choice, choiceIndex) => {
          const number = choiceIndex + 1;
          const active = selected === number;
          return (
            <p
              key={choice}
              className={`flex min-h-11 items-center rounded-sm border-2 px-3 py-1.5 transition-colors ${
                active ? "border-stamp bg-sky font-bold text-ink" : "border-line text-muted"
              }`}
            >
              <span className={`mr-2 ${active ? "text-stamp" : "text-mark"}`}>{number}</span>
              {choice}
            </p>
          );
        })}
      </div>
      <div className="mt-4">
        <div className={marked ? "quiz-stamp-in" : "invisible"}>
          <CorrectMark />
        </div>
      </div>
    </div>
  );
}

/** A paper stack: a question, the pick, then the next. */
export function QuizStack() {
  const reduced = useReducedMotion();
  const [index, setIndex] = useState(0);
  const [selected, setSelected] = useState<number | null>(null);
  const [marked, setMarked] = useState(false);

  useEffect(() => {
    if (reduced) return;

    let cancelled = false;
    const timers: number[] = [];

    async function play() {
      let card = 0;
      while (!cancelled) {
        setIndex(card);
        setSelected(null);
        setMarked(false);
        await wait(chooseMs, timers);
        if (cancelled) return;
        setSelected(deck[card].correct);
        await wait(markMs, timers);
        if (cancelled) return;
        setMarked(true);
        await wait(holdMs, timers);
        if (cancelled) return;
        card = (card + 1) % deck.length;
      }
    }

    void play();
    return () => {
      cancelled = true;
      for (const id of timers) window.clearTimeout(id);
    };
  }, [reduced]);

  if (reduced) {
    return (
      <div className="relative space-y-4" aria-hidden="true">
        {deck.map((example, card) => (
          <QuizCard key={example.question} example={example} index={card} selected={example.correct} marked />
        ))}
        <ShipWheel />
      </div>
    );
  }

  return (
    <div className="quiz-deck relative px-4 py-5" aria-hidden="true">
      <div className="relative">
        <div className="quiz-sheet quiz-sheet-a" />
        <div className="quiz-sheet quiz-sheet-b" />
        <div className="relative z-10 grid">
          {deck.map((example, card) => {
            const active = card === index;
            return (
              <div
                key={example.question}
                className={`col-start-1 row-start-1 ${active ? "quiz-flip-in" : "invisible"}`}
              >
                <QuizCard
                  example={example}
                  index={card}
                  selected={active ? selected : example.correct}
                  marked={active && marked}
                />
              </div>
            );
          })}
        </div>
      </div>
      <ShipWheel />
    </div>
  );
}
