// Mirrors the JSON shapes returned by core/internal/httpapi/admin.go and
// core/internal/store/*.go. Kept hand-written and minimal on purpose — the
// Core is the source of truth, this is just enough typing for the UI.

export interface Me {
  user_id: string;
  org_id: string;
  role: string;
  email: string;
  org: string;
  is_superadmin: boolean;
}

export interface PlatformOrgSummary {
  name: string;
  created_at: string;
  users: number;
  projects: number;
}

export interface User {
  id: string;
  org_id: string;
  org?: string;
  email: string;
  name: string;
  role: string;
  created_at: string;
  disabled: boolean;
}

export interface Team {
  id: string;
  org_id: string;
  name: string;
  created_at: string;
}

export interface TeamMember {
  email: string;
  name: string;
  role: string;
}

export interface APIKey {
  id: string;
  org: string;
  team?: string;
  label: string;
  role: string;
  created_at: string;
  last_used_at?: string;
  revoked_at?: string;
}

export interface ProjectSummary {
  name: string;
  commit_count: number;
  last_activity: string | null;
}

export interface Feature {
  id?: string;
  name: string;
  status: string;
  description: string;
  related_patterns: string[];
  updated_at?: string;
}

export interface Decision {
  id?: string;
  title: string;
  status: string;
  context: string;
  decision: string;
  consequences: string;
  created_at?: string;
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

export interface ProjectContext {
  project: string;
  exists: boolean;
  features: Feature[];
  patterns: string[];
  decisions: Decision[];
  recent_commits: RecentChange[];
}

export interface DailyTotals {
  day: string;
  commits: number;
  knowledge: number;
  decisions: number;
  features: number;
  breaking: number;
}

export interface ProjectActivity {
  project: string;
  total: number;
}

export interface EmbeddingCoverage {
  commits_total: number;
  commits_embedded: number;
  knowledge_total: number;
  knowledge_embedded: number;
}

export interface StatsOverview {
  days: DailyTotals[];
  top_projects: ProjectActivity[];
  agents_active_today: number;
  embeddings: EmbeddingCoverage;
}

export type PanelKind = "counter" | "top_projects" | "timeseries";

export interface Panel {
  id: string;
  title: string;
  kind: PanelKind;
  params: Record<string, unknown>;
  position: number;
}

export type Severity = "low" | "medium" | "high";

export interface LeakRule {
  id: string;
  name: string;
  pattern: string;
  severity: Severity;
  enabled: boolean;
  builtin: boolean;
  created_at: string;
}

export type LeakAlertStatus = "open" | "dismissed" | "resolved";

export interface LicenseState {
  enabled: boolean;
  status: "active" | "grace" | "locked";
  reason?: string;
  instance_id?: string;
  org?: string;
  plan?: string;
  expires_at?: string;
}

export interface LeakAlert {
  id: string;
  project: string;
  rule_name: string;
  severity: Severity;
  source: string;
  source_id: string;
  excerpt: string;
  status: LeakAlertStatus;
  created_at: string;
}
