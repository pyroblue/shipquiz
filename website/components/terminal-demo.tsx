"use client";

import { useEffect, useRef, useState } from "react";
import { useInView, useReducedMotion, wait } from "@/lib/motion";

type ChatLine = {
  from: "you" | "agent";
  text: string;
  /** Type this message one character at a time. */
  typed?: boolean;
  /** Wait after the message is on screen, in milliseconds. */
  pause?: number;
  /** The quiz passed, so the bubble uses the stamp. */
  pass?: boolean;
  /** Numbered choices inside an agent question. */
  choices?: string[];
  /** The 1-based choice that gets clicked. */
  choice?: number;
};

/** A chat where the agent relays ShipQuiz's question and you answer it. */
const skillChat: ChatLine[] = [
  { from: "you", text: "Ship this change.", typed: true, pause: 500 },
  { from: "agent", text: "ShipQuiz has one question for you before I push.", pause: 700 },
  {
    from: "agent",
    text: "Say a request arrives with an expired session. What happens now?",
    choices: ["The page renders, then redirects", "The handler returns 401 before the route runs", "The database query fails"],
    pause: 900,
  },
  { from: "you", text: "2", typed: true, pause: 600 },
  { from: "agent", text: "🚢 ✅ 🎉  Cleared to ship! 1 of 1. You and this change are on the same page.", pass: true, pause: 600 },
  { from: "agent", text: "Pushing now.", pause: 400 },
];

const typeMs = 28;
/** How long the finished transcript stays before the loop starts over. */
const holdMs = 5000;

/** One message in the skill chat. `typing` draws the cursor on a partial line. */
function ChatBubble({ message, typing }: { message: ChatLine; typing: boolean }) {
  const you = message.from === "you";
  const shell = you
    ? "bg-ink text-paper"
    : message.pass
      ? "border border-stamp bg-sky font-medium text-stamp"
      : "border border-line bg-paper text-ink";

  return (
    <div className={`flex flex-col gap-1 ${you ? "items-end" : "items-start"}`}>
      <p className="text-[11px] tracking-[0.08em] text-muted uppercase">{you ? "You" : "Agent"}</p>
      <div className={`max-w-[85%] rounded-2xl px-3 py-2 text-sm leading-relaxed ${shell}`}>
        <p>
          {message.text}
          {typing ? <span className="term-cursor" /> : null}
        </p>
        {message.choices ? (
          <div className="mt-2 space-y-1.5">
            {message.choices.map((choice, index) => {
              const picked = message.choice === index + 1;
              return (
                <p
                  key={choice}
                  className={`rounded-xl border-2 px-3 py-1.5 ${
                    picked
                      ? "border-stamp bg-sky font-bold text-ink"
                      : "border-line bg-card text-ink"
                  }`}
                >
                  <span className={`mr-2 ${picked ? "text-stamp" : "text-mark"}`}>{index + 1}</span>
                  {choice}
                </p>
              );
            })}
          </div>
        ) : null}
      </div>
    </div>
  );
}

/** A looping chat: you ask to ship, the agent quizzes, then clears it. */
export function SkillDemo() {
  const rootRef = useRef<HTMLDivElement>(null);
  const logRef = useRef<HTMLDivElement>(null);
  const [played, setMessages] = useState<ChatLine[] | null>(null);
  const reduced = useReducedMotion();
  const visible = useInView(rootRef);
  const messages = reduced ? skillChat : (played ?? []);

  useEffect(() => {
    const log = logRef.current;
    if (!log) return;
    log.scrollTop = log.scrollHeight;
  }, [messages]);

  useEffect(() => {
    if (reduced || !visible) return;

    let cancelled = false;
    const timers: number[] = [];

    async function play() {
      while (!cancelled) {
        const shown: ChatLine[] = [];
        setMessages([]);
        await wait(300, timers);
        for (const message of skillChat) {
          if (cancelled) return;
          if (message.typed) {
            for (let i = 1; i <= message.text.length; i++) {
              if (cancelled) return;
              setMessages([...shown, { ...message, text: message.text.slice(0, i) }]);
              await wait(typeMs, timers);
            }
          }
          if (cancelled) return;
          if (message.choices && message.choice) {
            shown.push({ ...message, choice: undefined });
            setMessages([...shown]);
            await wait(900, timers);
            if (cancelled) return;
            shown[shown.length - 1] = message;
          } else {
            shown.push(message);
          }
          setMessages([...shown]);
          await wait(message.pause ?? 400, timers);
        }
        await wait(holdMs, timers);
      }
    }

    void play();
    return () => {
      cancelled = true;
      for (const id of timers) window.clearTimeout(id);
    };
  }, [reduced, visible]);

  return (
    <div
      ref={rootRef}
      className="border border-line border-t-[3px] border-t-mark bg-card"
      aria-hidden="true"
    >
      <div className="bg-ink px-4 py-2 text-[11px] font-bold tracking-[0.07em] text-white uppercase">
        chat
      </div>
      <div ref={logRef} className="flex h-[28rem] flex-col gap-3 overflow-y-auto px-4 py-4">
        {messages.map((message, index) => (
          <ChatBubble
            key={`${message.from}-${index}`}
            message={message}
            typing={
              !reduced &&
              index === messages.length - 1 &&
              message.text !== skillChat[index]?.text
            }
          />
        ))}
      </div>
    </div>
  );
}
