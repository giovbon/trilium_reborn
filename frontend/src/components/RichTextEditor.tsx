import { createEffect, createSignal, onCleanup, onMount } from "solid-js";
import { Editor } from "@tiptap/core";
import StarterKit from "@tiptap/starter-kit";
import type { ProseMirrorDocument } from "../api";

interface Props {
  noteId: string;
  document?: ProseMirrorDocument | null;
  text: string;
  onChange: (document: ProseMirrorDocument) => void;
}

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

  onMount(() => {
    if (!editorElement) return;
    const instance = new Editor({
      element: editorElement,
      extensions: [
        StarterKit.configure({
          // Keep the editor output inside the backend's v1 document schema.
          link: false,
          underline: false,
        }),
      ],
      content: toDocument(props.document, props.text),
      editorProps: {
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
    onCleanup(() => instance.destroy());
  });

  createEffect(() => {
    const instance = editor();
    const noteId = props.noteId;
    const incoming = toDocument(props.document, props.text);
    if (!instance) return;

    const incomingJSON = JSON.stringify(incoming);
    const currentJSON = JSON.stringify(instance.getJSON());
    if (noteId !== lastNoteId || incomingJSON !== currentJSON) {
      instance.commands.setContent(incoming, { emitUpdate: false });
      lastNoteId = noteId;
    }
  });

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
        <button type="button" class="editor-tool" aria-label="Parágrafo" title="Parágrafo"
          classList={{ active: isActive("paragraph") }} aria-pressed={isActive("paragraph")}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().setParagraph().run())}>¶</button>
        <span class="editor-tool-separator" />
        <button type="button" class="editor-tool" aria-label="Título 1" title="Título 1"
          classList={{ active: isActive("heading", { level: 1 }) }} aria-pressed={isActive("heading", { level: 1 })}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleHeading({ level: 1 }).run())}>H1</button>
        <button type="button" class="editor-tool" aria-label="Título 2" title="Título 2"
          classList={{ active: isActive("heading", { level: 2 }) }} aria-pressed={isActive("heading", { level: 2 })}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleHeading({ level: 2 }).run())}>H2</button>
        <span class="editor-tool-separator" />
        <button type="button" class="editor-tool editor-tool-bold" aria-label="Negrito" title="Negrito (Ctrl+B)"
          classList={{ active: isActive("bold") }} aria-pressed={isActive("bold")}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleBold().run())}>B</button>
        <button type="button" class="editor-tool editor-tool-italic" aria-label="Itálico" title="Itálico (Ctrl+I)"
          classList={{ active: isActive("italic") }} aria-pressed={isActive("italic")}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleItalic().run())}>I</button>
        <button type="button" class="editor-tool editor-tool-strike" aria-label="Tachado" title="Tachado"
          classList={{ active: isActive("strike") }} aria-pressed={isActive("strike")}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleStrike().run())}>S</button>
        <button type="button" class="editor-tool editor-tool-code" aria-label="Código em linha" title="Código em linha"
          classList={{ active: isActive("code") }} aria-pressed={isActive("code")}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleCode().run())}>{'</>'}</button>
        <span class="editor-tool-separator" />
        <button type="button" class="editor-tool" aria-label="Lista com marcadores" title="Lista com marcadores"
          classList={{ active: isActive("bulletList") }} aria-pressed={isActive("bulletList")}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleBulletList().run())}>• ≡</button>
        <button type="button" class="editor-tool" aria-label="Lista numerada" title="Lista numerada"
          classList={{ active: isActive("orderedList") }} aria-pressed={isActive("orderedList")}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleOrderedList().run())}>1. ≡</button>
        <button type="button" class="editor-tool" aria-label="Citação" title="Citação"
          classList={{ active: isActive("blockquote") }} aria-pressed={isActive("blockquote")}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleBlockquote().run())}>❝</button>
        <button type="button" class="editor-tool" aria-label="Bloco de código" title="Bloco de código"
          classList={{ active: isActive("codeBlock") }} aria-pressed={isActive("codeBlock")}
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().toggleCodeBlock().run())}>{'{ }'}</button>
        <button type="button" class="editor-tool" aria-label="Linha horizontal" title="Linha horizontal"
          onMouseDown={keepSelection} onClick={() => run((instance) => instance.chain().focus().setHorizontalRule().run())}>―</button>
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
