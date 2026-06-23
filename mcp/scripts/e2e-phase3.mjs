// Phase-3 e2e: knowledge tool, unified search, resources, prompts.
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

const client = new Client({ name: "e2e3", version: "0.0.0" });
await client.connect(transport);

const callTool = async (name, args = {}) => {
  const r = await client.callTool({ name, arguments: args });
  console.log(`\n### tool ${name}\n${r.content[0].text}`);
};

console.log("TOOLS:", (await client.listTools()).tools.map((t) => t.name).sort().join(", "));
console.log("PROMPTS:", (await client.listPrompts()).prompts.map((p) => p.name).sort().join(", "));
console.log("RESOURCE TEMPLATES:", (await client.listResourceTemplates()).resourceTemplates.map((r) => r.uriTemplate).join(", "));

await callTool("add_knowledge", {
  title: "Transport remoto MCP",
  content: "El SDK removio SSE server-side; el transport remoto debe ser Streamable HTTP, no SSE.",
  tags: ["mcp", "transport"],
});

await callTool("search_knowledge", { query: "Streamable HTTP transport SSE" });

const res = await client.readResource({ uri: "cortex://context/cortex" });
const ctx = JSON.parse(res.contents[0].text);
console.log("\n### resource cortex://context/cortex");
console.log(`exists=${ctx.exists} features=${ctx.features.length} patterns=${ctx.patterns.length} decisions=${ctx.decisions.length} recent=${ctx.recent_commits.length}`);

const prompt = await client.getPrompt({ name: "analyze-impact", arguments: { change: "migrar checkout a colas" } });
console.log("\n### prompt analyze-impact (first 120 chars)");
console.log(prompt.messages[0].content.text.slice(0, 120) + "...");

await client.close();
process.exit(0);
