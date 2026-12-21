import { createEffect, createSignal, onSettled, For } from "solid-js";
import { basicSetup } from "codemirror";
import { css } from "@codemirror/lang-css";
import { go } from "@codemirror/lang-go";
import { html } from "@codemirror/lang-html";
import { javascript } from "@codemirror/lang-javascript";
import { json } from "@codemirror/lang-json";
import { python } from "@codemirror/lang-python";
import { sql } from "@codemirror/lang-sql";
import { yaml } from "@codemirror/lang-yaml";
import { Annotation, Compartment, type Extension } from "@codemirror/state";

const externalValueChange = Annotation.define<boolean>();
import { EditorView } from "@codemirror/view";

type CodeLanguage =
  | "plain"
  | "javascript"
  | "typescript"
  | "python"
  | "go"
  | "json"
  | "html"
  | "css"
  | "sql"
  | "yaml";

interface Props {
  noteId: string;
  title: string;
  value: string;
  onChange: (value: string) => void;
}

const languageOptions: Array<{ value: CodeLanguage; label: string }> = [
  { value: "plain", label: "Texto simples" },
  { value: "javascript", label: "JavaScript" },
  { value: "typescript", label: "TypeScript" },
  { value: "python", label: "Python" },
  { value: "go", label: "Go" },
  { value: "json", label: "JSON" },
  { value: "html", label: "HTML" },
  { value: "css", label: "CSS" },
  { value: "sql", label: "SQL" },
  { value: "yaml", label: "YAML" },
];

function detectLanguage(title: string): CodeLanguage {
  const extension = title.trim().toLowerCase().split(".").pop() ?? "";
  switch (extension) {
    case "js":
    case "jsx":
    case "mjs":
    case "cjs":
      return "javascript";
    case "ts":
    case "tsx":
      return "typescript";
    case "py":
    case "pyw":
      return "python";
    case "go":
      return "go";
    case "json":
    case "jsonc":
      return "json";
    case "html":
    case "htm":
    case "xml":
      return "html";
    case "css":
      return "css";
    case "sql":
      return "sql";
    case "yaml":
    case "yml":
      return "yaml";
    default:
      return "plain";
  }
}

function languageExtension(language: CodeLanguage): Extension {
  switch (language) {
    case "javascript":
      return javascript({ jsx: true });
    case "typescript":
      return javascript({ jsx: true, typescript: true });
    case "python":
      return python();
    case "go":
      return go();
    case "json":
      return json();
    case "html":
      return html();
    case "css":
      return css();
    case "sql":
      return sql();
    case "yaml":
      return yaml();
    case "plain":
      return [];
  }
}

const editorTheme = EditorView.theme({
  "&": {
    height: "min(68vh, 900px)",
    backgroundColor: "#11161d",
    color: "#cbd5df",
    fontSize: "13px",
  },
  ".cm-scroller": {
    overflow: "auto",
    fontFamily: "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace",
    lineHeight: "1.7",
  },
  ".cm-content": {
    padding: "16px 0",
    caretColor: "#a7d3bf",
  },
  ".cm-line": {
    padding: "0 16px",
  },
  ".cm-gutters": {
    backgroundColor: "#151b23",
    color: "#687586",
    border: "none",
    borderRight: "1px solid #29313c",
  },
  ".cm-activeLine": {
    backgroundColor: "#1b242e",
  },
  ".cm-activeLineGutter": {
    backgroundColor: "#202a35",
    color: "#c0cbd7",
  },
  "&.cm-focused .cm-cursor": {
    borderLeftColor: "#a7d3bf",
  },
  "&.cm-focused .cm-selectionBackground, .cm-selectionBackground": {
    backgroundColor: "#344c5d",
  },
  ".cm-tooltip": {
    backgroundColor: "#202832",
    border: "1px solid #3a4654",
    color: "#dbe3eb",
  },
  ".cm-tooltip-autocomplete ul li[aria-selected]": {
    backgroundColor: "#35443f",
  },
}, { dark: true });

export default function CodeMirrorEditor(props: Props) {
  let hostElement: HTMLDivElement | undefined;
  let lastNoteId: string | undefined;
  const languageSlot = new Compartment();
  const [view, setView] = createSignal<EditorView | null>(null);
  const [language, setLanguage] = createSignal<CodeLanguage>(detectLanguage(props.title));

  onSettled(() => {
    if (!hostElement) return;

    const initialLanguage = detectLanguage(props.title);
    setLanguage(initialLanguage);
    const instance = new EditorView({
      parent: hostElement,
      doc: props.value,
      extensions: [
        basicSetup,
        editorTheme,
        languageSlot.of(languageExtension(initialLanguage)),
        EditorView.updateListener.of((update) => {
          if (update.docChanged && !update.transactions.some((transaction) => transaction.annotation(externalValueChange))) {
            props.onChange(update.state.doc.toString());
          }
        }),
        EditorView.contentAttributes.of({
          "aria-label": "Código da nota",
          spellcheck: "false",
        }),
      ],
    });

    setView(instance);
    return () => {
      instance.destroy();
      setView(null);
    };
  });

  createEffect(
    () => {
      const currentView = view();
      const noteId = props.noteId;
      const title = props.title;
      const value = props.value;
      return { currentView, noteId, title, value };
    },
    (state) => {
      if (!state.currentView) return;

      if (state.noteId !== lastNoteId) {
        lastNoteId = state.noteId;
        const detected = detectLanguage(state.title);
        setLanguage(detected);
        state.currentView.dispatch({
          effects: languageSlot.reconfigure(languageExtension(detected)),
        });
      }

      const currentValue = state.currentView.state.doc.toString();
      if (currentValue !== state.value) {
        state.currentView.dispatch({
          changes: {
            from: 0,
            to: state.currentView.state.doc.length,
            insert: state.value,
          },
          annotations: externalValueChange.of(true),
        });
      }
    },
  );

  function changeLanguage(nextLanguage: CodeLanguage) {
    setLanguage(nextLanguage);
    view()?.dispatch({
      effects: languageSlot.reconfigure(languageExtension(nextLanguage)),
    });
  }

  return (
    <section class="code-editor" aria-label="Editor de código">
      <div class="code-editor-toolbar">
        <label class="code-language-control">
          <span>Linguagem</span>
          <select
            aria-label="Linguagem do código"
            value={language()}
            onChange={(event) => changeLanguage(event.currentTarget.value as CodeLanguage)}
          >
            <For each={languageOptions}>
              {(option) => <option value={option.value}>{option.label}</option>}
            </For>
          </select>
        </label>
        <span class="code-editor-note">CodeMirror 6 · conteúdo salvo como texto simples</span>
      </div>
      <div class="code-editor-surface" ref={hostElement} />
    </section>
  );
}
