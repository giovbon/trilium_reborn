import { afterEach, describe, expect, it, vi } from "vitest";
import { render } from "@solidjs/web";
import { createSignal, For } from "solid-js";
import { Icon, type IconName } from "./Icons";

const iconNames: IconName[] = [
  "search",
  "plus",
  "download",
  "upload",
  "archive",
  "database",
  "code",
  "file-text",
  "file",
  "image",
  "paperclip",
  "chevron-right",
  "chevron-down",
  "chevron-up",
  "more",
  "link",
  "unlink",
  "arrow-up",
  "arrow-down",
  "trash",
  "x",
  "panel-right",
  "panel-left",
  "pilcrow",
  "list",
  "list-ordered",
  "quote",
  "braces",
  "minus",
  "undo",
  "redo",
  "external",
  "restore",
  "check",
];

describe("Icon", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  it("renders the SVG artwork for every icon instance, including repeated names", () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => (
        <div>
          <For each={iconNames}>{(name) => <Icon name={name} />}</For>
          <For each={iconNames}>{(name) => <Icon name={name} />}</For>
        </div>
      ),
      container,
    );

    const svgs = Array.from(container.querySelectorAll("svg"));
    expect(svgs).toHaveLength(iconNames.length * 2);
    for (const svg of svgs) {
      expect(svg.children.length, `empty icon: ${svg.outerHTML}`).toBeGreaterThan(0);
    }
  });

  it("updates its artwork when the name changes", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    const [name, setName] = createSignal<IconName>("search");
    dispose = render(() => <Icon name={name()} />, container);

    const svg = container.querySelector("svg");
    expect(svg?.children.length).toBeGreaterThan(0);
    const before = svg?.innerHTML;
    setName("trash");
    await vi.waitFor(() => {
      expect(svg?.innerHTML).toContain("M4 7h16");
    });
    expect(svg?.innerHTML).not.toBe(before);
  });
});
