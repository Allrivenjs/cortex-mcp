// register_change — the agent writes ONLY the semantic fields. This tool runs
// git locally to fill the mechanical fields, then posts the merged record.
import { z } from "zod";
import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";

import type { CortexClient } from "../client.js";
import type { Config } from "../config.js";
import { readHead } from "../git.js";

export function registerChangeTool(server: McpServer, client: CortexClient, cfg: Config) {
  server.registerTool(
    "register_change",
    {
      title: "Register change",
      description:
        "Record what you just did and why, for the HEAD commit. You write the " +
        "semantic fields (what/why/decisions/risks); this tool reads git for the " +
        "mechanical fields (sha/branch/files/diff). Call it after committing.\n\n" +
        "IMPORTANT: write ALL semantic fields in ENGLISH, regardless of the " +
        "conversation language. Cortex is a shared tool for agents and indexes " +
        "this text with an English search model — mixing languages degrades search.",
      inputSchema: {
        what: z.string().describe("What was done (summary of the change). In English."),
        why: z.string().describe("Why it was done — context the diff does not show. In English."),
        decisions: z.string().optional().describe("Trade-offs and decisions taken. In English."),
        risks: z.string().optional().describe("What might break / fragile areas. In English."),
        features: z.array(z.string()).optional().describe("Functional areas touched (English tags)"),
        patterns: z.array(z.string()).optional().describe("Development patterns used (English tags)"),
        status: z.enum(["done", "in_progress", "needs_review"]).optional(),
        breaking: z.boolean().optional().describe("Breaks API/schema contracts"),
        project: z.string().optional().describe("Project name (default: repo)"),
      },
    },
    async (args) => {
      const git = readHead();
      const project = args.project || cfg.project || git.repo;

      const result = await client.registerCommit({
        project,
        repo: git.repo,
        remote_url: git.remoteUrl,
        sha: git.sha,
        branch: git.branch,
        author: git.author,
        files_changed: git.filesChanged,
        diff_stat: git.diffStat,
        committed_at: git.committedAt || undefined,
        what: args.what,
        why: args.why,
        decisions: args.decisions,
        risks: args.risks,
        features: args.features,
        patterns: args.patterns,
        status: args.status ?? "done",
        breaking: args.breaking ?? false,
      });

      let text = `Registered ${git.sha.slice(0, 8)} on ${git.branch} (${git.diffStat}, ${git.filesChanged.length} files) → project "${project}", id ${result.id}, status ${result.status}.`;
      if (result.leak_warnings?.length) {
        text += `\n\n⚠ Leak detection flagged this registration:\n` +
          result.leak_warnings.map((w) => `- ${w}`).join("\n") +
          `\nIf this is a real secret, rotate it and remove it from what/why/decisions/risks, then re-register.`;
      }

      return {
        content: [{ type: "text" as const, text }],
      };
    },
  );
}
