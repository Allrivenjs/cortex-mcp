#!/usr/bin/env node
// Cortex MCP (stdio) — the per-agent shell. Spawned over stdio by Claude Code,
// one process per conversation. Speaks MCP, runs git locally, forwards to Core.
import { StdioServerTransport } from "@modelcontextprotocol/sdk/server/stdio.js";

import { loadConfig } from "./config.js";
import { buildMcpServer } from "./server.js";

async function main() {
  const server = buildMcpServer(loadConfig());
  const transport = new StdioServerTransport();
  await server.connect(transport);
  // stderr is safe for logs; stdout is the MCP channel.
  console.error("cortex-mcp: connected over stdio");
}

main().catch((err) => {
  console.error("cortex-mcp fatal:", err);
  process.exit(1);
});
