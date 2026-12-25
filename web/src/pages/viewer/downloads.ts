import { useCallback, useRef } from "react";
import type { ArtifactDetail } from "../../api";
import { confirm } from "../../components/Confirm";
import { downloadBlob } from "../../lib/clipboard";
import { formatBytes } from "../../lib/format";
import type { PageRequest, Reply } from "./pageBridge";

// Same allowlist as Claude artifacts, so a page behaves alike in both.
const EXTENSIONS = new Set(
  "gif png jpg jpeg webp mp4 webm mov txt json md docx pptx epub csv ttf html svg pdf xlsx zip fig ics mp3 m4a tif tiff otf woff2 psd ai sketch step stp stl 3mf".split(" "),
);
const MAX_NAME_BYTES = 240;
const MAX_DECLINES_PER_MINUTE = 3;
const enc = new TextEncoder();

function clip(s: string, bytes: number) {
  let out = "";
  let n = 0;
  for (const ch of s) {
    n += enc.encode(ch).length;
    if (n > bytes) break;
    out += ch;
  }
  return out;
}

// Invisible and bidi characters could disguise the real extension; separators could reach other folders.
export function cleanFilename(raw: string): { name: string; ext: string } {
  let name = raw
    .normalize("NFC")
    .replace(/[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/gu, "")
    .replace(/[/\\:*?"<>|]/g, "_")
    .replace(/\s+/g, " ")
    .trim()
    .replace(/^[.\s]+/, "");
  const dot = name.lastIndexOf(".");
  const ext = dot > 0 ? name.slice(dot + 1).toLowerCase() : "";
  if (enc.encode(name).length > MAX_NAME_BYTES) {
    const tail = dot > 0 ? name.slice(dot) : "";
    name = clip(name.slice(0, name.length - tail.length), MAX_NAME_BYTES - enc.encode(tail).length).trimEnd() + tail;
  }
  return { name, ext };
}

// useDownloads saves a file the page generated, once the visitor accepts its final name and size.
export function useDownloads(artifact: ArtifactDetail | null) {
  const open = useRef(false);
  const declines = useRef<number[]>([]);
  const title = useRef("");
  title.current = artifact?.title || "This page";

  return useCallback(async (d: PageRequest, reply: Reply) => {
    const fail = (code: string, message: string) => reply(undefined, { code, message });
    const data = d.data;
    if (typeof d.filename !== "string" || d.filename.length > 512 || !(data instanceof Blob) || !data.size) {
      return fail("bad_request", "Expected a filename and non-empty data");
    }
    const { name, ext } = cleanFilename(d.filename);
    if (!EXTENSIONS.has(ext)) return fail("rejected_extension", `Files ending in "${ext ? "." + ext : name}" cannot be saved`);
    if (open.current) return fail("rate_limited", "A download prompt is already open");
    const now = Date.now();
    declines.current = declines.current.filter((t) => now - t < 60_000);
    if (declines.current.length >= MAX_DECLINES_PER_MINUTE) return fail("rate_limited", "Too many declined downloads, try again in a minute");

    open.current = true;
    try {
      const ok = await confirm({
        title: "Save a file from this page?",
        message: `“${title.current}” wants to save “${name}” (${formatBytes(data.size)}) to your device.`,
        confirmLabel: "Save",
      });
      if (!ok) {
        declines.current.push(Date.now());
        return fail("declined", "The visitor did not save the file");
      }
    } finally {
      open.current = false;
    }
    // octet-stream keeps the browser from renaming the file after a guessed type.
    downloadBlob(name, data, "application/octet-stream");
    reply({ status: "saved" });
  }, []);
}
