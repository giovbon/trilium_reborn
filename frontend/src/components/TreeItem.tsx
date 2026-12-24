import { Show } from "solid-js";
import { type TreeItem as TreeNodeData } from "../api";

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
  selectedTitle: () => string;
  onExpandedChange: (branchId: string, noteId: string, expanded: boolean) => void;
  titleOverrides: () => Record<string, string>;
  onSelect: (id: string) => void;
  onCreateChild: (parentId: string, branchId: string) => Promise<void>;
  onMoveBranch: (branchId: string, parentId: string | null, position?: number) => Promise<void>;
  onLinkSelected: (parentId: string, parentTitle: string) => Promise<void>;
  onUnlinkBranch: (branchId: string) => Promise<void>;
}

export default function TreeItem(props: Props) {
  const nodeTitle = () => props.titleOverrides()[props.node.noteId] ?? props.node.title;

  function toggle() {
    props.onExpandedChange(props.node.branchId, props.node.noteId, !props.isExpanded);
  }

  function startDrag(event: DragEvent) {
    if (!event.dataTransfer) return;
    event.dataTransfer.setData("text/plain", props.node.branchId);
    event.dataTransfer.effectAllowed = "move";
  }

  function dropOnNode(event: DragEvent) {
    event.preventDefault();
    const branchId = event.dataTransfer?.getData("text/plain");
    if (!branchId || branchId === props.node.branchId) return;
    void props.onMoveBranch(branchId, props.node.noteId);
  }

  async function linkSelected(event: MouseEvent) {
    event.stopPropagation();
    await props.onLinkSelected(props.node.noteId, nodeTitle());
  }

  async function unlinkThisLocation(event: MouseEvent) {
    event.stopPropagation();
    try {
      await props.onUnlinkBranch(props.node.branchId);
    } catch {
      // The App already displays the API error in the editor status area.
    }
  }

  async function addChild(event: MouseEvent) {
    event.stopPropagation();
    await props.onCreateChild(props.node.noteId, props.node.branchId);
  }

  return (
    <li class="tree-item">
      <div
        class={{
          "tree-row": true,
          selected: props.selectedId() === props.node.noteId,
        }}
        style={{ "--depth": props.depth }}
        draggable="true"
        onDragStart={startDrag}
        onDragOver={(event) => {
          event.preventDefault();
          if (event.dataTransfer) event.dataTransfer.dropEffect = "move";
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
          <Show when={props.loading} fallback={props.canExpand ? (props.isExpanded ? "⌄" : "›") : "·"}>
            <span class="spinner" />
          </Show>
        </button>
        <button class="tree-label" type="button" onClick={() => props.onSelect(props.node.noteId)} title={nodeTitle()}>
          <span class="tree-icon">{props.node.type === "code" ? "‹›" : "▤"}</span>
          <span class="tree-title">{nodeTitle()}</span>
        </button>
        <div class="tree-actions">
          <Show when={props.position > 0}>
            <button
              class="tree-action"
              type="button"
              title="Mover para cima"
              aria-label="Mover para cima"
              onClick={(event) => {
                event.stopPropagation();
                void props.onMoveBranch(props.node.branchId, props.parentId, props.position - 1);
              }}
            >↑</button>
          </Show>
          <Show when={props.position < props.siblingCount - 1}>
            <button
              class="tree-action"
              type="button"
              title="Mover para baixo"
              aria-label="Mover para baixo"
              onClick={(event) => {
                event.stopPropagation();
                void props.onMoveBranch(props.node.branchId, props.parentId, props.position + 1);
              }}
            >↓</button>
          </Show>
          <button
            class="tree-action tree-unlink-action"
            type="button"
            title="Remover somente esta localização; a nota continuará salva"
            aria-label={`Desvincular "${nodeTitle()}" desta localização`}
            onClick={unlinkThisLocation}
          >Desvincular</button>
          <Show when={props.selectedId() && props.selectedId() !== props.node.noteId}>
            <button
              class="tree-action tree-link-action"
              type="button"
              title={`Mostrar "${props.selectedTitle()}" também dentro de "${nodeTitle()}" (sem duplicar a nota)`}
              aria-label={`Vincular a nota selecionada dentro de "${nodeTitle()}"`}
              onClick={linkSelected}
            >Vincular</button>
          </Show>
          <button class="tree-add" type="button" title="Criar nota filha" aria-label="Criar nota filha" onClick={addChild}>+</button>
        </div>
      </div>
    </li>
  );
}
