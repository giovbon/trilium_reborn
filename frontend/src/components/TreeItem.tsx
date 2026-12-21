import { createEffect, createSignal, For, Show } from "solid-js";
import { api, type TreeItem as TreeNodeData } from "../api";

interface Props {
  node: TreeNodeData;
  depth: number;
  selectedId: () => string | null;
  treeRevision: () => number;
  titleOverrides: () => Record<string, string>;
  onSelect: (id: string) => void;
  onCreateChild: (parentId: string) => Promise<void>;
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

  return (
    <li class="tree-item">
      <div
        classList={{
          "tree-row": true,
          selected: props.selectedId() === props.node.noteId,
        }}
        style={{ "--depth": props.depth }}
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
        <button class="tree-add" type="button" title="Criar nota filha" onClick={addChild}>+</button>
      </div>
      <Show when={loadError()}>
        <div class="tree-error" style={{ "--depth": props.depth + 1 }}>{loadError()}</div>
      </Show>
      <Show when={expanded()}>
        <ul class="tree-children">
          <For each={children()}>
            {(child) => (
              <TreeItem
                node={child}
                depth={props.depth + 1}
                selectedId={props.selectedId}
                treeRevision={props.treeRevision}
                titleOverrides={props.titleOverrides}
                onSelect={props.onSelect}
                onCreateChild={props.onCreateChild}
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
