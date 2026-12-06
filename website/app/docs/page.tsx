import type { Metadata } from "next";
import { CodeBlock } from "@/components/code-block";
import {
  commands,
  globalConfig,
  installCommand,
  pathExport,
  repoConfig,
  skillInstall,
  sourceBuild,
  workflowYaml,
} from "@/lib/content";

export const metadata: Metadata = {
  title: "Docs",
  description:
    "Setup, config, the pre-push hook, the GitHub Action, and the agent skill for shipquiz.",
};

const toc = [
  ["setup", "Setup"],
  ["commands", "Commands"],
  ["config", "Config"],
  ["hook", "Hook"],
  ["action", "GitHub Action"],
  ["skill", "Skill"],
  ["scoring", "Scoring"],
  ["source", "From source"],
];

/** Reference for installing and operating shipquiz. */
export default function DocsPage() {
  return (
    <main className="mx-auto max-w-6xl px-5 py-10">
      <div className="grid min-w-0 gap-10 lg:grid-cols-[14rem_1fr]">
      <aside className="lg:sticky lg:top-24 lg:self-start">
        <p className="text-xs tracking-[0.08em] text-stamp">ON THIS PAGE</p>
        <nav className="mt-4 flex flex-wrap gap-x-4 gap-y-2 text-sm lg:flex-col">
          {toc.map(([id, label]) => (
            <a key={id} href={`#${id}`} className="text-muted hover:text-ink">
              {label}
            </a>
          ))}
        </nav>
      </aside>

      <div className="min-w-0 space-y-16">
        <header>
          <h1 className="font-serif text-4xl">Docs</h1>
          <p className="mt-4 max-w-2xl leading-relaxed text-muted">
            Use a pre-push hook, a GitHub Action, or an agent skill. All three
            run the same command-line tool, which calls your model provider.
            ShipQuiz does not store API keys or diffs.
          </p>
        </header>

        <section id="setup" className="space-y-4">
          <h2 className="font-serif text-3xl">Setup</h2>
          <p className="leading-relaxed text-muted">
            The installer detects macOS or Linux and your architecture, downloads
            the release into <code className="font-mono text-ink">~/.shipquiz/bin</code>,
            and appends that directory to <code className="font-mono text-ink">.zshrc</code> or{" "}
            <code className="font-mono text-ink">.bashrc</code> if it is not already there.
            Re-running it is safe.
          </p>
          <CodeBlock label="install" code={`${installCommand}\n${pathExport}`} />
          <ol className="list-decimal space-y-2 pl-5 leading-relaxed text-muted">
            <li>If a config already exists, setup asks before replacing it.</li>
            <li>Pick anthropic, openai, gemini, or xai. Gemini and xAI use the OpenAI API.</li>
            <li>The API key is read from the terminal and stored in the macOS Keychain, or in a file only you can read on Linux.</li>
            <li>ShipQuiz lists that provider’s models and lets you pick one. The default is a fast model for that provider.</li>
            <li>You can send a one-token test to check that the key and model work.</li>
            <li>Inside a git repo, setup offers to install the pre-push hook.</li>
          </ol>
          <p className="leading-relaxed text-muted">
            Set <code className="font-mono text-ink">base_url</code> when you use a host that speaks the OpenAI API.
            For Anthropic, <code className="font-mono text-ink">base_url</code> is the site origin, such as{" "}
            <code className="font-mono text-ink">https://api.anthropic.com</code>. For OpenAI, Gemini, and xAI it is the API root, and it already includes the version, such as <code className="font-mono text-ink">https://api.openai.com/v1</code> or <code className="font-mono text-ink">https://api.x.ai/v1</code>.
          </p>
        </section>

        <section id="commands" className="space-y-4">
          <h2 className="font-serif text-3xl">Commands</h2>
          <dl className="divide-y divide-line">
            {commands.map((item) => (
              <div key={item.command} className="grid gap-2 py-4 md:grid-cols-[22rem_1fr]">
                <dt className="font-mono text-sm">{item.command}</dt>
                <dd className="text-muted">{item.detail}</dd>
              </div>
            ))}
          </dl>
          <p className="text-sm leading-relaxed text-muted">
            The hook calls <code className="font-mono text-ink">shipquiz hook-run</code>.
            GitHub Actions calls <code className="font-mono text-ink">shipquiz action-run</code>.
            Neither is a command you type.
          </p>
        </section>

        <section id="config" className="space-y-4">
          <h2 className="font-serif text-3xl">Config</h2>
          <p className="leading-relaxed text-muted">
            Global config is <code className="font-mono text-ink">~/.config/shipquiz/config.toml</code>.
            A repo may add <code className="font-mono text-ink">.shipquiz.toml</code>. Repo values override the global file for the keys they set.
          </p>
          <CodeBlock label="~/.config/shipquiz/config.toml" code={globalConfig.trim()} />
          <CodeBlock label=".shipquiz.toml" code={repoConfig.trim()} />
          <p className="leading-relaxed text-muted">
            <code className="font-mono text-ink">question_style</code> is{" "}
            <code className="font-mono text-ink">default</code>,{" "}
            <code className="font-mono text-ink">failure-modes</code>, or{" "}
            <code className="font-mono text-ink">data-flow</code>.
            Default asks about what this diff changes. Failure-modes asks what this change can break. Data-flow asks you to follow one value this change moves.
          </p>
          <p className="leading-relaxed text-muted">
            <code className="font-mono text-ink">shipquiz config set quiz.timeout_seconds 15</code> writes the global file.
            Keys you can set: <code className="font-mono text-ink">provider</code>,{" "}
            <code className="font-mono text-ink">model</code>,{" "}
            <code className="font-mono text-ink">base_url</code>,{" "}
            <code className="font-mono text-ink">question_style</code>,{" "}
            <code className="font-mono text-ink">quiz.min_questions</code>,{" "}
            <code className="font-mono text-ink">quiz.max_questions</code>,{" "}
            <code className="font-mono text-ink">quiz.timeout_seconds</code>,{" "}
            <code className="font-mono text-ink">hooks.pre_push</code>.
          </p>
        </section>

        <section id="hook" className="space-y-4">
          <h2 className="font-serif text-3xl">Hook</h2>
          <p className="leading-relaxed text-muted">
            The hook is a short shell script. It runs the CLI with the commits git was about to push.
            If you already had a pre-push hook, ShipQuiz moves it to <code className="font-mono text-ink">pre-push.previous</code> and runs it after you pass.
            <code className="font-mono text-ink"> shipquiz uninstall</code> puts the old hook back.
          </p>
          <ul className="list-disc space-y-2 pl-5 leading-relaxed text-muted">
            <li>Empty diffs, lockfiles, and paths in <code className="font-mono text-ink">skip_paths</code> skip the quiz and let the push continue.</li>
            <li>Questions are saved by the two commits, the diff, the model, and the question style. A diff you already passed is not asked again.</li>
            <li>A failed quiz stops the push.</li>
            <li>If the model times out, the hook prints a warning and lets the push through.</li>
            <li>
              <code className="font-mono text-ink">SHIPQUIZ_SKIP=1</code> prints a skip line and lets the push through.{" "}
              <code className="font-mono text-ink">git push --no-verify</code> skips the hook entirely.
            </li>
            <li>Set <code className="font-mono text-ink">hooks.pre_push</code> to false to leave the hook installed but skip the quiz.</li>
          </ul>
          <p className="leading-relaxed text-muted">
            You answer in the terminal by pressing 1, 2, or 3. Press <code className="font-mono text-ink">?</code> if
            you&apos;re not sure; it counts as a miss. Answers are held until the end, then ShipQuiz walks through anything
            you missed: why your pick was tempting, the right answer, and what the change does.
          </p>
        </section>

        <section id="action" className="space-y-4">
          <h2 className="font-serif text-3xl">GitHub Action</h2>
          <p className="leading-relaxed text-muted">
            On a pull request, the Action writes the quiz, posts it as a comment, and opens a check named{" "}
            <code className="font-mono text-ink">shipquiz</code> with the result{" "}
            <code className="font-mono text-ink">action_required</code>. Require that check in branch protection if you want it to block merging.
            The diff is sent to your model provider, not to shipquiz.
          </p>
          <p className="leading-relaxed text-muted">
            The pull request author ticks one answer per question, then ticks{" "}
            <strong className="text-ink">Final answer, lock it in, I&apos;m ready to ship!</strong> About 30 seconds later
            the same comment shows the result. On a miss, the comment shows how many are left to revisit and asks the
            missed questions again, boxes cleared. The ones already right show their answer. The <code className="font-mono text-ink">shipquiz</code> check&apos;s
            page explains each one. Lock in again to pass.
          </p>
          <p className="leading-relaxed text-muted">
            The <code className="font-mono text-ink">shipquiz</code> check is green only when the author passed a
            quiz. With no quiz, it&apos;s gray (neutral), doesn&apos;t block merging, and its title says why:
          </p>
          <ul className="list-disc space-y-2 pl-5 leading-relaxed text-muted">
            <li>
              <strong className="text-ink">Not quizzed: no questions survived validation.</strong> ShipQuiz wrote
              questions twice, and its second pass rejected all of them.
            </li>
            <li>
              <strong className="text-ink">Not quizzed: nothing to quiz.</strong> The diff is empty, or it only touches
              lockfiles or <code className="font-mono text-ink">skip_paths</code>.
            </li>
          </ul>
          <p className="leading-relaxed text-muted">
            Only the author&apos;s ticks count. On pull requests from forks, where boxes can&apos;t be ticked, the author
            replies with their picks in order instead.
          </p>
          <CodeBlock
            label="fork reply"
            code={`2, 1, 3`}
          />
          <p className="leading-relaxed text-muted">
            The Action reads <code className="font-mono text-ink">.shipquiz.toml</code> from the pull request&apos;s base
            commit, so a pull request can&apos;t change its own quiz settings. Only the{" "}
            <code className="font-mono text-ink">SHIPQUIZ_BASE_URL</code> secret sets where the API key is sent.
          </p>
          <p className="leading-relaxed text-muted">
            The answer key is sealed inside the comment, so grading is instant and needs no model call. A miss keeps
            the check at action required; it doesn&apos;t fail the job. Set{" "}
            <code className="font-mono text-ink">SHIPQUIZ_LLM_API_KEY</code> to the model provider key.
            Optional secrets <code className="font-mono text-ink">SHIPQUIZ_PROVIDER</code> and{" "}
            <code className="font-mono text-ink">SHIPQUIZ_MODEL</code> override the workflow defaults.
            If the API key is missing, the job warns and continues.
          </p>
          <CodeBlock label=".github/workflows/shipquiz.yml" code={workflowYaml.trim()} />
          <p className="text-sm leading-relaxed text-muted">
            <code className="font-mono text-ink">shipquiz github-action</code> asks for the provider, model, and LLM API key, writes this file, and shows the secret to set.
            The key stays out of the file. <code className="font-mono text-ink">--print</code> prints the workflow without asking.
          </p>
        </section>

        <section id="skill" className="space-y-4">
          <h2 className="font-serif text-3xl">Skill</h2>
          <p className="leading-relaxed text-muted">
            Agents run commands without a terminal, so the skill splits the quiz in two.{" "}
            <code className="font-mono text-ink">shipquiz quiz --json</code> prints the questions without the answer key.
            The agent asks you in chat (in Claude Code, as clickable options), then runs <code className="font-mono text-ink">shipquiz answer 2,1</code>, which
            grades on your machine. The agent never answers for you and never sees the key. The skill is not a gate:
            the hook is what holds the push. If the CLI is missing, the skill stops and shows the install commands.
          </p>
          <p className="leading-relaxed text-muted">
            The same goes for any push without a terminal, like an editor&apos;s git button or a GUI client. The hook
            holds the push and says so. Run <code className="font-mono text-ink">shipquiz quiz</code> in a terminal, and
            it asks about exactly that push. Once you pass, push again.
          </p>
          <CodeBlock label="project skill" code={skillInstall} />
          <p className="leading-relaxed text-muted">
            The file is also at <a className="text-ink underline" href="/skill/SKILL.md">/skill/SKILL.md</a>.
            Commit both copies if the whole team should get it. Claude Code reads{" "}
            <code className="font-mono text-ink">.claude/skills</code>. Cursor reads that folder and{" "}
            <code className="font-mono text-ink">.agents/skills</code>.
          </p>
        </section>

        <section id="scoring" className="space-y-4">
          <h2 className="font-serif text-3xl">Scoring</h2>
          <p className="leading-relaxed text-muted">
            Every question has to be right to pass. Answers are graded on your machine against the quiz&apos;s answer
            key, so grading is instant and the same every time. Results read as a tally, like &ldquo;2 of 3&rdquo;,
            never a score.
          </p>
          <p className="leading-relaxed text-muted">
            Questions have to be about what this diff changes. They do not ask about the rest of the application.
            Most quizzes have 1–3 questions. Diffs with four or five distinct changes can have 4–5. Each question has
            one correct choice and two reasonable misreadings. A second, blind pass checks every answer key, and any
            question it disagrees with is dropped. If none survive, there&apos;s no quiz for that change. After a failed quiz, you can push anyway, try fresh questions on what
            you missed, or start over with a new quiz.
            The quiz is skipped only when the diff is empty, when it only touches lockfiles, or when every file matches{" "}
            <code className="font-mono text-ink">skip_paths</code>.
          </p>
        </section>

        <section id="source" className="space-y-4">
          <h2 className="font-serif text-3xl">From source</h2>
          <p className="leading-relaxed text-muted">
            From a checkout of this repo, with Go installed:
          </p>
          <CodeBlock label="build" code={sourceBuild} />
          <p className="leading-relaxed text-muted">
            <code className="font-mono text-ink">go test ./...</code> covers config merging, skipped paths, grading, the hook installer, and comment parsing.
            Point Vercel at the <code className="font-mono text-ink">website</code> directory to host this site.
            <code className="font-mono text-ink"> SHIPQUIZ_LLM_API_KEY</code> overrides the saved key. That is the model provider key CI sends as a repository secret.
          </p>
        </section>
      </div>
      </div>
    </main>
  );
}
