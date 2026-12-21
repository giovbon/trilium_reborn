import { createEffect, createSignal, For, Show } from "solid-js";
import { api, type TreeItem as TreeNodeData } from "../api";

interface Props {
  node: TreeNodeData;
  parentId: string | null;
  position: number;
  siblingCount: number;
  depth: number;
  selectedId: () => string | null;
  selectedTitle: () => string;
  expandedBranches: () => Set<string>;
  onExpandedChange: (branchId: string, expanded: boolean) => void;
  titleOverrides: () => Record<string, string>;
  onSelect: (id: string) => void;
  onCreateChild: (parentId: string) => Promise<void>;
  onMoveBranch: (branchId: string, parentId: string | null, position?: number) => Promise<void>;
  onLinkSelected: (parentId: string, parentTitle: string) => Promise<void>;
  onUnlinkBranch: (branchId: string) => Promise<void>;
}

export default function TreeItem(props: Props) {
  const [loaded, setLoaded] = createSignal(false);
  const [loading, setLoading] = createSignal(false);
  const [children, setChildren] = createSignal<TreeNodeData[]>([]);
  const [loadError, setLoadError] = createSignal("");

  const expanded = () => props.expandedBranches().has(props.node.branchId);
  const nodeTitle = () => props.titleOverrides()[props.node.noteId] ?? props.node.title;

  createEffect(
    () => expanded(),
    (isExpanded) => {
      if (isExpanded && !loaded() && !loading()) void loadChildren();
    },
  );

  async function loadChildren() {
    setLoading(true);
    setLoadError("");
    try {
      setChildren(await api.tree(props.node.noteId));
      setLoaded(true);
    } catch (error) {
      setLoadError(error instanceof Error ? error.message : "Falha ao carregar filhos");
    } finally {
      setLoading(false);
    }
  }

  function toggle() {
    props.onExpandedChange(props.node.branchId, !expanded());
  }

  async function addChild(event: MouseEvent) {
    event.stopPropagation();
    await props.onCreateChild(props.node.noteId);
    await loadChildren();
    props.onExpandedChange(props.node.branchId, true);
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
    props.onExpandedChange(props.node.branchId, true);
  }

  async function unlinkThisLocation(event: MouseEvent) {
    event.stopPropagation();
    try {
      await props.onUnlinkBranch(props.node.branchId);
    } catch {
      // The App already displays the API error in the editor status area.
    }
  }

  async function unlinkChildLocation(branchId: string) {
    await props.onUnlinkBranch(branchId);
    await loadChildren();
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
          aria-label={expanded() ? "Recolher" : "Expandir"}
          disabled={!props.node.hasChildren && !loaded()}
          onClick={toggle}
        >
          <Show when={loading()} fallback={props.node.hasChildren || children().length > 0 ? (expanded() ? "⌄" : "›") : "·"}>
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
      <Show when={loadError()}>
        <div class="tree-error" style={{ "--depth": props.depth + 1 }}>{loadError()}</div>
      </Show>
      <Show when={expanded()}>
        <ul class="tree-children">
          <For each={children()}>
            {(child, index) => (
              <TreeItem
                node={child}
                parentId={props.node.noteId}
                position={index()}
                siblingCount={children().length}
                depth={props.depth + 1}
                selectedId={props.selectedId}
                selectedTitle={props.selectedTitle}
                expandedBranches={props.expandedBranches}
                onExpandedChange={props.onExpandedChange}
                titleOverrides={props.titleOverrides}
                onSelect={props.onSelect}
                onCreateChild={props.onCreateChild}
                onMoveBranch={props.onMoveBranch}
                onLinkSelected={props.onLinkSelected}
                onUnlinkBranch={unlinkChildLocation}
              />
            )}
          </For>
          <Show when={!loading() && children().length === 0}>
            <li class="tree-empty" style={{ "--depth": props.depth + 1 }}>Pasta vazia</li>
          </Show>
        </ul>
      </Show>
    </li>
  );
}
