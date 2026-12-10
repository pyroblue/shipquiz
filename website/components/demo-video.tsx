"use client";

import { useEffect, useRef } from "react";
import { useInView, useReducedMotion } from "@/lib/motion";

type Props = {
  /** The bar above the video, like the other demo frames. */
  label: string;
  src: string;
  poster: string;
  width: number;
  height: number;
  /** What the recording shows, for screen readers. */
  description: string;
};

/**
 * A real recording in the demo frame. It plays muted on a loop while it's on
 * screen; with reduced motion it shows the poster and waits for a click.
 */
export function DemoVideo({ label, src, poster, width, height, description }: Props) {
  const rootRef = useRef<HTMLDivElement>(null);
  const videoRef = useRef<HTMLVideoElement>(null);
  const reduced = useReducedMotion();
  const visible = useInView(rootRef);

  useEffect(() => {
    const video = videoRef.current;
    if (!video || reduced) return;
    if (visible) void video.play().catch(() => {});
    else video.pause();
  }, [reduced, visible]);

  return (
    <div ref={rootRef} className="border border-line border-t-[3px] border-t-mark bg-card">
      <div className="bg-ink px-4 py-2 text-[11px] font-bold tracking-[0.07em] text-white uppercase">
        {label}
      </div>
      <video
        ref={videoRef}
        className="block h-auto w-full"
        src={src}
        poster={poster}
        width={width}
        height={height}
        muted
        loop
        playsInline
        preload="metadata"
        controls={reduced}
        aria-label={description}
      />
    </div>
  );
}
