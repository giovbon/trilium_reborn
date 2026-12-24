import { afterEach, describe, expect, it, vi } from "vitest";
import { render } from "@solidjs/web";
import TreeItem from "./TreeItem";
import type { TreeItem as TreeNodeData } from "../api";

const node: TreeNodeData = {
  branchId: "branch-1",
  noteId: "note-1",
  title: "Nota de teste",
  type: "text",
  updatedAt: "2026-12-24T12:00:00Z",
  hasChildren: true,
  hasAttachments: false,
};

describe("TreeItem", () => {
  let container: HTMLDivElement | undefined;
  let dispose: (() => void) | undefined;

  afterEach(() => {
    dispose?.();
    dispose = undefined;
    container?.remove();
    container = undefined;
  });

  it("renders the expand, note type and actions icons", () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    dispose = render(
      () => (
        <ul>
          <TreeItem
            node={node}
            parentId={null}
            position={0}
            siblingCount={1}
            depth={0}
            isExpanded={false}
            canExpand={true}
            loading={false}
            selectedId={() => null}
            titleOverrides={() => ({})}
            onExpandedChange={() => {}}
            onSelect={() => {}}
            onOpenMenu={() => {}}
            onMoveBranch={async () => {}}
            onMoveAttachment={async () => {}}
          />
        </ul>
      ),
      container,
    );

    const icons = Array.from(container.querySelectorAll(".tree-row svg"));
    expect(icons).toHaveLength(5);
    for (const icon of icons) {
      expect(icon.children.length).toBeGreaterThan(0);
    }
  });

  it("opens the note menu on right click and reorders siblings", () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    const onOpenMenu = vi.fn();
    const onMoveBranch = vi.fn(async () => {});
    dispose = render(() => (
      <ul><TreeItem node={node} parentId="parent" position={1} siblingCount={3} depth={0}
        isExpanded={false} canExpand={true} loading={false} selectedId={() => null}
        titleOverrides={() => ({})} onExpandedChange={() => {}} onSelect={() => {}}
        onOpenMenu={onOpenMenu} onMoveBranch={onMoveBranch} onMoveAttachment={async () => {}}
      /></ul>
    ), container);
    const row = container.querySelector(".tree-row")!;
    const event = new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 50, clientY: 70 });
    expect(row.dispatchEvent(event)).toBe(false);
    expect(onOpenMenu).toHaveBeenCalledWith(expect.objectContaining({ node, parentId: "parent", position: 1, x: 50, y: 70 }));
    container.querySelector<HTMLButtonElement>('[aria-label*="para cima"]')!.click();
    expect(onMoveBranch).toHaveBeenCalledWith("branch-1", "parent", 0);
    container.querySelector<HTMLButtonElement>('[aria-label*="para baixo"]')!.click();
    expect(onMoveBranch).toHaveBeenCalledWith("branch-1", "parent", 2);
  });

  it("shows a clone action when another note is selected", () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    const onLinkSelected = vi.fn(async () => {});
    dispose = render(
      () => (
        <ul>
          <TreeItem
            node={node}
            parentId={null}
            position={0}
            siblingCount={1}
            depth={0}
            isExpanded={false}
            canExpand={true}
            loading={false}
            selectedId={() => "other-note"}
            titleOverrides={() => ({})}
            onExpandedChange={() => {}}
            onSelect={() => {}}
            onOpenMenu={() => {}}
            onMoveBranch={async () => {}}
            onMoveAttachment={async () => {}}
            onLinkSelected={onLinkSelected}
          />
        </ul>
      ),
      container,
    );

    const cloneButton = container.querySelector<HTMLButtonElement>(".tree-clone");
    expect(cloneButton).not.toBeNull();
    cloneButton!.click();
    expect(onLinkSelected).toHaveBeenCalledWith("note-1", "Nota de teste");
  });
});
