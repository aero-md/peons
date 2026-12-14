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

// Les chapeaux : un dossier par chapeau dans HatsDir, avec son sprite (hat.png) et son
// calage (hat.json). Chacun a le sien :
//
//	{
//	  "name": "Sombrero",              // le nom du menu
//	  "anchor": [9, 9],                // le pixel du sprite posé sur le haut de la tête
//	  "manual": false,                 // facultatif : pas dans le menu (le casque du chef)
//	  "team": true,                    // facultatif : recoloré au matériau de l'équipe
//	  "mining": {"image": "mining.png", "anchor": [8, 5]}, // facultatif : variante du minage
//	  "ground": {"image": "ground.png"}                    // facultatif : variante posée au sol
//	}
//
// L'ancre peut sortir du sprite : [x, h] pose sa rangée du bas juste au-dessus de la tête.
// Sur la tête, elle tombe sur la rangée du haut de la tête (premier pixel opaque entre
// x 7 et 24), à la colonne des yeux du corps (Eyes.X du manifest : 16 au repos et en
// alerte, celle de la frame au minage). Sans variante, le minage et le sol reprennent le
// sprite de hat.png. Au sol, le sprite est centré sur groundHat, sa rangée du bas (un
// contour) sur la rangée sous les pieds.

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
	Mining Variant // au minage, sur la tête de 3/4
	Ground Variant // posé au sol devant lui (compactage, sommeil, banc) ; son ancre ne sert pas
}

// Variant : un sprite de chapeau et son ancre, le pixel posé sur le haut de la tête.
type Variant struct {
	Image  *image.NRGBA
	Anchor image.Point
}

type hatFile struct {
	Name   string       `json:"name"`
	Anchor *[2]int      `json:"anchor"`
	Manual *bool        `json:"manual"`
	Team   bool         `json:"team"`
	Mining *variantFile `json:"mining"`
	Ground *variantFile `json:"ground"`
}

type variantFile struct {
	Image  string  `json:"image"`
	Anchor *[2]int `json:"anchor"`
}

// LoadHats lit les chapeaux de HatsDir : ceux qu'on choisit à la main dans l'ordre
// alphabétique de leur nom, puis les autres.
func LoadHats(fsys fs.FS) ([]*Hat, error) {
	dirs, err := fs.ReadDir(fsys, HatsDir)
	if err != nil {
		return nil, err
	}
	var hats []*Hat
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		h, err := loadHat(fsys, d.Name())
		if err != nil {
			return nil, fmt.Errorf("chapeau %q : %w", d.Name(), err)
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
	dir := path.Join(HatsDir, id)
	data, err := fs.ReadFile(fsys, path.Join(dir, "hat.json"))
	if err != nil {
		return nil, err
	}
	var f hatFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	if f.Name == "" || f.Anchor == nil {
		return nil, fmt.Errorf("hat.json : « name » et « anchor » sont obligatoires")
	}
	img, err := avatar.LoadImage(fsys, path.Join(dir, "hat.png"))
	if err != nil {
		return nil, err
	}
	h := &Hat{ID: id, Name: f.Name, Manual: f.Manual == nil || *f.Manual, Team: f.Team}
	h.Head = Variant{Image: img, Anchor: image.Pt(f.Anchor[0], f.Anchor[1])}
	variant := func(v *variantFile) (Variant, error) {
		if v == nil {
			return h.Head, nil
		}
		out := h.Head
		if v.Image != "" {
			if out.Image, err = avatar.LoadImage(fsys, path.Join(dir, v.Image)); err != nil {
				return out, err
			}
		}
		if v.Anchor != nil {
			out.Anchor = image.Pt(v.Anchor[0], v.Anchor[1])
		}
		return out, nil
	}
	if h.Mining, err = variant(f.Mining); err != nil {
		return nil, err
	}
	if h.Ground, err = variant(f.Ground); err != nil {
		return nil, err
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
	for _, v := range []*Variant{&out.Head, &out.Mining, &out.Ground} {
		v.Image = Recolor(v.Image, p)
	}
	return &out
}

// Hats : les chapeaux qu'on choisit à la main, dans l'ordre du menu.
func (s *Set) Hats() []*Hat { return s.manual }

// Hat : un chapeau par son identifiant (casque compris), nil s'il n'existe pas.
func (s *Set) Hat(id string) *Hat { return s.hats[id] }
