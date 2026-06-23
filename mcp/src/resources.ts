// MCP resources — expose project context as a mountable resource so an agent
// (or client UI) can pull it without an explicit tool call.
import { McpServer, ResourceTemplate } from "@modelcontextprotocol/sdk/server/mcp.js";

import type { CortexClient } from "./client.js";
import type { Config } from "./config.js";

function pick(v: string | string[] | undefined): string {
  return Array.isArray(v) ? (v[0] ?? "") : (v ?? "");
}

export function registerResources(server: McpServer, client: CortexClient, cfg: Config) {
  server.registerResource(
    "project-context",
    new ResourceTemplate("cortex://context/{project}", { list: undefined }),
    {
      title: "Project context",
      description: "Features, patterns, decisions and recent changes for a project.",
      mimeType: "application/json",
    },
    async (uri, variables) => {
      const project = pick(variables.project) || cfg.project;
      const ctx = await client.context(project);
      return {
        contents: [
          {
            uri: uri.href,
            mimeType: "application/json",
            text: JSON.stringify(ctx, null, 2),
          },
        ],
      };
    },
  );
}
