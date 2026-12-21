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

export interface SearchResult {
  noteId: string;
  title: string;
  type: string;
  updatedAt: string;
  snippet: string;
}

interface APIError {
  error?: { code?: string; message?: string };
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
    try {
      const body = (await response.json()) as APIError;
      detail = body.error?.message ?? detail;
    } catch {
      // Keep the HTTP status as the error message.
    }
    throw new Error(detail);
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
  updateNote(id: string, input: { title: string; content: string }): Promise<Note> {
    return request<Note>(`/api/notes/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(input),
    });
  },
  deleteNote(id: string): Promise<void> {
    return request<void>(`/api/notes/${encodeURIComponent(id)}`, { method: "DELETE" });
  },
  search(query: string): Promise<SearchResult[]> {
    return request<SearchResult[]>(`/api/search?q=${encodeURIComponent(query)}`);
  },
};
