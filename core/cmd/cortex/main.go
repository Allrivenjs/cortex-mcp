// cortex — CLI to wire a repository into Cortex. `cortex init` writes
// .cortex.yml and merges an MCP server entry into .mcp.json without clobbering
// any existing servers. No server connection required.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "init":
		if err := runInit(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "cortex init:", err)
			os.Exit(1)
		}
	case "admin":
		if err := runAdmin(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "cortex admin:", err)
			os.Exit(1)
		}
	case "license":
		if err := runLicense(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "cortex license:", err)
			os.Exit(1)
		}
	case "version", "-v", "--version":
		fmt.Println("cortex 0.1.0")
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: cortex <command>

commands:
  init     wire the current repo into Cortex (.cortex.yml + .mcp.json)
  admin    manage orgs and tokens (needs CORTEX_DSN) — run 'cortex admin' for help
  license  vendor tooling: keygen / sign licenses — run 'cortex license' for help
  version  print version

init flags:
  --project   <name>   project name (default: repo directory name)
  --server    <url>    Core URL (default: http://localhost:8742)
  --token     <token>  bearer token (default: dev-token)
  --mcp-path  <path>   path to the built MCP entrypoint (default: mcp/dist/index.js)
  --force              overwrite .cortex.yml if it exists`)
}

type initFlags struct {
	project string
	server  string
	token   string
	mcpPath string
	force   bool
}

func parseInitFlags(args []string) (initFlags, error) {
	f := initFlags{
		server:  "http://localhost:8742",
		token:   "dev-token",
		mcpPath: "mcp/dist/index.js",
	}
	for i := 0; i < len(args); i++ {
		next := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("missing value for %s", args[i])
			}
			i++
			return args[i], nil
		}
		var err error
		switch args[i] {
		case "--project":
			f.project, err = next()
		case "--server":
			f.server, err = next()
		case "--token":
			f.token, err = next()
		case "--mcp-path":
			f.mcpPath, err = next()
		case "--force":
			f.force = true
		default:
			return f, fmt.Errorf("unknown flag %q", args[i])
		}
		if err != nil {
			return f, err
		}
	}
	return f, nil
}

func runInit(args []string) error {
	f, err := parseInitFlags(args)
	if err != nil {
		return err
	}

	root := repoRoot()
	if f.project == "" {
		f.project = filepath.Base(root)
	}

	if err := writeCortexYML(root, f); err != nil {
		return err
	}
	if err := mergeMCPJSON(root, f); err != nil {
		return err
	}

	fmt.Printf("✓ Cortex wired for project %q in %s\n\n", f.project, root)
	fmt.Println("Next:")
	fmt.Println("  1. Start the Core:   (cd core && go run ./cmd/server)")
	fmt.Println("  2. Build the MCP:    (cd mcp && npm install && npm run build)")
	fmt.Println("  3. Restart your agent so it picks up .mcp.json")
	return nil
}

// repoRoot returns the git top-level dir, falling back to the cwd.
func repoRoot() string {
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err == nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			return s
		}
	}
	cwd, _ := os.Getwd()
	return cwd
}

func writeCortexYML(root string, f initFlags) error {
	path := filepath.Join(root, ".cortex.yml")
	if _, err := os.Stat(path); err == nil && !f.force {
		fmt.Printf("• .cortex.yml exists, leaving as-is (use --force to overwrite)\n")
		return nil
	}
	content := fmt.Sprintf(`# Cortex — per-project config. CORTEX_TOKEN is read from the environment.
project: %s
server: %s
`, f.project, f.server)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return err
	}
	fmt.Printf("• wrote .cortex.yml\n")
	return nil
}

// mergeMCPJSON adds (or updates) the "cortex" server entry in .mcp.json while
// preserving any other servers and unrelated keys.
func mergeMCPJSON(root string, f initFlags) error {
	path := filepath.Join(root, ".mcp.json")

	doc := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("existing .mcp.json is not valid JSON: %w", err)
		}
	}

	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok {
		servers = map[string]any{}
	}
	servers["cortex"] = map[string]any{
		"command": "node",
		"args":    []any{f.mcpPath},
		"env": map[string]any{
			"CORTEX_SERVER":  f.server,
			"CORTEX_TOKEN":   f.token,
			"CORTEX_PROJECT": f.project,
		},
	}
	doc["mcpServers"] = servers

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	if err := os.WriteFile(path, out, 0o644); err != nil {
		return err
	}
	fmt.Printf("• merged cortex server into .mcp.json\n")
	return nil
}
