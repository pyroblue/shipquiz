# ShipQuiz

You're the captain. Ship only what you can explain.

ShipQuiz asks a few questions about your change. It can block `git push`, fail a CI check, or run on its own as a skill. You might not have written the code. You still have to understand what changed. You use your own API key and model. The diff never goes to a ShipQuiz server.

Use a pre-push hook, a GitHub Action, or an agent skill. All three run the same command-line tool, which calls your model provider. ShipQuiz does not store API keys or diffs.

macOS and Linux. The site is [shipquiz.com](https://shipquiz.com). Source is [github.com/pyroblue/shipquiz](https://github.com/pyroblue/shipquiz).

## Install

Paste the install command on a Mac or Linux machine. It downloads ShipQuiz into `~/.shipquiz/bin` and adds that directory to `.zshrc` or `.bashrc` if it is not already there. Re-running it is safe. Setup then asks for your API key, a model, and whether to quiz this repo before a push.

```bash
curl -fsSL https://shipquiz.com/install.sh | sh
export PATH="$HOME/.shipquiz/bin:$PATH"
```

Run the path line if you want to stay in the same terminal. A new one already finds `shipquiz` on its own.

Have the repo checked out and want to build it yourself? Go is required.

```bash
mkdir -p ~/.shipquiz/bin
go build -o ~/.shipquiz/bin/shipquiz ./cmd/shipquiz
shipquiz setup
shipquiz install
```

`make install` builds the same binary into `~/.shipquiz/bin`. `make build` writes `dist/shipquiz`.

Setup does this:

1. If a config already exists, setup asks before replacing it.
2. Pick anthropic, openai, gemini, or xai. Gemini and xAI use the OpenAI API.
3. The API key is read from the terminal and stored in the macOS Keychain, or in a file only you can read on Linux.
4. ShipQuiz lists that provider's models and lets you pick one. The default is a fast model for that provider.
5. You can send a one-token test to check that the key and model work.
6. Inside a git repo, setup offers to install the pre-push hook.

Set `base_url` when you use a host that speaks the OpenAI API. For Anthropic, `base_url` is the site origin, such as `https://api.anthropic.com`. For OpenAI, Gemini, and xAI it is the API root, and it already includes the version, such as `https://api.openai.com/v1` or `https://api.x.ai/v1`.

`SHIPQUIZ_LLM_API_KEY` overrides the saved key. That is the model provider key CI sends as a repository secret.

## Commands

| Command | What it does |
| --- | --- |
| `shipquiz setup` | Choose a provider, store the API key, and pick a model. |
| `shipquiz install` | Install the pre-push hook in the current repo. |
| `shipquiz uninstall` | Remove the hook and restore the previous one. |
| `shipquiz quiz` | Ask about the current change. Saved questions for this diff are reused. |
| `shipquiz quiz --cached` | Use a saved quiz only. Exits with an error if there isn't one. |
| `shipquiz quiz --again` | Ask again even if this diff already passed. |
| `shipquiz quiz --json` | For agents: print the questions without the answer key. `--retry` asks fresh questions on what was missed. |
| `shipquiz answer 2,1` | For agents: grade the developer's picks, in question order. `?` means not sure. |
| `shipquiz status` | Show the config, the hook, and whether the API key works. |
| `shipquiz config` | Print the config that will be used, including repo overrides. |
| `shipquiz config set KEY VALUE` | Update one global setting, such as `quiz.timeout_seconds`. |
| `shipquiz github-action` | Ask for the provider, model, and LLM API key, write the workflow, and show the secret to set. |
| `shipquiz github-action --print` | Print the workflow without asking. |
| `shipquiz update` | Replace this binary with the latest GitHub release. |

Interactive commands check for a newer release about once a day and ask before replacing this binary. `SHIPQUIZ_NO_UPDATE=1` skips that check. The hook and GitHub Action do not ask.

The hook calls `shipquiz hook-run`. GitHub Actions calls `shipquiz action-run`. Neither is a command you type.

## Config

Global config is `~/.config/shipquiz/config.toml`. A repo may add `.shipquiz.toml`. Repo values override the global file for the keys they set.

```toml
provider = "anthropic"
model = "claude-sonnet-5-5"
# base_url = "" # optional OpenAI-compatible host
# The API key lives in the macOS Keychain, or a 0600 file on Linux.

[quiz]
min_questions = 1
max_questions = 5
timeout_seconds = 60

[hooks]
pre_push = true
```

A repo file can override the model, skip paths, and question style:

```toml
model = "claude-haiku-5-5"
skip_paths = ["**/*_test.go", "docs/**", "*.md"]
question_style = "default" # default | failure-modes | data-flow
```

`question_style` is `default`, `failure-modes`, or `data-flow`. Default asks about what this diff changes. Failure-modes asks what this change can break. Data-flow asks you to follow one value this change moves.

`shipquiz config set quiz.timeout_seconds 15` writes the global file. Keys you can set: `provider`, `model`, `base_url`, `question_style`, `quiz.min_questions`, `quiz.max_questions`, `quiz.timeout_seconds`, `hooks.pre_push`.

## Hook

`shipquiz install` adds a pre-push hook. Git sends it the commits you are about to push. If you pass, the push goes through. If you don't, it stops.

The hook is a short shell script. It runs the CLI with the commits git was about to push. If you already had a pre-push hook, ShipQuiz moves it to `pre-push.previous` and runs it after you pass. `shipquiz uninstall` puts the old hook back.

- Empty diffs, lockfiles, and paths in `skip_paths` skip the quiz and let the push continue.
- Questions are saved by the two commits, the diff, the model, and the question style. A diff you already passed is not asked again.
- A failed quiz stops the push until you pass or choose to push anyway.
- If the model times out, the hook prints a warning and lets the push through.
- `SHIPQUIZ_SKIP=1` prints a skip line and lets the push through. `git push --no-verify` skips the hook entirely.
- Set `hooks.pre_push` to false to leave the hook installed but skip the quiz.

You answer in the terminal, one question at a time, by pressing 1, 2, or 3. Press `?` if you're not sure; it counts as a miss. Answers are held until the end, then ShipQuiz walks through anything you missed: why your pick was tempting, the right answer, and what the change does. Scoring is local.

## GitHub Action

On a pull request, the Action posts the quiz as a comment and opens a check named `shipquiz` with the result `action_required`. Require that check in branch protection if you want it to block merging. The diff is sent to your model provider, not to shipquiz.

The pull request author ticks one answer per question, then ticks **Final answer, lock it in, I'm ready to ship!** About 30 seconds later the same comment shows the result:

- **Cleared to ship.** The check passes.
- **Not quite yet.** The comment shows how many are left to revisit, then asks the missed questions again with the boxes cleared. The ones already right show ✅ and their answer. The details are on the `shipquiz` check's page, out of the conversation: what was picked, why it was tempting, the right answer, and what the change does. Lock in again to pass. The check stays `action_required` until they pass. A miss doesn't fail the job.

The `shipquiz` check is green only when the author passed a quiz. With no quiz, it's gray (neutral), doesn't block merging, and its title says why:

- **Not quizzed: no questions survived validation.** ShipQuiz wrote questions twice, and its second pass rejected all of them.
- **Not quizzed: nothing to quiz.** The diff is empty, or it only touches lockfiles or `skip_paths`.

If a question has no pick or two picks, the comment keeps the ticks and says which one to fix.

Only the pull request author's ticks and replies count. GitHub lets anyone with write access tick boxes in a comment, but ShipQuiz ignores anyone else's. Boxes can't be ticked on pull requests from forks, so the author can reply with their picks in order instead, such as `2, 1, 3`. After a miss, they reply with picks for the questions asked again.

There's one quiz comment per pull request. A new push replaces its quiz in place.

The answer key travels in the comment, sealed with a key derived from `SHIPQUIZ_LLM_API_KEY`: it can't be read, edited, or moved to another pull request. Each set of questions also gets a round id stored on the check, so pasting an older copy of the comment back from its edit history doesn't count. Grading is local, so answering costs no model call.

The Action reads `.shipquiz.toml` from the pull request's base commit, not from the pull request itself, so a pull request can't change its own quiz settings or skip paths. It never reads `base_url` from `.shipquiz.toml`: that decides where the API key is sent, so only the `SHIPQUIZ_BASE_URL` secret sets it.

Repository secrets:

| Secret | Purpose |
| --- | --- |
| `SHIPQUIZ_LLM_API_KEY` | Model provider key. Required. If missing, the job warns and continues. |
| `SHIPQUIZ_PROVIDER` | `anthropic`, `openai`, `gemini`, or `xai`. Overrides the workflow default. |
| `SHIPQUIZ_MODEL` | Model id for that provider. Overrides the workflow default. |
| `SHIPQUIZ_BASE_URL` | Optional custom API root. |

The workflow reads those secrets. A hardcoded provider in the YAML is only the fallback when the secret is empty.

Ticks and replies run the workflow from the default branch (`main`). That file must also read these secrets, and it must listen for `edited` comments, or ticking a box does nothing. Re-run `shipquiz github-action` after upgrading to get the current workflow.

`shipquiz github-action` asks which provider and model to use, reads the LLM API key, writes `.github/workflows/shipquiz.yml`, and prints the secret to set. It can set that secret with `gh` when the repo has a GitHub remote. The key is not written into the workflow file. `--print` prints the file without asking. This repo already has that file. The Action installs with `install.sh --no-setup` and runs `shipquiz action-run`. Pushes to `main` publish a GitHub release the installer downloads.

## Skill

The skill has your agent quiz you when a change is about to commit, push, or open a pull request. You can also invoke it by name. An agent's shell has no terminal, so the quiz comes in two steps: `shipquiz quiz --json` prints the questions without the answer key, the agent asks you in chat, and `shipquiz answer 2,1` grades your picks on your machine. In Claude Code, the questions show up as clickable options. The skill tells the agent never to answer for you. It is not a gate: the hook is what holds the push. If the CLI is missing, the skill stops and shows the install commands.

### Pushing without a terminal

An editor's git button, a GUI client, or an agent pushes without a terminal, so the hook can't ask anything. It holds the push and says how to take the quiz. Run `shipquiz quiz` in a terminal (or have the agent use `--json`): it asks about exactly the push that was held. Once you pass, push again and it goes through.

Claude Code and Cursor both read `.claude/skills`. Cursor also reads `.agents/skills`, which covers the other agents that look there.

```bash
mkdir -p .claude/skills/shipquiz .agents/skills
curl -fsSL https://shipquiz.com/skill/SKILL.md -o .claude/skills/shipquiz/SKILL.md
cp -R .claude/skills/shipquiz .agents/skills/
```

The same file is in this repo at `skills/shipquiz/SKILL.md` and on the site at [shipquiz.com/skill/SKILL.md](https://shipquiz.com/skill/SKILL.md). Commit both copies if the whole team should get it.

## Scoring

Every question has to be right to pass. Answers are graded on your machine against the quiz's answer key, so grading is instant and the same every time. Results read as a tally, like "2 of 3", never a score.

Questions have to be about what this diff changes. They do not ask about the rest of the application. Most quizzes have 1–3 questions; 4–5 are reserved for diffs with that many distinct changes. The hard cap is 5. Questions favor small scenarios ("say someone pushes a new branch — what happens now?") over recalling names from the diff. Each has one correct choice and two reasonable misreadings. If you pick a wrong one, ShipQuiz explains why it was tempting and what actually happens. Even a trivial change gets one question.

After a failed quiz, you can push anyway, try fresh questions on what you missed, or start over with a new quiz. Fresh questions test the same ideas from a new angle, so the answers you just read don't give them away. Push anyway remembers that you read the answers, so the next push of this diff is allowed.

Before a quiz is shown, a second model call answers each question without the answer key. Any question where it disagrees with the key is dropped, because a wrong key or an ambiguous question shouldn't stand between you and a push. If no question survives twice, there's no quiz for that change, and on a pull request the check says so.

The model sees the whole function around each change, not just the changed lines, so it can ask what the change does to the code around it. Very large diffs fall back to the changed lines only.

The quiz is skipped only when the diff is empty, when it only touches lockfiles, or when every file matches `skip_paths`.

## Website

The marketing site and docs live in `website/`. Point Vercel at that directory. The docs page is the long form of this file.

```bash
cd website
npm install
npm run dev
```

## Tests

`go test ./...` covers config merging, skipped paths, grading, the hook installer, and comment parsing.
