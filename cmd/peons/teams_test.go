package main

import (
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"peons/assets"
	"peons/internal/equip"
	"peons/internal/ipc"
	"peons/internal/mood"
	"peons/internal/prefs"
	"peons/internal/session"
	"peons/internal/team"
)

// teamApp : testApp avec les équipes, leur équipement et une fenêtre factice. Tirage des
// couleurs déterministe : la première libre (bois).
func teamApp(t *testing.T) *app {
	t.Helper()
	a := testApp(t, prefs.Prefs{})
	kit, err := equip.Load(assets.FS, a.char)
	if err != nil {
		t.Fatal(err)
	}
	a.ov, a.rng, a.cfg = &fakeOverlay{}, rand.New(rand.NewSource(1)), mood.DefaultConfig
	a.equip, a.teams = kit, team.New(func(int) int { return 0 })
	a.crowds = crowdsOf(a.char, kit)
	return a
}

func ids(a *app) []string {
	var out []string
	for _, v := range a.views {
		out = append(out, v.sess.ID)
	}
	return out
}

// hasTone : l'image contient-elle un des tons de la palette ?
func hasTone(img *image.NRGBA, p equip.Palette) bool {
	for i := 0; i < len(img.Pix); i += 4 {
		c := color.NRGBA{img.Pix[i], img.Pix[i+1], img.Pix[i+2], 255}
		if img.Pix[i+3] != 0 && slices.Contains(p[:], c) {
			return true
		}
	}
	return false
}

// Sans équipe, rien ne change ; une équipe regroupe ses membres sur l'île (le chef, puis
// ses ouvriers à sa droite) et écarte un peu les bonhommes ; quand son dernier membre est
// parti, l'île revient à l'ordre et à l'écart d'avant.
func TestTeamsGroupOnTheIsland(t *testing.T) {
	a := teamApp(t)
	t0 := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	for _, id := range []string{"a", "chef", "b", "w1", "c", "w2"} {
		a.store.Apply(session.Event{Session: id, Name: "Stop", Cwd: id}, t0)
	}
	a.update(t0)
	if got := ids(a); !slices.Equal(got, []string{"a", "chef", "b", "w1", "c", "w2"}) || a.crowd != a.crowds[0] {
		t.Fatalf("sans équipe : ordre %v, écart %d (attendu %d)", got, a.crowd.slot, a.crowds[0].slot)
	}
	w := a.W

	a.teams.Create("t", "chef")
	a.teams.Join("t", "w1")
	a.teams.Join("t", "w2")
	t1 := t0.Add(time.Second)
	a.update(t1)
	if got := ids(a); !slices.Equal(got, []string{"a", "chef", "w1", "w2", "b", "c"}) {
		t.Fatalf("avec l'équipe : ordre %v", got)
	}
	if a.crowd != a.crowds[1] || a.W < w || a.n != 6 {
		t.Fatalf("avec l'équipe : écart %d (attendu %d), fenêtre %d px (avant %d), %d emplacements", a.crowd.slot, a.crowds[1].slot, a.W, w, a.n)
	}

	// le chef part : ses ouvriers gardent leur équipe et leur place
	a.store.Apply(session.Event{Session: "chef", Name: "SessionEnd"}, t1)
	t2 := t1.Add(5 * time.Second) // désagrégation finie
	a.update(t1)
	a.update(t2)
	if tm, role, ok := a.teams.Of("w1"); !ok || role != team.Ouvrier || tm.Chief != "" {
		t.Fatal("les ouvriers restent en équipe quand le chef part")
	}
	if got := ids(a); !slices.Equal(got, []string{"a", "w1", "w2", "b", "c"}) {
		t.Fatalf("sans chef : ordre %v", got)
	}
	for _, id := range []string{"w1", "w2"} {
		a.store.Apply(session.Event{Session: id, Name: "SessionEnd"}, t2)
	}
	t3 := t2.Add(5 * time.Second)
	a.update(t2)
	a.update(t3)
	if len(a.teams.Teams()) != 0 || a.crowd != a.crowds[0] {
		t.Fatalf("équipe vide : %d équipes, écart %d (attendu %d)", len(a.teams.Teams()), a.crowd.slot, a.crowds[0].slot)
	}
	if got := ids(a); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("après l'équipe : ordre %v", got)
	}
}

// Seuls les membres portent l'équipement, à la couleur de leur équipe ; le chef qui mine
// a son casque (la lampe) ; un clawd hors équipe garde son apparence classique.
func TestOnlyMembersWearTheKit(t *testing.T) {
	a := teamApp(t)
	t0 := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	a.store.Apply(session.Event{Session: "solo", Name: "UserPromptSubmit"}, t0)
	a.store.Apply(session.Event{Session: "chef", Name: "UserPromptSubmit"}, t0)
	a.store.Apply(session.Event{Session: "w", Name: "Stop"}, t0)
	tm := a.teams.Create("t", "chef")
	a.teams.Join("t", "w")
	a.update(t0)
	pal := equip.Palettes[tm.Color]
	lamp := equip.Palette{{0xff, 0xfb, 0xe6, 255}, {0xff, 0xe9, 0x8a, 255}}
	for i, v := range a.views {
		art := artOf(a, i)
		switch v.sess.ID {
		case "solo":
			if hasTone(art, pal) || hasTone(art, lamp) {
				t.Error("le clawd hors équipe doit garder son apparence classique")
			}
		case "chef":
			if !hasTone(art, pal) || !hasTone(art, lamp) {
				t.Error("le chef qui mine : pioche et casque à la couleur de l'équipe")
			}
		case "w":
			if !hasTone(art, pal) || hasTone(art, lamp) {
				t.Error("l'ouvrier au repos : sa pioche, pas de casque")
			}
		}
	}
}

// Un membre qui part se désagrège avec son équipement, comme il était.
func TestLeavingMemberTurnsToDustWithItsKit(t *testing.T) {
	a := teamApp(t)
	t0 := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	for _, id := range []string{"chef", "w"} {
		a.store.Apply(session.Event{Session: id, Name: "Stop"}, t0)
	}
	a.teams.Create("t", "chef")
	a.teams.Join("t", "w")
	a.update(t0)
	before := artOf(a, 1)
	leave := t0.Add(time.Second)
	a.store.Apply(session.Event{Session: "w", Name: "SessionEnd"}, leave)
	a.update(leave)
	if v := a.views[1]; v.dying.IsZero() || v.sess.ID != "w" {
		t.Fatal("w devrait se désagréger à sa place")
	}
	if !equalPix(artOf(a, 1), before) {
		t.Error("la désagrégation doit montrer l'ouvrier avec sa pioche, tel qu'il était")
	}
	a.update(leave.Add(5 * time.Second)) // désagrégé
	if _, _, ok := a.teams.Of("w"); ok || len(a.views) != 1 {
		t.Error("désagrégé, w doit avoir quitté son équipe et sa place")
	}
}

// Ancienne reprise (SessionEnd sans raison, même processus) : l'héritier attend la fin de
// la désagrégation, puis reprend la place et le rôle dans l'équipe.
func TestHeirTakesTheTeamPlace(t *testing.T) {
	a := teamApp(t)
	base := time.Now()
	a.store.Apply(session.Event{Session: "chef", Name: "Stop"}, base)
	a.store.Apply(session.Event{Session: "w1", Name: "Stop"}, base)
	a.store.Apply(session.Event{Session: "solo", Name: "Stop"}, base)
	a.update(base) // première vérification des processus : le faux PID de w2 vient après
	a.store.Apply(session.Event{Session: "w2", Name: "UserPromptSubmit", PID: 42, Started: 7}, base)
	a.teams.Create("t", "chef")
	a.teams.Join("t", "w1")
	a.teams.Join("t", "w2")
	a.update(base.Add(10 * time.Millisecond))
	a.store.Apply(session.Event{Session: "w2", Name: "SessionEnd"}, base.Add(20*time.Millisecond))
	a.store.Apply(session.Event{Session: "w2b", Name: "SessionStart", PID: 42, Started: 7}, base.Add(50*time.Millisecond))
	a.update(base.Add(100 * time.Millisecond))
	a.update(base.Add(2700 * time.Millisecond)) // désagrégation finie, avant la vérification suivante des processus
	if _, role, ok := a.teams.Of("w2b"); !ok || role != team.Ouvrier {
		t.Fatal("l'héritier doit reprendre le rôle d'ouvrier")
	}
	if got := ids(a); !slices.Equal(got, []string{"chef", "w1", "w2b", "solo"}) {
		t.Fatalf("après l'héritage : %v", got)
	}
}

// /resume : la session qui prend la suite garde la place et le rôle dans l'équipe.
func TestResumeKeepsTheTeam(t *testing.T) {
	a := teamApp(t)
	t0 := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	a.store.Apply(session.Event{Session: "chef", Name: "Stop"}, t0)
	a.store.Apply(session.Event{Session: "w1", Name: "Stop"}, t0)
	a.teams.Create("t", "chef")
	a.teams.Join("t", "w1")
	a.update(t0)
	t1 := t0.Add(time.Second)
	// sans PID : la nouvelle session prolonge la seule qui attend sa suite
	a.store.Apply(session.Event{Session: "w1", Name: "SessionEnd", Reason: "resume"}, t1)
	a.store.Apply(session.Event{Session: "w1b", Name: "SessionStart", Source: "resume"}, t1)
	a.update(t1)
	a.update(t1.Add(10 * time.Second))
	if _, role, ok := a.teams.Of("w1b"); !ok || role != team.Ouvrier {
		t.Fatal("la suite d'un /resume doit rester ouvrière de l'équipe")
	}
	if got := ids(a); !slices.Equal(got, []string{"chef", "w1b"}) {
		t.Fatalf("après /resume : %v", got)
	}
}

// TestRenderTeamsScene compose hors écran la démo -teams (île comprise), avec le vrai
// placement, pour regarder le résultat : PEONS_TEAMS_PNG=<dossier> go test ./cmd/peons
// -run TestRenderTeamsScene. Deux images : la démo telle quelle, puis quelques secondes
// plus tard avec des durées courtes (ceux au repos se sont endormis).
func TestRenderTeamsScene(t *testing.T) {
	dir := os.Getenv("PEONS_TEAMS_PNG")
	if dir == "" {
		t.Skip("PEONS_TEAMS_PNG non défini")
	}
	t.Cleanup(removeDemoJournals)
	a := teamApp(t)
	t0 := time.Now()
	a.seedTeamsDemo(t0)
	a.update(t0)
	shot := func(name string, now time.Time) {
		a.update(now)
		u := a.ui
		w, h := a.W/u, a.H/u
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.NRGBA{0x9f, 0xc3, 0xdf, 0xff}), image.Point{}, draw.Src)
		f := a.frameFor(a.n)
		picks := make([]int, f.g.sections)
		for i := range picks {
			picks[i] = (i*7 + 3) % len(a.terr.Centers)
		}
		isl := a.terr.Build(picks)
		draw.Draw(img, isl.Bounds().Add(image.Pt(f.g.islandX, a.ground/u-a.terr.Feet)), isl, image.Point{}, draw.Over)
		for i := range a.views {
			for _, p := range a.layout(i, a.views[i]) {
				draw.Draw(img, p.img.Bounds().Add(p.at.Div(u)), p.img, image.Point{}, draw.Over)
			}
		}
		big := image.NewNRGBA(image.Rect(0, 0, w*4, h*4))
		for y := 0; y < h*4; y++ {
			for x := 0; x < w*4; x++ {
				big.SetNRGBA(x, y, img.NRGBAAt(x/4, y/4))
			}
		}
		out, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		if err := png.Encode(out, big); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s : %v, écart %d", name, ids(a), a.crowd.slot)
	}
	shot("equipes-demo.png", t0)
	// le premier chef s'arrête : endormi, il pose son casque au sol
	a.store.Apply(session.Event{Session: "chef-1", Name: "Stop"}, t0.Add(time.Second))
	a.cfg = mood.Config{HappyFor: time.Second, NeutralFor: time.Second, SadFor: time.Second, SleepFor: time.Hour, BenchFor: 20 * time.Second}
	shot("equipes-sommeil.png", t0.Add(5*time.Second))
	a.cfg.SleepFor = time.Second // puis le banc
	shot("equipes-banc.png", t0.Add(9*time.Second))
}

// Une session ouverte par Peons pour un chef (PEONS_TEAM) rejoint son équipe à son
// premier événement ; une équipe inconnue ne crée rien.
func TestWorkerJoinsFromItsEvent(t *testing.T) {
	a := teamApp(t)
	a.events = make(chan session.Event, 8)
	t0 := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	a.store.Apply(session.Event{Session: "chef", Name: "Stop"}, t0)
	a.teams.Create("t", "chef")
	for _, ev := range []session.Event{
		{Session: "w", Name: "SessionStart", Team: "t"},
		{Session: "x", Name: "SessionStart", Team: "inconnue"},
	} {
		a.events <- ev
	}
	a.drain(t0)
	if _, role, ok := a.teams.Of("w"); !ok || role != team.Ouvrier {
		t.Fatal("w doit avoir rejoint l'équipe t")
	}
	if _, _, ok := a.teams.Of("x"); ok || len(a.teams.Teams()) != 1 {
		t.Fatal("une équipe inconnue ne doit rien créer")
	}
}

// Le serveur MCP d'un chef interroge l'application par l'IPC : son processus Claude
// Code désigne sa session, qui devient chef (une seule fois) ; l'état de l'équipe
// donne chaque membre et ce qu'il fait.
func TestChiefQueries(t *testing.T) {
	a := teamApp(t)
	t0 := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	a.store.Apply(session.Event{Session: "chef", Name: "UserPromptSubmit", PID: 42, Started: 7}, t0)
	a.store.Apply(session.Event{Session: "w", Name: "PermissionRequest", Tool: "Bash"}, t0)
	ask := func(op string, pid uint32) (map[string]any, string) {
		r := a.handleQuery(ipc.Request{Op: op, PID: pid, Started: 7}, t0.Add(90*time.Second))
		var data map[string]any
		json.Unmarshal(r.Data, &data)
		return data, r.Err
	}
	if _, err := ask(opTeamCreate, 99); err == "" {
		t.Fatal("un processus inconnu ne doit pas pouvoir créer d'équipe")
	}
	if _, err := ask(opTeamStatus, 42); err == "" {
		t.Fatal("hors équipe, team.status doit refuser")
	}
	first, err := ask(opTeamCreate, 42)
	if err != "" || first["team"] == "" || first["chief"] != "chef" || first["color"] != "bois" {
		t.Fatalf("création : %v %q", first, err)
	}
	again, _ := ask(opTeamCreate, 42)
	if again["team"] != first["team"] || len(a.teams.Teams()) != 1 {
		t.Fatal("un chef qui redemande retrouve son équipe")
	}
	a.teams.Join(first["team"].(string), "w")
	st, err := ask(opTeamStatus, 42)
	if err != "" {
		t.Fatal(err)
	}
	members := st["members"].([]any)
	if len(members) != 2 {
		t.Fatalf("état : %v", st)
	}
	w := members[1].(map[string]any)
	if w["session"] != "w" || w["role"] != "ouvrier" || w["state"] != "attend l'utilisateur" || w["since"] != "1m30s" {
		t.Fatalf("ouvrier : %v", w)
	}
	if _, err := ask("rm -rf", 42); err == "" {
		t.Fatal("une opération inconnue doit être refusée")
	}
}

// Les équipes survivent à un redémarrage de Peons : sauvées à chaque changement,
// reprises au lancement ; un membre jamais revu est oublié après teamGrace.
func TestTeamsSurviveARestart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "teams.json")
	a := teamApp(t)
	a.teamsFile = file
	t0 := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	for _, id := range []string{"chef", "w1", "w2"} {
		a.store.Apply(session.Event{Session: id, Name: "Stop"}, t0)
	}
	tm := a.teams.Create("t", "chef")
	a.teams.Join("t", "w1")
	a.teams.Join("t", "w2")
	a.update(t0)
	if _, err := os.Stat(file); err != nil {
		t.Fatal("les équipes doivent être sauvées :", err)
	}

	b := teamApp(t) // relancé : aucune session vue encore
	b.teamsFile = file
	t1 := t0.Add(time.Minute)
	b.loadTeams(t1)
	b.store.Apply(session.Event{Session: "chef", Name: "Stop"}, t1)
	b.store.Apply(session.Event{Session: "w1", Name: "Stop"}, t1)
	b.update(t1)
	if got, role, ok := b.teams.Of("w2"); !ok || role != team.Ouvrier || got.Color != tm.Color {
		t.Fatal("w2, pas encore revu, garde sa place pendant la grâce")
	}
	if got := ids(b); !slices.Equal(got, []string{"chef", "w1"}) {
		t.Fatalf("après reprise : %v", got)
	}
	b.update(t1.Add(b.teamGrace()))
	if _, _, ok := b.teams.Of("w2"); ok {
		t.Fatal("jamais revu après la grâce, w2 doit être oublié")
	}
	if _, _, ok := b.teams.Of("w1"); !ok {
		t.Fatal("w1, revu, reste dans l'équipe")
	}
}

// La grâce des équipes est le délai « Part après » : réglée, ou « jamais ».
func TestTeamGraceFollowsExpire(t *testing.T) {
	file := filepath.Join(t.TempDir(), "teams.json")
	a := teamApp(t)
	a.teamsFile = file
	t0 := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	for _, id := range []string{"chef", "w1"} {
		a.store.Apply(session.Event{Session: id, Name: "Stop"}, t0)
	}
	a.teams.Create("t", "chef")
	a.teams.Join("t", "w1")
	a.update(t0)

	for _, c := range []struct {
		expire time.Duration
		after  time.Duration
		kept   bool
	}{
		{30 * time.Minute, 29 * time.Minute, true},
		{30 * time.Minute, 30 * time.Minute, false},
		{mood.Forever, 10000 * time.Hour, true},
	} {
		b := teamApp(t)
		b.store.Expire = c.expire
		t1 := t0.Add(time.Minute)
		b.teamsFile = file
		b.loadTeams(t1)
		b.teamsFile = "" // ne pas réécrire la sauvegarde d'un cas à l'autre
		b.store.Apply(session.Event{Session: "chef", Name: "Stop"}, t1.Add(c.after))
		b.update(t1.Add(c.after))
		if _, _, ok := b.teams.Of("w1"); ok != c.kept {
			t.Errorf("Part après %v, %v après la reprise : w1 gardé %v, attendu %v", c.expire, c.after, ok, c.kept)
		}
	}
}
