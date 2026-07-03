// Phase-2 tools: richer reads (recent changes, project context, patterns,
// feature check) and formal writes (decisions, feature state).
import { z } from "zod";
import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";

import type { CortexClient } from "../client.js";
import type { Config } from "../config.js";
import { resolveProject, capField } from "./util.js";

const text = (s: string) => ({ content: [{ type: "text" as const, text: s }] });
const noProject = () => ({
  isError: true,
  content: [{ type: "text" as const, text: "No project: set CORTEX_PROJECT or pass project." }],
});

export function registerPhase2Tools(server: McpServer, client: CortexClient, cfg: Config) {
  server.registerTool(
    "get_recent_changes",
    {
      title: "Get recent changes",
      description: "List the latest registered changes, optionally filtered by branch or file path.",
      inputSchema: {
        branch: z.string().optional(),
        path: z.string().optional().describe("Substring of a changed file path"),
        limit: z.number().int().positive().max(100).optional(),
        project: z.string().optional(),
        brief: z.boolean().optional().describe("One line per hit (sha + what only) — cheaper on tokens"),
      },
    },
    async (args) => {
      const project = resolveProject(args.project, cfg);
      if (!project) return noProject();
      const rows = await client.recentChanges(project, {
        branch: args.branch,
        path: args.path,
        limit: args.limit,
      });
      if (rows.length === 0) return text(`No changes recorded for "${project}".`);
      if (args.brief) {
        return text(rows.map((r) => `${r.sha.slice(0, 8)} ${r.what}`).join("\n"));
      }
      const body = rows
        .map((r) => {
          const when = r.committed_at ? r.committed_at.slice(0, 10) : "?";
          const files = r.files_changed.slice(0, 4).join(", ");
          return `- [${r.sha.slice(0, 8)} @ ${r.branch}] ${when} (${r.diff_stat}) ${r.status}\n  ${capField(r.what, cfg.fieldCap)}${files ? `\n  files: ${files}` : ""}`;
        })
        .join("\n");
      return text(body);
    },
  );

  server.registerTool(
    "get_project_context",
    {
      title: "Get project context",
      description:
        "Full-detail project summary: active features with descriptions, patterns, recent " +
        "decisions, latest changes. Costs more tokens than get_context_digest — call that " +
        "first and only reach for this when you need the fuller detail (e.g. feature " +
        "descriptions, more decisions/commits than the digest carries).",
      inputSchema: {
        recent_limit: z.number().int().positive().max(50).optional(),
        project: z.string().optional(),
      },
    },
    async (args) => {
      const project = resolveProject(args.project, cfg);
      if (!project) return noProject();
      const ctx = await client.context(project, args.recent_limit);
      if (!ctx.exists) return text(`Project "${project}" has no recorded context yet.`);

      const parts: string[] = [`# Context: ${project}`];
      if (ctx.features.length) {
        parts.push(
          "## Features\n" +
            ctx.features
              .map((f) => `- ${f.name} (${f.status || "?"})${f.description ? ` — ${capField(f.description, cfg.fieldCap)}` : ""}`)
              .join("\n"),
        );
      }
      if (ctx.patterns.length) parts.push("## Patterns in use\n" + ctx.patterns.join(", "));
      if (ctx.decisions.length) {
        parts.push("## Recent decisions\n" + ctx.decisions.map((d) => `- ${d.title} (${d.status || "?"})`).join("\n"));
      }
      if (ctx.recent_commits.length) {
        parts.push(
          "## Recent changes\n" +
            ctx.recent_commits.map((r) => `- [${r.sha.slice(0, 8)}] ${capField(r.what, cfg.fieldCap)} (${r.status})`).join("\n"),
        );
      }
      return text(parts.join("\n\n"));
    },
  );

  server.registerTool(
    "get_patterns",
    {
      title: "Get patterns",
      description: "List the development patterns in use across the project's commits and features.",
      inputSchema: { project: z.string().optional() },
    },
    async (args) => {
      const project = resolveProject(args.project, cfg);
      if (!project) return noProject();
      const pats = await client.patterns(project);
      return text(pats.length ? pats.join("\n") : `No patterns recorded for "${project}".`);
    },
  );

  server.registerTool(
    "check_feature_exists",
    {
      title: "Check feature exists",
      description: "Ask whether something is already implemented (e.g. 'rate limiting'). Returns matching features and commits.",
      inputSchema: {
        description: z.string().describe("What you're looking for"),
        project: z.string().optional(),
      },
    },
    async (args) => {
      const project = resolveProject(args.project, cfg);
      if (!project) return noProject();
      const res = await client.checkFeature(project, args.description);
      if (res.features.length === 0 && res.commits.length === 0) {
        return text(`No existing feature or change matches "${args.description}".`);
      }
      const parts: string[] = [];
      if (res.features.length) {
        parts.push("Features:\n" + res.features.map((f) => `- ${f.name} (${f.status || "?"})`).join("\n"));
      }
      if (res.commits.length) {
        parts.push("Related changes:\n" + res.commits.map((c) => `- [${c.sha.slice(0, 8)}] ${c.what}`).join("\n"));
      }
      return text(parts.join("\n\n"));
    },
  );

  server.registerTool(
    "upsert_feature",
    {
      title: "Upsert feature",
      description: "Create or update the status of a functional area (feature) in the project. Write name and description in ENGLISH (project convention).",
      inputSchema: {
        name: z.string().describe("Feature name, in English"),
        status: z.string().optional().describe("active | done | planned | deprecated"),
        description: z.string().optional().describe("In English"),
        related_patterns: z.array(z.string()).optional().describe("English tags"),
        project: z.string().optional(),
      },
    },
    async (args) => {
      const project = resolveProject(args.project, cfg);
      if (!project) return noProject();
      const res = await client.upsertFeature({
        project,
        name: args.name,
        status: args.status,
        description: args.description,
        related_patterns: args.related_patterns,
      });
      return text(`Feature "${res.name}" saved (id ${res.id}).`);
    },
  );

  server.registerTool(
    "add_knowledge",
    {
      title: "Add knowledge",
      description: "Record a free-form knowledge entry not tied to a commit (a gotcha, a convention, an external reference). Searchable via search_knowledge. Write title and content in ENGLISH (project convention; indexed by an English search model).",
      inputSchema: {
        title: z.string().describe("Short title, in English"),
        content: z.string().describe("The knowledge body, in English"),
        tags: z.array(z.string()).optional().describe("English tags"),
        source: z.string().optional().describe("agent | manual"),
        project: z.string().optional(),
      },
    },
    async (args) => {
      const project = resolveProject(args.project, cfg);
      if (!project) return noProject();
      const res = await client.addKnowledge({
        project,
        title: args.title,
        content: args.content,
        tags: args.tags,
        source: args.source ?? "agent",
      });
      return text(`Knowledge "${res.title}" saved (id ${res.id}).`);
    },
  );

  server.registerTool(
    "add_decision",
    {
      title: "Add decision",
      description: "Record a formal architecture decision (ADR-style): title, context, decision, consequences. Write all fields in ENGLISH (project convention; shared across agents).",
      inputSchema: {
        title: z.string().describe("Decision title, in English"),
        status: z.enum(["proposed", "accepted", "deprecated"]).optional(),
        context: z.string().optional().describe("In English"),
        decision: z.string().optional().describe("In English"),
        consequences: z.string().optional().describe("In English"),
        project: z.string().optional(),
      },
    },
    async (args) => {
      const project = resolveProject(args.project, cfg);
      if (!project) return noProject();
      const res = await client.addDecision({
        project,
        title: args.title,
        status: args.status ?? "accepted",
        context: args.context,
        decision: args.decision,
        consequences: args.consequences,
      });
      return text(`Decision "${res.title}" recorded (id ${res.id}).`);
    },
  );
}
