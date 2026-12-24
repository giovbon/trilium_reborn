import { afterEach, describe, expect, it, vi } from "vitest";
import { render } from "@solidjs/web";
import RichTextEditor from "./RichTextEditor";
import type { ProseMirrorDocument } from "../api";

// jsdom does not implement layout APIs used by ProseMirror when it scrolls
// the selection into view. Zero-sized rectangles are enough for these tests.
const emptyRect = (): DOMRect => ({
  top: 0,
  left: 0,
  bottom: 0,
  right: 0,
  width: 0,
  height: 0,
  x: 0,
  y: 0,
  toJSON: () => ({}),
});
if (!Range.prototype.getClientRects) {
  Range.prototype.getClientRects = () =>
    ({ length: 0, item: () => null, [Symbol.iterator]: function* () {} }) as unknown as DOMRectList;
}
if (!Range.prototype.getBoundingClientRect) {
  Range.prototype.getBoundingClientRect = emptyRect;
}

const TARGET_ID = "0123456789abcdef0123456789abcdef";

const linkedDocument: ProseMirrorDocument = {
  type: "doc",
  content: [
    {
      type: "paragraph",
      content: [
        { type: "text", text: "Abrir " },
        {
          type: "text",
          text: "nota destino",
          marks: [{ type: "internalLink", attrs: { noteId: TARGET_ID } }],
        },
        { type: "text", text: " agora" },
      ],
    },
  ],
};

describe("RichTextEditor internal links", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  it("renders a saved internalLink mark as a clickable link and opens its target", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    const onOpenNote = vi.fn();
    dispose = render(
      () => (
        <RichTextEditor
          noteId="source-note"
          document={linkedDocument}
          text="Abrir nota destino agora"
          onChange={() => {}}
          onOpenNote={onOpenNote}
        />
      ),
      container,
    );

    let link: HTMLElement | null = null;
    await vi.waitFor(() => {
      link = container!.querySelector<HTMLElement>(".internal-note-link");
      expect(link).not.toBeNull();
    });
    expect(link!.textContent).toBe("nota destino");
    expect(link!.dataset.noteId).toBe(TARGET_ID);

    const editorDom = container.querySelector(".tiptap-content") as HTMLElement & {
      editor?: { view: { posAtCoords: (coords: { left: number; top: number }) => { pos: number; inside: number; affinity: number } } };
    };
    editorDom.editor!.view.posAtCoords = () => ({ pos: 8, inside: -1, affinity: 0 });

    link!.dispatchEvent(new MouseEvent("mousedown", { bubbles: true, cancelable: true, button: 0, detail: 1 }));
    link!.dispatchEvent(new MouseEvent("mouseup", { bubbles: true, cancelable: true, button: 0, detail: 1 }));
    expect(onOpenNote).toHaveBeenCalledTimes(1);
    expect(onOpenNote).toHaveBeenCalledWith(TARGET_ID);
  });

  it("does not open a note when clicking ordinary text", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    const onOpenNote = vi.fn();
    dispose = render(
      () => (
        <RichTextEditor
          noteId="source-note"
          document={linkedDocument}
          text="Abrir nota destino agora"
          onChange={() => {}}
          onOpenNote={onOpenNote}
        />
      ),
      container,
    );

    await vi.waitFor(() => {
      expect(container!.querySelector(".tiptap-content")).not.toBeNull();
    });
    const paragraph = container.querySelector(".tiptap-content p");
    expect(paragraph).not.toBeNull();
    paragraph!.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, button: 0 }));
    expect(onOpenNote).not.toHaveBeenCalled();
  });
});
