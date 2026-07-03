// Shared factory: builds a fully-configured McpServer. Both transports
// (stdio in index.ts, Streamable HTTP in http.ts) use this — the tool/resource
// surface is identical regardless of how the agent connects.
import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";

import { CortexClient } from "./client.js";
import type { Config } from "./config.js";
import { registerChangeTool } from "./tools/register-change.js";
import { searchKnowledgeTool } from "./tools/search-knowledge.js";
import { registerPhase2Tools } from "./tools/phase2.js";
import { digestTool } from "./tools/digest.js";
import { registerResources } from "./resources.js";
import { registerPrompts } from "./prompts.js";

export function buildMcpServer(cfg: Config): McpServer {
  const client = new CortexClient(cfg);
  const server = new McpServer({ name: "cortex", version: "0.1.0" });
  registerChangeTool(server, client, cfg);
  searchKnowledgeTool(server, client, cfg);
  registerPhase2Tools(server, client, cfg);
  digestTool(server, client, cfg);
  registerResources(server, client, cfg);
  registerPrompts(server);
  return server;
}
