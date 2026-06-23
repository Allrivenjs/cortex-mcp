#!/usr/bin/env node
// Cortex MCP (Streamable HTTP) — remote transport for CI bots and shared use.
// SSE was removed server-side from the MCP SDK; Streamable HTTP is the modern
// remote transport. Runs stateless: a fresh server+transport per request.
import { createServer, type IncomingMessage, type ServerResponse } from "node:http";
import { StreamableHTTPServerTransport } from "@modelcontextprotocol/sdk/server/streamableHttp.js";

import { loadConfig } from "./config.js";
import { buildMcpServer } from "./server.js";

function readBody(req: IncomingMessage): Promise<unknown> {
  return new Promise((resolve, reject) => {
    const chunks: Buffer[] = [];
    req.on("data", (c) => chunks.push(c as Buffer));
    req.on("end", () => {
      const raw = Buffer.concat(chunks).toString("utf8");
      if (!raw) return resolve(undefined);
      try {
        resolve(JSON.parse(raw));
      } catch (e) {
        reject(e);
      }
    });
    req.on("error", reject);
  });
}

async function handleMcp(cfg: ReturnType<typeof loadConfig>, req: IncomingMessage, res: ServerResponse) {
  const body = await readBody(req);
  const server = buildMcpServer(cfg);
  const transport = new StreamableHTTPServerTransport({ sessionIdGenerator: undefined });
  res.on("close", () => {
    void transport.close();
    void server.close();
  });
  await server.connect(transport);
  await transport.handleRequest(req, res, body);
}

async function main() {
  const cfg = loadConfig();
  const port = Number(process.env.CORTEX_MCP_HTTP_PORT ?? "9000");
  const gate = process.env.CORTEX_MCP_TOKEN ?? "";

  const httpServer = createServer((req, res) => {
    const url = new URL(req.url ?? "/", "http://localhost");
    if (url.pathname !== "/mcp") {
      res.writeHead(404).end("not found");
      return;
    }
    if (gate && req.headers.authorization !== `Bearer ${gate}`) {
      res.writeHead(401).end("unauthorized");
      return;
    }
    if (req.method !== "POST") {
      // Stateless mode uses POST only (no standalone SSE GET / session DELETE).
      res.writeHead(405).end("method not allowed");
      return;
    }
    handleMcp(cfg, req, res).catch((err) => {
      console.error("cortex-mcp http error:", err);
      if (!res.headersSent) res.writeHead(500).end("internal error");
    });
  });

  httpServer.listen(port, () => {
    console.error(`cortex-mcp: Streamable HTTP on :${port}/mcp`);
  });
}

main().catch((err) => {
  console.error("cortex-mcp http fatal:", err);
  process.exit(1);
});
