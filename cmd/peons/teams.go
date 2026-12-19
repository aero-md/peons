package main

// Les équipes côté application : qui en est (les sessions que Peons ouvre pour un chef
// portent PEONS_TEAM ; le chef lui-même passe par son serveur MCP, qui interroge
// l'application par l'IPC), et leur sauvegarde d'un lancement à l'autre.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"peons/internal/ipc"
	"peons/internal/mood"
	"peons/internal/session"
	"peons/internal/team"
)

// teamGrace : un membre retrouvé dans la sauvegarde mais jamais revu depuis le lancement
// est oublié après ce délai (sa session ne reviendra pas : redémarrage…). C'est celui des
// sessions (« Part après ») ; mood.Forever : jamais.
func (a *app) teamGrace() time.Duration { return a.store.ExpireDelay() }

const (
	// queryWait : le temps laissé à la boucle pour prendre puis traiter une requête ;
	// l'IPC coupe la connexion au bout de 2 s.
	queryWait = 700 * time.Millisecond
)

// query : une requête IPC confiée à la boucle, seule à toucher aux sessions et aux équipes.
type query struct {
	req   ipc.Request
	reply chan ipc.Reply
}

// answer est appelé par le serveur IPC, depuis sa goroutine : il confie la requête à la
// boucle, la réveille et attend sa réponse.
func (a *app) answer(req ipc.Request) ipc.Reply {
	q := query{req: req, reply: make(chan ipc.Reply, 1)}
	select {
	case a.queries <- q:
		wake()
	case <-time.After(queryWait):
		return ipc.Reply{Err: "peons est occupé, réessaie"}
	}
	select {
	case r := <-q.reply:
		return r
	case <-time.After(2 * queryWait):
		return ipc.Reply{Err: "peons ne répond pas"}
	}
}

// drainQueries répond aux requêtes arrivées depuis le dernier passage.
func (a *app) drainQueries(now time.Time) {
	for {
		select {
		case q := <-a.queries:
			q.reply <- a.handleQuery(q.req, now)
		default:
			return
		}
	}
}

// Les opérations de l'IPC.
const (
	opTeamCreate  = "team.create"  // l'appelant devient chef d'une nouvelle équipe (ou retrouve la sienne)
	opTeamStatus  = "team.status"  // l'équipe de l'appelant, membre par membre
	opTeamRecruit = "team.recruit" // le chef réserve un ouvrier : son nom et la valeur de PEONS_TEAM
)

// teamValue : la valeur de PEONS_TEAM d'un ouvrier, « équipe:nom » ; splitTeam la relit.
func teamValue(id, name string) string { return id + ":" + name }

func splitTeam(v string) (id, name string) {
	id, name, _ = strings.Cut(v, ":")
	return id, name
}

// workerName : le nom d'un ouvrier, celui qui sert à lui écrire (SendMessage) et que
// montre son terminal : la couleur et son numéro (or-2). Si une autre équipe a la même
// couleur (toutes prises, le cycle a repris), le début de l'identifiant les distingue.
func (a *app) workerName(t *team.Team, n int) string {
	for _, o := range a.teams.Teams() {
		if o != t && o.Color == t.Color {
			return fmt.Sprintf("%s-%s-%d", t.Color, t.ID[:min(4, len(t.ID))], n)
		}
	}
	return fmt.Sprintf("%s-%d", t.Color, n)
}

// recruitInfo : ce que le serveur MCP du chef doit savoir pour ouvrir un ouvrier.
type recruitInfo struct {
	teamInfo
	Name string `json:"name"` // --name de la session, et à qui écrire
	Env  string `json:"env"`  // valeur de PEONS_TEAM
}

func (a *app) handleQuery(req ipc.Request, now time.Time) ipc.Reply {
	if a.teams == nil {
		return ipc.Reply{Err: "les équipes ne sont pas disponibles"}
	}
	caller := a.caller(req)
	if caller == nil {
		return ipc.Reply{Err: "Peons ne connaît pas encore cette session de Claude Code (le hook du plugin est-il branché ?)"}
	}
	switch req.Op {
	case opTeamCreate:
		t, role, ok := a.teams.Of(caller.ID)
		if !ok || role != team.Chef {
			t = a.teams.Create(newTeamID(), caller.ID)
			if t == nil {
				return ipc.Reply{Err: "création de l'équipe impossible"}
			}
			a.syncTeams(now)
		}
		return reply(teamInfo{Team: t.ID, Color: t.Color.String(), Chief: t.Chief})
	case opTeamStatus:
		t, _, ok := a.teams.Of(caller.ID)
		if !ok {
			return ipc.Reply{Err: "cette session n'est dans aucune équipe"}
		}
		return reply(a.teamStatus(t, now))
	case opTeamRecruit:
		t, role, ok := a.teams.Of(caller.ID)
		if !ok || role != team.Chef {
			return ipc.Reply{Err: "seul un chef d'équipe recrute (team_create d'abord)"}
		}
		name := a.workerName(t, a.teams.Hire(t.ID))
		a.saveTeams()
		return reply(recruitInfo{teamInfo: teamInfo{Team: t.ID, Color: t.Color.String(), Chief: t.Chief}, Name: name, Env: teamValue(t.ID, name)})
	}
	return ipc.Reply{Err: "opération inconnue : " + req.Op}
}

// caller : la session de Claude Code dont le processus a posé la question (la plus
// récente s'il y en a plusieurs : après un /clear, l'ancienne attend encore sa suite).
func (a *app) caller(req ipc.Request) *session.Session {
	if req.PID == 0 {
		return nil
	}
	var found *session.Session
	for _, s := range a.store.Sessions() {
		if s.PID == req.PID && (req.Started == 0 || s.Started == req.Started) {
			found = s
		}
	}
	return found
}

func reply(v any) ipc.Reply {
	data, err := json.Marshal(v)
	if err != nil {
		return ipc.Reply{Err: err.Error()}
	}
	return ipc.Reply{Data: data}
}

func newTeamID() string {
	var b [6]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// teamInfo : une équipe, telle que le serveur MCP la montre au chef.
type teamInfo struct {
	Team  string `json:"team"`
	Color string `json:"color"`
	Chief string `json:"chief,omitempty"`
}

// memberStatus : où en est un membre, pour le chef.
type memberStatus struct {
	Session string `json:"session"`
	Role    string `json:"role"`           // chef, ouvrier
	Name    string `json:"name,omitempty"` // nom de l'ouvrier (à qui écrire)
	Title   string `json:"title,omitempty"`
	Project string `json:"project,omitempty"`
	State   string `json:"state"`           // voir stateName ; « pas encore vue » pour un membre restauré
	Since   string `json:"since,omitempty"` // depuis quand, arrondi à la seconde
	Tool    string `json:"tool,omitempty"`  // outil en cours
	Context int    `json:"context_pct,omitempty"`
}

type teamStatus struct {
	teamInfo
	Members []memberStatus `json:"members"`
}

func stateName(act mood.Activity) string {
	switch act {
	case mood.Working:
		return "travaille"
	case mood.Awaiting:
		return "attend l'utilisateur"
	case mood.Compacting:
		return "compacte son contexte"
	}
	return "inactif"
}

func (a *app) teamStatus(t *team.Team, now time.Time) teamStatus {
	st := teamStatus{teamInfo: teamInfo{Team: t.ID, Color: t.Color.String(), Chief: t.Chief}}
	byID := map[string]*session.Session{}
	for _, s := range a.store.Sessions() {
		byID[s.ID] = s
	}
	add := func(id, role string) {
		m := memberStatus{Session: id, Role: role, Name: a.workerNames[id], State: "pas encore vue"}
		if s := byID[id]; s != nil {
			snap := s.Snapshot(now)
			m.Title, m.Project, m.Tool = s.Title(), s.Project, s.Tool
			m.State, m.Since = stateName(snap.Activity), now.Sub(snap.Since).Round(time.Second).String()
			if u, ok := s.Context(); ok {
				m.Context = int(u.Fraction()*100 + 0.5)
			}
		}
		st.Members = append(st.Members, m)
	}
	if t.Chief != "" {
		add(t.Chief, "chef")
	}
	for _, id := range t.Members {
		add(id, "ouvrier")
	}
	return st
}

// joinFromEvent : une session ouverte par Peons pour un chef porte son équipe et son nom
// (PEONS_TEAM « équipe:nom », voir le hook) ; elle la rejoint à son premier événement.
// Le nom, non sauvé, revient avec chaque événement.
func (a *app) joinFromEvent(ev session.Event) {
	if a.teams == nil || ev.Team == "" || ev.Name == "SessionEnd" {
		return
	}
	id, name := splitTeam(ev.Team)
	if name != "" {
		if a.workerNames == nil {
			a.workerNames = map[string]string{}
		}
		a.workerNames[ev.Session] = name
	}
	if _, _, ok := a.teams.Of(ev.Session); ok {
		return
	}
	a.teams.Join(id, ev.Session) // équipe inconnue (dissoute) : il reste hors équipe
}

// teamsPath : la sauvegarde des équipes, à côté des réglages.
func teamsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "peons", "teams.json")
}

// loadTeams reprend les équipes du lancement précédent : leurs membres ont un délai de
// grâce (teamGrace) pour se remontrer.
func (a *app) loadTeams(now time.Time) {
	a.teamsLoaded = now
	if a.teamsFile == "" {
		return
	}
	data, err := os.ReadFile(a.teamsFile)
	if err != nil {
		return
	}
	var st team.State
	if json.Unmarshal(data, &st) == nil {
		a.teams.Restore(st)
	}
}

// saveTeams écrit les équipes (fichier temporaire + renommage, comme les réglages).
func (a *app) saveTeams() {
	if a.teamsFile == "" || a.teams == nil {
		return
	}
	data, err := json.Marshal(a.teams.State())
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(a.teamsFile), 0o700) != nil {
		return
	}
	tmp := a.teamsFile + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		os.Rename(tmp, a.teamsFile)
	}
}
