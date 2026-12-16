package equip

import (
	"encoding/json"
	"fmt"
	"image"
	"io/fs"
	"path"
	"slices"
	"strings"

	"peons/internal/avatar"
)

// Les chapeaux, à plat dans HatsDir, nommés par leur identifiant (sombrero…) :
//
//	<id>.json          le calage (obligatoire : c'est lui qui déclare le chapeau)
//	<id>.png           le sprite de face, sur la tête
//	<id>_mining.png    au minage, frame 0 du corps (facultatif)
//	<id>_mining_1.png  au minage, frame 1 (facultatif : sinon celui de la frame 0)
//	<id>_ground.png    posé au sol (facultatif : sinon celui de face)
//
// Le calage :
//
//	{
//	  "name": "Sombrero",   // le nom du menu
//	  "anchor": [9, 9],     // le pixel du sprite de face posé sur le haut de la tête
//	  "mining": [13, 8],    // facultatif : celui des sprites de minage (sinon anchor) ;
//	                        // [[13, 8], [12, 8]] : un par frame
//	  "manual": false,      // facultatif : pas dans le menu (le casque du chef)
//	  "team": true          // facultatif : recoloré au matériau de l'équipe
//	}
//
// L'ancre peut sortir du sprite : [x, h] pose sa rangée du bas juste au-dessus de la tête.
// Sur la tête, elle tombe sur la rangée du haut de la tête de la frame (premier pixel
// opaque entre x 7 et 24), à la colonne des yeux de la frame (Eyes.X du manifest : 16 au
// repos et en alerte, 20 puis 17 au minage). Au minage, la même ancre vaut pour les deux
// frames, chacune avec son sprite. Au sol, le sprite est centré sur groundHat, sa rangée
// du bas (un contour) sur la rangée sous les pieds.

// HatsDir : le dossier des chapeaux dans les assets.
const HatsDir = "hats"

// HelmetID : le casque du chef, un chapeau qu'on ne choisit pas à la main.
const HelmetID = "helmet"

// Hat : un chapeau.
type Hat struct {
	ID     string
	Name   string
	Manual bool // dans le menu du clic droit ; faux pour le casque du chef
	Team   bool // recoloré au matériau de l'équipe (le casque)
	Head   Variant
	Mining []Variant // au minage, sur la tête de 3/4 : une par frame du corps (au moins une)
	Ground Variant   // posé au sol devant lui (compactage, sommeil, banc) ; son ancre ne sert pas
}

// MiningAt : le chapeau de la frame f du minage (la dernière connue au-delà).
func (h *Hat) MiningAt(f int) Variant { return h.Mining[max(0, min(f, len(h.Mining)-1))] }

// Variant : un sprite de chapeau et son ancre, le pixel posé sur le haut de la tête.
type Variant struct {
	Image  *image.NRGBA
	Anchor image.Point
}

type hatFile struct {
	Name   string          `json:"name"`
	Anchor *[2]int         `json:"anchor"`
	Mining json.RawMessage `json:"mining"` // [x, y] pour toutes les frames, ou [[x, y], [x, y]…] une par frame
	Manual *bool           `json:"manual"`
	Team   bool            `json:"team"`
}

// miningAnchors lit « mining » : une ancre pour toutes les frames, ou une par frame
// (la dernière vaut pour les frames suivantes). Absent : nil.
func miningAnchors(raw json.RawMessage) ([]image.Point, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var one [2]int
	if json.Unmarshal(raw, &one) == nil {
		return []image.Point{image.Pt(one[0], one[1])}, nil
	}
	var each [][2]int
	if err := json.Unmarshal(raw, &each); err != nil || len(each) == 0 {
		return nil, fmt.Errorf("« mining » : [x, y] ou [[x, y], [x, y]] attendu")
	}
	out := make([]image.Point, len(each))
	for i, a := range each {
		out[i] = image.Pt(a[0], a[1])
	}
	return out, nil
}

// LoadHats lit les chapeaux de HatsDir (un <id>.json chacun) : ceux qu'on choisit à la
// main dans l'ordre alphabétique de leur nom, puis les autres.
func LoadHats(fsys fs.FS) ([]*Hat, error) {
	files, err := fs.ReadDir(fsys, HatsDir)
	if err != nil {
		return nil, err
	}
	var hats []*Hat
	for _, d := range files {
		id, ok := strings.CutSuffix(d.Name(), ".json")
		if d.IsDir() || !ok {
			continue
		}
		h, err := loadHat(fsys, id)
		if err != nil {
			return nil, fmt.Errorf("chapeau %q : %w", id, err)
		}
		hats = append(hats, h)
	}
	slices.SortStableFunc(hats, func(a, b *Hat) int {
		if a.Manual != b.Manual {
			if a.Manual {
				return -1
			}
			return 1
		}
		return strings.Compare(sortKey(a.Name), sortKey(b.Name))
	})
	return hats, nil
}

func loadHat(fsys fs.FS, id string) (*Hat, error) {
	file := func(suffix string) string { return path.Join(HatsDir, id+suffix) }
	data, err := fs.ReadFile(fsys, file(".json"))
	if err != nil {
		return nil, err
	}
	var f hatFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	if f.Name == "" || f.Anchor == nil {
		return nil, fmt.Errorf("%s.json : « name » et « anchor » sont obligatoires", id)
	}
	img, err := avatar.LoadImage(fsys, file(".png"))
	if err != nil {
		return nil, err
	}
	h := &Hat{ID: id, Name: f.Name, Manual: f.Manual == nil || *f.Manual, Team: f.Team}
	h.Head = Variant{Image: img, Anchor: image.Pt(f.Anchor[0], f.Anchor[1])}
	// facultatif : un sprite absent reprend un autre ; un sprite présent mais illisible est une erreur
	optional := func(suffix string) (*image.NRGBA, error) {
		if _, err := fs.Stat(fsys, file(suffix)); err != nil {
			return nil, nil
		}
		return avatar.LoadImage(fsys, file(suffix))
	}
	anchors, err := miningAnchors(f.Mining)
	if err != nil {
		return nil, fmt.Errorf("%s.json : %w", id, err)
	}
	if len(anchors) == 0 {
		anchors = []image.Point{h.Head.Anchor}
	}
	at := func(k int) image.Point { return anchors[min(k, len(anchors)-1)] }
	mining := at(0)
	for k := 0; ; k++ { // _mining, _mining_1, _mining_2…
		suffix := "_mining.png"
		if k > 0 {
			suffix = fmt.Sprintf("_mining_%d.png", k)
		}
		m, err := optional(suffix)
		if err != nil {
			return nil, err
		}
		if m == nil {
			break
		}
		h.Mining = append(h.Mining, Variant{Image: m, Anchor: at(k)})
	}
	if len(h.Mining) == 0 { // pas de sprite de minage : celui de face
		h.Mining = []Variant{{Image: img, Anchor: mining}}
	}
	h.Ground = h.Head
	if g, err := optional("_ground.png"); err != nil {
		return nil, err
	} else if g != nil {
		h.Ground.Image = g
	}
	return h, nil
}

// sortKey : le nom sans accents ni majuscules, pour l'ordre du menu (Béret avant Brain slug).
func sortKey(s string) string {
	return strings.NewReplacer("é", "e", "è", "e", "ê", "e", "ë", "e", "à", "a", "â", "a",
		"î", "i", "ï", "i", "ô", "o", "ù", "u", "û", "u", "ü", "u", "ç", "c").Replace(strings.ToLower(s))
}

// recolor : le chapeau aux couleurs d'une palette d'équipe (un chapeau « team »).
func (h *Hat) recolor(p Palette) *Hat {
	out := *h
	out.Mining = slices.Clone(h.Mining)
	vs := []*Variant{&out.Head, &out.Ground}
	for i := range out.Mining {
		vs = append(vs, &out.Mining[i])
	}
	for _, v := range vs {
		v.Image = Recolor(v.Image, p)
	}
	return &out
}

// Hats : les chapeaux qu'on choisit à la main, dans l'ordre du menu.
func (s *Set) Hats() []*Hat { return s.manual }

// Hat : un chapeau par son identifiant (casque compris), nil s'il n'existe pas.
func (s *Set) Hat(id string) *Hat { return s.hats[id] }
