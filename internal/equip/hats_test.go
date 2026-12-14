package equip

import (
	"image"
	"testing"

	"peons/internal/avatar"
	"peons/internal/team"
)

// Le menu : les 9 chapeaux de la planche, dans l'ordre alphabétique (accents ignorés) ;
// le casque du chef n'en est pas.
func TestHatsCatalog(t *testing.T) {
	_, s := load(t)
	var names []string
	for _, h := range s.Hats() {
		names = append(names, h.Name)
		if h.ID == HelmetID {
			t.Error("le casque du chef ne se choisit pas à la main")
		}
	}
	want := []string{"Béret", "Brain slug", "Casquette canettes", "Couronne", "Fedora", "Gnome", "Haut-de-forme", "Magicien", "Sombrero"}
	if len(names) != len(want) {
		t.Fatalf("chapeaux %q, attendu %q", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("ordre %q, attendu %q", names, want)
		}
	}
	if h := s.Hat(HelmetID); h == nil || h.Manual || !h.Team {
		t.Fatalf("casque : %+v", h)
	}
}

// find : le calque d'une image parmi ls.
func find(ls []avatar.Sprite, img *image.NRGBA) (int, avatar.Sprite, bool) {
	for i, l := range ls {
		if l.Image == img {
			return i, l, true
		}
	}
	return -1, avatar.Sprite{}, false
}

// Chaque chapeau tombe là où la planche de référence (14/12/2026) le dessine : coin
// haut-gauche du sprite, au repos (frame 0). En alerte, même colonne, la tête plus bas.
func TestHatsMatchTheSheet(t *testing.T) {
	c, s := load(t)
	sheet := map[string]image.Point{
		"sombrero": {7, -5}, "couronne": {6, -3}, "casquette-canettes": {6, -2},
		"gnome": {11, -8}, "magicien": {6, -9}, "fedora": {9, -3},
		"beret": {8, -4}, "brain-slug": {4, -6}, "haut-de-forme": {10, -4},
	}
	for id, want := range sheet {
		h := s.Hat(id)
		if h == nil {
			t.Fatalf("chapeau %q introuvable", id)
		}
		for _, body := range []string{"normal", "alert"} {
			ls, fx := wearing(t, c, s, body, 0, Outfit{Hat: id})
			i, l, ok := find(ls, h.Head.Image)
			if !ok {
				t.Fatalf("%s %s : pas de chapeau", id, body)
			}
			if i >= fx {
				t.Errorf("%s %s : le chapeau doit passer sous les effets et les particules des sous-agents", id, body)
			}
			w := want
			if body == "alert" {
				w.Y += s.headTop(ls[0].Image) - 4 // la tête en 4 au repos
			}
			if l.At != w {
				t.Errorf("%s %s : en %v, la planche le met en %v", id, body, l.At, w)
			}
		}
	}
}

// Il suit la tête quand le corps respire, et au minage se cale sur les yeux de la frame.
func TestHatFollowsTheHead(t *testing.T) {
	c, s := load(t)
	h := s.Hat("fedora")
	for _, body := range []string{"normal", "alert", "mining"} {
		for f, fr := range c.Bodies[body].Frames {
			ls, _ := wearing(t, c, s, body, f, Outfit{Hat: "fedora"})
			v := h.Head
			if body == "mining" {
				v = h.Mining
			}
			_, l, ok := find(ls, v.Image)
			if !ok {
				t.Fatalf("%s %d : pas de chapeau", body, f)
			}
			if got := l.At.Add(v.Anchor); got != image.Pt(fr.Eyes.X, s.headTop(fr.Image)) {
				t.Errorf("%s %d : ancre en %v, attendu les yeux (x %d) sur le haut de la tête (y %d)", body, f, got, fr.Eyes.X, s.headTop(fr.Image))
			}
		}
	}
}

// Au compactage et au sommeil, le chapeau est posé au sol devant lui, comme le casque.
func TestHatOnTheGround(t *testing.T) {
	c, s := load(t)
	h := s.Hat("sombrero")
	for _, body := range []string{"compacting", "sleeping", "bench"} {
		for f, fr := range c.Bodies[body].Frames {
			ls, _ := wearing(t, c, s, body, f, Outfit{Hat: "sombrero"})
			l := ls[len(ls)-1]
			if l.Image != h.Ground.Image {
				t.Fatalf("%s %d : chapeau au sol absent ou pas devant", body, f)
			}
			if bottom := l.At.Y + l.Image.Rect.Dy() - 1; bottom != fr.Image.Rect.Dy() {
				t.Errorf("%s %d : bas du chapeau en %d, attendu la rangée sous les pieds", body, f, bottom)
			}
			if n := countImage(ls, h.Head.Image); n != 1 {
				t.Errorf("%s %d : %d chapeaux, attendu un seul", body, f, n)
			}
		}
	}
}

func countImage(ls []avatar.Sprite, img *image.NRGBA) int {
	n := 0
	for _, l := range ls {
		if l.Image == img {
			n++
		}
	}
	return n
}

// Le chef porte le casque à la place de son chapeau ; un ouvrier garde le sien, pioche en
// main. Le casque et un chapeau inconnu ne se mettent pas à la main.
func TestHatAndTeams(t *testing.T) {
	c, s := load(t)
	k := s.Kit(team.Or)
	ls, _ := wearing(t, c, s, "normal", 0, Outfit{InTeam: true, Team: team.Or, Chief: true, Hat: "couronne"})
	if _, _, ok := find(ls, s.Hat("couronne").Head.Image); ok {
		t.Error("le chef ne montre pas son chapeau")
	}
	if _, _, ok := find(ls, k.Helmet.Head.Image); !ok {
		t.Error("le chef porte son casque")
	}
	ls, _ = wearing(t, c, s, "normal", 0, Outfit{InTeam: true, Team: team.Or, Hat: "couronne"})
	if _, _, ok := find(ls, s.Hat("couronne").Head.Image); !ok {
		t.Error("l'ouvrier garde son chapeau")
	}
	if _, _, ok := find(ls, k.Stand); !ok {
		t.Error("l'ouvrier garde sa pioche")
	}
	plain, _ := c.Layers("normal", c.At("normal", 0), "neutral")
	for _, id := range []string{HelmetID, "inconnu"} {
		got, _ := s.Dress("normal", 0, plain, Outfit{Hat: id})
		if len(got) != len(plain) {
			t.Errorf("chapeau %q : rien ne doit changer", id)
		}
	}
}
