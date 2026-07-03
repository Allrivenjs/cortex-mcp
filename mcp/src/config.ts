// config.ts — resolves connection config from the environment. The MCP server
// is spawned per-agent by Claude Code with these env vars set.
export interface Config {
  server: string;
  token: string;
  project: string; // default project name when a tool call omits it
  fieldCap: number; // max chars per free-text field in non-brief responses
}

export function loadConfig(): Config {
  return {
    server: process.env.CORTEX_SERVER ?? "http://localhost:8742",
    token: process.env.CORTEX_TOKEN ?? "dev-token",
    project: process.env.CORTEX_PROJECT ?? "",
    fieldCap: Number(process.env.CORTEX_FIELD_CAP) || 320,
  };
}
