export interface Source {
  id: string;
  name: string;
  readOnly: boolean;
}

export interface Usage {
  total: number;
  used: number;
  free: number;
}

export interface Item {
  name: string;
  path: string;
  isDir: boolean;
  isHidden?: boolean;
  size: number;
  modified: string;
  mime: string;
  ext?: string;
  hasPreview?: boolean;
  itemCount?: number;
}

export interface Listing extends Item {
  items?: Item[];
}

export interface SearchResult {
  items: Item[];
  truncated: boolean;
}

export interface ApiErrorBody {
  error: { code: string; message: string };
}

export type ViewMode = "icons" | "list" | "columns";
export type SortKey = "name" | "modified" | "size" | "kind";
export type SortDir = "asc" | "desc";

export type Role = "admin" | "user";
export type GrantLevel = "read" | "write";

export interface Grant {
  sourceId: string;
  level: GrantLevel;
  path: string;
}

export interface User {
  id: number;
  username: string;
  displayName: string;
  role: Role;
  disabled: boolean;
  createdAt: string;
  lastLoginAt: string | null;
  grants: Grant[];
}

export interface AuthStatus {
  mode: "local" | "none";
  setupRequired: boolean;
  authenticated: boolean;
  user?: User;
  version?: string;
  trash?: { enabled: boolean; retentionDays: number };
}

export interface Token {
  id: number;
  name: string;
  scope: GrantLevel;
  prefix: string;
  createdAt: string;
  expiresAt: string | null;
  lastUsedAt: string | null;
}

export interface ShareCreator {
  id: number;
  username: string;
  displayName: string;
}

export interface Share {
  id: number;
  token: string;
  url: string;
  sourceId: string;
  path: string;
  name: string;
  isDir: boolean;
  hasPassword: boolean;
  expiresAt: string | null;
  maxDownloads: number | null;
  downloads: number;
  createdAt: string;
  lastAccessAt: string | null;
  disabled: boolean;
  createdBy: ShareCreator;
}

export interface PublicShare {
  name: string;
  isDir: boolean;
  size?: number;
  modified?: string;
  mime?: string;
  ext?: string;
  hasPreview?: boolean;
  expiresAt: string | null;
  downloadsLeft: number | null;
  /** Shares with a download limit serve files only as downloads; previews use thumbnails. */
  downloadOnly?: boolean;
  locked: boolean;
  items?: Item[];
}

export interface TrashItem {
  id: string;
  name: string;
  originalPath: string;
  isDir: boolean;
  size: number;
  deletedAt: string;
  deletedBy: number;
  deletedByName?: string;
}
