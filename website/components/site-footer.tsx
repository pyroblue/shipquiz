import Link from "next/link";

/** Footer. There's no ShipQuiz server: diffs go only to the user's model provider. */
export function SiteFooter() {
  return (
    <footer className="mt-20 border-t-2 border-mark text-ink">
      <div className="mx-auto flex max-w-6xl flex-col gap-3 px-5 py-8 text-sm sm:flex-row sm:items-center sm:justify-between">
        <p className="text-muted">
          macOS and Linux. Your API key, your model. Diffs go only to your model provider.
        </p>
        <div className="flex gap-5">
          <Link href="/docs" className="hover:underline">
            Docs
          </Link>
          <a href="https://github.com/pyroblue/shipquiz" className="hover:underline">
            GitHub
          </a>
        </div>
      </div>
    </footer>
  );
}
