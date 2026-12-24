import { createSignal, Show } from "solid-js";
import { type TreeItem as TreeNodeData } from "../api";
import { Icon } from "./Icons";

export const ATTACHMENT_DRAG_MIME = "application/x-notes-attachment";

export interface TreeMenuAnchor {
  node: TreeNodeData;
  parentId: string | null;
  position: number;
  siblingCount: number;
  x: number;
  y: number;
}

interface Props {
  node: TreeNodeData;
  parentId: string | null;
  position: number;
  siblingCount: number;
  depth: number;
  isExpanded: boolean;
  canExpand: boolean;
  loading: boolean;
  selectedId: () => string | null;
  titleOverrides: () => Record<string, string>;
  onExpandedChange: (branchId: string, noteId: string, expanded: boolean) => void;
  onSelect: (id: string) => void;
  onOpenMenu: (anchor: TreeMenuAnchor) => void;
  onMoveBranch: (branchId: string, parentId: string | null, position?: number) => Promise<void>;
  onMoveAttachment: (attachmentId: string, parentId: string | null) => Promise<void>;
  onLinkSelected?: (parentId: string, parentTitle: string) => Promise<void>;
}

export default function TreeItem(props: Props) {
  const nodeTitle = () => props.titleOverrides()[props.node.noteId] ?? props.node.title;
  const [dropActive, setDropActive] = createSignal(false);

  function toggle(event: MouseEvent) {
    event.stopPropagation();
    props.onExpandedChange(props.node.branchId, props.node.noteId, !props.isExpanded);
  }

  function startDrag(event: DragEvent) {
    if (!event.dataTransfer) return;
    event.dataTransfer.setData("text/plain", props.node.branchId);
    event.dataTransfer.effectAllowed = "move";
  }

  function dropOnNode(event: DragEvent) {
    event.preventDefault();
    setDropActive(false);
    const transfer = event.dataTransfer;
    if (!transfer) return;
    const attachmentId = transfer.getData(ATTACHMENT_DRAG_MIME);
    if (attachmentId) {
      void props.onMoveAttachment(attachmentId, props.node.noteId);
      return;
    }
    const branchId = transfer.getData("text/plain");
    if (!branchId || branchId === props.node.branchId) return;
    void props.onMoveBranch(branchId, props.node.noteId);
  }

  function openMenu(event: MouseEvent) {
    event.stopPropagation();
    const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
    props.onOpenMenu({
      node: props.node,
      parentId: props.parentId,
      position: props.position,
      siblingCount: props.siblingCount,
      x: rect.right,
      y: rect.bottom + 4,
    });
  }

  async function linkSelected(event: MouseEvent) {
    event.stopPropagation();
    try {
      await props.onLinkSelected?.(props.node.noteId, nodeTitle());
    } catch {
      // The App displays the API error in the editor status area.
    }
  }

  return (
    <li class="tree-item">
      <div
        class={{
          "tree-row": true,
          selected: props.selectedId() === props.node.noteId,
          "drop-target": dropActive(),
        }}
        style={{ "--depth": props.depth }}
        draggable="true"
        onContextMenu={(event) => {
          event.preventDefault();
          event.stopPropagation();
          props.onOpenMenu({
            node: props.node, parentId: props.parentId, position: props.position,
            siblingCount: props.siblingCount, x: event.clientX, y: event.clientY,
          });
        }}
        onDragStart={startDrag}
        onDragOver={(event) => {
          event.preventDefault();
          if (event.dataTransfer) event.dataTransfer.dropEffect = "move";
          if (!dropActive()) setDropActive(true);
        }}
        onDragLeave={(event) => {
          const next = event.relatedTarget;
          if (!(next instanceof Node) || !event.currentTarget.contains(next)) setDropActive(false);
        }}
        onDrop={dropOnNode}
      >
        <button
          class="tree-toggle"
          type="button"
          aria-label={props.isExpanded ? "Recolher" : "Expandir"}
          aria-expanded={props.isExpanded ? "true" : "false"}
          disabled={!props.canExpand}
          onClick={toggle}
        >
          <Show
            when={props.loading}
            fallback={
              <Show when={props.canExpand}>
                <Icon name={props.isExpanded ? "chevron-down" : "chevron-right"} size={14} />
              </Show>
            }
          >
            <span class="spinner" />
          </Show>
        </button>
        <button
          class="tree-label"
          type="button"
          onClick={() => props.onSelect(props.node.noteId)}
          title={nodeTitle()}
        >
          <span class="tree-icon">
            <Icon name={props.node.type === "code" ? "code" : "file-text"} size={14} />
          </span>
          <span class="tree-title">{nodeTitle()}</span>
        </button>
        <Show when={props.onLinkSelected && props.selectedId() && props.selectedId() !== props.node.noteId}>
          <button
            class="tree-clone"
            type="button"
            title={`Clonar a nota selecionada aqui (sem duplicar o conteúdo)`}
            aria-label={`Clonar a nota selecionada dentro de "${nodeTitle()}"`}
            onClick={linkSelected}
          >
            <Icon name="link" size={14} />
          </button>
        </Show>
        <div class="tree-reorder" aria-label="Reordenar nota">
          <button
            class="tree-reorder-button" type="button" title="Mover para cima"
            aria-label={`Mover "${nodeTitle()}" para cima`}
            disabled={props.position <= 0}
            draggable="false"
            onPointerDown={(event) => event.stopPropagation()}
            onClick={(event) => {
              event.stopPropagation();
              if (props.position > 0) void props.onMoveBranch(props.node.branchId, props.parentId, props.position - 1);
            }}
          ><Icon name="arrow-up" size={12} /></button>
          <button
            class="tree-reorder-button" type="button" title="Mover para baixo"
            aria-label={`Mover "${nodeTitle()}" para baixo`}
            disabled={props.position >= props.siblingCount - 1}
            draggable="false"
            onPointerDown={(event) => event.stopPropagation()}
            onClick={(event) => {
              event.stopPropagation();
              if (props.position < props.siblingCount - 1) void props.onMoveBranch(props.node.branchId, props.parentId, props.position + 1);
            }}
          ><Icon name="arrow-down" size={12} /></button>
        </div>
        <button
          class="tree-more"
          type="button"
          title="Ações da nota"
          aria-label={`Ações de "${nodeTitle()}"`}
          onClick={openMenu}
        >
          <Icon name="more" size={15} />
        </button>
      </div>
    </li>
  );
}
