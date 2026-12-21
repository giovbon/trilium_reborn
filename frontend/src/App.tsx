import { createSignal, For, Show } from "solid-js";
import { api, type Note, type SearchResult, type TreeItem as TreeNodeData } from "./api";
import TreeItem from "./components/TreeItem";

export default function App() {
  const [rootNodes, setRootNodes] = createSignal<TreeNodeData[]>([]);
  const [selectedId, setSelectedId] = createSignal<string | null>(null);
  const [treeRevision, setTreeRevision] = createSignal(0);
  const [titleOverrides, setTitleOverrides] = createSignal<Record<string, string>>({});
  const [note, setNote] = createSignal<Note | null>(null);
  const [title, setTitle] = createSignal("");
  const [content, setContent] = createSignal("");
  const [searchQuery, setSearchQuery] = createSignal("");
  const [searchResults, setSearchResults] = createSignal<SearchResult[] | null>(null);
  const [busy, setBusy] = createSignal(false);
  const [saving, setSaving] = createSignal(false);
  const [message, setMessage] = createSignal("");

  async function refreshRoot() {
    try {
      setRootNodes(await api.tree());
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível carregar a árvore");
    }
  }

  async function openNote(id: string) {
    setMessage("");
    try {
      const result = await api.note(id);
      setSelectedId(id);
      setNote(result);
      setTitle(result.title);
      setContent(result.content);
      setSearchResults(null);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível abrir a nota");
    }
  }

  async function createNote(parentId: string | null) {
    setBusy(true);
    setMessage("");
    try {
      const created = await api.createNote({
        title: "Nova nota",
        type: "text",
        content: "",
        parentId,
      });
      if (!parentId) await refreshRoot();
      await openNote(created.id);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível criar a nota");
    } finally {
      setBusy(false);
    }
  }

  async function saveNote() {
    const current = note();
    if (!current) return;
    setSaving(true);
    setMessage("");
    try {
      const saved = await api.updateNote(current.id, { title: title(), content: content() });
      setNote(saved);
      setTitle(saved.title);
      setContent(saved.content);
      setTitleOverrides((current) => ({ ...current, [saved.id]: saved.title }));
      setTreeRevision((value) => value + 1);
      setMessage("Salvo");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Falha ao salvar");
    } finally {
      setSaving(false);
    }
  }

  async function deleteCurrentNote() {
    const current = note();
    if (!current) return;
    if (!window.confirm(`Excluir a nota “${current.title}”?`)) return;
    try {
      await api.deleteNote(current.id);
      setRootNodes((items) => items.filter((item) => item.noteId !== current.id));
      setTreeRevision((value) => value + 1);
      setNote(null);
      setSelectedId(null);
      setTitle("");
      setContent("");
      setMessage("Nota excluída");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Falha ao excluir nota");
    }
  }

  async function search(event: SubmitEvent) {
    event.preventDefault();
    const query = searchQuery().trim();
    if (!query) {
      setSearchResults(null);
      return;
    }
    try {
      setSearchResults(await api.search(query));
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Falha na pesquisa");
    }
  }

  void refreshRoot();

  return (
    <div class="app-shell">
      <header class="topbar">
        <div class="brand"><span class="brand-mark">N</span><span>Notes Core</span></div>
        <form class="search-form" onSubmit={search}>
          <span class="search-symbol">⌕</span>
          <input
            aria-label="Pesquisar notas"
            placeholder="Pesquisar notas..."
            value={searchQuery()}
            onInput={(event) => setSearchQuery(event.currentTarget.value)}
          />
          <kbd>Enter</kbd>
        </form>
        <button class="button button-primary" type="button" disabled={busy()} onClick={() => createNote(null)}>
          <span>＋</span> Nova nota
        </button>
      </header>

      <div class="workspace">
        <aside class="sidebar">
          <div class="sidebar-heading">
            <span>ESPAÇO DE TRABALHO</span>
            <button class="icon-button" type="button" title="Criar nota na raiz" onClick={() => createNote(null)}>＋</button>
          </div>
          <Show when={searchResults() === null} fallback={
            <div class="search-results">
              <div class="section-caption">RESULTADOS ({searchResults()?.length ?? 0})</div>
              <For each={searchResults() ?? []}>
                {(result) => (
                  <button class="search-result" type="button" onClick={() => openNote(result.noteId)}>
                    <span class="result-title">{result.title}</span>
                    <span class="result-snippet">{result.snippet.replace(/<\/?mark>/g, "")}</span>
                  </button>
                )}
              </For>
            </div>
          }>
            <div class="section-caption">NOTAS</div>
            <Show when={rootNodes().length > 0} fallback={<div class="empty-tree">Ainda não há notas.<br />Crie sua primeira nota.</div>}>
              <ul class="tree-root">
                <For each={rootNodes()}>
                  {(node) => (
                    <TreeItem
                      node={node}
                      depth={0}
                      selectedId={selectedId}
                      treeRevision={treeRevision}
                      titleOverrides={titleOverrides}
                      onSelect={openNote}
                      onCreateChild={createNote}
                    />
                  )}
                </For>
              </ul>
            </Show>
          </Show>
          <div class="sidebar-footer">Banco local · SQLite</div>
        </aside>

        <main class="editor-area">
          <Show when={note()} fallback={
            <div class="welcome-state">
              <div class="welcome-icon">▤</div>
              <h1>Seu espaço de conhecimento</h1>
              <p>Selecione uma nota na árvore ou crie uma nova para começar.</p>
              <button class="button button-primary" type="button" onClick={() => createNote(null)}>Criar primeira nota</button>
            </div>
          }>
            <div class="editor-toolbar">
              <div class="breadcrumbs"><span>Notas</span><span class="crumb-separator">/</span><span>{note()?.type}</span></div>
              <div class="toolbar-actions">
                <Show when={message()}><span class="save-message">{message()}</span></Show>
                <button class="button button-quiet danger" type="button" onClick={deleteCurrentNote}>Excluir</button>
                <button class="button button-primary" type="button" disabled={saving()} onClick={saveNote}>{saving() ? "Salvando…" : "Salvar"}</button>
              </div>
            </div>
            <article class="note-editor">
              <input class="title-input" aria-label="Título da nota" value={title()} onInput={(event) => setTitle(event.currentTarget.value)} />
              <div class="note-meta">{note()?.updatedAt ? `Última atualização: ${new Date(note()!.updatedAt).toLocaleString("pt-BR")}` : ""}</div>
              <textarea
                class="content-input"
                aria-label="Conteúdo da nota"
                placeholder="Comece a escrever..."
                value={content()}
                onInput={(event) => setContent(event.currentTarget.value)}
                spellcheck={true}
              />
            </article>
          </Show>
        </main>
      </div>
      <Show when={message() && !note()}><div class="toast" role="status">{message()}</div></Show>
    </div>
  );
}
