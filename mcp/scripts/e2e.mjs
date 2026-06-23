// e2e smoke test: spawn the built MCP server over stdio, list tools, call
// register_change (reads real git HEAD of the cortex repo), then search_knowledge.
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

const client = new Client({ name: "e2e", version: "0.0.0" });
await client.connect(transport);

const tools = await client.listTools();
console.log("TOOLS:", tools.tools.map((t) => t.name).join(", "));

const reg = await client.callTool({
  name: "register_change",
  arguments: {
    what: "Scaffold inicial de Cortex: Go Core + MCP server",
    why: "Necesitabamos el slice vertical para probar el ciclo register/search end-to-end",
    decisions: "Fiber v3 y pgx directo; migracion embebida en startup en vez de migrate CLI",
    risks: "Sin auth multi-tenant todavia; el token es estatico",
    features: ["core", "mcp"],
    patterns: ["repository-pattern"],
    status: "done",
  },
});
console.log("REGISTER:", reg.content[0].text);

const search = await client.callTool({
  name: "search_knowledge",
  arguments: { query: "Fiber pgx migracion" },
});
console.log("SEARCH:\n" + search.content[0].text);

await client.close();
process.exit(0);
