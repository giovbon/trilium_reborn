import { createMemo, createSignal, For, onSettled, Show } from "solid-js";
import { APIError, api, type Attachment, type Attribute, type Note, type SearchResult, type TrashItem, type TreeItem as TreeNodeData } from "./api";
import TreeItem, { ATTACHMENT_DRAG_MIME, type TreeMenuAnchor } from "./components/TreeItem";
import RichTextEditor from "./components/RichTextEditor";
import CodeMirrorEditor from "./components/CodeMirrorEditor";
import { Icon } from "./components/Icons";
import ChildNotes from "./components/ChildNotes";

const ROOT_TREE_KEY = "__root__";
const TREE_PAGE_SIZE = 200;
const TREE_ROW_HEIGHT = 32;
const TREE_OVERSCAN = 10;
const TREE_PREFETCH_ROWS = 20;
const SIDEBAR_MIN_WIDTH = 228;
const SIDEBAR_MAX_WIDTH = 540;
const SIDEBAR_STORAGE_KEY = "notes-core.sidebar-width";
const SIDEBAR_COLLAPSED_STORAGE_KEY = "notes-core.sidebar-collapsed";
const PDF_HEADER_COLLAPSED_STORAGE_KEY = "notes-core.pdf-header-collapsed";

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
      kind: "attachment";
      key: string;
      attachment: Attachment;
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

function clampSidebarWidth(width: number): number {
  const viewport = typeof window === "undefined" ? 1280 : window.innerWidth;
  const max = Math.max(SIDEBAR_MIN_WIDTH, Math.min(SIDEBAR_MAX_WIDTH, viewport - 420));
  return Math.max(SIDEBAR_MIN_WIDTH, Math.min(width, max));
}

function initialSidebarWidth(): number {
  try {
    const stored = Number(window.localStorage.getItem(SIDEBAR_STORAGE_KEY));
    if (Number.isFinite(stored) && stored > 0) return clampSidebarWidth(stored);
  } catch {
    // Storage can be unavailable in private contexts; use the default width.
  }
  return 288;
}

function initialStoredBoolean(key: string): boolean {
  if (typeof window === "undefined") return false;
  try {
    return window.localStorage.getItem(key) === "1";
  } catch {
    // Storage can be unavailable in private contexts; use the default state.
    return false;
  }
}

function persistStoredBoolean(key: string, value: boolean) {
  try {
    window.localStorage.setItem(key, value ? "1" : "0");
  } catch {
    // Ignore storage failures; the toggle still works for this session.
  }
}

export default function App(props: { onLogout?: () => void } = {}) {
  const [childOrderRevision, setChildOrderRevision] = createSignal(0);
  const [treeCollections, setTreeCollections] = createSignal<Record<string, TreeCollection>>({});
  const rootNodes = createMemo(() => treeCollections()[ROOT_TREE_KEY]?.items ?? []);
  const [scrollTop, setScrollTop] = createSignal(0);
  const [viewportHeight, setViewportHeight] = createSignal(600);
  let treeViewport: HTMLDivElement | undefined;
  const treeReloadPending = new Set<string>();
  const [trashItems, setTrashItems] = createSignal<TrashItem[]>([]);
  const [sidebarView, setSidebarView] = createSignal<"notes" | "trash">("notes");
  const [sidebarWidth, setSidebarWidth] = createSignal(initialSidebarWidth());
  const [sidebarCollapsed, setSidebarCollapsed] = createSignal(initialStoredBoolean(SIDEBAR_COLLAPSED_STORAGE_KEY));
  const [pdfHeaderCollapsed, setPdfHeaderCollapsed] = createSignal(initialStoredBoolean(PDF_HEADER_COLLAPSED_STORAGE_KEY));
  const [inspectorOpen, setInspectorOpen] = createSignal(typeof window === "undefined" || window.innerWidth >= 1180);
  const [selectedId, setSelectedId] = createSignal<string | null>(null);
  const [selectedAttachment, setSelectedAttachment] = createSignal<Attachment | null>(null);
  const [treeMenu, setTreeMenu] = createSignal<TreeMenuAnchor | null>(null);
  const [expandedBranches, setExpandedBranches] = createSignal<Set<string>>(new Set());
  const [titleOverrides, setTitleOverrides] = createSignal<Record<string, string>>({});
  const [attachmentsByParent, setAttachmentsByParent] = createSignal<Record<string, Attachment[]>>({});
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
  let attachmentInput: HTMLInputElement | undefined;
  let searchInput: HTMLInputElement | undefined;
  const [backlinks, setBacklinks] = createSignal<SearchResult[]>([]);
  const [backlinkError, setBacklinkError] = createSignal("");
  const [attributes, setAttributes] = createSignal<Attribute[]>([]);
  const [attachmentBusy, setAttachmentBusy] = createSignal(false);
  const [inheritedAttributes, setInheritedAttributes] = createSignal<import("./api").InheritedAttribute[]>([]);
  const [inheritedAttributeError, setInheritedAttributeError] = createSignal("");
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

  async function loadTreeAttachments(parentId: string | null) {
    try {
      const items = await api.attachmentsAt(parentId);
      setAttachmentsByParent((current) => ({ ...current, [treeKey(parentId)]: items }));
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível carregar os anexos");
    }
  }

  function toggleTreeBranch(branchId: string, noteId: string, expanded: boolean) {
    setBranchExpanded(branchId, expanded);
    if (!expanded) return;
    const collection = treeCollections()[noteId];
    if (!collection?.loaded || collection.error) void loadTreePage(noteId, true);
    void loadTreeAttachments(noteId);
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
    const attachments = attachmentsByParent();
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
      const parentAttachments = attachments[key] ?? [];

      if (!collection) {
        appendStatus(parentId, depth, "Carregando notas…");
        return;
      }

      if (collection.items.length === 0) {
        if (collection.error) {
          appendStatus(parentId, depth, `Erro: ${collection.error} · clique para tentar novamente`, true);
          return;
        }
        if (collection.loading || !collection.loaded) {
          appendStatus(parentId, depth, "Carregando notas…");
          return;
        }
        if (parentAttachments.length === 0) {
          appendStatus(parentId, depth, parentId === null ? "Nenhuma nota ainda" : "Sem subnotas");
          return;
        }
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

      for (const attachment of parentAttachments) {
        entries.push({
          kind: "attachment",
          key: `attachment:${attachment.id}`,
          attachment,
          depth,
        });
      }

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
    setTreeMenu(null);
    maybeLoadTreePages(top, height);
  }

  function persistSidebarWidth() {
    try {
      window.localStorage.setItem(SIDEBAR_STORAGE_KEY, String(sidebarWidth()));
    } catch {
      // Ignore storage failures; resizing still works for this session.
    }
  }

  function startSidebarResize(event: PointerEvent) {
    if (event.button !== 0) return;
    event.preventDefault();
    const startX = event.clientX;
    const startWidth = sidebarWidth();
    const previousCursor = document.body.style.cursor;
    const previousSelect = document.body.style.userSelect;
    document.body.style.cursor = "col-resize";
    document.body.style.userSelect = "none";
    const onMove = (moveEvent: PointerEvent) => {
      setSidebarWidth(clampSidebarWidth(startWidth + moveEvent.clientX - startX));
    };
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      document.body.style.cursor = previousCursor;
      document.body.style.userSelect = previousSelect;
      persistSidebarWidth();
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  }

  function handleResizerKeyDown(event: KeyboardEvent) {
    if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
    event.preventDefault();
    const delta = event.key === "ArrowLeft" ? -16 : 16;
    setSidebarWidth((width) => clampSidebarWidth(width + delta));
    persistSidebarWidth();
  }

  function toggleSidebar() {
    const collapsed = !sidebarCollapsed();
    setSidebarCollapsed(collapsed);
    persistStoredBoolean(SIDEBAR_COLLAPSED_STORAGE_KEY, collapsed);
  }

  function togglePdfHeader() {
    const collapsed = !pdfHeaderCollapsed();
    setPdfHeaderCollapsed(collapsed);
    persistStoredBoolean(PDF_HEADER_COLLAPSED_STORAGE_KEY, collapsed);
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
    setTreeMenu(null);
    await refreshTree();
  }

  async function showTrash() {
    setSidebarView("trash");
    setSearchResults(null);
    setTreeMenu(null);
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
          setChildOrderRevision((revision) => revision + 1);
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
      case "saved": return "Salvo";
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
    setChildOrderRevision((revision) => revision + 1);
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
    if (id === selectedId() && !selectedAttachment()) return;
    const request = ++openRequest;
    if (!(await flushPendingSave())) return;
    if (request !== openRequest) return;

    setMessage("");
    setTreeMenu(null);
    try {
      const result = await api.note(id);
      const [loadedAttributes, loadedInheritedAttributes] = await Promise.all([
        api.attributes(id),
        api.inheritedAttributes(id),
      ]);
      if (request !== openRequest) return;
      cancelAutoSaveTimer();
      noteSession += 1;
      editRevision = 0;
      setSelectedAttachment(null);
      setSelectedId(id);
      setNote(result);
      setTitle(result.title);
      setContent(result.content);
      setRichDocument(result.document ?? null);
      setAttributes(loadedAttributes);
      setInheritedAttributes(loadedInheritedAttributes);
      setInheritedAttributeError("");
      setBacklinks([]);
      setBacklinkError("");
      void loadBacklinks(id);
      void loadTreeAttachments(id);
      setConflictRemote(null);
      setSaveState("saved");
      setSearchResults(null);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível abrir a nota");
    }
  }

  async function openAttachment(item: Attachment) {
    if (!(await flushPendingSave())) return;
    cancelAutoSaveTimer();
    noteSession += 1;
    editRevision = 0;
    setTreeMenu(null);
    setSelectedId(null);
    setNote(null);
    setTitle("");
    setContent("");
    setRichDocument(null);
    setAttributes([]);
    setInheritedAttributes([]);
    setBacklinks([]);
    setConflictRemote(null);
    setSaveState("saved");
    setMessage("");
    setSearchResults(null);
    setSelectedAttachment(item);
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
      setChildOrderRevision((revision) => revision + 1);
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
      setChildOrderRevision((revision) => revision + 1);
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
      setBacklinks([]);
      setConflictRemote(null);
      setSaveState("saved");
      setSidebarView("notes");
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
      setChildOrderRevision((revision) => revision + 1);
      await refreshTree();
      const currentId = selectedId();
      if (currentId) void loadInheritedAttributes(currentId);
      setMessage("Hierarquia atualizada");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível mover a ramificação");
    }
  }

  function findCachedAttachment(attachmentId: string): Attachment | undefined {
    for (const items of Object.values(attachmentsByParent())) {
      const match = items.find((item) => item.id === attachmentId);
      if (match) return match;
    }
    const selected = selectedAttachment();
    return selected?.id === attachmentId ? selected : undefined;
  }

  async function moveAttachmentById(attachmentId: string, parentId: string | null) {
    const item = findCachedAttachment(attachmentId);
    if (!item) {
      setMessage("Anexo não encontrado na árvore.");
      return;
    }
    if ((item.parentId ?? null) === parentId) return;
    setMessage("");
    try {
      const moved = await api.moveAttachment(item.id, parentId);
      setChildOrderRevision((revision) => revision + 1);
      setAttachmentsByParent((current) => {
        const next: Record<string, Attachment[]> = {};
        for (const [key, items] of Object.entries(current)) {
          next[key] = items.filter((entry) => entry.id !== moved.id);
        }
        const targetKey = treeKey(parentId);
        next[targetKey] = [...(next[targetKey] ?? []), moved];
        return next;
      });
      if (selectedAttachment()?.id === moved.id) setSelectedAttachment(moved);
      if (parentId) {
        expandBranchesForNote(parentId);
        await refreshTree();
        const targetCollection = treeCollections()[parentId];
        if (!targetCollection?.loaded || targetCollection.error) await loadTreePage(parentId, true);
      } else {
        await refreshTree();
      }
      await Promise.all([
        loadTreeAttachments(parentId),
        ...(item.parentId !== parentId ? [loadTreeAttachments(item.parentId)] : []),
      ]);
      setMessage(`"${moved.fileName}" movido para ${parentId ? `"${noteTitleById(parentId)}"` : "a raiz"}.`);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível mover o anexo");
    }
  }

  function dropBranchOnRoot(event: DragEvent) {
    event.preventDefault();
    const transfer = event.dataTransfer;
    if (!transfer) return;
    const attachmentId = transfer.getData(ATTACHMENT_DRAG_MIME);
    if (attachmentId) {
      void moveAttachmentById(attachmentId, null);
      return;
    }
    const branchId = transfer.getData("text/plain");
    const rootTotal = treeCollections()[ROOT_TREE_KEY]?.total ?? rootNodes().length;
    if (branchId) void moveBranch(branchId, null, rootTotal);
  }

  async function linkSelectedNote(parentId: string, parentTitle: string) {
    const childId = selectedId();
    if (!childId || childId === parentId) return;
    setMessage("");
    try {
      await api.createBranch(parentId, childId);
      setChildOrderRevision((revision) => revision + 1);
      expandBranchesForNote(parentId);
      await refreshTree();
      const targetCollection = treeCollections()[parentId];
      if (!targetCollection?.loaded || targetCollection.error) await loadTreePage(parentId, true);
      void loadInheritedAttributes(childId);
      const childTitle = title().trim() || note()?.title || "Nota sem título";
      setMessage(`"${childTitle}" agora também aparece dentro de "${parentTitle}". A localização anterior foi mantida.`);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível adicionar a nota aqui");
    }
  }

  async function unlinkBranch(branchId: string, parentId?: string) {
    try {
      await api.deleteBranch(branchId);
      setChildOrderRevision((revision) => revision + 1);
      await refreshTree();
      const currentId = selectedId();
      if (currentId) void loadInheritedAttributes(currentId);
      setMessage("Localização removida. A nota e seu conteúdo foram mantidos.");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível desvincular esta localização");
    }
  }

  async function addAttribute(event: SubmitEvent) {
    event.preventDefault();
    const current = note();
    const name = attributeName().trim();
    if (!current || !name) return;
    try {
      const created = await api.createAttribute(current.id, {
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

  function expandBranchesForNote(noteId: string) {
    const branchIds = new Set<string>();
    for (const collection of Object.values(treeCollections())) {
      for (const item of collection.items) {
        if (item.noteId === noteId) branchIds.add(item.branchId);
      }
    }
    if (branchIds.size === 0) return;
    setExpandedBranches((current) => new Set([...current, ...branchIds]));
  }

  async function uploadNoteAttachment(file: File) {
    const current = note();
    if (!current || attachmentBusy()) return;
    setAttachmentBusy(true);
    try {
      const created = await api.uploadAttachment(current.id, file);
      setChildOrderRevision((revision) => revision + 1);
      setAttachmentsByParent((currentMap) => ({
        ...currentMap,
        [treeKey(current.id)]: [...(currentMap[treeKey(current.id)] ?? []), created],
      }));
      expandBranchesForNote(current.id);
      await refreshTree();
      await Promise.all([loadTreePage(current.id, true), loadTreeAttachments(current.id)]);
      setMessage(`"${created.fileName}" foi anexado como nota de arquivo.`);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível anexar o arquivo");
    } finally {
      setAttachmentBusy(false);
    }
  }

  async function removeNoteAttachment(item: Attachment) {
    if (!window.confirm(`Excluir o anexo "${item.fileName}"?`)) return;
    try {
      await api.deleteAttachment(item.id);
      setChildOrderRevision((revision) => revision + 1);
      setAttachmentsByParent((currentMap) => {
        const next: Record<string, Attachment[]> = {};
        for (const [key, items] of Object.entries(currentMap)) {
          next[key] = items.filter((entry) => entry.id !== item.id);
        }
        return next;
      });
      if (selectedAttachment()?.id === item.id) {
        setSelectedAttachment(null);
      }
      await refreshTree();
      if (item.parentId) void loadTreeAttachments(item.parentId);
      setMessage(`Anexo "${item.fileName}" excluído.`);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Não foi possível remover o anexo");
    }
  }

  function formatAttachmentSize(size: number): string {
    if (size < 1024) return `${size} B`;
    if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
    return `${(size / (1024 * 1024)).toFixed(1)} MB`;
  }

  function attachmentIcon(item: Attachment) {
    return item.mediaType.startsWith("image/") ? "image" : "paperclip";
  }

  function attachmentKindLabel(item: Attachment): string {
    if (item.mediaType.startsWith("image/")) return "Imagem";
    if (item.mediaType.startsWith("text/")) return "Texto";
    if (item.mediaType === "application/pdf") return "PDF";
    return item.mediaType || "Arquivo";
  }

  function isPdfAttachment(item: Attachment): boolean {
    return item.mediaType.split(";")[0]?.trim().toLowerCase() === "application/pdf";
  }

  function noteTitleById(noteId: string): string {
    for (const collection of Object.values(treeCollections())) {
      for (const item of collection.items) {
        if (item.noteId === noteId) return item.title;
      }
    }
    return noteId === note()?.id ? title() || note()?.title || "Nota" : "Nota";
  }

  async function search(event: SubmitEvent) {
    event.preventDefault();
    const query = searchQuery().trim();
    setSidebarView("notes");
    setTreeMenu(null);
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

  function clearSearch() {
    setSearchQuery("");
    setSearchResults(null);
    searchInput?.focus();
  }

  async function runMenuAction(action: () => Promise<void> | void) {
    setTreeMenu(null);
    await action();
  }

  const warnBeforeUnload = (event: BeforeUnloadEvent) => {
    if (["dirty", "saving", "error", "conflict"].includes(saveState())) {
      event.preventDefault();
      event.returnValue = "";
    }
  };
  const closeMenuOnEscape = (event: KeyboardEvent) => {
    if (event.key === "Escape") setTreeMenu(null);
  };
  const closeMenuOnResize = () => setTreeMenu(null);
  onSettled(() => {
    window.addEventListener("beforeunload", warnBeforeUnload);
    window.addEventListener("keydown", closeMenuOnEscape);
    window.addEventListener("resize", closeMenuOnResize);
    // Initial loading runs after the first render settles: component bodies
    // are pure scopes in Solid 2 and reject synchronous signal writes.
    void refreshRoot();
    void loadTreeAttachments(null);
    void loadTrash();
    return () => {
      cancelAutoSaveTimer();
      window.removeEventListener("beforeunload", warnBeforeUnload);
      window.removeEventListener("keydown", closeMenuOnEscape);
      window.removeEventListener("resize", closeMenuOnResize);
    };
  });

  return (
    <div class="app-shell">
      <header class="topbar">
        <button
          class="icon-button sidebar-toggle"
          type="button"
          title={sidebarCollapsed() ? "Mostrar barra lateral" : "Recolher barra lateral"}
          aria-label={sidebarCollapsed() ? "Mostrar barra lateral" : "Recolher barra lateral"}
          aria-controls="workspace-sidebar"
          aria-expanded={sidebarCollapsed() ? "false" : "true"}
          onClick={toggleSidebar}
        >
          <Icon name="panel-left" size={16} />
        </button>
        <div class="brand">
          <span class="brand-mark"><Icon name="file-text" size={15} /></span>
          <span>Notes Core</span>
        </div>
        <form class="search-form" onSubmit={search}>
          <span class="search-icon"><Icon name="search" size={15} /></span>
          <input
            ref={searchInput}
            aria-label="Pesquisar notas"
            placeholder="Pesquisar notas…"
            value={searchQuery()}
            onInput={(event) => setSearchQuery(event.currentTarget.value)}
          />
          <Show when={searchQuery().length > 0}>
            <button class="search-clear" type="button" title="Limpar pesquisa" aria-label="Limpar pesquisa" onClick={clearSearch}>
              <Icon name="x" size={13} />
            </button>
          </Show>
          <kbd>Enter</kbd>
        </form>
        <div class="topbar-actions">
          <div class="data-actions">
            <a class="button button-ghost" href="/api/export" title="Exportar notas e anexos em formato JSON">
              <Icon name="download" size={14} /><span>Exportar</span>
            </a>
            <a class="button button-ghost" href="/api/backup" title="Baixar backup completo para restauração">
              <Icon name="archive" size={14} /><span>Backup</span>
            </a>
          </div>
          <span class="topbar-divider" aria-hidden="true" />
          <button class="button button-ghost" type="button" disabled={busy()} onClick={() => createNote(null, "code")}>
            <Icon name="code" size={14} /><span>Código</span>
          </button>
          <button class="button button-primary" type="button" disabled={busy()} onClick={() => createNote(null)}>
            <Icon name="plus" size={14} /><span>Nova nota</span>
          </button>
          <Show when={props.onLogout}>
            <button class="button button-ghost session-logout" type="button" title="Encerrar sessão" onClick={() => void props.onLogout?.()}>
              <Icon name="log-out" size={14} /><span>Sair</span>
            </button>
          </Show>
        </div>
      </header>

      <div class="workspace">
        <Show when={!sidebarCollapsed()}>
        <aside id="workspace-sidebar" class="sidebar" style={{ width: `${sidebarWidth()}px`, flex: `0 0 ${sidebarWidth()}px` }}>
          <div class="sidebar-head">
            <div class="sidebar-heading">
              <span>Espaço de trabalho</span>
              <button class="icon-button" type="button" title="Criar nota na raiz" aria-label="Criar nota na raiz" onClick={() => createNote(null)}>
                <Icon name="plus" size={15} />
              </button>
            </div>
            <nav class="sidebar-nav" aria-label="Navegação do espaço de trabalho">
              <button class={sidebarView() === "notes" ? "sidebar-nav-button active" : "sidebar-nav-button"} type="button" onClick={showNotes}>
                <Icon name="file-text" size={13} /> Notas
              </button>
              <button class={sidebarView() === "trash" ? "sidebar-nav-button active" : "sidebar-nav-button"} type="button" onClick={showTrash}>
                <Icon name="trash" size={13} /> Lixeira <span class="sidebar-nav-count">{trashItems().length}</span>
              </button>
            </nav>
          </div>

          <Show when={sidebarView() !== "trash"} fallback={
            <div class="trash-view">
              <div class="section-caption">Excluídas recentemente</div>
              <Show when={trashItems().length > 0} fallback={<div class="empty-tree">A lixeira está vazia.</div>}>
                <div class="trash-list">
                  <For each={trashItems()}>
                    {(item) => (
                      <div class="trash-entry">
                        <div class="trash-entry-main">
                          <span class="trash-entry-title" title={item.title}>{item.title}</span>
                          <span class="trash-entry-meta">{item.type} · {new Date(item.deletedAt).toLocaleString("pt-BR")}</span>
                        </div>
                        <button class="trash-restore" type="button" onClick={() => restoreFromTrash(item)}>
                          <Icon name="restore" size={13} /> Restaurar
                        </button>
                      </div>
                    )}
                  </For>
                </div>
              </Show>
            </div>
          }>
            <Show when={searchResults() === null} fallback={
              <div class="search-results">
                <div class="section-caption">Resultados ({searchResults()?.length ?? 0})</div>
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
                title="Solte uma nota ou anexo aqui para mover para a raiz"
              >
                Notas
                <span class="tree-root-drop-hint">solte para mover à raiz</span>
              </div>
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
                        canExpand={entry.node.hasChildren || entry.node.hasAttachments || (treeCollections()[entry.node.noteId]?.total ?? 0) > 0}
                        loading={treeCollections()[entry.node.noteId]?.loading ?? false}
                        selectedId={selectedId}
                        titleOverrides={titleOverrides}
                        onExpandedChange={toggleTreeBranch}
                        onSelect={(id) => void openNote(id)}
                        onOpenMenu={setTreeMenu}
                        onMoveBranch={moveBranch}
                        onMoveAttachment={(attachmentId, parentId) => moveAttachmentById(attachmentId, parentId)}
                        onLinkSelected={linkSelectedNote}
                      />
                    ) : entry.kind === "attachment" ? (
                      <li class="tree-item">
                        <div
                          class={`tree-row attachment-row${selectedAttachment()?.id === entry.attachment.id ? " selected" : ""}`}
                          style={{ "--depth": entry.depth }}
                          draggable="true"
                          onDragStart={(event) => {
                            if (!event.dataTransfer) return;
                            event.dataTransfer.setData(ATTACHMENT_DRAG_MIME, entry.attachment.id);
                            event.dataTransfer.effectAllowed = "move";
                          }}
                        >
                          <span class="tree-toggle-spacer" aria-hidden="true" />
                          <button
                            class="tree-label"
                            type="button"
                            title={`${entry.attachment.fileName} — arraste para mover entre notas`}
                            onClick={() => void openAttachment(entry.attachment)}
                          >
                            <span class="tree-icon attachment-icon"><Icon name={attachmentIcon(entry.attachment)} size={14} /></span>
                            <span class="tree-title">{entry.attachment.fileName}</span>
                          </button>
                        </div>
                      </li>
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
        </aside>
        </Show>

        <Show when={!sidebarCollapsed()}>
        <div
          class="sidebar-resizer"
          role="separator"
          aria-orientation="vertical"
          aria-label="Redimensionar barra lateral"
          aria-valuemin={SIDEBAR_MIN_WIDTH}
          aria-valuemax={SIDEBAR_MAX_WIDTH}
          aria-valuenow={sidebarWidth()}
          tabindex="0"
          title="Arraste para redimensionar"
          onPointerDown={startSidebarResize}
          onKeyDown={handleResizerKeyDown}
        />
        </Show>

        <div class="main-area">
          <main class="editor-area">
            <Show when={selectedAttachment()} fallback={
              <Show when={note()} fallback={
                <div class="welcome-state">
                  <div class="welcome-icon"><Icon name="file-text" size={26} /></div>
                  <h1>Seu espaço de conhecimento</h1>
                  <p>Selecione uma nota na árvore ou crie uma nova para começar.</p>
                  <button class="button button-primary" type="button" onClick={() => createNote(null)}>
                    <Icon name="plus" size={14} /> Criar primeira nota
                  </button>
                </div>
              }>
                <div class="editor-toolbar">
                  <div class="breadcrumbs">
                    <span>Notas</span>
                    <span class="crumb-separator">/</span>
                    <span>{note()?.type === "code" ? "código" : "texto"}</span>
                  </div>
                  <div class="toolbar-actions">
                    <span class={`save-indicator save-${saveState()}`} role="status">{saveStatusText()}</span>
                    <Show when={message()}><span class="save-message">{message()}</span></Show>
                    <button
                      class="button button-ghost"
                      type="button"
                      disabled={attachmentBusy()}
                      title="Anexar arquivo (aparece como nota de arquivo)"
                      onClick={() => attachmentInput?.click()}
                    >
                      <Icon name="upload" size={14} /><span>{attachmentBusy() ? "Enviando…" : "Anexar"}</span>
                    </button>
                    <input
                      ref={attachmentInput}
                      class="visually-hidden-input"
                      type="file"
                      tabindex="-1"
                      aria-hidden="true"
                      onChange={(event) => {
                        const input = event.currentTarget;
                        const selected = input.files?.[0];
                        if (selected) void uploadNoteAttachment(selected);
                        input.value = "";
                      }}
                    />
                    <button
                      class={inspectorOpen() ? "button button-ghost active" : "button button-ghost"}
                      type="button"
                      title="Mostrar ou ocultar detalhes da nota"
                      aria-pressed={inspectorOpen() ? "true" : "false"}
                      onClick={() => setInspectorOpen((open) => !open)}
                    >
                      <Icon name="panel-right" size={14} /><span>Detalhes</span>
                    </button>
                    <Show when={saveState() === "conflict"} fallback={
                      <>
                        <button class="button button-ghost danger" type="button" onClick={deleteCurrentNote}>
                          <Icon name="trash" size={14} /><span>Excluir</span>
                        </button>
                        <button class="button button-primary" type="button" disabled={saveState() === "saved" || saveState() === "saving"} onClick={saveNote}>
                          Salvar agora
                        </button>
                      </>
                    }>
                      <button class="button button-ghost" type="button" onClick={useRemoteVersion}>Usar versão remota</button>
                      <button class="button button-primary" type="button" onClick={keepLocalVersion}>Manter minha versão</button>
                    </Show>
                  </div>
                </div>
                <article class={note()?.type === "code" ? "note-editor code-note" : "note-editor"}>
                  <input class="title-input" aria-label="Título da nota" placeholder="Sem título" value={title()} onInput={(event) => { const value = event.currentTarget.value; setTitle(value); const id = selectedId(); if (id) setTitleOverrides((items) => ({ ...items, [id]: value })); markDirty(); }} />
                  <div class="note-meta">{note()?.updatedAt ? `Atualizada em ${new Date(note()!.updatedAt).toLocaleString("pt-BR")}` : ""}</div>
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
                      onError={(error) => setMessage(error)}
                    />
                  </Show>
                  <Show when={note()?.id ? `${note()!.id}:${childOrderRevision()}` : undefined} keyed>{(key) => <ChildNotes id={key.slice(0, key.lastIndexOf(":"))} titleOverrides={titleOverrides} onOpen={(child) => void openNote(child)} />}</Show>
                </article>
              </Show>
            }>
              {(attachment) => (
                <>
                  <div class="editor-toolbar">
                    <div class="breadcrumbs">
                      <span>Arquivo</span>
                      <span class="crumb-separator">/</span>
                      <span>{attachmentKindLabel(attachment())}</span>
                    </div>
                    <div class="toolbar-actions">
                      <Show when={message()}><span class="save-message">{message()}</span></Show>
                      <button class="button button-ghost danger" type="button" onClick={() => void removeNoteAttachment(attachment())}>
                        <Icon name="trash" size={14} /><span>Excluir anexo</span>
                      </button>
                      <a
                        class="button button-ghost"
                        href={isPdfAttachment(attachment()) ? api.attachmentPreviewUrl(attachment().id) : api.attachmentDownloadUrl(attachment().id)}
                        target="_blank"
                        rel="noreferrer"
                      >
                        <Icon name="external" size={14} /><span>Abrir</span>
                      </a>
                      <a class="button button-primary" href={api.attachmentDownloadUrl(attachment().id)} download={attachment().fileName}>
                        <Icon name="download" size={14} /><span>Baixar</span>
                      </a>
                    </div>
                  </div>
                  <article class={isPdfAttachment(attachment()) ? "note-editor file-note pdf-note" : "note-editor file-note"}>
                    <header
                      class={
                        isPdfAttachment(attachment())
                          ? pdfHeaderCollapsed()
                            ? "file-note-header pdf-header collapsed"
                            : "file-note-header pdf-header"
                          : "file-note-header"
                      }
                    >
                      <div class="file-note-header-info">
                        <h1 class="file-note-title">{attachment().fileName}</h1>
                        <p class="note-meta">
                          {attachmentKindLabel(attachment())} · {formatAttachmentSize(attachment().size)} · {new Date(attachment().createdAt).toLocaleString("pt-BR")}
                        </p>
                        <p class="file-note-origin">
                          <Show
                            when={attachment().parentId}
                            fallback={
                              <>
                                Na raiz · origem{" "}
                                <button class="link-button" type="button" onClick={() => void openNote(attachment().noteId)}>
                                  {noteTitleById(attachment().noteId)}
                                </button>
                              </>
                            }
                          >
                            {(parentId) => (
                              <>
                                Anexo da nota{" "}
                                <button class="link-button" type="button" onClick={() => void openNote(parentId())}>
                                  {noteTitleById(parentId())}
                                </button>
                              </>
                            )}
                          </Show>
                        </p>
                      </div>
                      <Show when={isPdfAttachment(attachment())}>
                        <button
                          class="pdf-header-toggle"
                          type="button"
                          title={pdfHeaderCollapsed() ? "Mostrar informações do PDF" : "Recolher informações do PDF"}
                          aria-label={pdfHeaderCollapsed() ? "Mostrar informações do PDF" : "Recolher informações do PDF"}
                          aria-expanded={pdfHeaderCollapsed() ? "false" : "true"}
                          aria-controls="pdf-preview-content"
                          onClick={togglePdfHeader}
                        >
                          <Icon name={pdfHeaderCollapsed() ? "chevron-down" : "chevron-up"} size={14} />
                        </button>
                      </Show>
                    </header>
                    <Show when={attachment().mediaType.startsWith("image/")}>
                      <div class="file-preview">
                        <img src={api.attachmentDownloadUrl(attachment().id)} alt={attachment().fileName} />
                      </div>
                    </Show>
                    <Show when={isPdfAttachment(attachment())}>
                      <div class="pdf-preview" id="pdf-preview-content">
                        <iframe
                          src={api.attachmentPreviewUrl(attachment().id)}
                          title={attachment().fileName}
                        />
                      </div>
                    </Show>
                    <Show when={!attachment().mediaType.startsWith("image/") && !isPdfAttachment(attachment())}>
                      <div class="file-preview file-generic-preview">
                        <div class="file-note-icon"><Icon name={attachmentIcon(attachment())} size={24} /></div>
                        <p>Pré-visualização não disponível para este tipo de arquivo.</p>
                      </div>
                    </Show>
                  </article>
                </>
              )}
            </Show>
          </main>

          <Show when={inspectorOpen() && note()}>
            <aside class="inspector" aria-label="Detalhes da nota">
              <div class="inspector-head">
                <div class="inspector-title">
                  <span class="inspector-eyebrow">Detalhes</span>
                  <h2>{title() || "Sem título"}</h2>
                </div>
                <button class="icon-button" type="button" title="Fechar detalhes" aria-label="Fechar detalhes" onClick={() => setInspectorOpen(false)}>
                  <Icon name="x" size={15} />
                </button>
              </div>
              <div class="inspector-scroll">
                <section class="inspector-section attributes-panel">
                  <div class="attributes-heading">
                    <span>Atributos</span>
                    <span class="attribute-count">{attributes().length}</span>
                  </div>
                  <Show when={attributes().length > 0} fallback={<p class="attributes-empty">Nenhum atributo nesta nota.</p>}>
                    <div class="attribute-list">
                      <For each={attributes()}>
                        {(attribute) => (
                          <div class="attribute-chip">
                            <strong>{attribute.name}</strong>
                            <Show when={attribute.value}><span class="attribute-value">{attribute.value}</span></Show>
                            <Show when={attribute.isInheritable}><span class="attribute-inheritable" title="Herdável">↳</span></Show>
                            <button type="button" class="attribute-remove" title="Remover atributo" aria-label="Remover atributo" onClick={() => removeAttribute(attribute.id)}>
                              <Icon name="x" size={12} />
                            </button>
                          </div>
                        )}
                      </For>
                    </div>
                  </Show>
                  <form class="attribute-form" onSubmit={addAttribute}>
                    <div class="attribute-form-row">
                      <input aria-label="Nome do atributo" placeholder="Nome" value={attributeName()} onInput={(event) => setAttributeName(event.currentTarget.value)} />
                    </div>
                    <div class="attribute-form-row">
                      <input aria-label="Valor do atributo" placeholder="Valor (opcional)" value={attributeValue()} onInput={(event) => setAttributeValue(event.currentTarget.value)} />
                      <button class="button button-ghost" type="submit" disabled={!attributeName().trim()}>Adicionar</button>
                    </div>
                    <label class="attribute-inherit-option">
                      <input type="checkbox" checked={attributeInheritable()} onChange={(event) => setAttributeInheritable(event.currentTarget.checked)} />
                      Herdável para descendentes
                    </label>
                  </form>
                </section>

                <section class="inspector-section">
                  <div class="attributes-heading">
                    <span>Herdados dos ancestrais</span>
                    <span class="attribute-count">{inheritedAttributes().length}</span>
                  </div>
                  <Show when={inheritedAttributeError()}>
                    <p class="attributes-empty">{inheritedAttributeError()}</p>
                  </Show>
                  <Show when={inheritedAttributes().length > 0} fallback={<p class="attributes-empty">Nenhum atributo herdável nos ancestrais.</p>}>
                    <div class="attribute-list">
                      <For each={inheritedAttributes()}>
                        {(attribute) => (
                          <div class="attribute-chip inherited" title={`Herdado de ${attribute.sourceNoteTitle}`}>
                            <strong>{attribute.name}</strong>
                            <Show when={attribute.value}><span class="attribute-value">{attribute.value}</span></Show>
                            <span class="attribute-source">de {attribute.sourceNoteTitle}</span>
                          </div>
                        )}
                      </For>
                    </div>
                  </Show>
                </section>

                <section class="inspector-section backlinks-panel">
                  <div class="attributes-heading">
                    <span>Backlinks</span>
                    <span class="attribute-count">{backlinks().length}</span>
                    <button
                      type="button"
                      class="icon-button small"
                      title="Atualizar backlinks"
                      aria-label="Atualizar backlinks"
                      onClick={() => { const id = selectedId(); if (id) void loadBacklinks(id); }}
                    >
                      <Icon name="restore" size={13} />
                    </button>
                  </div>
                  <Show when={backlinkError()}><p class="attributes-empty">{backlinkError()}</p></Show>
                  <Show when={backlinks().length > 0} fallback={<p class="attributes-empty">Nenhuma nota aponta para esta nota.</p>}>
                    <div class="backlink-list">
                      <For each={backlinks()}>
                        {(item) => (
                          <button type="button" class="backlink-item" onClick={() => void openNote(item.noteId)}>
                            <Icon name={item.type === "code" ? "code" : "file-text"} size={13} />
                            <span>{item.title}</span>
                          </button>
                        )}
                      </For>
                    </div>
                  </Show>
                </section>
              </div>
            </aside>
          </Show>
        </div>
      </div>

      <Show when={treeMenu()}>
        {(menu) => (
          <div class="menu-layer" onPointerDown={() => setTreeMenu(null)}>
            <div
              class="context-menu"
              role="menu"
              aria-label={`Ações de ${menu().node.title}`}
              style={{
                left: `${Math.max(8, Math.min(menu().x - 212, window.innerWidth - 224))}px`,
                top: `${Math.max(8, Math.min(menu().y, window.innerHeight - 252))}px`,
              }}
              onPointerDown={(event) => event.stopPropagation()}
            >
              <div class="context-menu-title">{menu().node.title}</div>
              <button class="context-menu-item" type="button" role="menuitem" onClick={() => void runMenuAction(() => createTreeChild(menu().node.noteId, menu().node.branchId))}>
                <Icon name="plus" size={14} /><span>Nova subnota</span>
              </button>
              <Show when={menu().position > 0}>
                <button class="context-menu-item" type="button" role="menuitem" onClick={() => void runMenuAction(() => moveBranch(menu().node.branchId, menu().parentId, menu().position - 1))}>
                  <Icon name="arrow-up" size={14} /><span>Mover para cima</span>
                </button>
              </Show>
              <Show when={menu().position < menu().siblingCount - 1}>
                <button class="context-menu-item" type="button" role="menuitem" onClick={() => void runMenuAction(() => moveBranch(menu().node.branchId, menu().parentId, menu().position + 1))}>
                  <Icon name="arrow-down" size={14} /><span>Mover para baixo</span>
                </button>
              </Show>
              <Show when={selectedId() && selectedId() !== menu().node.noteId}>
                <div class="context-menu-divider" />
                <button
                  class="context-menu-item"
                  type="button"
                  role="menuitem"
                  title="Cria outra localização para a nota selecionada sem duplicar o conteúdo"
                  onClick={() => void runMenuAction(() => linkSelectedNote(menu().node.noteId, menu().node.title))}
                >
                  <Icon name="link" size={14} /><span>Clonar nota selecionada aqui</span>
                </button>
              </Show>
              <div class="context-menu-divider" />
              <button class="context-menu-item danger" type="button" role="menuitem" onClick={() => void runMenuAction(() => unlinkBranch(menu().node.branchId))}>
                <Icon name="unlink" size={14} /><span>Desvincular desta localização</span>
              </button>
            </div>
          </div>
        )}
      </Show>

      <Show when={message() && !note() && !selectedAttachment()}>
        <div class="toast" role="status">{message()}</div>
      </Show>
    </div>
  );
}
