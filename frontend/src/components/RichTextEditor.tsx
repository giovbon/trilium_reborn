import { createEffect, createMemo, createSignal, For, onCleanup, onSettled, Show } from "solid-js";
import { Editor, Mark, Node, mergeAttributes } from "@tiptap/core";
import StarterKit from "@tiptap/starter-kit";
import { api, type NoteSuggestion, type ProseMirrorDocument } from "../api";
import { Icon } from "./Icons";

interface Props {
  noteId: string;
  document?: ProseMirrorDocument | null;
  text: string;
  onChange: (document: ProseMirrorDocument) => void;
  onOpenNote: (id: string) => void;
  onError?: (message: string) => void;
}

const InternalLink = Mark.create({
  name: "internalLink",
  inclusive: false,
  addAttributes() {
    return { noteId: { default: null, parseHTML: (element) => element.getAttribute("data-note-id"),
      renderHTML: (attrs) => ({ "data-note-id": attrs.noteId }) } };
  },
  parseHTML() { return [{ tag: "span[data-note-id]" }]; },
  renderHTML({ HTMLAttributes }) {
    return ["span", mergeAttributes(HTMLAttributes, { class: "internal-note-link", title: "Clique para abrir a nota" }), 0];
  },
});


const InlineImage = Node.create({
  name: "image", inline: true, group: "inline", atom: true, draggable: true,
  addAttributes() {
    return {
      attachmentId: { default: null, parseHTML: (element) => element.getAttribute("data-attachment-id") },
      alt: { default: null }, title: { default: null },
    };
  },
  parseHTML() { return [{ tag: "img[data-attachment-id]" }]; },
  renderHTML({ HTMLAttributes }) {
    const attachmentId = String(HTMLAttributes.attachmentId ?? "");
    return ["img", mergeAttributes(HTMLAttributes, {
      src: api.attachmentPreviewUrl(attachmentId), "data-attachment-id": attachmentId,
      class: "note-inline-image", loading: "lazy",
    })];
  },
});

function toDocument(document: ProseMirrorDocument | null | undefined, text: string): ProseMirrorDocument {
  if (document) return document;
  return {
    type: "doc",
    content: [{
      type: "paragraph",
      content: text ? [{ type: "text", text }] : [],
    }],
  };
}

type SuggestMode = "trigger" | "wrap" | "slash";

export default function RichTextEditor(props: Props) {
  let editorElement: HTMLDivElement | undefined;
  let suggestionElement: HTMLDivElement | undefined;
  let imageInput: HTMLInputElement | undefined;
  let lastNoteId: string | undefined;
  const [editor, setEditor] = createSignal<Editor | null>(null);
  const [selectionVersion, setSelectionVersion] = createSignal(0);
  const [editorFocused, setEditorFocused] = createSignal(false);
  const [imageUploading, setImageUploading] = createSignal(false);
  const [viewportTick, setViewportTick] = createSignal(0);

  const [suggestOpen, setSuggestOpen] = createSignal(false);
  const [suggestMode, setSuggestMode] = createSignal<SuggestMode>("trigger");
  const [suggestQuery, setSuggestQuery] = createSignal("");
  const [suggestStart, setSuggestStart] = createSignal(0);
  const [suggestItems, setSuggestItems] = createSignal<NoteSuggestion[]>([]);
  const [suggestIndex, setSuggestIndex] = createSignal(0);
  const [suggestPosition, setSuggestPosition] = createSignal({ top: 0, left: 0 });
  const [suggestLoading, setSuggestLoading] = createSignal(false);
  let wrapRange: { from: number; to: number } | null = null;
  let suggestTimer: number | undefined;
  let suggestRequest = 0;
  let lastAnchorPos = 0;

  function closeSuggestions() {
    window.clearTimeout(suggestTimer);
    setSuggestOpen(false);
    setSuggestLoading(false);
    wrapRange = null;
    suggestRequest += 1;
  }

  function loadSuggestions(query: string) {
    window.clearTimeout(suggestTimer);
    const request = ++suggestRequest;
    suggestTimer = window.setTimeout(async () => {
      if (!suggestOpen()) return;
      setSuggestLoading(true);
      try {
        const items = (await api.suggestNotes(query)).filter((item) => item.noteId !== props.noteId);
        if (request !== suggestRequest || !suggestOpen()) return;
        setSuggestItems(items);
        setSuggestIndex(0);
      } catch {
        if (request === suggestRequest && suggestOpen()) {
          setSuggestItems([]);
          setSuggestIndex(0);
        }
      } finally {
        if (request === suggestRequest) setSuggestLoading(false);
      }
    }, query ? 90 : 0);
  }

  function positionSuggestion(instance: Editor, pos: number) {
    lastAnchorPos = pos;
    try {
      const coords = instance.view.coordsAtPos(pos);
      const width = suggestionElement?.offsetWidth || 330;
      const height = suggestionElement?.offsetHeight || 190;
      const gap = 8;
      const left = Math.max(10, Math.min(coords.left, window.innerWidth - width - 10));
      let top = coords.bottom + gap;
      if (top + height > window.innerHeight - 10) {
        top = Math.max(10, coords.top - height - gap);
      }
      setSuggestPosition((previous) => previous.top === top && previous.left === left ? previous : { top, left });
    } catch {
      // The position may be unavailable while the editor is being torn down.
    }
  }

  function syncTriggerSuggestion(instance: Editor) {
    if (suggestOpen() && suggestMode() === "wrap") return;
    const { state } = instance;
    const { $from, empty } = state.selection;
    if (!empty || !$from.parent.isTextblock || $from.parent.type.name === "codeBlock") {
      if (suggestOpen()) closeSuggestions();
      return;
    }
    const before = $from.parent.textBetween(0, $from.parentOffset, undefined, "\ufffc");
    const linkMatch = before.match(/\[\[([^\[\]\n]*)$/);
    const slashMatch = before.match(/(?:^|\s)\/([a-z]*)$/i);
    if (!linkMatch && !slashMatch) {
      if (suggestOpen()) closeSuggestions();
      return;
    }
    const mode: SuggestMode = linkMatch ? "trigger" : "slash";
    const match = linkMatch ?? slashMatch!;
    const start = state.selection.from - match[0].length + (mode === "slash" ? match[0].lastIndexOf("/") : 0);
    const query = linkMatch ? linkMatch[1] : slashMatch![1];
    const changed = !suggestOpen() || suggestMode() !== mode || suggestQuery() !== query || suggestStart() !== start;
    setSuggestMode(mode);
    setSuggestOpen(true);
    setSuggestStart(start);
    if (changed) {
      setSuggestQuery(query);
      setSuggestIndex(0);
      if (mode === "trigger") loadSuggestions(query);
      else {
        window.clearTimeout(suggestTimer);
        setSuggestItems([]);
        setSuggestLoading(false);
      }
    }
    positionSuggestion(instance, start);
  }

  function slashImageAvailable() {
    return suggestQuery().length === 0 || "image".startsWith(suggestQuery().toLowerCase());
  }

  function chooseSlashCommand() {
    const instance = editor();
    if (!instance || !slashImageAvailable()) return;
    const from = suggestStart();
    const to = instance.state.selection.from;
    closeSuggestions();
    instance.view.dispatch(instance.state.tr.delete(from, to));
    instance.commands.focus();
    chooseInlineImage();
  }

  function chooseCurrentSuggestion() {
    if (suggestMode() === "slash") chooseSlashCommand();
    else {
      const item = suggestItems()[suggestIndex()];
      if (item) chooseSuggestion(item);
      else closeSuggestions();
    }
  }

  function chooseSuggestion(item: NoteSuggestion) {
    const instance = editor();
    if (!instance) return;
    const markType = instance.state.schema.marks.internalLink;
    if (suggestMode() === "wrap" && wrapRange) {
      const docSize = instance.state.doc.content.size;
      const from = Math.max(0, Math.min(wrapRange.from, docSize));
      const to = Math.max(from, Math.min(wrapRange.to, docSize));
      if (markType && to > from) {
        instance.view.dispatch(instance.state.tr.addMark(from, to, markType.create({ noteId: item.noteId })));
      }
      closeSuggestions();
      instance.commands.focus();
      return;
    }
    const from = suggestStart();
    const to = instance.state.selection.from;
    closeSuggestions();
    if (to < from) return;
    const title = item.title || "Sem título";
    const tr = instance.state.tr.insertText(title, from, to);
    if (markType) tr.addMark(from, from + title.length, markType.create({ noteId: item.noteId }));
    instance.view.dispatch(tr);
    instance.commands.focus();
  }

  function insertInternalLink() {
    const instance = editor();
    if (!instance) return;
    const { from, to } = instance.state.selection;
    if (from !== to) {
      closeSuggestions();
      setSuggestMode("wrap");
      wrapRange = { from, to };
      setSuggestStart(from);
      setSuggestQuery("");
      setSuggestOpen(true);
      setSuggestItems([]);
      setSuggestIndex(0);
      loadSuggestions("");
      positionSuggestion(instance, from);
      return;
    }
    closeSuggestions();
    setSuggestMode("trigger");
    instance.chain().focus().insertContent("[[").run();
    syncTriggerSuggestion(instance);
  }


  async function uploadAndInsertImage(file: File) {
    if (!file.type.startsWith("image/")) { props.onError?.("Selecione um arquivo de imagem."); return; }
    const targetEditor = editor();
    const targetNoteId = props.noteId;
    if (!targetEditor) return;
    setImageUploading(true);
    try {
      const uploaded = await api.uploadInlineImage(targetNoteId, file);
      if (props.noteId !== targetNoteId || editor() !== targetEditor) return;
      targetEditor.chain().focus().insertContent({ type: "image", attrs: { attachmentId: uploaded.id, alt: file.name } }).run();
    } catch (error) {
      props.onError?.(error instanceof Error ? error.message : "Não foi possível inserir a imagem.");
    } finally { setImageUploading(false); }
  }
  function chooseInlineImage() { imageInput?.click(); }

  onSettled(() => {
    if (!editorElement) return;
    const instance = new Editor({
      element: editorElement,
      extensions: [
        InternalLink,
        InlineImage,
        StarterKit.configure({
          // Keep the editor output inside the backend's v1 document schema.
          link: false,
          underline: false,
        }),
      ],
      content: toDocument(props.document, props.text),
      editorProps: {
        // Clipboard HTML is not imported into the document. Paste plain text
        // as paragraphs, retaining line breaks without importing markup.
        handlePaste: (view, event) => {
          const imageFile = Array.from(event.clipboardData?.files ?? []).find((file) => file.type.startsWith("image/"));
          if (imageFile) { event.preventDefault(); void uploadAndInsertImage(imageFile); return true; }
          event.preventDefault();
          const text = event.clipboardData?.getData("text/plain");
          if (!text) return true;
          const lines = text.replace(/\r\n?/g, "\n").split("\n");
          const paragraphs = lines.map((line) => ({
            type: "paragraph",
            ...(line ? { content: [{ type: "text", text: line }] } : {}),
          }));
          view.dispatch(view.state.tr.replaceSelection(
            view.state.schema.nodeFromJSON({ type: "doc", content: paragraphs }).slice(0)
          ).scrollIntoView());
          return true;
        },
        // Do not import external HTML or files by dropping them into the editor.
        handleDrop: (_view, event) => {
          event.preventDefault();
          const imageFile = Array.from(event.dataTransfer?.files ?? []).find((file) => file.type.startsWith("image/"));
          if (imageFile) void uploadAndInsertImage(imageFile);
          return true;
        },
        handleKeyDown: (_view, event) => {
          if (!suggestOpen()) return false;
          const itemCount = suggestMode() === "slash" ? (slashImageAvailable() ? 1 : 0) : suggestItems().length;
          if (event.key === "ArrowDown") {
            event.preventDefault();
            if (itemCount > 0) setSuggestIndex((index) => (index + 1) % itemCount);
            return true;
          }
          if (event.key === "ArrowUp") {
            event.preventDefault();
            if (itemCount > 0) setSuggestIndex((index) => (index - 1 + itemCount) % itemCount);
            return true;
          }
          if (event.key === "Escape") {
            event.preventDefault();
            closeSuggestions();
            return true;
          }
          if (event.key === "Enter" || event.key === "Tab") {
            event.preventDefault();
            chooseCurrentSuggestion();
            return true;
          }
          if (suggestMode() === "wrap" && !["Shift", "Control", "Alt", "Meta"].includes(event.key)) {
            closeSuggestions();
          }
          return false;
        },
        handleDOMEvents: {
          focus: () => {
            setEditorFocused(true);
            return false;
          },
          blur: () => {
            setEditorFocused(false);
            closeSuggestions();
            return false;
          },
          scroll: () => {
            const instance = editor();
            if (instance && suggestOpen()) positionSuggestion(instance, suggestMode() === "wrap" ? suggestStart() : instance.state.selection.from);
            return false;
          },
        },
        handleClick: (_view, _pos, event) => {
          if (!(event.target instanceof Element)) return false;
          const id = event.target.closest("[data-note-id]")?.getAttribute("data-note-id");
          if (!id) return false;
          event.preventDefault();
          props.onOpenNote(id);
          return true;
        },
        attributes: {
          class: "tiptap-content",
          role: "textbox",
          "aria-label": "Conteúdo da nota",
          "aria-multiline": "true",
          spellcheck: "true",
        },
      },
      onUpdate: ({ editor: current }) => {
        props.onChange(current.getJSON() as ProseMirrorDocument);
        syncTriggerSuggestion(current);
      },
      onSelectionUpdate: ({ editor: current }) => {
        setSelectionVersion((value) => value + 1);
        syncTriggerSuggestion(current);
      },
      onTransaction: () => setSelectionVersion((value) => value + 1),
    });
    setEditor(instance);
    return () => {
      closeSuggestions();
      instance.destroy();
    };
  });

  onCleanup(() => {
    window.clearTimeout(suggestTimer);
  });

  // Re-measure floating overlays when the page scrolls or the window resizes.
  const refreshOverlayPosition = (event?: Event) => {
    if (event?.target instanceof Element && event.target.closest(".suggestion-popup")) return;
    setViewportTick((value) => value + 1);
    const instance = editor();
    if (instance && suggestOpen()) {
      positionSuggestion(instance, suggestMode() === "wrap" ? suggestStart() : lastAnchorPos || instance.state.selection.from);
    }
  };
  window.addEventListener("scroll", refreshOverlayPosition, true);
  window.addEventListener("resize", refreshOverlayPosition);
  onCleanup(() => {
    window.removeEventListener("scroll", refreshOverlayPosition, true);
    window.removeEventListener("resize", refreshOverlayPosition);
  });

  // The popup height changes with the number of suggestions. Reposition after
  // render using the real box size so it never flies above the caret.
  createEffect(
    () => ({
      open: suggestOpen(),
      query: suggestQuery(),
      items: suggestItems(),
      loading: suggestLoading(),
      mode: suggestMode(),
      start: suggestStart(),
    }),
    (state) => {
      if (!state.open) return;
      window.requestAnimationFrame(() => {
        const instance = editor();
        if (!instance || !suggestOpen()) return;
        const anchor = state.mode === "wrap" ? state.start : lastAnchorPos || instance.state.selection.from;
        positionSuggestion(instance, anchor);
      });
    },
  );

  createEffect(
    () => {
      const instance = editor();
      const noteId = props.noteId;
      const incoming = toDocument(props.document, props.text);
      return {
        instance,
        noteId,
        incoming,
        incomingJSON: JSON.stringify(incoming),
        currentJSON: instance ? JSON.stringify(instance.getJSON()) : "",
      };
    },
    (state) => {
      if (!state.instance) return;
      if (state.noteId !== lastNoteId || state.incomingJSON !== state.currentJSON) {
        state.instance.commands.setContent(state.incoming, { emitUpdate: false });
        lastNoteId = state.noteId;
      }
    },
  );

  const isActive = (name: string, attributes?: Record<string, unknown>) => {
    selectionVersion();
    return editor()?.isActive(name, attributes) ?? false;
  };
  const run = (command: (instance: Editor) => void) => {
    const instance = editor();
    if (instance) command(instance);
  };
  const keepSelection = (event: MouseEvent) => event.preventDefault();

  const inlineToolbarVisible = createMemo(() => {
    selectionVersion();
    const instance = editor();
    return editorFocused() && !!instance && !instance.state.selection.empty && !suggestOpen();
  });

  const inlineToolbarPosition = createMemo(() => {
    selectionVersion();
    viewportTick();
    const instance = editor();
    if (!instance) return { top: 0, left: 0 };
    const { from, to } = instance.state.selection;
    if (from === to) return { top: 0, left: 0 };
    try {
      const start = instance.view.coordsAtPos(from);
      const end = instance.view.coordsAtPos(Math.max(from, to - 1));
      const width = 448;
      const height = 42;
      const gap = 10;
      const left = Math.max(10, Math.min((start.left + end.right) / 2 - width / 2, window.innerWidth - width - 10));
      let top = Math.min(start.top, end.top) - height - gap;
      if (top < 10) top = Math.max(start.bottom, end.bottom) + gap;
      return { top, left };
    } catch {
      return { top: 0, left: 0 };
    }
  });

  return (
    <section class="rich-editor" aria-label="Editor de texto rico">
      <input ref={imageInput} class="visually-hidden-input" type="file" accept="image/png,image/jpeg,image/gif,image/webp" tabindex="-1" aria-hidden="true" onChange={(event) => {
        const input = event.currentTarget; const file = input.files?.[0];
        if (file) void uploadAndInsertImage(file);
        input.value = "";
      }} />
      <Show when={inlineToolbarVisible()}>
        <div
          class="inline-toolbar"
          role="toolbar"
          aria-label="Formatação do texto selecionado"
          style={{ top: `${inlineToolbarPosition().top}px`, left: `${inlineToolbarPosition().left}px` }}
        >
          <button type="button" class={isActive("paragraph") ? "editor-tool active" : "editor-tool"} aria-label="Parágrafo" title="Parágrafo" aria-pressed={isActive("paragraph") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().setParagraph().run())}><Icon name="pilcrow" size={15} /></button>
          <span class="editor-tool-separator" />
          <button type="button" class={isActive("heading", { level: 1 }) ? "editor-tool active" : "editor-tool"} aria-label="Título 1" title="Título 1" aria-pressed={isActive("heading", { level: 1 }) ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleHeading({ level: 1 }).run())}>H1</button>
          <button type="button" class={isActive("heading", { level: 2 }) ? "editor-tool active" : "editor-tool"} aria-label="Título 2" title="Título 2" aria-pressed={isActive("heading", { level: 2 }) ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleHeading({ level: 2 }).run())}>H2</button>
          <span class="editor-tool-separator" />
          <button type="button" class={isActive("bold") ? "editor-tool editor-tool-bold active" : "editor-tool editor-tool-bold"} aria-label="Negrito" title="Negrito (Ctrl+B)" aria-pressed={isActive("bold") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleBold().run())}>B</button>
          <button type="button" class={isActive("italic") ? "editor-tool editor-tool-italic active" : "editor-tool editor-tool-italic"} aria-label="Itálico" title="Itálico (Ctrl+I)" aria-pressed={isActive("italic") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleItalic().run())}>I</button>
          <button type="button" class={isActive("strike") ? "editor-tool editor-tool-strike active" : "editor-tool editor-tool-strike"} aria-label="Tachado" title="Tachado" aria-pressed={isActive("strike") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleStrike().run())}>S</button>
          <button type="button" class={isActive("code") ? "editor-tool active" : "editor-tool"} aria-label="Código em linha" title="Código em linha" aria-pressed={isActive("code") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleCode().run())}><Icon name="code" size={15} /></button>
          <span class="editor-tool-separator" />
          <button type="button" class={isActive("bulletList") ? "editor-tool active" : "editor-tool"} aria-label="Lista com marcadores" title="Lista com marcadores" aria-pressed={isActive("bulletList") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleBulletList().run())}><Icon name="list" size={15} /></button>
          <button type="button" class={isActive("orderedList") ? "editor-tool active" : "editor-tool"} aria-label="Lista numerada" title="Lista numerada" aria-pressed={isActive("orderedList") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleOrderedList().run())}><Icon name="list-ordered" size={15} /></button>
          <button type="button" class={isActive("blockquote") ? "editor-tool active" : "editor-tool"} aria-label="Citação" title="Citação" aria-pressed={isActive("blockquote") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleBlockquote().run())}><Icon name="quote" size={15} /></button>
          <button type="button" class={isActive("codeBlock") ? "editor-tool active" : "editor-tool"} aria-label="Bloco de código" title="Bloco de código" aria-pressed={isActive("codeBlock") ? "true" : "false"}
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleCodeBlock().run())}><Icon name="braces" size={15} /></button>
          <span class="editor-tool-separator" />
          <button type="button" class="editor-tool" title="Inserir link interno no texto selecionado" aria-label="Inserir link interno"
            onMouseDown={keepSelection} onClick={insertInternalLink}><Icon name="link" size={15} /></button>
          <button type="button" class="editor-tool" title="Remover link interno" aria-label="Remover link interno"
            onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().unsetMark("internalLink").run())}><Icon name="unlink" size={15} /></button>
        </div>
      </Show>
      <div class="rich-editor-surface" ref={editorElement} />
      <Show when={suggestOpen()}>
        <div
          ref={suggestionElement}
          class="suggestion-popup"
          role="listbox"
          aria-label="Sugestões de notas para link"
          style={{ top: `${suggestPosition().top}px`, left: `${suggestPosition().left}px` }}
        >
          <div class="suggestion-header">
            <span>{suggestMode() === "slash" ? "Comandos" : "Link para nota"}</span>
            <span class="suggestion-query">{suggestMode() === "slash" ? "/" + suggestQuery() : "[[" + suggestQuery()}</span>
          </div>
          <Show when={suggestMode() === "slash"} fallback={
            <Show when={suggestItems().length > 0} fallback={
              <div class="suggestion-empty">{suggestLoading() ? "Buscando notas…" : "Nenhuma nota encontrada"}</div>
            }>
              <ul class="suggestion-list">
                <For each={suggestItems()}>
                  {(item, index) => (
                    <li role="option" aria-selected={suggestIndex() === index() ? "true" : "false"}>
                      <button type="button" class={suggestIndex() === index() ? "suggestion-item active" : "suggestion-item"}
                        onMouseDown={keepSelection} onMouseEnter={() => setSuggestIndex(index())} onClick={() => chooseSuggestion(item)}>
                        <Icon name={item.type === "code" ? "code" : "file-text"} size={14} />
                        <span class="suggestion-title">{item.title}</span>
                        <Show when={item.type === "code"}><span class="suggestion-kind">código</span></Show>
                      </button>
                    </li>
                  )}
                </For>
              </ul>
            </Show>
          }>
            <Show when={slashImageAvailable()} fallback={<div class="suggestion-empty">Nenhum comando encontrado</div>}>
              <ul class="suggestion-list">
                <li role="option" aria-selected={suggestIndex() === 0 ? "true" : "false"}>
                  <button type="button" class={suggestIndex() === 0 ? "suggestion-item active" : "suggestion-item"}
                    onMouseDown={keepSelection} onMouseEnter={() => setSuggestIndex(0)} onClick={chooseSlashCommand}>
                    <Icon name="image" size={14} />
                    <span class="suggestion-title">Inserir imagem</span>
                    <span class="suggestion-kind">arquivo</span>
                  </button>
                </li>
              </ul>
            </Show>
          </Show>
          <div class="suggestion-footer">↑↓ navegar · Enter inserir · Esc fechar</div>
        </div>
      </Show>
    </section>
  );
}
