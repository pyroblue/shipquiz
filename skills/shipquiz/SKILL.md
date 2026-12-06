---
name: shipquiz
description: >
  Quizzes the developer on the change in a diff before a push or pull
  request. Use when the user is about to commit, push, open a PR, or asks
  for a ship quiz, pre-push hook, architecture quiz, or shipquiz.
---

# ShipQuiz

ShipQuiz asks the developer a few questions about what the current diff changes. The pre-push hook holds `git push` until they pass. The CLI calls the developer's own model provider. Do not send the diff or the API key anywhere else. Do not write a quiz yourself.

The quiz is for the developer, not for you. Never answer it, hint at answers, or read the code to work them out.

## Before a change ships

1. Check that `shipquiz` is on `PATH` (`shipquiz version`). If it isn't, stop and give the user the install commands below.
2. Run `shipquiz quiz --json` in the repository. Your shell has no terminal, so the plain `shipquiz quiz` can't ask questions there.
3. Read `status` in the JSON:
   - `asking`: make it obvious these are ShipQuiz questions, not yours. Say `title` first, then `summary` (if any). Then ask every question, with its choices exactly as written:
     - If you have a tool for asking the user multiple-choice questions (in Claude Code, `AskUserQuestion`), use it so they can click. Make one question per quiz question, at most 4 per call; use a second call for a fifth. Use each question's `prompt` as the question text and its `header` as the header, exactly as given, line breaks included; they name ShipQuiz on every question. Each option's label is the choice text, word for word, in the given order, and its description is `Choice 1`, `Choice 2`, or `Choice 3`. Single-select. Never mark an option as recommended, and add no previews. If they answer with their own text instead of a choice, treat it as `?`.
     - Otherwise, show `title` as a heading, list each question with its numbered choices, and ask them to reply with their picks in order, like `2,1,3`, using `?` for any they're not sure of.
     - Wait for their answers.
   - `passed`, `skipped`, or `nothing`: tell them `message`. No quiz is needed, so go ahead.
4. Turn the answers into choice numbers (1, 2, or 3, or `?`) and run `shipquiz answer` with them in question order, like `shipquiz answer 2,1,3`. It grades locally and prints a review. Show the developer the whole review.
5. Exit 0 means they passed. Celebrate: lead your reply with the `🚢 ✅ 🎉  Cleared to ship!` line exactly as printed, emoji included, then push again. The hook won't ask about this change again.
6. Exit 1 means they missed something. Offer the choices the output lists, and let the developer pick:
   - fresh questions on what they missed: `shipquiz quiz --json --retry`, then back to step 3
   - start over: `shipquiz quiz --json --again`
   - push anyway: `git push --no-verify`, only if the developer says so
7. Never set `SHIPQUIZ_SKIP` or pass `--no-verify` unless the developer explicitly asks to skip.

If a push fails with "this push needs a quick quiz, and there's no terminal here", start at step 2. That quiz asks about exactly the push that was held.

## Install

Hook (local gate):

```bash
curl -fsSL https://shipquiz.com/install.sh | sh
export PATH="$HOME/.shipquiz/bin:$PATH"
shipquiz install
```

GitHub Action (pull request gate):

```bash
shipquiz github-action
```

The command asks for the provider, model, and LLM API key, writes `.github/workflows/shipquiz.yml`, and tells you to set the repository secret `SHIPQUIZ_LLM_API_KEY`. That secret is the model provider key. The key is not written into the workflow. Require the `shipquiz` check if a failed quiz should block merging. The pull request author ticks an answer per question in the quiz comment, then ticks the lock-in box; ticks from anyone else are ignored. On forks, the author replies with their picks in order instead.

Agent skill (this file), from the repository root. Claude Code reads `.claude/skills`. Cursor reads that folder and `.agents/skills`.

```bash
mkdir -p .claude/skills/shipquiz .agents/skills
curl -fsSL https://shipquiz.com/skill/SKILL.md -o .claude/skills/shipquiz/SKILL.md
cp -R .claude/skills/shipquiz .agents/skills/
```

## Rules the quiz enforces

- Questions are only about what this diff changes. Do not ask about the rest of the application.
- In a terminal, press 1, 2, or 3. Through an agent, the developer picks in chat and the agent runs `shipquiz answer`. Answers are held until the end, then misses are explained. `?` means not sure and counts as a miss.
- Ask one question per distinct change. Most quizzes have 1–3 questions. Use 4–5 only when the diff has that many distinct changes. Hard cap is 5.
- Pass only when every question is correct.
- Lockfiles and `skip_paths` in `.shipquiz.toml` skip the quiz. A trivial code change still gets one question.
- The same diff is cached. A passed diff is not asked again unless the user runs `shipquiz quiz --again`.
- With no terminal (an IDE's git button, a GUI client, an agent), the hook holds the push and says how to take the quiz. Passing it lets the next push through.
- On a hook timeout, the push is allowed and a warning is printed. After a miss, the user can push anyway, try fresh questions on what they missed, or start over with a new quiz.

## Config

Global config is `~/.config/shipquiz/config.toml`. The API key is in the macOS Keychain, or a mode-0600 file on Linux. Per-repo overrides live in `.shipquiz.toml` (`model`, `skip_paths`, `question_style`).

`question_style` is `default`, `failure-modes`, or `data-flow`.
