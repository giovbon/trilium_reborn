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
    expect(icons).toHaveLength(3);
    for (const icon of icons) {
      expect(icon.children.length).toBeGreaterThan(0);
    }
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
