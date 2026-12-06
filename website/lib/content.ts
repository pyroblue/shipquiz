/** One-line installer. Serves from this site at /install.sh. */
export const installCommand = "curl -fsSL https://shipquiz.com/install.sh | sh";

/** Path export for the shell that just ran the installer. */
export const pathExport = 'export PATH="$HOME/.shipquiz/bin:$PATH"';

/** Build the CLI from a checkout of this repo. */
export const sourceBuild = `mkdir -p ~/.shipquiz/bin
go build -o ~/.shipquiz/bin/shipquiz ./cmd/shipquiz
shipquiz setup
shipquiz install`;

/** Install the agent skill where Claude Code and Cursor both look. */
export const skillInstall = `mkdir -p .claude/skills/shipquiz .agents/skills
curl -fsSL https://shipquiz.com/skill/SKILL.md -o .claude/skills/shipquiz/SKILL.md
cp -R .claude/skills/shipquiz .agents/skills/`;

/** Global config written by shipquiz setup. */
export const globalConfig = `provider = "anthropic"
model = "claude-sonnet-5-5"
# base_url = "" # optional OpenAI-compatible host
# The API key lives in the macOS Keychain, or a 0600 file on Linux.

[quiz]
min_questions = 1
max_questions = 5
timeout_seconds = 60

[hooks]
pre_push = true
`;

/** Optional per-repo override committed next to the code. */
export const repoConfig = `model = "claude-haiku-5-5"
skip_paths = ["**/*_test.go", "docs/**", "*.md"]
question_style = "default" # default | failure-modes | data-flow
`;

/** Workflow written by `shipquiz github-action`. */
export const workflowYaml = `name: shipquiz

on:
  pull_request:
    types: [opened, synchronize, reopened]
  issue_comment:
    types: [created, edited]

permissions:
  contents: read
  pull-requests: write
  checks: write

jobs:
  quiz:
    # Runs on a push to the pull request, on a reply from its author, and when
    # the author ticks "lock it in" (or, on older comments, "try fresh
    # questions") in the quiz comment. Ticking an answer box on its own, or a
    # comment from anyone else (a reviewer, a deploy bot), doesn't start a run.
    if: >-
      github.event_name == 'pull_request' ||
      (github.event_name == 'issue_comment' && github.event.issue.pull_request && (
        (github.event.action == 'created' &&
          github.event.comment.user.login == github.event.issue.user.login &&
          !contains(github.event.comment.body, '<!-- shipquiz')) ||
        (github.event.action == 'edited' &&
          github.event.comment.user.login == 'github-actions[bot]' &&
          github.event.sender.login == github.event.issue.user.login &&
          (contains(github.event.comment.body, '- [x] **Final answer') || contains(github.event.comment.body, '- [x] **Try fresh questions')))
      ))
    # One run per pull request at a time, so two runs never rewrite the quiz
    # comment over each other. This sits on the job, not the workflow, so
    # comments that skip the job don't take a place in the queue.
    concurrency:
      group: shipquiz-\${{ github.event.pull_request.number || github.event.issue.number }}
      cancel-in-progress: false
    runs-on: ubuntu-latest
    steps:
      - name: Resolve checkout ref
        id: target
        run: |
          if [ "\${{ github.event_name }}" = "pull_request" ]; then
            echo "ref=\${{ github.event.pull_request.head.sha }}" >> "$GITHUB_OUTPUT"
          else
            echo "ref=refs/pull/\${{ github.event.issue.number }}/head" >> "$GITHUB_OUTPUT"
          fi

      - name: Checkout
        uses: actions/checkout@v4
        with:
          fetch-depth: 0
          ref: \${{ steps.target.outputs.ref }}

      - name: Install shipquiz
        run: |
          curl -fsSL https://shipquiz.com/install.sh | sh -s -- --no-setup
          echo "$HOME/.shipquiz/bin" >> "$GITHUB_PATH"

      - name: Run the quiz
        env:
          SHIPQUIZ_LLM_API_KEY: \${{ secrets.SHIPQUIZ_LLM_API_KEY }}
          SHIPQUIZ_PROVIDER: \${{ secrets.SHIPQUIZ_PROVIDER || 'anthropic' }}
          SHIPQUIZ_MODEL: \${{ secrets.SHIPQUIZ_MODEL || 'claude-sonnet-5-5' }}
          SHIPQUIZ_BASE_URL: \${{ secrets.SHIPQUIZ_BASE_URL }}
          GITHUB_TOKEN: \${{ secrets.GITHUB_TOKEN }}
        run: |
          if [ -z "$SHIPQUIZ_LLM_API_KEY" ]; then
            echo "::warning::shipquiz: SHIPQUIZ_LLM_API_KEY is not set, so this quiz was skipped"
            exit 0
          fi
          shipquiz action-run
`;

export const commands: { command: string; detail: string }[] = [
  { command: "shipquiz setup", detail: "Choose a provider, store the API key, and pick a model." },
  { command: "shipquiz install", detail: "Install the pre-push hook in the current repo." },
  { command: "shipquiz uninstall", detail: "Remove the hook and restore the previous one." },
  { command: "shipquiz quiz", detail: "Ask about the current change. Saved questions for this diff are reused." },
  { command: "shipquiz quiz --cached", detail: "Use a saved quiz only. Exits with an error if there isn't one." },
  { command: "shipquiz quiz --again", detail: "Ask again even if this diff already passed." },
  { command: "shipquiz quiz --json", detail: "For agents: print the questions without the answer key. Add --retry for fresh questions on misses." },
  { command: "shipquiz answer 2,1", detail: "For agents: grade the developer's picks, in question order. ? means not sure." },
  { command: "shipquiz status", detail: "Show the config, the hook, and whether the API key works." },
  { command: "shipquiz config", detail: "Print the config that will be used, including repo overrides." },
  { command: "shipquiz config set KEY VALUE", detail: "Update one global setting, such as quiz.timeout_seconds." },
  { command: "shipquiz github-action", detail: "Ask for the provider, model, and LLM API key, write the workflow, and show the secret to set." },
  { command: "shipquiz github-action --print", detail: "Print the workflow without asking." },
  { command: "shipquiz update", detail: "Replace this binary with the latest GitHub release." },
];

/** The commands worth knowing on day one. The docs list them all. */
export const homeCommands = [
  "shipquiz setup",
  "shipquiz install",
  "shipquiz quiz",
  "shipquiz github-action",
  "shipquiz update",
];

/** Short answers to what people ask before installing. */
/** FAQ answers mark code with backticks; the page renders it as monospace. */
export const faq: { question: string; answer: string }[] = [
  {
    question: "What does it cost?",
    answer:
      "ShipQuiz is free. A quiz is a few small calls to your own model provider, on your own key, usually a few cents or less.",
  },
  {
    question: "How long does a push wait?",
    answer:
      "Questions usually show up in 10 to 20 seconds. A change you've passed isn't asked about again.",
  },
  {
    question: "What gets sent where?",
    answer:
      "The diff goes to the model provider you chose, with your key. There's no ShipQuiz server, so nothing goes to us.",
  },
  {
    question: "Can I skip it?",
    answer:
      "Yes. `SHIPQUIZ_SKIP=1 git push` or `git push --no-verify` skips one push, and after a miss you can push anyway. It's a seatbelt, not a lock.",
  },
  {
    question: "What if a question is wrong?",
    answer:
      "Before you see a quiz, a second pass answers every question without the answer key and drops any it disagrees with. If none hold up, there's no quiz that time. On a pull request, the `shipquiz` check goes gray and says the author wasn't quizzed, so green always means they passed.",
  },
  {
    question: "I push from my editor or an agent.",
    answer:
      "With no terminal to ask in, the hook holds the push and says how to take the quiz. Run `shipquiz quiz` once, or let your agent ask you, then push again.",
  },
];
