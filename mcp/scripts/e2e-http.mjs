// Verify the Streamable HTTP transport: connect a client over HTTP, list tools,
// call a read tool that round-trips to the Go Core.
import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { StreamableHTTPClientTransport } from "@modelcontextprotocol/sdk/client/streamableHttp.js";

const port = process.env.CORTEX_MCP_HTTP_PORT ?? "9000";
const transport = new StreamableHTTPClientTransport(new URL(`http://127.0.0.1:${port}/mcp`));

const client = new Client({ name: "e2e-http", version: "0.0.0" });
await client.connect(transport);

console.log("TOOLS:", (await client.listTools()).tools.map((t) => t.name).sort().join(", "));

const r = await client.callTool({
  name: "get_project_context",
  arguments: { project: "cortex" },
});
console.log("\n### get_project_context (over HTTP)\n" + r.content[0].text.slice(0, 200) + "...");

await client.close();
process.exit(0);
