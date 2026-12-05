import type { Metadata, Viewport } from "next";
import { Newsreader, Special_Elite } from "next/font/google";
import localFont from "next/font/local";
import { RepoBadge } from "@/components/repo-badge";
import { NauticalScatter } from "@/components/nautical-scatter";
import { SiteFooter } from "@/components/site-footer";
import { SiteHeader } from "@/components/site-header";
import "./globals.css";

const body = Newsreader({
  subsets: ["latin"],
  weight: ["400", "500", "600", "700"],
  variable: "--font-body",
});

const display = localFont({
  src: "./fonts/Galley.ttf",
  weight: "500",
  variable: "--font-display",
});

const typewriter = Special_Elite({
  subsets: ["latin"],
  weight: "400",
  variable: "--font-typewriter",
});

const description =
  "You're the captain. ShipQuiz asks a few friendly questions about what your change does before it ships: on git push, on the pull request, or in your agent's chat. You might not have written every line. You should still know what it does. Your key, your model; the diff goes only to your model provider.";

export const metadata: Metadata = {
  metadataBase: new URL("https://shipquiz.com"),
  title: {
    default: "ShipQuiz — ship only what you can explain",
    template: "%s · ShipQuiz",
  },
  description,
  openGraph: {
    siteName: "ShipQuiz",
    type: "website",
    images: [
      {
        url: "/og.png",
        width: 1200,
        height: 630,
        alt: "ShipQuiz across the hull of a ship. Ship only what you can explain.",
      },
    ],
  },
  twitter: {
    card: "summary_large_image",
    images: ["/og.png"],
  },
};

/** Navy browser chrome, the same ink as the mark and the header. */
export const viewport: Viewport = {
  themeColor: "#1a3148",
};

/** A hand-drawn serif for titles, a text serif, and a typewriter for commands. */
export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html
      lang="en"
      className={`${body.variable} ${display.variable} ${typewriter.variable} h-full`}
    >
      <body className="flex min-h-full flex-col">
        <SiteHeader badge={<RepoBadge />} />
        <div className="relative min-w-0 flex-1 overflow-x-clip">
          <NauticalScatter />
          <div className="relative z-10">{children}</div>
        </div>
        <SiteFooter />
      </body>
    </html>
  );
}
