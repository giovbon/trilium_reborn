export interface TreeItem {
  branchId: string;
  noteId: string;
  title: string;
  type: string;
  updatedAt: string;
  hasChildren: boolean;
  hasAttachments: boolean;
  preview?: string;
}

export interface NoteSuggestion {
  noteId: string;
  title: string;
  type: string;
}

export type NoteView = "list" | "grid";

export interface TreePage {
  items: TreeItem[];
  total: number;
  hasMore: boolean;
}

export type ProseMirrorMark =
  | { type: "bold" | "italic" | "strike" | "code" }
  | { type: "internalLink"; attrs: { noteId: string } };

export interface ProseMirrorNode {
  type:
    | "doc"
    | "paragraph"
    | "heading"
    | "bulletList"
    | "orderedList"
    | "listItem"
    | "blockquote"
    | "codeBlock"
    | "horizontalRule"
    | "text"
    | "hardBreak"
    | "image";
  attrs?: { level?: number; start?: number; language?: string | null; attachmentId?: string; alt?: string | null; title?: string | null };
  content?: ProseMirrorNode[];
  text?: string;
  marks?: ProseMirrorMark[];
}

export interface ProseMirrorDocument extends ProseMirrorNode {
  type: "doc";
  content: ProseMirrorNode[];
}

type NoteContentPayload =
  | { content: string; document?: never }
  | { document: ProseMirrorDocument; content?: never };

type NoteUpdateContentPayload =
  | NoteContentPayload
  | { content?: never; document?: never };

export interface Note {
  id: string;
  title: string;
  type: string;
  mime: string;
  content: string;
  document?: ProseMirrorDocument | null;
  documentVersion: number;
  createdAt: string;
  updatedAt: string;
}

export interface InheritedAttribute extends Attribute {
  sourceNoteTitle: string;
}

export interface Attachment {
  id: string;
  noteId: string;
  parentId: string | null;
  sha256: string;
  fileName: string;
  mediaType: string;
  size: number;
  createdAt: string;
}

export interface TrashItem {
  id: string;
  title: string;
  type: string;
  deletedAt: string;
}

export interface SearchResult {
  noteId: string;
  title: string;
  type: string;
  updatedAt: string;
  snippet: string;
}

export interface Attribute {
  id: string;
  noteId: string;
  kind: "label";
  name: string;
  value: string;
  isInheritable: boolean;
  position: number;
  createdAt: string;
  updatedAt: string;
}

export interface AuthStatus {
  enabled: boolean;
  authenticated: boolean;
}

interface APIErrorPayload {
  error?: { code?: string; message?: string; requestId?: string };
}

export class APIError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code?: string,
    readonly requestId?: string,
  ) {
    super(message);
    this.name = "APIError";
  }
}

function notifyUnauthorized(response: Response, path: string) {
  if (response.status === 401 && path !== "/api/auth/login" && typeof window !== "undefined") {
    window.dispatchEvent(new Event("notes-core:auth-required"));
  }
}

async function responseError(response: Response): Promise<APIError> {
  let detail = `HTTP ${response.status}`;
  let code: string | undefined;
  let requestId: string | undefined;
  try {
    const body = (await response.json()) as APIErrorPayload;
    detail = body.error?.message ?? detail;
    code = body.error?.code;
    requestId = body.error?.requestId ?? response.headers.get("X-Request-ID") ?? undefined;
  } catch {
    requestId = response.headers.get("X-Request-ID") ?? undefined;
  }
  return new APIError(detail, response.status, code, requestId);
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, {
    credentials: "same-origin",
    ...init,
    headers: {
      "Content-Type": "application/json",
      ...init?.headers,
    },
  });

  notifyUnauthorized(response, path);
  if (!response.ok) throw await responseError(response);
  if (response.status === 204) return undefined as T;
  return (await response.json()) as T;
}

async function requestForm<T>(path: string, form: FormData): Promise<T> {
  const response = await fetch(path, { method: "POST", body: form, credentials: "same-origin" });
  notifyUnauthorized(response, path);
  if (!response.ok) throw await responseError(response);
  return (await response.json()) as T;
}

// Collection endpoints are consumed page by page so every HTTP response stays
// bounded, while the existing UI continues receiving a plain array.
async function requestAll<T>(path: string): Promise<T[]> {
  const pageSize = 200;
  const items: T[] = [];
  let offset = 0;

  while (true) {
    const separator = path.includes("?") ? "&" : "?";
    const response = await fetch(
      `${path}${separator}limit=${pageSize}&offset=${offset}`,
      { headers: { "Content-Type": "application/json" }, credentials: "same-origin" },
    );
    notifyUnauthorized(response, path);
    if (!response.ok) throw await responseError(response);

    const page = (await response.json()) as T[];
    items.push(...page);
    if (response.headers.get("X-Has-More") !== "true" || page.length === 0) break;
    offset += pageSize;
  }
  return items;
}

export const api = {
  authStatus(): Promise<AuthStatus> {
    return request<AuthStatus>("/api/auth/status");
  },
  login(password: string): Promise<void> {
    return request<void>("/api/auth/login", {
      method: "POST",
      body: JSON.stringify({ password }),
    });
  },
  logout(): Promise<void> {
    return request<void>("/api/auth/logout", { method: "POST" });
  },
  async treePage(parentId?: string, limit = 200, offset = 0, preview = false): Promise<TreePage> {
    const params = new URLSearchParams();
    if (parentId) params.set("parentId", parentId);
    params.set("limit", String(limit));
    params.set("offset", String(offset));
    if (preview) params.set("preview", "1");

    const response = await fetch(`/api/tree?${params.toString()}`, {
      headers: { "Content-Type": "application/json" },
      credentials: "same-origin",
    });
    notifyUnauthorized(response, "/api/tree");
    if (!response.ok) throw await responseError(response);

    const items = (await response.json()) as TreeItem[];
    const rawTotal = response.headers.get("X-Total-Count");
    const totalHeader = rawTotal === null ? Number.NaN : Number(rawTotal);
    return {
      items,
      total: Number.isFinite(totalHeader) && totalHeader >= 0 ? totalHeader : items.length,
      hasMore: response.headers.get("X-Has-More") === "true",
    };
  },
  tree(parentId?: string): Promise<TreeItem[]> {
    const params = new URLSearchParams();
    if (parentId) params.set("parentId", parentId);
    const query = params.toString();
    return requestAll<TreeItem>(`/api/tree${query ? `?${query}` : ""}`);
  },
  noteView(id: string): Promise<{ view: NoteView }> {
    return request(`/api/notes/${encodeURIComponent(id)}/view`);
  },
  setNoteView(id: string, view: NoteView): Promise<{ view: NoteView }> {
    return request(`/api/notes/${encodeURIComponent(id)}/view`, { method: "PUT", body: JSON.stringify({ view }) });
  },
  note(id: string): Promise<Note> {
    return request<Note>(`/api/notes/${encodeURIComponent(id)}`);
  },
  trash(): Promise<TrashItem[]> {
    return requestAll<TrashItem>("/api/trash");
  },
  restoreNote(id: string): Promise<void> {
    return request<void>(`/api/notes/${encodeURIComponent(id)}/restore`, { method: "POST" });
  },
  createNote(input: {
    title: string;
    type: string;
    parentId: string | null;
  } & NoteContentPayload): Promise<Note> {
    return request<Note>("/api/notes", {
      method: "POST",
      body: JSON.stringify(input),
    });
  },
  updateNote(id: string, input: {
    title: string;
    expectedUpdatedAt: string;
  } & NoteUpdateContentPayload): Promise<Note> {
    return request<Note>(`/api/notes/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(input),
    });
  },
  deleteNote(id: string): Promise<void> {
    return request<void>(`/api/notes/${encodeURIComponent(id)}`, { method: "DELETE" });
  },
  createBranch(parentId: string, childId: string): Promise<{ branchId: string; status: string }> {
    return request<{ branchId: string; status: string }>("/api/branches", {
      method: "POST",
      body: JSON.stringify({ parentId, childId }),
    });
  },
  updateBranch(branchId: string, parentId: string | null, position?: number): Promise<{ branchId: string; status: string }> {
    return request<{ branchId: string; status: string }>(`/api/branches/${encodeURIComponent(branchId)}`, {
      method: "PATCH",
      body: JSON.stringify({ parentId, ...(position === undefined ? {} : { position }) }),
    });
  },
  deleteBranch(branchId: string): Promise<void> {
    return request<void>(`/api/branches/${encodeURIComponent(branchId)}`, { method: "DELETE" });
  },
  attachments(noteId: string): Promise<Attachment[]> {
    return requestAll<Attachment>(`/api/notes/${encodeURIComponent(noteId)}/attachments`);
  },
  attachmentsAt(parentId: string | null): Promise<Attachment[]> {
    const query = parentId ? `?parentId=${encodeURIComponent(parentId)}` : "";
    return requestAll<Attachment>(`/api/attachments${query}`);
  },
  uploadAttachment(noteId: string, file: File): Promise<Attachment> {
    const form = new FormData();
    form.append("file", file, file.name);
    return requestForm<Attachment>(`/api/notes/${encodeURIComponent(noteId)}/attachments`, form);
  },
  uploadInlineImage(noteId: string, file: File): Promise<Attachment> {
    const form = new FormData();
    form.append("file", file, file.name);
    form.append("usage", "inline");
    return requestForm<Attachment>(`/api/notes/${encodeURIComponent(noteId)}/attachments`, form);
  },
  moveAttachment(id: string, parentId: string | null): Promise<Attachment> {
    return request<Attachment>(`/api/attachments/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify({ parentId }),
    });
  },
  deleteAttachment(id: string): Promise<void> {
    return request<void>(`/api/attachments/${encodeURIComponent(id)}`, { method: "DELETE" });
  },
  attachmentDownloadUrl(id: string): string {
    return `/api/attachments/${encodeURIComponent(id)}/download`;
  },
  attachmentPreviewUrl(id: string): string {
    return `/api/attachments/${encodeURIComponent(id)}/download?inline=1`;
  },
  attributes(noteId: string): Promise<Attribute[]> {
    return requestAll<Attribute>(`/api/notes/${encodeURIComponent(noteId)}/attributes`);
  },
  inheritedAttributes(noteId: string): Promise<InheritedAttribute[]> {
    return requestAll<InheritedAttribute>(`/api/notes/${encodeURIComponent(noteId)}/inherited-attributes`);
  },
  createAttribute(noteId: string, input: Pick<Attribute, "name" | "value" | "isInheritable">): Promise<Attribute> {
    return request<Attribute>(`/api/notes/${encodeURIComponent(noteId)}/attributes`, {
      method: "POST",
      body: JSON.stringify(input),
    });
  },
  deleteAttribute(id: string): Promise<void> {
    return request<void>(`/api/attributes/${encodeURIComponent(id)}`, { method: "DELETE" });
  },
  backlinks(id: string): Promise<SearchResult[]> {
    return requestAll<SearchResult>(`/api/notes/${encodeURIComponent(id)}/backlinks`);
  },
  search(query: string): Promise<SearchResult[]> {
    return request<SearchResult[]>(`/api/search?q=${encodeURIComponent(query)}`);
  },
  suggestNotes(query: string): Promise<NoteSuggestion[]> {
    return request<NoteSuggestion[]>(`/api/notes/suggest?q=${encodeURIComponent(query)}&limit=10`);
  },
};
