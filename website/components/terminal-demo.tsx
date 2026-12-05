"use client";

import { useEffect, useRef, useState } from "react";
import { useInView, useReducedMotion, wait } from "@/lib/motion";

type Line = {
  text: string;
  /** Type this line one character at a time. */
  typed?: boolean;
  /** Wait after the line is on screen, in milliseconds. */
  pause?: number;
};

/** A push with one miss: the review, a fresh question, then the pass. */
const pushScript: Line[] = [
  { text: "$ git push", typed: true, pause: 500 },
  { text: "", pause: 300 },
  { text: "Small change  · 2 questions", pause: 250 },
  { text: "Touches the session check in session.ts.", pause: 500 },
  { text: "", pause: 150 },
  { text: "Q1  A request arrives with an expired", pause: 120 },
  { text: "    session. What happens now?", pause: 500 },
  { text: "   1  The page renders, then redirects", pause: 110 },
  { text: "   2  A 401, before the handler runs", pause: 110 },
  { text: "   3  The database query fails", pause: 250 },
  { text: "   press 1, 2, or 3 · ? if you're not sure", pause: 300 },
  { text: "   > 1", typed: true, pause: 400 },
  { text: "", pause: 150 },
  { text: "Q2  A signed-in request comes in. Does", pause: 120 },
  { text: "    anything change for it?", pause: 450 },
  { text: "   1  No, the handler runs as before", pause: 110 },
  { text: "   2  It's checked twice", pause: 110 },
  { text: "   3  It skips the handler", pause: 250 },
  { text: "   > 1", typed: true, pause: 500 },
  { text: "", pause: 200 },
  { text: "Q1  ✗  A request arrives with an expired...", pause: 200 },
  { text: "       you picked  1 · The page renders", pause: 180 },
  { text: "       That's how it worked before. The new", pause: 80 },
  { text: "       check runs first now.", pause: 250 },
  { text: "       answer  2 · A 401, before the handler", pause: 250 },
  { text: "Q2  ✓  got it", pause: 300 },
  { text: "", pause: 120 },
  { text: "1 of 2 · one to revisit", pause: 600 },
  { text: "", pause: 120 },
  { text: "What next?", pause: 120 },
  { text: "   1  push anyway", pause: 90 },
  { text: "   2  try fresh questions on what I missed", pause: 90 },
  { text: "   3  start over with a new quiz", pause: 250 },
  { text: "   > 2", typed: true, pause: 500 },
  { text: "", pause: 150 },
  { text: "A fresh question on what you missed.", pause: 120 },
  { text: "Same ideas, new angles.", pause: 300 },
  { text: "Q1  An API client calls with a session", pause: 120 },
  { text: "    that ran out an hour ago. What comes back?", pause: 450 },
  { text: "   1  A 401; the handler never runs", pause: 110 },
  { text: "   2  The handler's normal response", pause: 110 },
  { text: "   3  A redirect to sign in", pause: 250 },
  { text: "   > 1", typed: true, pause: 500 },
  { text: "", pause: 200 },
  { text: "⚓ PASS  cleared to ship! 🎉  2 of 2", pause: 350 },
  { text: "", pause: 150 },
  { text: "To github.com:acme/app.git", pause: 160 },
  { text: "   a1b2c3d..e4f5g6h  main -> main", pause: 2200 },
];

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

/** Commands and passes use the accent; a miss uses the warm red. */
function lineColor(line: string) {
  if (line.startsWith("$") || line.startsWith("⚓") || line.includes("✓")) return "text-stamp";
  if (line.includes("✗")) return "text-del";
  if (line.trimStart().startsWith("answer")) return "text-add";
  return undefined;
}

/** A looping terminal. `label` is the bar; `script` is what gets typed. */
function TerminalPlay({ script, label }: { script: Line[]; label: string }) {
  const rootRef = useRef<HTMLDivElement>(null);
  const screenRef = useRef<HTMLPreElement>(null);
  const [played, setLines] = useState<string[] | null>(null);
  const reduced = useReducedMotion();
  const visible = useInView(rootRef);
  const lines = reduced ? script.map((line) => line.text) : (played ?? []);

  // Keep the newest line in view, like a real terminal.
  useEffect(() => {
    const screen = screenRef.current;
    if (screen) screen.scrollTop = screen.scrollHeight;
  }, [lines]);

  useEffect(() => {
    if (reduced || !visible) return;

    let cancelled = false;
    const timers: number[] = [];

    async function play() {
      while (!cancelled) {
        const shown: string[] = [];
        setLines([]);
        await wait(300, timers);
        for (const line of script) {
          if (cancelled) return;
          if (line.typed) {
            for (let i = 1; i <= line.text.length; i++) {
              if (cancelled) return;
              setLines([...shown, line.text.slice(0, i)]);
              await wait(typeMs, timers);
            }
          }
          if (cancelled) return;
          shown.push(line.text);
          setLines([...shown]);
          await wait(line.pause ?? 160, timers);
        }
        await wait(holdMs, timers);
      }
    }

    void play();
    return () => {
      cancelled = true;
      for (const id of timers) window.clearTimeout(id);
    };
  }, [reduced, script, visible]);

  return (
    <div
      ref={rootRef}
      className="border border-line border-t-[3px] border-t-mark bg-card"
      aria-hidden="true"
    >
      <div className="bg-ink px-4 py-2 text-[11px] font-bold tracking-[0.07em] text-white uppercase">
        {label}
      </div>
      <pre
        ref={screenRef}
        className={`h-[28rem] px-4 py-4 font-mono text-[13px] leading-relaxed whitespace-pre-wrap break-words sm:text-sm ${
          reduced ? "overflow-y-auto" : "overflow-hidden"
        }`}
      >
        {lines.map((line, index) => (
          <div key={index} className={lineColor(line)}>
            {line.length > 0 ? line : "\u00a0"}
            {!reduced && index === lines.length - 1 ? <span className="term-cursor text-mark" /> : null}
          </div>
        ))}
      </pre>
    </div>
  );
}

/** A looping terminal: git push, a miss, a fresh question, then the push finishes. */
export function TerminalDemo() {
  return <TerminalPlay label="terminal" script={pushScript} />;
}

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
