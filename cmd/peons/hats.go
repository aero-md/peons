package main

// Les chapeaux côté application : celui de chaque session, choisi dans le menu du clic
// droit (menu.go), gardé au /resume et au /clear (même processus, comme l'équipe), et
// sauvé d'un lancement à l'autre dans hats.json, à côté de teams.json. Le chapeau d'un
// chef reste retenu sous son casque : il revient quand l'équipe n'est plus.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"peons/internal/equip"
	"peons/internal/team"
)

// Le chapeau automatique (réglage « Chapeau automatique », prefs.AutoHat) : chaque
// nouvelle session en reçoit un, tiré au hasard parmi ceux qu'aucune session ne porte ;
// tous pris, on reprend le cycle dans l'ordre où ils ont été attribués (le moins porté,
// puis celui dont l'attribution la plus ancienne encore portée est la plus vieille). Les
// clawd déjà là quand on l'active restent nus ; un « Aucun » choisi à la main tient ; le
// désactiver laisse les chapeaux en place. Les ouvriers recrutés par un chef n'en reçoivent
// pas (16/12/2026) : seulement à la main. Une session explicitement nue est notée avec un
// chapeau vide (hats[id] == ""), pour ne pas en recevoir un plus tard.

// hatsEnabled : les chapeaux choisis à la main ou automatiques. Activés le 16/12/2026 avec
// leurs variantes de minage (désactivés en v0.1.13). À false : ni « Chapeau » dans le menu
// du clic droit, ni case « Chapeau automatique » dans les réglages, ni chapeau attribué
// ou dessiné (une sauvegarde hats.json est gardée telle quelle) ; le casque du chef n'en
// dépend pas, et les démos -hats et -hat les réactivent.
var hatsEnabled = true

// hatsFileState : le contenu de hats.json.
type hatsFileState struct {
	Hats map[string]string `json:"hats"`          // session → identifiant du chapeau ; vide : nue exprès
	Seq  map[string]int64  `json:"seq,omitempty"` // session → rang de l'attribution de son chapeau
	Next int64             `json:"next,omitempty"`
}

// hatsPath : la sauvegarde des chapeaux, à côté des réglages.
func hatsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "peons", "hats.json")
}

// loadHats reprend les chapeaux du lancement précédent : leurs sessions ont le même délai
// de grâce que les membres d'équipe (teamGrace) pour se remontrer.
func (a *app) loadHats() {
	if a.hatsFile == "" {
		return
	}
	data, err := os.ReadFile(a.hatsFile)
	if err != nil {
		return
	}
	var st hatsFileState
	if json.Unmarshal(data, &st) == nil {
		for id, h := range st.Hats {
			if h == "" || a.knownHat(h) {
				a.hatOf()[id] = h
				if s, ok := st.Seq[id]; ok && h != "" {
					a.seqOf()[id] = s
				}
			}
		}
		a.hatNext = st.Next
	}
}

// saveHats écrit les chapeaux (fichier temporaire + renommage, comme les équipes).
func (a *app) saveHats() {
	if a.hatsFile == "" {
		return
	}
	data, err := json.Marshal(hatsFileState{Hats: a.hats, Seq: a.hatSeq, Next: a.hatNext})
	if err != nil || os.MkdirAll(filepath.Dir(a.hatsFile), 0o700) != nil {
		return
	}
	tmp := a.hatsFile + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		os.Rename(tmp, a.hatsFile)
	}
}

func (a *app) hatOf() map[string]string {
	if a.hats == nil {
		a.hats = map[string]string{}
	}
	return a.hats
}

// knownHat : un chapeau qu'on peut choisir à la main (pas le casque, pas un inconnu).
func (a *app) knownHat(id string) bool {
	if a.equip == nil {
		return false
	}
	h := a.equip.Hat(id)
	return h != nil && h.Manual
}

func (a *app) seqOf() map[string]int64 {
	if a.hatSeq == nil {
		a.hatSeq = map[string]int64{}
	}
	return a.hatSeq
}

// setHat donne un chapeau à une session ; vide : elle n'en a plus, exprès (le chapeau
// automatique ne lui en remettra pas).
func (a *app) setHat(session, hat string) {
	if cur, ok := a.hatOf()[session]; hat != "" && !a.knownHat(hat) || ok && cur == hat {
		return
	}
	a.hats[session] = hat
	if hat == "" {
		delete(a.hatSeq, session)
	} else {
		a.hatNext++
		a.seqOf()[session] = a.hatNext
	}
	a.saveHats()
	a.dirty = true
	a.syncCrowd()
}

// relayHat : la session to prend la suite de from dans le même processus (/resume,
// /clear) ; elle garde son chapeau (ou sa nudité choisie), et son rang d'attribution.
func (a *app) relayHat(from, to string) {
	h, ok := a.hats[from]
	if !ok || from == to {
		return
	}
	delete(a.hats, from)
	a.hats[to] = h
	if s, ok := a.hatSeq[from]; ok {
		delete(a.hatSeq, from)
		a.hatSeq[to] = s
	}
	a.saveHats()
}

// setAutoHat règle le chapeau automatique. À l'activation, les clawd déjà là sans chapeau
// sont notés nus : seuls les suivants en recevront un.
func (a *app) setAutoHat(on bool) {
	a.prefs.AutoHat = on
	a.savePrefs()
	if !on {
		return
	}
	changed := false
	for _, v := range a.views {
		if _, ok := a.hatOf()[v.sess.ID]; !ok {
			a.hats[v.sess.ID] = ""
			changed = true
		}
	}
	if changed {
		a.saveHats()
	}
}

// autoHat : une nouvelle session arrive. Chapeau automatique actif, et rien de décidé
// pour elle (ni chapeau, ni « Aucun ») : elle en reçoit un (pickHat). Sauf un ouvrier
// recruté par un chef (il a rejoint son équipe à son premier événement, avant d'arriver
// ici) : il est noté nu, comme un « Aucun », et le reste même hors équipe ; on peut
// toujours lui en donner un à la main.
func (a *app) autoHat(session string) {
	if !hatsEnabled || !a.prefs.AutoHat || a.equip == nil {
		return
	}
	if _, ok := a.hatOf()[session]; ok {
		return
	}
	if a.teams != nil {
		if _, role, ok := a.teams.Of(session); ok && role == team.Ouvrier {
			a.setHat(session, "")
			return
		}
	}
	if h := a.pickHat(); h != "" {
		a.setHat(session, h)
	}
}

// pickHat : un chapeau qu'aucune session ne porte, au hasard ; tous pris, le moins porté,
// à égalité celui qui a été attribué le premier (le cycle reprend dans l'ordre).
func (a *app) pickHat() string {
	hats := a.equip.Hats()
	if len(hats) == 0 {
		return ""
	}
	count, first := map[string]int{}, map[string]int64{}
	for id, h := range a.hats {
		if h == "" {
			continue
		}
		count[h]++
		if s, ok := a.hatSeq[id]; ok {
			if f, seen := first[h]; !seen || s < f {
				first[h] = s
			}
		}
	}
	var free []string
	for _, h := range hats {
		if count[h.ID] == 0 {
			free = append(free, h.ID)
		}
	}
	if len(free) > 0 {
		if a.rng == nil {
			return free[0]
		}
		return free[a.rng.Intn(len(free))]
	}
	best := hats[0].ID
	for _, h := range hats[1:] {
		c, b := count[h.ID], count[best]
		if c < b || c == b && first[h.ID] < first[best] {
			best = h.ID
		}
	}
	return best
}

// forgetHats oublie le chapeau des sessions parties, une fois leur bonhomme désagrégé
// (alive : les sessions du Store et les bonhommes encore à l'écran), et de celles
// reprises de la sauvegarde mais jamais revues dans le délai de grâce.
func (a *app) forgetHats(now time.Time, alive map[string]bool) {
	if a.hatSeen == nil {
		a.hatSeen = map[string]bool{}
	}
	changed := false
	for id := range a.hats {
		switch {
		case alive[id]:
			a.hatSeen[id] = true
		case a.hatSeen[id] || now.Sub(a.teamsLoaded) >= a.teamGrace():
			delete(a.hats, id)
			delete(a.hatSeq, id)
			delete(a.hatSeen, id)
			changed = true
		}
	}
	if changed {
		a.saveHats()
	}
}

// outfit : ce que porte le bonhomme d'une session (équipe, rôle, chapeau).
func (a *app) outfit(session string) equip.Outfit {
	var o equip.Outfit
	if hatsEnabled {
		o.Hat = a.hats[session]
	}
	if a.teams != nil {
		if t, role, ok := a.teams.Of(session); ok {
			o.InTeam, o.Team, o.Chief = true, t.Color, role == team.Chef
		}
	}
	return o
}

// wearsHat : un bonhomme à l'écran a un chapeau (choisi à la main).
func (a *app) wearsHat() bool {
	if !hatsEnabled {
		return false
	}
	for _, v := range a.views {
		if a.hats[v.sess.ID] != "" {
			return true
		}
	}
	return false
}

// syncCrowd prend l'écart qui convient à l'équipement porté : tant qu'une équipe existe,
// les pioches et les casques ; tant qu'un bonhomme a un chapeau, les chapeaux. Sans rien,
// l'écart classique.
func (a *app) syncCrowd() {
	teams := a.teams != nil && len(a.teams.Teams()) > 0
	want := a.crowds[crowdKey(teams, a.wearsHat())]
	if want != a.crowd && want.slot > 0 {
		a.crowd = want
		a.n = -1 // même nombre d'emplacements, autre écart : la fenêtre se refait
		a.resize(a.slots())
	}
}

// crowdKey : l'indice de a.crowds (0 : rien, 1 : équipes, 2 : chapeaux, 3 : les deux).
func crowdKey(teams, hats bool) int {
	k := 0
	if teams {
		k |= 1
	}
	if hats {
		k |= 2
	}
	return k
}
