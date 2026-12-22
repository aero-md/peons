// Package team tient les équipes : un chef, lancé par la commande de chef d'équipe, et
// les ouvriers que Peons ouvre pour lui. Par défaut aucune session n'est en équipe et
// les clawd gardent leur apparence classique ; seuls les membres d'une équipe prennent
// la couleur (le matériau) de leur équipe.
//
// Règles (décidées le 05/12/2026) :
//   - la couleur d'une nouvelle équipe est tirée au hasard parmi celles qui ne sont pas
//     prises ; la couleur de la pioche par défaut (le diamant, sauf réglage « Pioche par
//     défaut », 22/12/2026 : voir SetDefault) n'est donnée que quand les cinq autres sont
//     prises, pour ne pas confondre une équipe avec des clawd hors équipe ;
//   - quand toutes sont prises, on reprend le cycle dans l'ordre de création des équipes :
//     la 7e prend la couleur de la plus ancienne, la 8e celle de la suivante… ;
//   - une équipe vit jusqu'au départ de son dernier membre, chef compris : les ouvriers
//     gardent leur couleur même si le chef part avant eux ;
//   - sur l'île, une équipe est un bloc : le chef, puis ses ouvriers à sa droite.
package team

import (
	"math/rand/v2"
	"slices"
)

// Color est le matériau d'une équipe.
type Color int

const (
	Bois Color = iota
	Cuivre
	Fer
	Or
	Netherite
	Diamant // la pioche classique, turquoise : la pioche par défaut, sauf réglage
	numColors
)

// Valid : c est l'une des couleurs.
func (c Color) Valid() bool { return c >= 0 && c < numColors }

var colorNames = [numColors]string{"bois", "cuivre", "fer", "or", "netherite", "diamant"}

func (c Color) String() string {
	if c < 0 || c >= numColors {
		return "?"
	}
	return colorNames[c]
}

// ParseColor lit un nom de couleur (« or », « diamant »…).
func ParseColor(name string) (Color, bool) {
	for c, n := range colorNames {
		if n == name {
			return Color(c), true
		}
	}
	return 0, false
}

// Role : chef ou ouvrier.
type Role int

const (
	Ouvrier Role = iota
	Chef
)

// Team est une équipe vivante.
type Team struct {
	ID      string   `json:"id"`
	Color   Color    `json:"color"`
	Chief   string   `json:"chief,omitempty"`   // session du chef, vide une fois qu'il est parti
	Members []string `json:"members,omitempty"` // sessions des ouvriers, dans l'ordre d'arrivée
	Hired   int      `json:"hired,omitempty"`   // ouvriers recrutés jusqu'ici (voir Hire)
}

// Hire compte un ouvrier de plus recruté par l'équipe id et rend son numéro (1, 2…),
// qui ne revient jamais, même après un départ : de quoi nommer chaque ouvrier. 0 :
// équipe inconnue.
func (r *Registry) Hire(id string) int {
	t := r.byID(id)
	if t == nil {
		return 0
	}
	t.Hired++
	return t.Hired
}

// State : ce qu'il faut garder d'un registre pour le retrouver au prochain lancement.
type State struct {
	Teams []Team `json:"teams"`
	Reuse int    `json:"reuse,omitempty"`
}

// State copie l'état du registre.
func (r *Registry) State() State {
	s := State{Reuse: r.reuse}
	for _, t := range r.teams {
		c := *t
		c.Members = slices.Clone(t.Members)
		s.Teams = append(s.Teams, c)
	}
	return s
}

// Restore remplace le registre par un état sauvé ; les équipes vides, en double ou de
// couleur inconnue sont ignorées, une session n'est gardée que dans sa première équipe.
func (r *Registry) Restore(s State) {
	r.teams, r.reuse = nil, max(0, s.Reuse)
	seen := map[string]bool{}
	keep := func(id string) bool {
		if id == "" || seen[id] {
			return false
		}
		seen[id] = true
		return true
	}
	for _, t := range s.Teams {
		if t.ID == "" || t.Color < 0 || t.Color >= numColors || r.byID(t.ID) != nil {
			continue
		}
		c := &Team{ID: t.ID, Color: t.Color, Hired: max(0, t.Hired)}
		if keep(t.Chief) {
			c.Chief = t.Chief
		}
		for _, m := range t.Members {
			if keep(m) {
				c.Members = append(c.Members, m)
			}
		}
		if !c.empty() {
			r.teams = append(r.teams, c)
		}
	}
}

// empty : plus personne, l'équipe disparaît et sa couleur se libère.
func (t *Team) empty() bool { return t.Chief == "" && len(t.Members) == 0 }

// Registry contient les équipes vivantes, dans l'ordre de leur création.
type Registry struct {
	teams []*Team
	reuse int             // couleurs reprises depuis que toutes sont prises (le cycle)
	def   Color           // la couleur de la pioche hors équipe : donnée en dernier
	intN  func(n int) int // tirage dans [0, n) ; remplaçable pour les tests
}

// New rend un registre vide, pioche par défaut en diamant ; intN nil = tirage aléatoire.
func New(intN func(n int) int) *Registry {
	if intN == nil {
		intN = rand.IntN
	}
	return &Registry{intN: intN, def: Diamant}
}

// SetDefault : la pioche des clawd hors équipe est de couleur c ; les nouvelles équipes
// l'évitent tant qu'il en reste d'autres. Les équipes déjà là gardent la leur.
func (r *Registry) SetDefault(c Color) {
	if c.Valid() {
		r.def = c
	}
}

// Teams donne les équipes vivantes dans l'ordre de création. Le slice appartient au registre.
func (r *Registry) Teams() []*Team { return r.teams }

// Create fonde l'équipe id autour de la session chief et lui choisit une couleur. Une
// session déjà membre d'une autre équipe la quitte. Refuse un id déjà pris (nil).
func (r *Registry) Create(id, chief string) *Team {
	if id == "" || chief == "" || r.byID(id) != nil {
		return nil
	}
	r.Leave(chief)
	t := &Team{ID: id, Color: r.pick(), Chief: chief}
	r.teams = append(r.teams, t)
	return t
}

// CreateWith : Create avec une couleur imposée, hors des règles de tirage (vérification
// des sprites : peons run -pin … -team or).
func (r *Registry) CreateWith(id, chief string, c Color) *Team {
	if id == "" || chief == "" || r.byID(id) != nil || c < 0 || c >= numColors {
		return nil
	}
	r.Leave(chief)
	t := &Team{ID: id, Color: c, Chief: chief}
	r.teams = append(r.teams, t)
	return t
}

// pick applique les règles de couleur (voir le commentaire du paquet).
func (r *Registry) pick() Color {
	used := [numColors]bool{}
	for _, t := range r.teams {
		used[t.Color] = true
	}
	var free []Color
	for c := Bois; c < numColors; c++ {
		if !used[c] && c != r.def {
			free = append(free, c)
		}
	}
	if len(free) > 0 {
		r.reuse = 0
		return free[r.intN(len(free))]
	}
	if !used[r.def] {
		r.reuse = 0
		return r.def
	}
	// toutes prises : les couleurs dans l'ordre de création des équipes, sans doublon
	var cycle []Color
	for _, t := range r.teams {
		if !slices.Contains(cycle, t.Color) {
			cycle = append(cycle, t.Color)
		}
	}
	c := cycle[r.reuse%len(cycle)]
	r.reuse++
	return c
}

// Join ajoute la session aux ouvriers de l'équipe id (à droite des précédents). Faux si
// l'équipe n'existe pas. Une session déjà dans une autre équipe la quitte.
func (r *Registry) Join(id, session string) bool {
	t := r.byID(id)
	if t == nil || session == "" {
		return false
	}
	if cur, _, ok := r.Of(session); ok && cur == t {
		return true
	}
	r.Leave(session)
	t.Members = append(t.Members, session)
	return true
}

// Leave retire la session de son équipe ; l'équipe disparaît avec son dernier membre.
func (r *Registry) Leave(session string) {
	t, role, ok := r.Of(session)
	if !ok {
		return
	}
	if role == Chef {
		t.Chief = ""
	} else {
		t.Members = slices.DeleteFunc(t.Members, func(s string) bool { return s == session })
	}
	if t.empty() {
		r.teams = slices.DeleteFunc(r.teams, func(x *Team) bool { return x == t })
	}
}

// Relay : la session next prend la suite de prev dans le même processus (/resume,
// /clear) et garde donc sa place et son rôle dans l'équipe.
func (r *Registry) Relay(prev, next string) {
	t, role, ok := r.Of(prev)
	if !ok || next == "" {
		return
	}
	if role == Chef {
		t.Chief = next
		return
	}
	t.Members[slices.Index(t.Members, prev)] = next
}

// Of donne l'équipe et le rôle d'une session ; ok faux hors équipe (apparence classique).
func (r *Registry) Of(session string) (t *Team, role Role, ok bool) {
	if session == "" {
		return nil, 0, false
	}
	for _, t := range r.teams {
		if t.Chief == session {
			return t, Chef, true
		}
		if slices.Contains(t.Members, session) {
			return t, Ouvrier, true
		}
	}
	return nil, 0, false
}

func (r *Registry) byID(id string) *Team {
	for _, t := range r.teams {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// Order range les sessions affichées (dans leur ordre d'apparition) : chaque équipe
// devient un bloc, chef puis ouvriers dans leur ordre d'arrivée, posé à la place de son
// premier membre affiché ; les sessions hors équipe gardent leur ordre. Les membres
// absents de sessions (cachés, pas encore vus) sont ignorés.
func (r *Registry) Order(sessions []string) []string {
	shown := make(map[string]bool, len(sessions))
	for _, s := range sessions {
		shown[s] = true
	}
	out := make([]string, 0, len(sessions))
	placed := map[*Team]bool{}
	for _, s := range sessions {
		t, _, ok := r.Of(s)
		if !ok {
			out = append(out, s)
			continue
		}
		if placed[t] {
			continue
		}
		placed[t] = true
		if t.Chief != "" && shown[t.Chief] {
			out = append(out, t.Chief)
		}
		for _, m := range t.Members {
			if shown[m] {
				out = append(out, m)
			}
		}
	}
	return out
}
