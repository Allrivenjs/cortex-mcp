// search_knowledge — FTS over the semantic fields the agent wrote. Read this
// before touching code another agent has already worked on.
import { z } from "zod";
import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";

import type { CortexClient } from "../client.js";
import type { Config } from "../config.js";
import { readHead } from "../git.js";

export function searchKnowledgeTool(server: McpServer, client: CortexClient, cfg: Config) {
  server.registerTool(
    "search_knowledge",
    {
      title: "Search knowledge",
      description:
        "Full-text search over past changes (what/why/decisions/risks) recorded " +
        "by any agent on this project. Use before working to find prior context.",
      inputSchema: {
        query: z.string().describe("Search text, in English (stored text is English), e.g. 'stock handling in checkout'"),
        limit: z.number().int().positive().max(50).optional(),
        project: z.string().optional().describe("Project name (default: repo)"),
      },
    },
    async (args) => {
      let project = args.project || cfg.project;
      if (!project) {
        try {
          project = readHead().repo;
        } catch {
          project = "";
        }
      }
      if (!project) {
        return {
          isError: true,
          content: [{ type: "text" as const, text: "No project: set CORTEX_PROJECT or pass project." }],
        };
      }

      const { commits, knowledge } = await client.search(project, args.query, args.limit);
      if (commits.length === 0 && knowledge.length === 0) {
        return { content: [{ type: "text" as const, text: `No matches for "${args.query}" in "${project}".` }] };
      }

      const sections: string[] = [];

      if (commits.length) {
        const body = commits
          .map((h, i) => {
            const files = h.files_changed.slice(0, 5).join(", ");
            return [
              `${i + 1}. [${h.sha.slice(0, 8)} @ ${h.branch}] (rank ${h.rank.toFixed(3)})`,
              `   what: ${h.what}`,
              h.why ? `   why: ${h.why}` : "",
              h.risks ? `   risks: ${h.risks}` : "",
              files ? `   files: ${files}` : "",
            ]
              .filter(Boolean)
              .join("\n");
          })
          .join("\n\n");
        sections.push(`## Changes\n${body}`);
      }

      if (knowledge.length) {
        const body = knowledge
          .map((k, i) => {
            const tags = k.tags.length ? ` [${k.tags.join(", ")}]` : "";
            return `${i + 1}. ${k.title}${tags} (rank ${k.rank.toFixed(3)})\n   ${k.content}`;
          })
          .join("\n\n");
        sections.push(`## Knowledge\n${body}`);
      }

      return { content: [{ type: "text" as const, text: sections.join("\n\n") }] };
    },
  );
}
