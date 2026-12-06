package main

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// plugin/hooks/hooks.json est la source des événements écoutés : chacun doit
// appeler « peons.exe hook », et ceux où le hook cherche le processus Claude Code
// (capturesProcess) doivent y figurer.
func TestPluginHooks(t *testing.T) {
	data, err := os.ReadFile("../../plugin/hooks/hooks.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Args []string `json:"args"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	for name, entries := range file.Hooks {
		calls := false
		for _, e := range entries {
			for _, h := range e.Hooks {
				calls = calls || slices.Contains(h.Args, "hook") || slices.ContainsFunc(h.Args, func(a string) bool { return strings.HasSuffix(a, "/bin/hook.cmd") }) // SessionStart passe par hook.cmd, qui lance « peons.exe hook »
			}
		}
		if !calls {
			t.Errorf("%s : aucun hook n'appelle « peons.exe hook »", name)
		}
	}
	for name := range capturesProcess {
		if _, ok := file.Hooks[name]; !ok {
			t.Errorf("%s : absent de hooks.json", name)
		}
	}
}

// plugin/.mcp.json lance « peons.exe mcp » (là où fetch.cmd l'installe), et le skill
// /peons:crew autorise des outils qui existent sous le nom que leur donne Claude Code
// (mcp__plugin_<plugin>_<serveur>__<outil>).
func TestPluginMCP(t *testing.T) {
	data, err := os.ReadFile("../../plugin/.mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Servers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	srv, ok := file.Servers["peons"]
	if !ok || srv.Command != "${LOCALAPPDATA}/peons/peons.exe" || !slices.Equal(srv.Args, []string{"mcp"}) {
		t.Fatalf("serveur MCP : %+v", file.Servers)
	}
	skill, err := os.ReadFile("../../plugin/skills/crew/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "mcp__plugin_peons_peons__"
	var allowed []string
	for _, line := range strings.Split(string(skill), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "allowed-tools:"); ok {
			allowed = strings.Fields(rest)
		}
	}
	if len(allowed) == 0 {
		t.Fatal("le skill chef n'autorise aucun outil")
	}
	for _, a := range allowed {
		name, ok := strings.CutPrefix(a, prefix)
		if !ok || !slices.ContainsFunc(mcpTools, func(t mcpTool) bool { return t.Name == name }) {
			t.Errorf("allowed-tools : %q n'est pas un outil du serveur MCP de Peons", a)
		}
	}
	if slices.Contains(allowed, prefix+"team_recruit") {
		t.Error("recruter ouvre une session complète : l'utilisateur doit l'autoriser à chaque fois")
	}
	for _, tl := range mcpTools {
		if !strings.Contains(string(skill), "`"+tl.Name+"`") {
			t.Errorf("le skill chef ne parle pas de l'outil %s", tl.Name)
		}
	}
}
