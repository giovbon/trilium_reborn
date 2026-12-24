import { createSignal, onSettled, createEffect, For, Show } from "solid-js";
import { api, type NoteView, type TreeItem } from "../api";

export default function ChildNotes(props: { id: string; orderRevision: () => number; onOpen: (id: string) => void }) {
  const [view, setView] = createSignal<NoteView>("cards");
  const [items, setItems] = createSignal<TreeItem[]>([]);
  const [total, setTotal] = createSignal(0);
  const [loading, setLoading] = createSignal(true);
  const [saving, setSaving] = createSignal(false);
  const [ready, setReady] = createSignal(false);
  const [error, setError] = createSignal("");
  let alive = true;
  let requestVersion = 0;
  async function load() {
    const version = ++requestVersion;
    setLoading(true); setError("");
    try {
      const [setting, page] = await Promise.all([api.noteView(props.id), api.treePage(props.id, 50, 0, true)]);
      if (!alive || version !== requestVersion) return;
      setView(setting.view); setItems(page.items); setTotal(page.total); setReady(true);
    } catch (e) { if (alive && version === requestVersion) setError(e instanceof Error ? e.message : "Falha ao carregar notas"); }
    finally { if (alive && version === requestVersion) setLoading(false); }
  }
  // Solid 2 component bodies are pure: start loading after the render settles.
  onSettled(() => {
    createEffect(() => {
      props.orderRevision();
      void load();
    });
    return () => { alive = false; requestVersion++; };
  });
  async function changeView(next: NoteView) {
    if (saving() || next === view()) return;
    setSaving(true); setError("");
    try { await api.setNoteView(props.id, next); if (alive) setView(next); }
    catch (e) { if (alive) setError(e instanceof Error ? e.message : "Falha ao salvar visualização"); }
    finally { if (alive) setSaving(false); }
  }
  async function more() {
    if (loading()) return;
    const version = ++requestVersion;
    setLoading(true); setError("");
    try {
      const page = await api.treePage(props.id, 50, items().length, true);
      if (alive && version === requestVersion) { setItems(old => [...old, ...page.items]); setTotal(page.total); }
    } catch (e) { if (alive && version === requestVersion) setError(e instanceof Error ? e.message : "Falha ao carregar notas"); }
    finally { if (alive && version === requestVersion) setLoading(false); }
  }
  return <section class="child-notes" aria-label="Notas filhas">
    <div class="child-notes-header">
      <span>Notas filhas <small>({total()})</small></span>
      <Show when={ready()}>
        <div class="child-view-switch" role="group" aria-label="Visualização das notas filhas">
          <For each={[["cards","Cards"],["list","Lista"],["grid","Grade"]] as const}>{([value,label]) =>
            <button type="button" class={view() === value ? "button button-ghost active" : "button button-ghost"} aria-pressed={view() === value ? "true" : "false"} disabled={saving()} onClick={() => void changeView(value)}>{label}</button>
          }</For>
        </div>
      </Show>
    </div>
    <Show when={error()}><p role="alert">{error()} <button type="button" class="link-button" onClick={() => void load()}>Tentar novamente</button></p></Show>
    <Show when={ready()}>
      <div class={"child-notes-items child-view-" + view()}>
        <For each={items()}>{item =>
          <button type="button" class="child-note" onClick={() => props.onOpen(item.noteId)}>
            <strong>{item.title || "Sem título"}</strong>
            <Show when={view() !== "list" && item.preview}><span class="child-note-preview">{item.preview}</span></Show>
          </button>
        }</For>
      </div>
      <Show when={items().length < total()}><button type="button" class="button button-ghost" disabled={loading()} onClick={() => void more()}>{loading() ? "Carregando…" : "Carregar mais"}</button></Show>
    </Show>
  </section>;
}
