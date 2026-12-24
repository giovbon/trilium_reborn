import type { JSX } from "@solidjs/web";

export type IconName =
  | "search"
  | "plus"
  | "download"
  | "upload"
  | "archive"
  | "database"
  | "code"
  | "file-text"
  | "file"
  | "image"
  | "paperclip"
  | "chevron-right"
  | "chevron-down"
  | "chevron-up"
  | "more"
  | "link"
  | "unlink"
  | "arrow-up"
  | "arrow-down"
  | "trash"
  | "x"
  | "panel-right"
  | "panel-left"
  | "pilcrow"
  | "list"
  | "list-ordered"
  | "quote"
  | "braces"
  | "minus"
  | "undo"
  | "redo"
  | "external"
  | "restore"
  | "check"
  | "log-out";

const paths: Record<IconName, () => JSX.Element> = {
  search: () => (
    <>
      <circle cx="11" cy="11" r="7" />
      <path d="m20 20-3.5-3.5" />
    </>
  ),
  plus: () => (
    <>
      <path d="M12 5v14" />
      <path d="M5 12h14" />
    </>
  ),
  download: () => (
    <>
      <path d="M12 3v12" />
      <path d="m7 10 5 5 5-5" />
      <path d="M5 21h14" />
    </>
  ),
  upload: () => (
    <>
      <path d="M12 16V4" />
      <path d="m7 9 5-5 5 5" />
      <path d="M5 20h14" />
    </>
  ),
  archive: () => (
    <>
      <rect x="3" y="4" width="18" height="4" rx="1" />
      <path d="M5 8v11a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8" />
      <path d="M10 12h4" />
    </>
  ),
  database: () => (
    <>
      <ellipse cx="12" cy="5" rx="8" ry="3" />
      <path d="M4 5v6c0 1.7 3.6 3 8 3s8-1.3 8-3V5" />
      <path d="M4 11v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6" />
    </>
  ),
  code: () => (
    <>
      <path d="m8 7-5 5 5 5" />
      <path d="m16 7 5 5-5 5" />
    </>
  ),
  "file-text": () => (
    <>
      <path d="M14 3H6a1 1 0 0 0-1 1v16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8z" />
      <path d="M14 3v5h5" />
      <path d="M9 13h6" />
      <path d="M9 17h6" />
    </>
  ),
  file: () => (
    <>
      <path d="M14 3H6a1 1 0 0 0-1 1v16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8z" />
      <path d="M14 3v5h5" />
    </>
  ),
  image: () => (
    <>
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <circle cx="8.5" cy="9.5" r="1.5" />
      <path d="m21 16-5-5-9 9" />
    </>
  ),
  paperclip: () => (
    <>
      <path d="m20 11-8.5 8.5a5 5 0 0 1-7-7L13 4a3.5 3.5 0 0 1 5 5l-8.5 8.5a2 2 0 0 1-3-3L14 7" />
    </>
  ),
  "chevron-right": () => (<path d="m9 6 6 6-6 6" />),
  "chevron-down": () => (<path d="m6 9 6 6 6-6" />),
  "chevron-up": () => (<path d="m18 15-6-6-6 6" />),
  more: () => (
    <>
      <circle cx="5" cy="12" r="1" fill="currentColor" stroke="none" />
      <circle cx="12" cy="12" r="1" fill="currentColor" stroke="none" />
      <circle cx="19" cy="12" r="1" fill="currentColor" stroke="none" />
    </>
  ),
  link: () => (
    <>
      <path d="M10 13a5 5 0 0 0 7.5.5l2-2a5 5 0 0 0-7-7l-1.2 1.2" />
      <path d="M14 11a5 5 0 0 0-7.5-.5l-2 2a5 5 0 0 0 7 7l1.2-1.2" />
    </>
  ),
  unlink: () => (
    <>
      <path d="m18.8 13.2 1.7-1.7a5 5 0 0 0-7-7l-1.7 1.7" />
      <path d="M5.2 10.8 3.5 12.5a5 5 0 0 0 7 7l1.7-1.7" />
      <path d="m4 4 16 16" />
    </>
  ),
  "arrow-up": () => (
    <>
      <path d="M12 19V5" />
      <path d="m6 11 6-6 6 6" />
    </>
  ),
  "arrow-down": () => (
    <>
      <path d="M12 5v14" />
      <path d="m6 13 6 6 6-6" />
    </>
  ),
  trash: () => (
    <>
      <path d="M4 7h16" />
      <path d="M9 7V4h6v3" />
      <path d="M6 7l1 13h10l1-13" />
      <path d="M10 11v5" />
      <path d="M14 11v5" />
    </>
  ),
  x: () => (
    <>
      <path d="m6 6 12 12" />
      <path d="m18 6-12 12" />
    </>
  ),
  "panel-right": () => (
    <>
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <path d="M15 4v16" />
    </>
  ),
  "panel-left": () => (
    <>
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <path d="M9 4v16" />
    </>
  ),
  pilcrow: () => (
    <>
      <path d="M13 4v16" />
      <path d="M17 4v16" />
      <path d="M19 4h-8a4 4 0 0 0 0 8h2" />
    </>
  ),
  list: () => (
    <>
      <path d="M9 6h11" />
      <path d="M9 12h11" />
      <path d="M9 18h11" />
      <circle cx="4" cy="6" r="1" fill="currentColor" stroke="none" />
      <circle cx="4" cy="12" r="1" fill="currentColor" stroke="none" />
      <circle cx="4" cy="18" r="1" fill="currentColor" stroke="none" />
    </>
  ),
  "list-ordered": () => (
    <>
      <path d="M10 6h10" />
      <path d="M10 12h10" />
      <path d="M10 18h10" />
      <path d="M4 5h1v4" />
      <path d="M4 12h2l-2 3h2" />
      <path d="M4 17h2v3H4" />
    </>
  ),
  quote: () => (
    <>
      <path d="M9 7H5v5h4v5H5" />
      <path d="M19 7h-4v5h4v5h-4" />
    </>
  ),
  braces: () => (
    <>
      <path d="M8 4H7a2 2 0 0 0-2 2v4l-2 2 2 2v4a2 2 0 0 0 2 2h1" />
      <path d="M16 4h1a2 2 0 0 1 2 2v4l2 2-2 2v4a2 2 0 0 1-2 2h-1" />
    </>
  ),
  minus: () => (<path d="M5 12h14" />),
  undo: () => (
    <>
      <path d="M9 7 4 12l5 5" />
      <path d="M4 12h9a6 6 0 0 1 6 6v1" />
    </>
  ),
  redo: () => (
    <>
      <path d="m15 7 5 5-5 5" />
      <path d="M20 12h-9a6 6 0 0 0-6 6v1" />
    </>
  ),
  external: () => (
    <>
      <path d="M14 4h6v6" />
      <path d="M20 4 10 14" />
      <path d="M18 13v6a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V8a1 1 0 0 1 1-1h6" />
    </>
  ),
  restore: () => (
    <>
      <path d="M4 4v6h6" />
      <path d="M4.5 15a8 8 0 1 0 1.8-8.3L4 10" />
    </>
  ),
  check: () => (<path d="m5 12 4.5 4.5L19 6.5" />),
  "log-out": () => (
    <>
      <path d="M10 17l5-5-5-5" />
      <path d="M15 12H3" />
      <path d="M12 3h6a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-6" />
    </>
  ),
};

interface Props {
  name: IconName;
  size?: number;
  class?: string;
}

export function Icon(props: Props) {
  const size = () => props.size ?? 16;
  return (
    <svg
      class={props.class ? `icon ${props.class}` : "icon"}
      width={size()}
      height={size()}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      stroke-width="1.8"
      stroke-linecap="round"
      stroke-linejoin="round"
      aria-hidden="true"
    >
      {paths[props.name]()}
    </svg>
  );
}

