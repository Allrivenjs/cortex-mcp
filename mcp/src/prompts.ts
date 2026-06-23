// MCP prompts — pre-armed workflows that steer the agent to consult Cortex
// before acting. They return a user message; the agent then calls the tools.
import { z } from "zod";
import type { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";

const userMessage = (text: string) => ({
  messages: [{ role: "user" as const, content: { type: "text" as const, text } }],
});

export function registerPrompts(server: McpServer) {
  server.registerPrompt(
    "analyze-impact",
    {
      title: "Analizar impacto de un cambio",
      description: "Antes de tocar código, consulta Cortex para evaluar el impacto de un cambio propuesto.",
      argsSchema: { change: z.string().describe("Descripción del cambio que vas a hacer") },
    },
    ({ change }) =>
      userMessage(
        [
          `Voy a hacer este cambio: "${change}".`,
          "",
          "Antes de empezar, usa las tools de Cortex para evaluar el impacto:",
          "1. search_knowledge sobre el área afectada — busca decisiones y riesgos previos.",
          "2. get_recent_changes filtrando por los archivos/paths que vas a tocar.",
          "3. check_feature_exists por si ya existe lógica para esto.",
          "",
          "Luego resume: qué podría romperse, qué decisiones previas aplican, y si hay trabajo duplicado.",
        ].join("\n"),
      ),
  );

  server.registerPrompt(
    "whats-left-for-feature",
    {
      title: "¿Qué falta para completar una feature?",
      description: "Evalúa el estado de una feature consultando el contexto del proyecto.",
      argsSchema: { feature: z.string().describe("Nombre o descripción de la feature") },
    },
    ({ feature }) =>
      userMessage(
        [
          `Quiero saber qué falta para completar la feature: "${feature}".`,
          "",
          "Usa Cortex:",
          "1. get_project_context — revisa el estado declarado de las features.",
          "2. check_feature_exists para esta feature — qué partes ya están registradas.",
          "3. get_recent_changes — qué se hizo recientemente relacionado.",
          "",
          "Devuelve una lista de lo que ya está hecho vs lo que falta, con los riesgos pendientes.",
        ].join("\n"),
      ),
  );
}
