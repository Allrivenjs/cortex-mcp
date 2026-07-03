// client.ts — thin HTTP client to the Go Core. Carries the Bearer token.
import type { Config } from "./config.js";

export interface CommitPayload {
  project: string;
  repo: string;
  remote_url?: string;
  sha: string;
  branch?: string;
  author?: string;
  files_changed?: string[];
  diff_stat?: string;
  committed_at?: string;
  what?: string;
  why?: string;
  decisions?: string;
  risks?: string;
  features?: string[];
  patterns?: string[];
  status?: string;
  breaking?: boolean;
}

export interface SearchHit {
  id: string;
  sha: string;
  branch: string;
  what: string;
  why: string;
  risks: string;
  files_changed: string[];
  rank: number;
}

export interface RecentChange {
  id: string;
  sha: string;
  branch: string;
  what: string;
  status: string;
  diff_stat: string;
  files_changed: string[];
  committed_at: string | null;
}

export interface Feature {
  id?: string;
  project: string;
  name: string;
  status?: string;
  description?: string;
  related_patterns?: string[];
}

export interface Decision {
  id?: string;
  project: string;
  title: string;
  status?: string;
  context?: string;
  decision?: string;
  consequences?: string;
}

export interface ProjectContext {
  project: string;
  exists: boolean;
  features: Feature[];
  patterns: string[];
  decisions: Decision[];
  recent_commits: RecentChange[];
}

export interface DigestStats {
  commits: number;
  knowledge: number;
  decisions: number;
  features: number;
  breaking: number;
}

export interface Digest {
  project: string;
  exists: boolean;
  stats_7d: DigestStats;
  active_features: string[];
  patterns: string[];
  open_risks: string[];
}

export interface FeatureCheck {
  features: Feature[];
  commits: SearchHit[];
}

export interface KnowledgeHit {
  id: string;
  title: string;
  content: string;
  tags: string[];
  source: string;
  rank: number;
}

export interface Knowledge {
  project: string;
  title: string;
  content: string;
  source?: string;
  tags?: string[];
}

export interface SearchResult {
  commits: SearchHit[];
  knowledge: KnowledgeHit[];
}

// LockedError is thrown when the Core responds 423 — the instance is
// licensed and locked (expired / revoked / no heartbeat). Agents should
// surface this verbatim rather than retry.
export class LockedError extends Error {}

async function lockedMessage(res: Response): Promise<string> {
  try {
    const body = (await res.json()) as { reason?: string };
    return `Cortex instance locked${body.reason ? ` (${body.reason})` : ""} — contact your provider.`;
  } catch {
    return "Cortex instance locked — contact your provider.";
  }
}

export class CortexClient {
  constructor(private cfg: Config) {}

  private get headers() {
    return {
      "Content-Type": "application/json",
      Authorization: `Bearer ${this.cfg.token}`,
    };
  }

  async registerCommit(
    p: CommitPayload,
  ): Promise<{ id: string; sha: string; status: string; leak_warnings?: string[] }> {
    const res = await fetch(`${this.cfg.server}/api/v1/commits`, {
      method: "POST",
      headers: this.headers,
      body: JSON.stringify(p),
    });
    if (res.status === 423) throw new LockedError(await lockedMessage(res));
    if (!res.ok) {
      throw new Error(`register failed (${res.status}): ${await res.text()}`);
    }
    return res.json() as Promise<{ id: string; sha: string; status: string; leak_warnings?: string[] }>;
  }

  async search(project: string, q: string, limit?: number): Promise<SearchResult> {
    const url = new URL(`${this.cfg.server}/api/v1/search`);
    url.searchParams.set("project", project);
    url.searchParams.set("q", q);
    if (limit) url.searchParams.set("limit", String(limit));
    const body = await this.getJSON<{ commits?: SearchHit[]; knowledge?: KnowledgeHit[] }>(url);
    return { commits: body.commits ?? [], knowledge: body.knowledge ?? [] };
  }

  async addKnowledge(k: Knowledge): Promise<{ id: string; title: string }> {
    return this.postJSON(`/api/v1/knowledge`, k);
  }

  async recentChanges(
    project: string,
    opts: { branch?: string; path?: string; limit?: number } = {},
  ): Promise<RecentChange[]> {
    const url = new URL(`${this.cfg.server}/api/v1/commits/recent`);
    url.searchParams.set("project", project);
    if (opts.branch) url.searchParams.set("branch", opts.branch);
    if (opts.path) url.searchParams.set("path", opts.path);
    if (opts.limit) url.searchParams.set("limit", String(opts.limit));
    const body = await this.getJSON<{ results: RecentChange[] }>(url);
    return body.results ?? [];
  }

  async context(project: string, recentLimit?: number): Promise<ProjectContext> {
    const url = new URL(`${this.cfg.server}/api/v1/context`);
    url.searchParams.set("project", project);
    if (recentLimit) url.searchParams.set("recent_limit", String(recentLimit));
    return this.getJSON<ProjectContext>(url);
  }

  async digest(project: string): Promise<Digest> {
    const url = new URL(`${this.cfg.server}/api/v1/digest`);
    url.searchParams.set("project", project);
    return this.getJSON<Digest>(url);
  }

  async patterns(project: string): Promise<string[]> {
    const url = new URL(`${this.cfg.server}/api/v1/patterns`);
    url.searchParams.set("project", project);
    const body = await this.getJSON<{ patterns: string[] }>(url);
    return body.patterns ?? [];
  }

  async checkFeature(project: string, q: string): Promise<FeatureCheck> {
    const url = new URL(`${this.cfg.server}/api/v1/features/check`);
    url.searchParams.set("project", project);
    url.searchParams.set("q", q);
    return this.getJSON<FeatureCheck>(url);
  }

  async upsertFeature(f: Feature): Promise<{ id: string; name: string }> {
    return this.postJSON(`/api/v1/features`, f);
  }

  async addDecision(d: Decision): Promise<{ id: string; title: string }> {
    return this.postJSON(`/api/v1/decisions`, d);
  }

  private async getJSON<T>(url: URL): Promise<T> {
    const res = await fetch(url, { headers: this.headers });
    if (res.status === 423) throw new LockedError(await lockedMessage(res));
    if (!res.ok) throw new Error(`GET ${url.pathname} failed (${res.status}): ${await res.text()}`);
    return res.json() as Promise<T>;
  }

  private async postJSON<T>(path: string, body: unknown): Promise<T> {
    const res = await fetch(`${this.cfg.server}${path}`, {
      method: "POST",
      headers: this.headers,
      body: JSON.stringify(body),
    });
    if (res.status === 423) throw new LockedError(await lockedMessage(res));
    if (!res.ok) throw new Error(`POST ${path} failed (${res.status}): ${await res.text()}`);
    return res.json() as Promise<T>;
  }
}
