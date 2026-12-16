package equip

import (
	"bytes"
	"image"
	"image/png"
	"testing"
	"testing/fstest"

	"peons/internal/avatar"
	"peons/internal/team"
)

// Le menu : les 14 chapeaux retenus des deux planches (tricorne, magicien, cowboy et gnome sont mis de côté, dans art/hats-wip), dans l'ordre alphabétique (accents
// ignorés) ; le casque du chef n'en est pas. Chacun a ses deux sprites de minage.
func TestHatsCatalog(t *testing.T) {
	_, s := load(t)
	var names []string
	for _, h := range s.Hats() {
		names = append(names, h.Name)
		if h.ID == HelmetID {
			t.Error("le casque du chef ne se choisit pas à la main")
		}
		if len(h.Mining) != 2 || h.Mining[0].Image == h.Head.Image || h.Mining[1].Image == h.Mining[0].Image {
			t.Errorf("%s : %d sprites de minage, attendu les deux frames, à part de celui de face", h.ID, len(h.Mining))
		}
	}
	want := []string{"Béret", "Bonnet de Noël", "Bouffon", "Brain slug", "Casque viking", "Casquette à hélice",
		"Casquette canettes", "Chapeau de fête", "Couronne", "Fedora", "Fez", "Haut-de-forme", "Sombrero", "Toque"}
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

// Le calage de minage : une ancre pour toutes les frames, une par frame, ou aucune (celle
// de face) ; sans sprite de minage, celui de face ; sans le second, le premier.
func TestHatMiningAnchors(t *testing.T) {
	sprite := func() *fstest.MapFile {
		var b bytes.Buffer
		img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
		img.Pix[3] = 0xff
		png.Encode(&b, img)
		return &fstest.MapFile{Data: b.Bytes()}
	}
	fsys := fstest.MapFS{
		"hats/one.json":          {Data: []byte(`{"name": "Un", "anchor": [1, 1], "mining": [2, 3]}`)},
		"hats/one.png":           sprite(),
		"hats/one_mining.png":    sprite(),
		"hats/one_mining_1.png":  sprite(),
		"hats/each.json":         {Data: []byte(`{"name": "Chacun", "anchor": [1, 1], "mining": [[2, 3], [4, 5]]}`)},
		"hats/each.png":          sprite(),
		"hats/each_mining.png":   sprite(),
		"hats/each_mining_1.png": sprite(),
		"hats/bare.json":         {Data: []byte(`{"name": "Nu", "anchor": [6, 7]}`)},
		"hats/bare.png":          sprite(),
		"hats/half.json":         {Data: []byte(`{"name": "Moitié", "anchor": [1, 1], "mining": [8, 9]}`)},
		"hats/half.png":          sprite(),
		"hats/half_mining.png":   sprite(),
	}
	hats, err := LoadHats(fsys)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]*Hat{}
	for _, h := range hats {
		by[h.ID] = h
	}
	for id, want := range map[string][2]image.Point{
		"one": {{2, 3}, {2, 3}}, "each": {{2, 3}, {4, 5}}, "bare": {{6, 7}, {6, 7}}, "half": {{8, 9}, {8, 9}},
	} {
		h := by[id]
		for f := range 2 {
			if got := h.MiningAt(f).Anchor; got != want[f] {
				t.Errorf("%s, frame %d : ancre %v, attendu %v", id, f, got, want[f])
			}
		}
	}
	if b := by["bare"]; b.MiningAt(0).Image != b.Head.Image {
		t.Error("sans sprite de minage : celui de face")
	}
	if h := by["half"]; len(h.Mining) != 1 || h.MiningAt(1).Image != h.MiningAt(0).Image {
		t.Error("sans le second sprite de minage : le premier")
	}
	bad := fstest.MapFS{"hats/x.json": {Data: []byte(`{"name": "X", "anchor": [1, 1], "mining": "?"}`)}, "hats/x.png": sprite()}
	if _, err := LoadHats(bad); err == nil {
		t.Error("« mining » illisible : une erreur")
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

// Chaque chapeau tombe là où les planches de référence (art/hats.png, art/hats_wave2.png)
// le dessinent : coin haut-gauche du sprite, au repos (frame 0). En alerte, même colonne,
// la tête plus bas.
func TestHatsMatchTheSheet(t *testing.T) {
	c, s := load(t)
	sheet := map[string]image.Point{
		"sombrero": {7, -5}, "crown": {6, -3}, "soda_cap": {6, -2},
		"fedora": {9, -3},
		"beret":  {8, -4}, "brain_slug": {4, -6}, "top_hat": {10, -4},
		"toque": {10, -6}, "fez": {10, -4},
		"viking": {8, -4}, "party_hat": {12, -7}, "propeller_cap": {10, -4},
		"santa_hat": {9, -4}, "jester": {4, -7},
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

// Au minage, chaque chapeau porte le sprite de la frame, là où les GIF de référence
// (art/hats_mining.gif, art/hats_wave2_mining.gif) le dessinent : coin haut-gauche, frame 0
// puis frame 1.
func TestHatsMatchTheMiningSheet(t *testing.T) {
	c, s := load(t)
	sheet := map[string][2]image.Point{
		"sombrero": {{7, 3}, {4, 2}}, "crown": {{5, 5}, {2, 4}}, "soda_cap": {{7, 6}, {4, 5}},
		"fedora": {{9, 5}, {6, 4}},
		"beret":  {{8, 3}, {5, 2}}, "brain_slug": {{4, 2}, {1, 1}}, "top_hat": {{10, 4}, {7, 3}},
		"toque": {{10, 2}, {7, 1}}, "fez": {{10, 4}, {7, 3}},
		"viking": {{11, 4}, {8, 3}}, "party_hat": {{12, 1}, {9, 0}}, "propeller_cap": {{11, 4}, {8, 3}},
		"santa_hat": {{9, 4}, {6, 3}}, "jester": {{7, 1}, {4, 0}},
	}
	for id, want := range sheet {
		h := s.Hat(id)
		if h == nil {
			t.Fatalf("chapeau %q introuvable", id)
		}
		for f := range c.Bodies["mining"].Frames {
			ls, _ := wearing(t, c, s, "mining", f, Outfit{Hat: id})
			_, l, ok := find(ls, h.MiningAt(f).Image)
			if !ok {
				t.Fatalf("%s, minage %d : pas le sprite de la frame", id, f)
			}
			if l.At != want[f] {
				t.Errorf("%s, minage %d : en %v, la planche le met en %v", id, f, l.At, want[f])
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
				v = h.MiningAt(f)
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
	ls, _ := wearing(t, c, s, "normal", 0, Outfit{InTeam: true, Team: team.Or, Chief: true, Hat: "crown"})
	if _, _, ok := find(ls, s.Hat("crown").Head.Image); ok {
		t.Error("le chef ne montre pas son chapeau")
	}
	if _, _, ok := find(ls, k.Helmet.Head.Image); !ok {
		t.Error("le chef porte son casque")
	}
	ls, _ = wearing(t, c, s, "normal", 0, Outfit{InTeam: true, Team: team.Or, Hat: "crown"})
	if _, _, ok := find(ls, s.Hat("crown").Head.Image); !ok {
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
