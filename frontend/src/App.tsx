import { createMemo, createSignal, For, onCleanup, Show } from "solid-js";
import { APIError, api, type Attachment, type Attribute, type Note, type SearchResult, type TrashItem, type TreeItem as TreeNodeData } from "./api";
import TreeItem from "./components/TreeItem";
import RichTextEditor from "./components/RichTextEditor";
import CodeMirrorEditor from "./components/CodeMirrorEditor";

const ROOT_TREE_KEY = "__root__";
const TREE_PAGE_SIZE = 200;
const TREE_ROW_HEIGHT = 32;
const TREE_OVERSCAN = 10;
const TREE_PREFETCH_ROWS = 20;

interface TreeCollection {
  items: TreeNodeData[];
  total: number;
  loaded: boolean;
  loading: boolean;
  error: string;
}

type FlatTreeEntry =
  | {
      kind: "note";
      key: string;
      node: TreeNodeData;
      parentId: string | null;
      position: number;
      siblingCount: number;
      depth: number;
    }
  | {
      kind: "status";
      key: string;
      message: string;
      depth: number;
      retryParentId?: string | null;
    };

const emptyTreeCollection = (): TreeCollection => ({
  items: [],
  total: 0,
  loaded: false,
  loading: false,
  error: "",
});

export default function App() {
  const [treeCollections, setTreeCollections] = createSignal<Record<string, TreeCollection>>({});
  const rootNodes = createMemo(() => treeCollections()[ROOT_TREE_KEY]?.items ?? []);
  const [scrollTop, setScrollTop] = createSignal(0);
  const [viewportHeight, setViewportHeight] = createSignal(600);
  let treeViewport: HTMLDivElement | undefined;
  const treeReloadPending = new Set<string>();
  const [trashItems, setTrashItems] = createSignal<TrashItem[]>([]);
  const [sidebarView, setSidebarView] = createSignal<"notes" | "trash">("notes");
  const [selectedId, setSelectedId] = createSignal<string | null>(null);
  const [expandedBranches, setExpandedBranches] = createSignal<Set<string>>(new Set());
  const [titleOverrides, setTitleOverrides] = createSignal<Record<string, string>>({});
  const [note, setNote] = createSignal<Note | null>(null);
  const [title, setTitle] = createSignal("");
  const [content, setContent] = createSignal("");
  const [richDocument, setRichDocument] = createSignal<import("./api").ProseMirrorDocument | null>(null);
  const [searchQuery, setSearchQuery] = createSignal("");
  const [searchResults, setSearchResults] = createSignal<SearchResult[] | null>(null);
  const [busy, setBusy] = createSignal(false);
  const [saveState, setSaveState] = createSignal<"saved" | "dirty" | "saving" | "error" | "conflict">("saved");
  const [conflictRemote, setConflictRemote] = createSignal<Note | null>(null);
  const [message, setMessage] = createSignal("");

  let debounceTimer: number | undefined;
  let activeSave: Promise<void> | null = null;
  let editRevision = 0;
  let noteSession = 0;
  let openRequest = 0;
  const [backlinks, setBacklinks] = createSignal<SearchResult[]>([]);
  const [backlinkError, setBacklinkError] = createSignal("");
  const [attributes, setAttributes] = createSignal<Attribute[]>([]);
  const [attachments, setAttachments] = createSignal<Attachment[]>([]);
  const [attachmentBusy, setAttachmentBusy] = createSignal(false);
  const [inheritedAttributes, setInheritedAttributes] = createSignal<import("./api").InheritedAttribute[]>([]);
  const [inheritedAttributeError, setInheritedAttributeError] = createSignal("");
  const [attributeKind, setAttributeKind] = createSignal<"label" | "relation">("label");
  const [attributeName, setAttributeName] = createSignal("");
  const [attributeValue, setAttributeValue] = createSignal("");
  const [attributeInheritable, setAttributeInheritable] = createSignal(false);

  function setBranchExpanded(branchId: string, expanded: boolean) {
    setExpandedBranches((current) => {
      const next = new Set(current);
      if (expanded) next.add(branchId);
      else next.delete(branchId);
      return next;
    });
  }

  function treeKey(parentId: string | null) {
    return parentId ?? ROOT_TREE_KEY;
  }

  async function loadTreePage(parentId: string | null, reset = false): Promise<void> {
    const key = treeKey(parentId);
    const current = treeCollections()[key] ?? emptyTreeCollection();

    if (current.loading) {
      if (reset) treeReloadPending.add(key);
      return;
    }
    if (!reset && current.loaded && current.items.length >= current.total) return;

    const offset = reset ? 0 : current.items.length;
    setTreeCollections((collections) => ({
      ...collections,
      [key]: { ...current, loading: true, error: "" },
    }));

    try {
      const page = await api.treePage(parentId ?? undefined, TREE_PAGE_SIZE, offset);
      setTreeCollections((collections) => {
        const previous = collections[key] ?? emptyTreeCollection();
        const items = reset ? page.items : [...previous.items, ...page.items];
        return {
          ...collections,
          [key]: {
            items,
            total: page.total,
            loaded: true,
            loading: false,
            error: "",
          },
        };
      });
    } catch (error) {
      setTreeCollections((collections) => {
        const previous = collections[key] ?? emptyTreeCollection();
        return {
          ...collections,
          [key]: {
            ...previous,
            loading: false,
            error: error instanceof Error ? error.message : "Falha ao carregar a árvore",
          },
        };
      });
      setMessage(error instanceof Error ? error.message : "Não foi possível carregar a árvore");
    }

    if (treeReloadPending.delete(key)) {
      void loadTreePage(parentId, true);
    } else {
      window.requestAnimationFrame(() => maybeLoadTreePages());
    }
  }

  async function refreshRoot() {
    await loadTreePage(null, true);
  }

  async function refreshTree() {
    const collections = treeCollections();
    const targets = Object.entries(collections)
      .filter(([, collection]) => collection.loaded || collection.items.length > 0 || collection.loading)
      .map(([key, collection]) => [key, collection.items.length] as const);
    if (!targets.some(([key]) => key === ROOT_TREE_KEY)) targets.unshift([ROOT_TREE_KEY, 0]);

    await Promise.all(targets.map(async ([key, loadedCount]) => {
      const parentId = key === ROOT_TREE_KEY ? null : key;
      await loadTreePage(parentId, true);

      // Refill the number of pages already visited so refreshes and moves do
      // not strand the user's scroll position beyond the newly loaded rows.
      let refreshed = treeCollections()[key] ?? emptyTreeCollection();
      const targetCount = Math.min(loadedCount, refreshed.total);
      while (refreshed.loaded && !refreshed.loading && refreshed.items.length < targetCount) {
        const previousCount = refreshed.items.length;
        await loadTreePage(parentId);
        refreshed = treeCollections()[key] ?? emptyTreeCollection();
        if (refreshed.items.length <= previousCount) break;
      }
    }));
  }

  function toggleTreeBranch(branchId: string, noteId: string, expanded: boolean) {
    setBranchExpanded(branchId, expanded);
    if (!expanded) return;
    const collection = treeCollections()[noteId];
    if (!collection?.loaded || collection.error) void loadTreePage(noteId, true);
  }

  async function createTreeChild(parentId: string, branchId: string) {
    await createNote(parentId);
    await loadTreePage(parentId, true);
    setBranchExpanded(branchId, true);
  }

  function retryTreeCollection(parentId: string | null) {
    void loadTreePage(parentId, true);
  }

  const visibleTreeEntries = createMemo<FlatTreeEntry[]>(() => {
    const collections = treeCollections();
    const expanded = expandedBranches();
    const entries: FlatTreeEntry[] = [];
    const path = new Set<string>();

    const appendStatus = (parentId: string | null, depth: number, message: string, retry = false) => {
      entries.push({
        kind: "status",
        key: `status:${treeKey(parentId)}:${message}`,
        message,
        depth,
        ...(retry ? { retryParentId: parentId } : {}),
      });
    };

    const appendCollection = (parentId: string | null, depth: number) => {
      const key = treeKey(parentId);
      const collection = collections[key];

      if (!collection) {
        appendStatus(parentId, depth, "Carregando notas…");
        return;
      }

      if (collection.items.length === 0) {
        if (collection.error) {
          appendStatus(parentId, depth, `Erro: ${collection.error} · clique para tentar novamente`, true);
        } else if (collection.loading || !collection.loaded) {
          appendStatus(parentId, depth, "Carregando notas…");
        } else {
          appendStatus(parentId, depth, parentId === null ? "Ainda não há notas. Use “Nova nota” para começar." : "Pasta vazia");
        }
        return;
      }

      collection.items.forEach((node, position) => {
        entries.push({
          kind: "note",
          key: node.branchId,
          node,
          parentId,
          position,
          siblingCount: Math.max(collection.total, collection.items.length),
          depth,
        });

        if (!expanded.has(node.branchId)) return;
        if (path.has(node.noteId)) {
          appendStatus(node.noteId, depth + 1, "Ciclo detectado; expansão interrompida.");
          return;
        }

        path.add(node.noteId);
        appendCollection(node.noteId, depth + 1);
        path.delete(node.noteId);
      });

      if (collection.loading) appendStatus(parentId, depth, "Carregando mais notas…");
      else if (collection.error) appendStatus(parentId, depth, `Erro: ${collection.error} · clique para tentar novamente`, true);
    };

    appendCollection(null, 0);
    return entries;
  });

  const treeWindow = createMemo(() => {
    const entries = visibleTreeEntries();
    const start = Math.min(entries.length, Math.max(0, Math.floor(scrollTop() / TREE_ROW_HEIGHT) - TREE_OVERSCAN));
    const end = Math.min(
      entries.length,
      Math.ceil((scrollTop() + viewportHeight()) / TREE_ROW_HEIGHT) + TREE_OVERSCAN,
    );
    return {
      items: entries.slice(start, end),
      before: start * TREE_ROW_HEIGHT,
      after: Math.max(0, entries.length - end) * TREE_ROW_HEIGHT,
    };
  });

  function maybeLoadTreePages(top = scrollTop(), height = viewportHeight()) {
    const entries = visibleTreeEntries();
    const start = Math.max(0, Math.floor(top / TREE_ROW_HEIGHT) - TREE_OVERSCAN);
    const end = Math.ceil((top + height) / TREE_ROW_HEIGHT) + TREE_OVERSCAN + TREE_PREFETCH_ROWS;
    const branchPositions = new Map<string, number[]>();

    entries.forEach((entry, index) => {
      if (entry.kind !== "note") return;
      const positions = branchPositions.get(entry.node.branchId) ?? [];
      positions.push(index);
      branchPositions.set(entry.node.branchId, positions);
    });

    for (const [key, collection] of Object.entries(treeCollections())) {
      if (!collection.loaded || collection.loading || collection.error || collection.items.length >= collection.total) continue;
      const lastBranchId = collection.items[collection.items.length - 1]?.branchId;
      if (!lastBranchId) continue;

      const positions = branchPositions.get(lastBranchId);
      const nearViewport = positions?.some((index) => index >= start && index <= end) ?? false;
      if (nearViewport) void loadTreePage(key === ROOT_TREE_KEY ? null : key);
    }
  }

  function attachTreeViewport(viewport: HTMLDivElement) {
    treeViewport = viewport;
    viewport.scrollTop = scrollTop();
    setViewportHeight(viewport.clientHeight || 600);
  }

  function handleTreeScroll(event: Event) {
    const viewport = event.currentTarget as HTMLDivElement;
    const top = viewport.scrollTop;
    const height = viewport.clientHeight;
    setScrollTop(top);
    setViewportHeight(height);
    maybeLoadTreePages(top, height);
  }

  async function loadTrash() {
    try {
      setTrashItems(await api.trash());
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível carregar a lixeira");
    }
  }

  async function showNotes() {
    setSidebarView("notes");
    setSearchResults(null);
    await refreshTree();
  }

  async function showTrash() {
    setSidebarView("trash");
    setSearchResults(null);
    await loadTrash();
  }

  async function restoreFromTrash(item: TrashItem) {
    try {
      await api.restoreNote(item.id);
      setTrashItems((items) => items.filter((entry) => entry.id !== item.id));
      await refreshTree();
      setMessage(`"${item.title}" foi restaurada.`);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível restaurar a nota");
    }
  }

  function cancelAutoSaveTimer() {
    if (debounceTimer !== undefined) {
      window.clearTimeout(debounceTimer);
      debounceTimer = undefined;
    }
  }

  function scheduleAutoSave(delay = 800) {
    cancelAutoSaveTimer();
    if (saveState() === "conflict") return;
    debounceTimer = window.setTimeout(() => {
      debounceTimer = undefined;
      void flushPendingSave();
    }, delay);
  }

  function markDirty() {
    editRevision += 1;
    setMessage("");
    if (saveState() === "conflict") return;
    setSaveState("dirty");
    scheduleAutoSave();
  }

  async function flushPendingSave(): Promise<boolean> {
    cancelAutoSaveTimer();

    if (activeSave) {
      await activeSave;
      if (saveState() === "dirty") return flushPendingSave();
      return saveState() === "saved";
    }

    const current = note();
    if (!current || saveState() === "saved") return true;
    if (saveState() === "conflict") return false;
    if (saveState() !== "dirty" && saveState() !== "error") return false;

    const session = noteSession;
    const revision = editRevision;
    const snapshot = { title: title(), content: content(), document: richDocument() };
    setSaveState("saving");
    setMessage("");

    const task = (async () => {
      try {
        const payload = snapshot.document
          ? { title: snapshot.title, document: snapshot.document, expectedUpdatedAt: current.updatedAt }
          : { title: snapshot.title, content: snapshot.content, expectedUpdatedAt: current.updatedAt };
        const saved = await api.updateNote(current.id, payload);
        if (session === noteSession && selectedId() === current.id) {
          setNote(saved);
          setTitleOverrides((items) => ({ ...items, [saved.id]: saved.title }));
          if (editRevision === revision) {
            setSaveState("saved");
            setMessage("");
          } else {
            setSaveState("dirty");
          }
        }
      } catch (error) {
        if (session === noteSession && selectedId() === current.id) {
          if (error instanceof APIError && error.status === 409) {
            try {
              const remote = await api.note(current.id);
              if (session === noteSession && selectedId() === current.id) {
                setConflictRemote(remote);
                setSaveState("conflict");
                setMessage("A nota mudou em outra janela. Suas alterações locais foram preservadas.");
              }
            } catch (loadError) {
              setSaveState("error");
              setMessage(loadError instanceof Error ? loadError.message : "Não foi possível consultar a versão atual");
            }
          } else if (editRevision !== revision) {
            setSaveState("dirty");
            setMessage(error instanceof Error ? error.message : "Falha ao salvar; tentando novamente");
          } else {
            setSaveState("error");
            setMessage(error instanceof Error ? error.message : "Falha ao salvar");
          }
        }
      }
    })();

    activeSave = task;
    await task;
    if (activeSave === task) activeSave = null;

    // Edits made while a request was in flight are sent afterward using the
    // updated version returned by the previous request.
    if (saveState() === "dirty") return flushPendingSave();
    return saveState() === "saved";
  }

  function saveStatusText() {
    switch (saveState()) {
      case "saved": return "Todas as alterações salvas";
      case "dirty": return "Alterações pendentes…";
      case "saving": return "Salvando…";
      case "error": return "Falha ao salvar";
      case "conflict": return "Conflito de edição";
    }
  }

  function keepLocalVersion() {
    const remote = conflictRemote();
    if (!remote) return;
    // This is an explicit choice to overwrite the newer server version.
    setNote(remote);
    setConflictRemote(null);
    setSaveState("dirty");
    setMessage("Salvando sua versão sobre a versão mais recente…");
    scheduleAutoSave(0);
  }

  function useRemoteVersion() {
    const remote = conflictRemote();
    if (!remote) return;
    setNote(remote);
    setTitle(remote.title);
    setContent(remote.content);
    setRichDocument(remote.document ?? null);
    setTitleOverrides((items) => ({ ...items, [remote.id]: remote.title }));
    setConflictRemote(null);
    editRevision = 0;
    setSaveState("saved");
    setMessage("Versão mais recente carregada. Suas alterações locais foram descartadas.");
  }

  async function loadInheritedAttributes(id: string) {
    try {
      const items = await api.inheritedAttributes(id);
      if (selectedId() === id) {
        setInheritedAttributes(items);
        setInheritedAttributeError("");
      }
    } catch (error) {
      if (selectedId() === id) {
        setInheritedAttributeError(error instanceof Error ? error.message : "Falha ao carregar atributos herdados");
      }
    }
  }

  async function loadBacklinks(id: string) {
    try {
      const items = await api.backlinks(id);
      if (selectedId() === id) { setBacklinks(items); setBacklinkError(""); }
    } catch (error) {
      if (selectedId() === id) setBacklinkError(error instanceof Error ? error.message : "Falha ao carregar backlinks");
    }
  }

  async function openNote(id: string) {
    if (id === selectedId()) return;
    const request = ++openRequest;
    if (!(await flushPendingSave())) return;
    if (request !== openRequest) return;

    setMessage("");
    try {
      const result = await api.note(id);
      const [loadedAttributes, loadedInheritedAttributes, loadedAttachments] = await Promise.all([
        api.attributes(id),
        api.inheritedAttributes(id),
        api.attachments(id),
      ]);
      if (request !== openRequest) return;
      cancelAutoSaveTimer();
      noteSession += 1;
      editRevision = 0;
      setSelectedId(id);
      setNote(result);
      setTitle(result.title);
      setContent(result.content);
      setRichDocument(result.document ?? null);
      setAttributes(loadedAttributes);
      setInheritedAttributes(loadedInheritedAttributes);
      setAttachments(loadedAttachments);
      setInheritedAttributeError("");
      setBacklinks([]);
      setBacklinkError("");
      void loadBacklinks(id);
      setConflictRemote(null);
      setSaveState("saved");
      setSearchResults(null);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível abrir a nota");
    }
  }

  async function createNote(parentId: string | null, type: "text" | "code" = "text") {
    if (!(await flushPendingSave())) return;
    setSidebarView("notes");
    setSearchResults(null);
    setBusy(true);
    setMessage("");
    try {
      const created = await api.createNote(type === "text"
        ? {
            title: "Nova nota",
            type,
            document: { type: "doc", content: [{ type: "paragraph" }] },
            parentId,
          }
        : {
            title: "Novo código",
            type,
            content: "",
            parentId,
          });
      if (!parentId) await refreshTree();
      await openNote(created.id);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível criar a nota");
    } finally {
      setBusy(false);
    }
  }

  async function saveNote() {
    await flushPendingSave();
  }

  async function deleteCurrentNote() {
    const current = note();
    if (!current) return;
    if (!window.confirm(`Excluir a nota “${current.title}”?`)) return;
    if (!(await flushPendingSave())) return;
    try {
      await api.deleteNote(current.id);
      cancelAutoSaveTimer();
      noteSession += 1;
      editRevision = 0;
      await refreshTree();
      setNote(null);
      setSelectedId(null);
      setTitle("");
      setContent("");
      setRichDocument(null);
      setAttributes([]);
      setInheritedAttributes([]);
      setAttachments([]);
      setConflictRemote(null);
      setSaveState("saved");
      setSidebarView("trash");
      await loadTrash();
      setMessage("Nota movida para a lixeira");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Falha ao excluir nota");
    }
  }


  async function moveBranch(branchId: string, parentId: string | null, position?: number) {
    setMessage("");
    try {
      await api.updateBranch(branchId, parentId, position);
      await refreshTree();
      const currentId = selectedId();
      if (currentId) void loadInheritedAttributes(currentId);
      setMessage("Hierarquia atualizada");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível mover a ramificação");
    }
  }

  function dropBranchOnRoot(event: DragEvent) {
    event.preventDefault();
    const branchId = event.dataTransfer?.getData("text/plain");
    const rootTotal = treeCollections()[ROOT_TREE_KEY]?.total ?? rootNodes().length;
    if (branchId) void moveBranch(branchId, null, rootTotal);
  }

  async function linkSelectedNote(parentId: string, parentTitle: string) {
    const childId = selectedId();
    if (!childId || childId === parentId) return;
    setMessage("");
    try {
      await api.createBranch(parentId, childId);
      await refreshTree();
      void loadInheritedAttributes(childId);
      const childTitle = title().trim() || note()?.title || "Nota sem título";
      setMessage(`"${childTitle}" agora também aparece dentro de "${parentTitle}". A localização anterior foi mantida.`);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível adicionar a nota aqui");
    }
  }

  async function unlinkBranch(branchId: string) {
    try {
      await api.deleteBranch(branchId);
      await refreshTree();
      const currentId = selectedId();
      if (currentId) void loadInheritedAttributes(currentId);
      setMessage("Localização removida. A nota e seu conteúdo foram mantidos.");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível desvincular esta localização");
      throw error;
    }
  }

  async function addAttribute(event: SubmitEvent) {
    event.preventDefault();
    const current = note();
    const name = attributeName().trim();
    if (!current || !name) return;
    try {
      const created = await api.createAttribute(current.id, {
        kind: attributeKind(),
        name,
        value: attributeValue().trim(),
        isInheritable: attributeInheritable(),
      });
      setAttributes((items) => [...items, created]);
      setAttributeName("");
      setAttributeValue("");
      setAttributeInheritable(false);
      setMessage("Atributo adicionado");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível adicionar o atributo");
    }
  }

  async function removeAttribute(attributeId: string) {
    try {
      await api.deleteAttribute(attributeId);
      setAttributes((items) => items.filter((item) => item.id !== attributeId));
      setMessage("Atributo removido");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível remover o atributo");
    }
  }

  async function uploadNoteAttachment(file: File) {
    const current = note();
    if (!current || attachmentBusy()) return;
    setAttachmentBusy(true);
    try {
      const created = await api.uploadAttachment(current.id, file);
      if (selectedId() === current.id) {
        setAttachments((items) => [...items, created]);
        setMessage(`Arquivo "${created.fileName}" anexado.`);
      }
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível anexar o arquivo");
    } finally {
      setAttachmentBusy(false);
    }
  }

  async function removeNoteAttachment(item: Attachment) {
    if (!window.confirm(`Remover o anexo "${item.fileName}" desta nota?`)) return;
    const current = note();
    if (!current) return;
    try {
      await api.deleteAttachment(item.id);
      if (selectedId() === current.id) {
        setAttachments((items) => items.filter((entry) => entry.id !== item.id));
        setMessage(`Anexo "${item.fileName}" removido.`);
      }
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível remover o anexo");
    }
  }

  function formatAttachmentSize(size: number): string {
    if (size < 1024) return `${size} B`;
    if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
    return `${(size / (1024 * 1024)).toFixed(1)} MB`;
  }

  async function search(event: SubmitEvent) {
    event.preventDefault();
    const query = searchQuery().trim();
    setSidebarView("notes");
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

  const warnBeforeUnload = (event: BeforeUnloadEvent) => {
    if (["dirty", "saving", "error", "conflict"].includes(saveState())) {
      event.preventDefault();
      event.returnValue = "";
    }
  };
  window.addEventListener("beforeunload", warnBeforeUnload);
  onCleanup(() => {
    cancelAutoSaveTimer();
    window.removeEventListener("beforeunload", warnBeforeUnload);
  });

  void refreshRoot();
  void loadTrash();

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
        <div class="data-actions">
          <a class="button button-quiet" href="/api/export" title="Exportar notas e anexos em formato JSON">Exportar</a>
          <a class="button button-quiet" href="/api/backup" title="Baixar backup completo para restauração">Backup</a>
        </div>
        <button class="button button-quiet" type="button" disabled={busy()} onClick={() => createNote(null, "code")}>
          <span>{"{ }"}</span> Código
        </button>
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
          <nav class="sidebar-nav" aria-label="Navegação do espaço de trabalho">
            <button class={sidebarView() === "notes" ? "sidebar-nav-button active" : "sidebar-nav-button"} type="button" onClick={showNotes}>Notas</button>
            <button class={sidebarView() === "trash" ? "sidebar-nav-button active" : "sidebar-nav-button"} type="button" onClick={showTrash}>
              Lixeira <span class="sidebar-nav-count">{trashItems().length}</span>
            </button>
          </nav>
          <Show when={sidebarView() !== "trash"} fallback={
            <div class="trash-view">
              <div class="section-caption">NOTAS EXCLUÍDAS</div>
              <Show when={trashItems().length > 0} fallback={<div class="empty-tree">A lixeira está vazia.</div>}>
                <div class="trash-list">
                  <For each={trashItems()}>
                    {(item) => (
                      <div class="trash-entry">
                        <div class="trash-entry-main">
                          <span class="trash-entry-title" title={item.title}>{item.title}</span>
                          <span class="trash-entry-meta">{item.type} · {new Date(item.deletedAt).toLocaleString("pt-BR")}</span>
                        </div>
                        <button class="trash-restore" type="button" onClick={() => restoreFromTrash(item)}>Restaurar</button>
                      </div>
                    )}
                  </For>
                </div>
              </Show>
            </div>
          }>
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
            <div
              class="section-caption tree-root-target"
              onDragOver={(event) => event.preventDefault()}
              onDrop={dropBranchOnRoot}
              title="Solte uma nota aqui para movê-la para a raiz"
            >NOTAS · SOLTAR PARA RAIZ</div>
            <Show when={selectedId()}>
              <div class="tree-link-hint">
                Nota selecionada: <strong>{title() || "Sem título"}</strong>. Para criar outra localização (não uma cópia),
                passe o mouse sobre a nota que será o destino e clique em <strong>Vincular</strong>.
              </div>
            </Show>
            <div class="tree-viewport" ref={attachTreeViewport} onScroll={handleTreeScroll}>
              <div class="tree-window-spacer" style={{ height: `${treeWindow().before}px` }} aria-hidden="true" />
              <ul class="tree-root">
                <For each={treeWindow().items}>
                  {(entry) => entry.kind === "note" ? (
                    <TreeItem
                      node={entry.node}
                      parentId={entry.parentId}
                      position={entry.position}
                      siblingCount={entry.siblingCount}
                      depth={entry.depth}
                      isExpanded={expandedBranches().has(entry.node.branchId)}
                      canExpand={entry.node.hasChildren || (treeCollections()[entry.node.noteId]?.total ?? 0) > 0}
                      loading={treeCollections()[entry.node.noteId]?.loading ?? false}
                      selectedId={selectedId}
                      titleOverrides={titleOverrides}
                      selectedTitle={title}
                      onExpandedChange={toggleTreeBranch}
                      onSelect={openNote}
                      onCreateChild={createTreeChild}
                      onMoveBranch={moveBranch}
                      onLinkSelected={linkSelectedNote}
                      onUnlinkBranch={unlinkBranch}
                    />
                  ) : (
                    <li
                      class={entry.retryParentId !== undefined ? "tree-status clickable" : "tree-status"}
                      style={{ "--depth": entry.depth }}
                      onClick={entry.retryParentId !== undefined ? () => retryTreeCollection(entry.retryParentId ?? null) : undefined}
                      role={entry.retryParentId !== undefined ? "button" : undefined}
                      tabindex={entry.retryParentId !== undefined ? 0 : undefined}
                      onKeyDown={entry.retryParentId !== undefined ? (event) => {
                        if (event.key === "Enter" || event.key === " ") {
                          event.preventDefault();
                          retryTreeCollection(entry.retryParentId ?? null);
                        }
                      } : undefined}
                    >{entry.message}</li>
                  )}
                </For>
              </ul>
              <div class="tree-window-spacer" style={{ height: `${treeWindow().after}px` }} aria-hidden="true" />
            </div>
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
                <span class={`save-indicator save-${saveState()}`} role="status">{saveStatusText()}</span>
                <Show when={message()}><span class="save-message">{message()}</span></Show>
                <button class="button button-quiet danger" type="button" onClick={deleteCurrentNote}>Excluir</button>
                <Show when={saveState() === "conflict"} fallback={
                  <button class="button button-primary" type="button" disabled={saveState() === "saved" || saveState() === "saving"} onClick={saveNote}>Salvar agora</button>
                }>
                  <button class="button button-quiet" type="button" onClick={useRemoteVersion}>Usar versão remota</button>
                  <button class="button button-primary" type="button" onClick={keepLocalVersion}>Manter minha versão</button>
                </Show>
              </div>
            </div>
            <article class="note-editor">
              <input class="title-input" aria-label="Título da nota" value={title()} onInput={(event) => { setTitle(event.currentTarget.value); markDirty(); }} />
              <div class="note-meta">{note()?.updatedAt ? `Última atualização: ${new Date(note()!.updatedAt).toLocaleString("pt-BR")}` : ""}</div>
              <Show when={note()?.type === "text"} fallback={
                <Show when={note()?.type === "code"} fallback={
                  <textarea
                    class="content-input"
                    aria-label="Conteúdo da nota"
                    placeholder="Comece a escrever..."
                    value={content()}
                    onInput={(event) => { setContent(event.currentTarget.value); markDirty(); }}
                    spellcheck={true}
                  />
                }>
                  <CodeMirrorEditor
                    noteId={note()?.id ?? ""}
                    title={title()}
                    value={content()}
                    onChange={(value) => { setContent(value); markDirty(); }}
                  />
                </Show>
              }>
                <RichTextEditor
                    onOpenNote={(id) => void openNote(id)}
                  noteId={note()?.id ?? ""}
                  document={richDocument()}
                  text={content()}
                  onChange={(document) => { setRichDocument(document); markDirty(); }}
                />
              </Show>
              <section class="backlinks-panel">
                <div class="attributes-heading"><span>BACKLINKS</span><span class="attribute-count">{backlinks().length}</span></div>
                <button type="button" class="button button-quiet" onClick={() => { const id = selectedId(); if (id) void loadBacklinks(id); }}>Atualizar</button>
                <Show when={backlinkError()}><p>{backlinkError()}</p></Show>
                <Show when={backlinks().length > 0} fallback={<p class="attributes-empty">Nenhuma nota aponta para esta nota.</p>}>
                  <For each={backlinks()}>{(item) => <button type="button" class="search-result" onClick={() => void openNote(item.noteId)}>{item.title}</button>}</For>
                </Show>
              </section>
              <section class="attributes-panel">
                <div class="attributes-heading">
                  <span>ATRIBUTOS</span>
                  <span class="attribute-count">{attributes().length}</span>
                </div>
                <Show when={attributes().length > 0} fallback={<p class="attributes-empty">Nenhum atributo nesta nota.</p>}>
                  <div class="attribute-list">
                    <For each={attributes()}>
                      {(attribute) => (
                        <div class="attribute-chip">
                          <span class={`attribute-kind kind-${attribute.kind}`}>{attribute.kind === "label" ? "label" : "relation"}</span>
                          <strong>{attribute.name}</strong>
                          <Show when={attribute.value}><span class="attribute-value">{attribute.value}</span></Show>
                          <Show when={attribute.isInheritable}><span class="attribute-inheritable" title="Herdável">↳</span></Show>
                          <button type="button" class="attribute-remove" title="Remover atributo" aria-label="Remover atributo" onClick={() => removeAttribute(attribute.id)}>×</button>
                        </div>
                      )}
                    </For>
                  </div>
                </Show>
                <form class="attribute-form" onSubmit={addAttribute}>
                  <select aria-label="Tipo de atributo" value={attributeKind()} onChange={(event) => setAttributeKind(event.currentTarget.value as "label" | "relation")}>
                    <option value="label">Label</option>
                    <option value="relation">Relation</option>
                  </select>
                  <input aria-label="Nome do atributo" placeholder="Nome" value={attributeName()} onInput={(event) => setAttributeName(event.currentTarget.value)} />
                  <input aria-label="Valor do atributo" placeholder="Valor (opcional)" value={attributeValue()} onInput={(event) => setAttributeValue(event.currentTarget.value)} />
                  <label class="attribute-inherit-option">
                    <input type="checkbox" checked={attributeInheritable()} onChange={(event) => setAttributeInheritable(event.currentTarget.checked)} />
                    Herdável
                  </label>
                  <button class="button button-quiet" type="submit" disabled={!attributeName().trim()}>Adicionar</button>
                </form>
                <div class="attributes-heading" style={{ "margin-top": "18px" }}>
                  <span>HERDADOS DOS ANCESTRAIS</span>
                  <span class="attribute-count">{inheritedAttributes().length}</span>
                </div>
                <Show when={inheritedAttributeError()}>
                  <p class="attributes-empty">{inheritedAttributeError()}</p>
                </Show>
                <Show when={inheritedAttributes().length > 0} fallback={<p class="attributes-empty">Nenhum atributo herdável nos ancestrais.</p>}>
                  <div class="attribute-list">
                    <For each={inheritedAttributes()}>
                      {(attribute) => (
                        <div class="attribute-chip" title={`Herdado de ${attribute.sourceNoteTitle}`}>
                          <span class="attribute-kind">herdado</span>
                          <span class={`attribute-kind kind-${attribute.kind}`}>{attribute.kind}</span>
                          <strong>{attribute.name}</strong>
                          <Show when={attribute.value}><span class="attribute-value">{attribute.value}</span></Show>
                          <span class="attribute-value">de {attribute.sourceNoteTitle}</span>
                        </div>
                      )}
                    </For>
                  </div>
                </Show>
              </section>
              <section class="attachments-panel">
                <div class="attachments-heading">
                  <div class="attributes-heading">
                    <span>ANEXOS</span>
                    <span class="attribute-count">{attachments().length}</span>
                  </div>
                  <label class={attachmentBusy() ? "attachment-upload disabled" : "attachment-upload"}>
                    <span>{attachmentBusy() ? "Enviando…" : "＋ Anexar arquivo"}</span>
                    <input
                      type="file"
                      disabled={attachmentBusy()}
                      onChange={(event) => {
                        const input = event.currentTarget;
                        const selected = input.files?.[0];
                        if (selected) void uploadNoteAttachment(selected);
                        input.value = "";
                      }}
                    />
                  </label>
                </div>
                <p class="attachment-hint">Até 16 MiB por arquivo. Conteúdos idênticos compartilham o mesmo blob no disco.</p>
                <Show when={attachments().length > 0} fallback={<p class="attributes-empty">Nenhum arquivo anexado.</p>}>
                  <div class="attachment-list">
                    <For each={attachments()}>
                      {(item) => (
                        <div class="attachment-entry">
                          <a
                            class="attachment-link"
                            href={api.attachmentDownloadUrl(item.id)}
                            download={item.fileName}
                            title={item.fileName}
                          >
                            <span class="attachment-symbol">↧</span>
                            <span class="attachment-name">{item.fileName}</span>
                            <span class="attachment-meta">{formatAttachmentSize(item.size)}</span>
                          </a>
                          <button
                            class="attribute-remove"
                            type="button"
                            title="Remover anexo"
                            aria-label={`Remover anexo ${item.fileName}`}
                            onClick={() => void removeNoteAttachment(item)}
                          >×</button>
                        </div>
                      )}
                    </For>
                  </div>
                </Show>
              </section>
            </article>
          </Show>
        </main>
      </div>
      <Show when={message() && !note()}><div class="toast" role="status">{message()}</div></Show>
    </div>
  );
}
