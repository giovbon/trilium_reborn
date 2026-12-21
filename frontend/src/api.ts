export interface TreeItem {
  branchId: string;
  noteId: string;
  title: string;
  type: string;
  updatedAt: string;
  hasChildren: boolean;
}

export interface Note {
  id: string;
  title: string;
  type: string;
  mime: string;
  content: string;
  createdAt: string;
  updatedAt: string;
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
  kind: "label" | "relation";
  name: string;
  value: string;
  isInheritable: boolean;
  position: number;
  createdAt: string;
  updatedAt: string;
}

interface APIErrorPayload {
  error?: { code?: string; message?: string };
}

export class APIError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code?: string,
  ) {
    super(message);
    this.name = "APIError";
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, {
    ...init,
    headers: {
      "Content-Type": "application/json",
      ...init?.headers,
    },
  });

  if (!response.ok) {
    let detail = `HTTP ${response.status}`;
    let code: string | undefined;
    try {
      const body = (await response.json()) as APIErrorPayload;
      detail = body.error?.message ?? detail;
      code = body.error?.code;
    } catch {
      // Keep the HTTP status as the error message.
    }
    throw new APIError(detail, response.status, code);
  }

  if (response.status === 204) return undefined as T;
  return (await response.json()) as T;
}

export const api = {
  tree(parentId?: string): Promise<TreeItem[]> {
    const params = new URLSearchParams();
    if (parentId) params.set("parentId", parentId);
    return request<TreeItem[]>(`/api/tree?${params.toString()}`);
  },
  note(id: string): Promise<Note> {
    return request<Note>(`/api/notes/${encodeURIComponent(id)}`);
  },
  trash(): Promise<TrashItem[]> {
    return request<TrashItem[]>("/api/trash");
  },
  restoreNote(id: string): Promise<void> {
    return request<void>(`/api/notes/${encodeURIComponent(id)}/restore`, { method: "POST" });
  },
  createNote(input: {
    title: string;
    type: string;
    content: string;
    parentId: string | null;
  }): Promise<Note> {
    return request<Note>("/api/notes", {
      method: "POST",
      body: JSON.stringify(input),
    });
  },
  updateNote(id: string, input: { title: string; content: string; expectedUpdatedAt: string }): Promise<Note> {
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
  attributes(noteId: string): Promise<Attribute[]> {
    return request<Attribute[]>(`/api/notes/${encodeURIComponent(noteId)}/attributes`);
  },
  createAttribute(noteId: string, input: Pick<Attribute, "kind" | "name" | "value" | "isInheritable">): Promise<Attribute> {
    return request<Attribute>(`/api/notes/${encodeURIComponent(noteId)}/attributes`, {
      method: "POST",
      body: JSON.stringify(input),
    });
  },
  deleteAttribute(id: string): Promise<void> {
    return request<void>(`/api/attributes/${encodeURIComponent(id)}`, { method: "DELETE" });
  },
  search(query: string): Promise<SearchResult[]> {
    return request<SearchResult[]>(`/api/search?q=${encodeURIComponent(query)}`);
  },
};
