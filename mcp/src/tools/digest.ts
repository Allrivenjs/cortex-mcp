// get_context_digest — the cheap alternative to get_project_context. Reads
// only capped lists and a rollup sum (nothing scans commit/knowledge bodies),
// and renders telegraphically. Meant to be the default startup read; agents
// should reach for get_project_context / search_knowledge only when the
// digest isn't enough.
import { z } from "zod";
import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";

import type { CortexClient } from "../client.js";
import type { Config } from "../config.js";
import { resolveProject } from "./util.js";

// Hard ceiling on the rendered text, independent of how many rows the Core
// returns — a safety net, since the Core's own per-section LIMITs already
// keep this well under budget in practice (~300-400 tokens typical).
const MAX_CHARS = 4000;

export function digestTool(server: McpServer, client: CortexClient, cfg: Config) {
  server.registerTool(
    "get_context_digest",
    {
      title: "Get context digest",
      description:
        "Cheap at-a-glance project summary: 7-day activity counts, active features, " +
        "patterns in use, open risks. Capped and telegraphic — read this FIRST when " +
        "starting work, before get_project_context or search_knowledge (both cost " +
        "more tokens). Reach for those only if the digest doesn't answer your question.",
      inputSchema: { project: z.string().optional() },
    },
    async (args) => {
      const project = resolveProject(args.project, cfg);
      if (!project) {
        return {
          isError: true,
          content: [{ type: "text" as const, text: "No project: set CORTEX_PROJECT or pass project." }],
        };
      }

      const d = await client.digest(project);
      if (!d.exists) {
        return { content: [{ type: "text" as const, text: `${project}: no recorded context yet.` }] };
      }

      const s = d.stats_7d;
      const lines: string[] = [`${project} | 7d: ${s.commits}c ${s.knowledge}k ${s.decisions}d ${s.features}f ${s.breaking}brk`];
      if (d.active_features.length) lines.push(`feat: ${d.active_features.join(", ")}`);
      if (d.patterns.length) lines.push(`pat: ${d.patterns.join(", ")}`);
      if (d.open_risks.length) lines.push(`risk: ${d.open_risks.join(" | ")}`);

      let out = lines.join("\n");
      if (out.length > MAX_CHARS) out = out.slice(0, MAX_CHARS - 1) + "…";
      return { content: [{ type: "text" as const, text: out }] };
    },
  );
}
