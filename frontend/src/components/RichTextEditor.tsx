import { createEffect, createSignal, onSettled } from "solid-js";
import { Editor, Mark, mergeAttributes } from "@tiptap/core";
import StarterKit from "@tiptap/starter-kit";
import { api, type ProseMirrorDocument } from "../api";

interface Props {
  noteId: string;
  document?: ProseMirrorDocument | null;
  text: string;
  onChange: (document: ProseMirrorDocument) => void;
  onOpenNote: (id: string) => void;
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
    return ["span", mergeAttributes(HTMLAttributes, { class: "internal-note-link", title: "Ctrl/Cmd + clique para abrir" }), 0];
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

export default function RichTextEditor(props: Props) {
  let editorElement: HTMLDivElement | undefined;
  let lastNoteId: string | undefined;
  const [editor, setEditor] = createSignal<Editor | null>(null);
  const [selectionVersion, setSelectionVersion] = createSignal(0);

  async function insertInternalLink() {
    const instance = editor();
    if (!instance) return;
    const query = window.prompt("Buscar nota de destino:");
    if (!query?.trim()) return;
    try {
      const results = (await api.search(query)).filter((item) => item.noteId !== props.noteId);
      if (!results.length) { window.alert("Nenhuma nota encontrada."); return; }
      const choices = results.map((item, i) => `${i + 1}. ${item.title}`).join("\n");
      const choice = window.prompt("Escolha o número da nota:\n" + choices);
      if (!choice) return;
      const index = Number(choice) - 1;
      if (!Number.isInteger(index) || !results[index]) { window.alert("Opção inválida."); return; }
      const target = results[index];
      const { from, to } = instance.state.selection;
      if (from === to) {
        instance.chain().focus().insertContent({ type: "text", text: target.title, marks: [{ type: "internalLink", attrs: { noteId: target.noteId } }] }).run();
      } else {
        instance.chain().focus().setMark("internalLink", { noteId: target.noteId }).run();
      }
    } catch (error) { window.alert(error instanceof Error ? error.message : "Falha ao buscar nota."); }
  }

  onSettled(() => {
    if (!editorElement) return;
    const instance = new Editor({
      element: editorElement,
      extensions: [
        InternalLink,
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
          return true;
        },
        handleClick: (_view, _pos, event) => {
          if (!(event.ctrlKey || event.metaKey) || !(event.target instanceof Element)) return false;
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
      },
      onSelectionUpdate: () => setSelectionVersion((value) => value + 1),
      onTransaction: () => setSelectionVersion((value) => value + 1),
    });
    setEditor(instance);
    return () => instance.destroy();
  });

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

  return (
    <section class="rich-editor" aria-label="Editor de texto rico">
      <div class="rich-editor-toolbar" role="toolbar" aria-label="Formatação do texto">
        <button type="button" class={isActive("paragraph") ? "editor-tool active" : "editor-tool"} aria-label="Parágrafo" title="Parágrafo" aria-pressed={isActive("paragraph") ? "true" : "false"}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().setParagraph().run())}>¶</button>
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
        <button type="button" class={isActive("code") ? "editor-tool editor-tool-code active" : "editor-tool editor-tool-code"} aria-label="Código em linha" title="Código em linha" aria-pressed={isActive("code") ? "true" : "false"}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleCode().run())}>{'</>'}</button>
        <span class="editor-tool-separator" />
        <button type="button" class={isActive("bulletList") ? "editor-tool active" : "editor-tool"} aria-label="Lista com marcadores" title="Lista com marcadores" aria-pressed={isActive("bulletList") ? "true" : "false"}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleBulletList().run())}>• ≡</button>
        <button type="button" class={isActive("orderedList") ? "editor-tool active" : "editor-tool"} aria-label="Lista numerada" title="Lista numerada" aria-pressed={isActive("orderedList") ? "true" : "false"}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleOrderedList().run())}>1. ≡</button>
        <button type="button" class={isActive("blockquote") ? "editor-tool active" : "editor-tool"} aria-label="Citação" title="Citação" aria-pressed={isActive("blockquote") ? "true" : "false"}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleBlockquote().run())}>❝</button>
        <button type="button" class={isActive("codeBlock") ? "editor-tool active" : "editor-tool"} aria-label="Bloco de código" title="Bloco de código" aria-pressed={isActive("codeBlock") ? "true" : "false"}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleCodeBlock().run())}>{'{ }'}</button>
        <button type="button" class="editor-tool" aria-label="Linha horizontal" title="Linha horizontal"
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().setHorizontalRule().run())}>―</button>
        <button type="button" class="editor-tool" title="Inserir link interno" aria-label="Inserir link interno"
          onMouseDown={keepSelection} onClick={() => void insertInternalLink()}>🔗</button>
        <button type="button" class="editor-tool" title="Remover link interno" aria-label="Remover link interno"
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().unsetMark("internalLink").run())}>×🔗</button>
        <span class="editor-tool-spacer" />
        <button type="button" class="editor-tool" aria-label="Desfazer" title="Desfazer"
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().undo().run())}>↶</button>
        <button type="button" class="editor-tool" aria-label="Refazer" title="Refazer"
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().redo().run())}>↷</button>
      </div>
      <div class="rich-editor-surface" ref={editorElement} />
    </section>
  );
}
