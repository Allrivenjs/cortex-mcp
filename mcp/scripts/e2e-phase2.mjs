// Phase-2 e2e: exercise all 8 tools through the real MCP protocol.
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { StdioClientTransport } from "@modelcontextprotocol/sdk/client/stdio.js";

const REPO = "/mnt/ssd500/projects/personal/cortex";

const transport = new StdioClientTransport({
  command: "node",
  args: [`${REPO}/mcp/dist/index.js`],
  cwd: REPO,
  env: {
    ...process.env,
    CORTEX_SERVER: "http://127.0.0.1:8742",
    CORTEX_TOKEN: "dev-token",
    CORTEX_PROJECT: "cortex",
  },
});

const client = new Client({ name: "e2e2", version: "0.0.0" });
await client.connect(transport);

const call = async (name, args = {}) => {
  const r = await client.callTool({ name, arguments: args });
  console.log(`\n### ${name}\n${r.content[0].text}`);
  return r;
};

const tools = await client.listTools();
console.log("TOOLS:", tools.tools.map((t) => t.name).sort().join(", "));

await call("upsert_feature", {
  name: "fts-search",
  status: "active",
  description: "Busqueda full-text sobre campos semanticos",
  related_patterns: ["generated-column", "gin-index"],
});

await call("add_decision", {
  title: "Usar Streamable HTTP en vez de SSE para transport remoto",
  status: "accepted",
  context: "El SDK MCP removio el transport SSE del lado servidor",
  decision: "v1 usa stdio; el transport remoto futuro sera Streamable HTTP",
  consequences: "No dependemos de un transport deprecado",
});

await call("check_feature_exists", { description: "full text search" });
await call("get_patterns", {});
await call("get_recent_changes", { limit: 5 });
await call("get_project_context", {});

await client.close();
process.exit(0);
