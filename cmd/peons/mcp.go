package main

// « peons mcp » : le serveur MCP du plugin (plugin/.mcp.json). Claude Code le lance dans
// chaque session, sur stdin/stdout (JSON-RPC, un message par ligne). Il donne au chef
// d'équipe ses outils : fonder l'équipe, voir où en sont ses ouvriers, en recruter. Il ne
// garde rien : il pose ses questions à l'application par l'IPC, en se présentant par le
// processus Claude Code dont il est l'enfant (c'est ainsi que l'application retrouve la
// session du chef). Les ouvriers recrutés s'ouvrent dans un onglet de Windows Terminal (à
// défaut une console), avec PEONS_TEAM : leur hook les rattache à l'équipe.

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unicode/utf16"

	"peons/internal/ipc"
	"peons/internal/proc"
)

const mcpMaxLine = 1 << 20

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcReply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// mcpTool : un outil tel que tools/list le décrit.
type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

var noArgs = map[string]any{"type": "object", "properties": map[string]any{}}

var mcpTools = []mcpTool{
	{
		Name: "team_create",
		Description: "Fait de cette session le chef d'une équipe Peons, ou retrouve son équipe si elle en a déjà une. " +
			"Rend la couleur de l'équipe (son matériau sur l'île de Peons) et son identifiant.",
		InputSchema: noArgs,
		Annotations: map[string]any{"idempotentHint": true},
	},
	{
		Name: "team_status",
		Description: "Où en est chaque membre de ton équipe : rôle, nom (à qui écrire avec SendMessage), titre, " +
			"ce qu'il fait (travaille, attend l'utilisateur, inactif, compacte) et depuis quand, contexte utilisé.",
		InputSchema: noArgs,
		Annotations: map[string]any{"readOnlyHint": true},
	},
	{
		Name: "team_recruit",
		Description: "Recrute un ouvrier : ouvre une nouvelle session Claude Code dans un onglet de terminal, avec la tâche " +
			"donnée comme premier message. Rend son nom : écris-lui avec SendMessage. Chaque ouvrier coûte une session " +
			"complète : une tâche par ouvrier, assez grosse pour valoir le coup et indépendante des autres.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task": map[string]any{"type": "string", "description": "La tâche de l'ouvrier, complète et autonome : il ne voit pas ta conversation."},
				"cwd":  map[string]any{"type": "string", "description": "Dossier de travail (chemin absolu) ; par défaut, celui du projet."},
			},
			"required": []string{"task"},
		},
	},
}

const mcpInstructions = "Outils d'équipe de Peons (un clawd par session Claude Code). Ils ne servent qu'à une session " +
	"devenue chef d'équipe avec /peons:crew : team_create, puis team_recruit pour chaque tâche, team_status pour suivre, " +
	"et SendMessage pour parler aux ouvriers par leur nom. Ne les utilise pas sans qu'on te l'ait demandé."

// runMCP sert les requêtes de Claude Code jusqu'à la fermeture de stdin.
func runMCP() {
	serveMCP(os.Stdin, os.Stdout, mcpCaller())
}

// mcpCaller : le processus Claude Code de la session (le parent, ou un ancêtre).
func mcpCaller() ipc.Request {
	pid, started, _ := proc.FindClaude()
	return ipc.Request{PID: pid, Started: started}
}

func serveMCP(in io.Reader, out io.Writer, who ipc.Request) {
	r := bufio.NewReaderSize(in, 64<<10)
	enc := json.NewEncoder(out)
	for {
		line, err := readLine(r)
		if err != nil {
			return
		}
		var m rpcMsg
		if json.Unmarshal(line, &m) != nil {
			enc.Encode(rpcReply{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "JSON illisible"}})
			continue
		}
		if len(m.ID) == 0 { // notification (initialized, cancelled…) : pas de réponse
			continue
		}
		res, rerr := handleMCP(m, who)
		enc.Encode(rpcReply{JSONRPC: "2.0", ID: m.ID, Result: res, Error: rerr})
	}
}

// readLine lit une ligne (sans sa fin), en refusant celles qui dépassent mcpMaxLine.
func readLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		chunk, more, err := r.ReadLine()
		if err != nil {
			return nil, err
		}
		line = append(line, chunk...)
		if len(line) > mcpMaxLine {
			return nil, errors.New("ligne trop longue")
		}
		if !more {
			return line, nil
		}
	}
}

func handleMCP(m rpcMsg, who ipc.Request) (any, *rpcError) {
	switch m.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(m.Params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-06-18"
		}
		return map[string]any{
			"protocolVersion": p.ProtocolVersion, // rien d'avancé : on parle la version du client
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "peons", "version": "1"},
			"instructions":    mcpInstructions,
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": mcpTools}, nil
	case "tools/call":
		var p struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if json.Unmarshal(m.Params, &p) != nil {
			return nil, &rpcError{-32602, "paramètres illisibles"}
		}
		text, err := callTool(p.Name, p.Arguments, who)
		if err != nil {
			return toolResult(err.Error(), true), nil
		}
		return toolResult(text, false), nil
	}
	return nil, &rpcError{-32601, "méthode inconnue : " + m.Method}
}

func toolResult(text string, isErr bool) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isErr}
}

// ask : une question à l'application, au nom de la session.
var ask = func(op string, who ipc.Request) (json.RawMessage, error) {
	if who.PID == 0 {
		return nil, errors.New("processus Claude Code introuvable : ce serveur doit être lancé par Claude Code")
	}
	who.Op = op
	r, err := ipc.Ask(who)
	if err != nil {
		return nil, fmt.Errorf("Peons ne répond pas (l'application tourne-t-elle ? le hook la lance au premier événement) : %w", err)
	}
	if r.Err != "" {
		return nil, errors.New(r.Err)
	}
	return r.Data, nil
}

func callTool(name string, args map[string]string, who ipc.Request) (string, error) {
	switch name {
	case "team_create":
		data, err := ask(opTeamCreate, who)
		if err != nil {
			return "", err
		}
		var t teamInfo
		json.Unmarshal(data, &t)
		return fmt.Sprintf("Tu es chef de l'équipe %s (identifiant %s). Sur l'île de Peons, ton clawd porte le casque, "+
			"tes ouvriers la pioche de %s. Recrute avec team_recruit, suis avec team_status.", t.Color, t.Team, t.Color), nil
	case "team_status":
		data, err := ask(opTeamStatus, who)
		if err != nil {
			return "", err
		}
		var st teamStatus
		if err := json.Unmarshal(data, &st); err != nil {
			return "", err
		}
		return formatStatus(st), nil
	case "team_recruit":
		task := strings.TrimSpace(args["task"])
		if task == "" {
			return "", errors.New("task est vide : donne la tâche complète de l'ouvrier")
		}
		dir := args["cwd"]
		if dir == "" {
			dir = os.Getenv("CLAUDE_PROJECT_DIR")
		}
		if dir == "" {
			dir, _ = os.Getwd()
		}
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return "", fmt.Errorf("dossier de travail introuvable : %q", dir)
		}
		data, err := ask(opTeamRecruit, who)
		if err != nil {
			return "", err
		}
		var r recruitInfo
		if err := json.Unmarshal(data, &r); err != nil {
			return "", err
		}
		how, err := launchWorker(dir, r.Name, r.Env, task)
		if err != nil {
			return "", fmt.Errorf("ouverture de l'ouvrier %s impossible : %w", r.Name, err)
		}
		return fmt.Sprintf("Ouvrier %s recruté (%s, dossier %s). Il démarre avec sa tâche ; écris-lui avec SendMessage "+
			"(destinataire %s) et suis-le avec team_status. S'il n'apparaît pas dans team_status d'ici une minute, "+
			"le terminal n'a pas pu lancer « claude » : préviens l'utilisateur.", r.Name, how, dir, r.Name), nil
	}
	return "", fmt.Errorf("outil inconnu : %s", name)
}

func formatStatus(st teamStatus) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Équipe %s (%s), %d membre(s) :\n", st.Color, st.Team, len(st.Members))
	for _, m := range st.Members {
		who := m.Role
		if m.Name != "" {
			who += " " + m.Name
		}
		fmt.Fprintf(&b, "- %s : %s", who, m.State)
		if m.Since != "" {
			fmt.Fprintf(&b, " depuis %s", m.Since)
		}
		if m.Tool != "" {
			fmt.Fprintf(&b, " (outil %s)", m.Tool)
		}
		if m.Title != "" {
			fmt.Fprintf(&b, " — « %s »", m.Title)
		}
		if m.Context > 0 {
			fmt.Fprintf(&b, ", contexte %d %%", m.Context)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// psQuote : une chaîne PowerShell entre apostrophes (rien n'y est interprété).
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// workerScript : ce que lance l'onglet de l'ouvrier. PEONS_TEAM est posé dans le shell :
// un onglet ouvert dans une fenêtre de Windows Terminal existante n'hérite pas de notre
// environnement. La tâche passe telle quelle, quels que soient ses caractères.
func workerScript(name, env, task string) string {
	return fmt.Sprintf("$env:%s = %s; claude --name %s %s", teamEnv, psQuote(env), psQuote(name), psQuote(task))
}

// encodedCommand : le script pour powershell -EncodedCommand (UTF-16LE en base64) : ni
// guillemets ni points-virgules (séparateurs de Windows Terminal) sur la ligne de commande.
func encodedCommand(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// launchWorker ouvre l'ouvrier : un onglet de Windows Terminal, sinon une console.
// Rend comment il a été ouvert.
var launchWorker = func(dir, name, env, task string) (string, error) {
	enc := encodedCommand(workerScript(name, env, task))
	if wt, err := exec.LookPath("wt.exe"); err == nil {
		cmd := exec.Command(wt, "-w", "0", "new-tab", "--title", name, "-d", dir,
			"powershell.exe", "-NoLogo", "-NoExit", "-EncodedCommand", enc)
		if err := cmd.Start(); err == nil {
			go cmd.Wait()
			return "onglet de Windows Terminal", nil
		}
	}
	// start veut le titre entre guillemets : la ligne de commande est écrite à la main
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: fmt.Sprintf(`cmd.exe /c start "%s" /d "%s" powershell.exe -NoLogo -NoExit -EncodedCommand %s`, name, dir, enc)}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	go cmd.Wait()
	return "console", nil
}
