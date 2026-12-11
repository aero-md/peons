package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"peons/internal/ipc"
	"peons/internal/session"
	"peons/internal/team"
)

// mcpSession joue une suite de messages (un par ligne) et rend les réponses, par id.
func mcpSession(t *testing.T, who ipc.Request, msgs ...string) map[string]map[string]any {
	t.Helper()
	var out bytes.Buffer
	serveMCP(strings.NewReader(strings.Join(msgs, "\n")+"\n"), &out, who)
	got := map[string]map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var r map[string]any
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("réponse illisible %q : %v", line, err)
		}
		id, _ := json.Marshal(r["id"])
		got[string(id)] = r
	}
	return got
}

func resultText(t *testing.T, r map[string]any) (string, bool) {
	t.Helper()
	res, ok := r["result"].(map[string]any)
	if !ok {
		t.Fatalf("pas de résultat : %v", r)
	}
	content := res["content"].([]any)
	return content[0].(map[string]any)["text"].(string), res["isError"] == true
}

// La poignée de main MCP, la liste des outils et une méthode inconnue ; une
// notification ne reçoit pas de réponse.
func TestMCPHandshake(t *testing.T) {
	got := mcpSession(t, ipc.Request{PID: 1},
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"claude-code"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":"x","method":"resources/list"}`,
		`pas du json`,
	)
	if len(got) != 4 { // 1, 2, "x" et l'erreur de syntaxe (id null)
		t.Fatalf("%d réponses : %v", len(got), got)
	}
	init := got["1"]["result"].(map[string]any)
	if init["protocolVersion"] != "2025-06-18" || init["capabilities"].(map[string]any)["tools"] == nil {
		t.Fatalf("initialize : %v", init)
	}
	var names []string
	for _, tl := range got["2"]["result"].(map[string]any)["tools"].([]any) {
		names = append(names, tl.(map[string]any)["name"].(string))
	}
	if strings.Join(names, ",") != "team_create,team_status,team_recruit" {
		t.Fatalf("outils : %v", names)
	}
	if got[`"x"`]["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Fatalf("méthode inconnue : %v", got[`"x"`])
	}
	if got["null"]["error"].(map[string]any)["code"].(float64) != -32700 {
		t.Fatalf("JSON illisible : %v", got["null"])
	}
}

// De bout en bout : le serveur MCP pose ses questions à une application par la vraie
// socket ; team_recruit ouvre l'ouvrier avec son nom, PEONS_TEAM et la tâche.
func TestMCPToolsThroughIPC(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir) // la socket de test
	t.Setenv("LocalAppData", dir)
	t.Setenv("CLAUDE_PROJECT_DIR", dir)
	a := teamApp(t)
	t0 := time.Now()
	a.store.Apply(session.Event{Session: "chef", Name: "UserPromptSubmit", PID: 42, Started: 7}, t0)
	srv, err := ipc.ListenWith(func(session.Event) {}, func(r ipc.Request) ipc.Reply { return a.handleQuery(r, time.Now()) })
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	type launch struct{ dir, name, env, task string }
	var launched []launch
	old := launchWorker
	launchWorker = func(dir, name, env, task string) (string, error) {
		launched = append(launched, launch{dir, name, env, task})
		return "test", nil
	}
	defer func() { launchWorker = old }()

	call := func(id int, tool, args string) string {
		got := mcpSession(t, ipc.Request{PID: 42, Started: 7},
			`{"jsonrpc":"2.0","id":`+string(rune('0'+id))+`,"method":"tools/call","params":{"name":"`+tool+`","arguments":`+args+`}}`)
		text, isErr := resultText(t, got[string(rune('0'+id))])
		if isErr {
			t.Fatalf("%s : erreur %q", tool, text)
		}
		return text
	}
	if text := call(1, "team_create", `{}`); !strings.Contains(text, "chef de l'équipe bois") {
		t.Fatalf("team_create : %q", text)
	}
	text := call(2, "team_recruit", `{"task":"Écris les tests de l'API ; n'oublie pas l'apostrophe d'"}`)
	if len(launched) != 1 || !strings.Contains(text, "bois-1") {
		t.Fatalf("team_recruit : %q, lancés %v", text, launched)
	}
	l := launched[0]
	tm := a.teams.Teams()[0]
	if l.dir != dir || l.name != "bois-1" || l.env != tm.ID+":bois-1" || !strings.HasPrefix(l.task, "Écris les tests") {
		t.Fatalf("lancement : %+v", l)
	}
	// l'ouvrier démarre : son hook porte PEONS_TEAM, il rejoint l'équipe sous son nom
	a.store.Apply(session.Event{Session: "w", Name: "SessionStart", Team: l.env}, t0)
	a.joinFromEvent(session.Event{Session: "w", Name: "SessionStart", Team: l.env})
	if status := call(3, "team_status", `{}`); !strings.Contains(status, "ouvrier bois-1 : inactif") || !strings.Contains(status, "chef : travaille") {
		t.Fatalf("team_status : %q", status)
	}
	// une session hors équipe ne peut pas recruter
	a.store.Apply(session.Event{Session: "autre", Name: "Stop", PID: 43, Started: 7}, t0)
	got := mcpSession(t, ipc.Request{PID: 43, Started: 7}, `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"team_recruit","arguments":{"task":"x"}}}`)
	if _, isErr := resultText(t, got["9"]); !isErr || len(launched) != 1 {
		t.Fatal("une session hors équipe ne doit pas recruter")
	}
}

// Sans application qui écoute, l'outil répond par une erreur claire, sans attendre.
func TestMCPWithoutApp(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	start := time.Now()
	got := mcpSession(t, ipc.Request{PID: 42}, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"team_status","arguments":{}}}`)
	text, isErr := resultText(t, got["1"])
	if !isErr || !strings.Contains(text, "Peons ne répond pas") || time.Since(start) > 2*time.Second {
		t.Fatalf("sans application : %q (%v)", text, time.Since(start))
	}
}

// Le script de l'onglet garde la tâche telle quelle (apostrophes, guillemets, ; & |) et
// passe en base64 UTF-16LE, comme l'attend powershell -EncodedCommand.
func TestWorkerScript(t *testing.T) {
	task := `Corrige "l'API" ; puis lance a && b | c`
	s := workerScript("or-2", "abc:or-2", task)
	want := `$env:PEONS_TEAM = 'abc:or-2'; claude --name 'or-2' 'Corrige "l''API" ; puis lance a && b | c'`
	if s != want {
		t.Fatalf("script :\n%s\nattendu :\n%s", s, want)
	}
	raw, err := base64.StdEncoding.DecodeString(encodedCommand(s))
	if err != nil || len(raw)%2 != 0 {
		t.Fatal(err)
	}
	u := make([]uint16, len(raw)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(raw[2*i:])
	}
	if string(utf16.Decode(u)) != s {
		t.Fatal("encodedCommand ne redonne pas le script")
	}
	if strings.ContainsAny(encodedCommand(s), `;"' `) {
		t.Fatal("la commande encodée ne doit contenir ni ; ni guillemets ni espaces")
	}
}

// Les noms d'ouvriers : couleur-numéro, distingués par l'équipe si une autre partage la couleur.
func TestWorkerNames(t *testing.T) {
	a := teamApp(t)
	t1 := a.teams.CreateWith("aaaa1111", "c1", team.Or)
	if n := a.workerName(t1, 3); n != "or-3" {
		t.Fatalf("nom %q", n)
	}
	a.teams.CreateWith("bbbb2222", "c2", team.Or)
	if n := a.workerName(t1, 3); n != "or-aaaa-3" {
		t.Fatalf("couleur partagée : %q", n)
	}
	if id, name := splitTeam("aaaa1111:or-3"); id != "aaaa1111" || name != "or-3" {
		t.Fatal("splitTeam")
	}
	if id, name := splitTeam("aaaa1111"); id != "aaaa1111" || name != "" {
		t.Fatal("splitTeam sans nom")
	}
}
