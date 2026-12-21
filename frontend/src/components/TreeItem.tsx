import { createEffect, createSignal, For, Show } from "solid-js";
import { api, type TreeItem as TreeNodeData } from "../api";

interface Props {
  node: TreeNodeData;
  parentId: string | null;
  position: number;
  siblingCount: number;
  depth: number;
  selectedId: () => string | null;
  treeRevision: () => number;
  titleOverrides: () => Record<string, string>;
  onSelect: (id: string) => void;
  onCreateChild: (parentId: string) => Promise<void>;
  onMoveBranch: (branchId: string, parentId: string | null, position?: number) => Promise<void>;
  onLinkSelected: (parentId: string) => Promise<void>;
}

export default function TreeItem(props: Props) {
  const [expanded, setExpanded] = createSignal(false);
  const [loaded, setLoaded] = createSignal(false);
  const [loading, setLoading] = createSignal(false);
  const [children, setChildren] = createSignal<TreeNodeData[]>([]);
  const [loadError, setLoadError] = createSignal("");

  createEffect(
    () => props.treeRevision(),
    () => {
      if (loaded()) void loadChildren();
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

  async function toggle() {
    if (!expanded() && !loaded()) await loadChildren();
    setExpanded((value) => !value);
  }

  async function addChild(event: MouseEvent) {
    event.stopPropagation();
    await props.onCreateChild(props.node.noteId);
    await loadChildren();
    setExpanded(true);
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
    await props.onLinkSelected(props.node.noteId);
    if (!expanded()) await loadChildren();
    else await loadChildren();
    setExpanded(true);
  }

  return (
    <li class="tree-item">
      <div
        class={{
          "tree-row": true,
          selected: props.selectedId() === props.node.noteId,
        }}
        style={{ "--depth": props.depth }}
        draggable={true}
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
        <button class="tree-label" type="button" onClick={() => props.onSelect(props.node.noteId)} title={props.node.title}>
          <span class="tree-icon">{props.node.type === "code" ? "‹›" : "▤"}</span>
          <span class="tree-title">{props.titleOverrides()[props.node.noteId] ?? props.node.title}</span>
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
          <Show when={props.selectedId() && props.selectedId() !== props.node.noteId}>
            <button class="tree-action" type="button" title="Adicionar nota aberta aqui (clone)" aria-label="Clonar posição da nota aberta" onClick={linkSelected}>⤷</button>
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
                treeRevision={props.treeRevision}
                titleOverrides={props.titleOverrides}
                onSelect={props.onSelect}
                onCreateChild={props.onCreateChild}
                onMoveBranch={props.onMoveBranch}
                onLinkSelected={props.onLinkSelected}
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
