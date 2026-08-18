/**
 * Settings › MCP — the gateway an external agent (Claude Code, an IDE) uses to
 * drive this organization. Mirrors backend/app/Http/Controllers/Api/V1/McpTokenController.
 */

export interface McpConfig {
  /** Full URL an MCP client posts to. */
  url: string;
  organization: { ulid: string; name: string } | null;
  transport: 'http';
}

/** One grantable tool, as the allowlist checkboxes render it. */
export interface McpTool {
  name: string;
  description: string;
  minimumRole: 'viewer' | 'editor' | 'admin' | 'owner';
  /** Off the default allowlist — granting it is a deliberate tick. */
  destructive: boolean;
}

export interface McpToolCatalog {
  tools: McpTool[];
  defaultAllowed: string[];
}

export interface McpToken {
  id: number;
  name: string;
  /** First characters of the secret — all that survives the one-time reveal. */
  tokenPrefix: string;
  /** null = the default set (everything non-destructive). */
  allowedTools: string[] | null;
  lastUsedAt: string | null;
  expiresAt: string | null;
  revokedAt: string | null;
  createdAt: string | null;
  createdBy: string | null;
}

/** The mint response — the ONLY time `token` is ever present. */
export interface McpTokenCreated extends McpToken {
  token: string;
}

export interface McpTokenPayload {
  name: string;
  allowedTools?: string[] | null;
  ttlDays?: number | null;
}

/** One audited tool call. */
export interface McpLog {
  id: number;
  tool: string;
  ok: boolean;
  durationMs: number | null;
  errorCode: string | null;
  args: string | null;
  createdAt: string | null;
}
