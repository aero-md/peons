package equip

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"slices"
	"strings"
	"testing"

	"peons/assets"
	"peons/internal/avatar"
	"peons/internal/team"
)

func load(t *testing.T) (*avatar.Character, *Set) {
	t.Helper()
	c, err := avatar.Load(assets.FS, "characters/clawd")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Load(assets.FS, c)
	if err != nil {
		t.Fatal(err)
	}
	return c, s
}

// letters : les couleurs des exemples retouchés par l'utilisateur, en lettres.
var letters = map[color.NRGBA]byte{
	rgb(0xf17944): 'B', rgb(0xcd5631): 'b', rgb(0x7f3f32): 'r', rgb(0x2e1f20): 'k',
	rgb(0x552f26): 'q', rgb(0x7b4033): 'p', rgb(0xf4a77d): 'w', rgb(0xef8c62): 'v',
	// fer
	rgb(0x24262b): 'o', rgb(0x6e737b): 'd', rgb(0xb4bac2): 'm', rgb(0xdde1e6): 'l', rgb(0xffffff): 'h',
	// manche
	rgb(0x271e0b): 'O', rgb(0x483515): 'H', rgb(0x674d1e): 'J', rgb(0x876627): 'K',
	// diamant (sprites tels que dessinés)
	rgb(0x082520): 'o', rgb(0x0e3e35): 'd', rgb(0x27b098): 'm', rgb(0x2ac5aa): 'l', rgb(0x32e8c9): 'h',
}

// render compose des calques (positions relatives au coin haut-gauche du corps) dans
// une image assez large pour ce qui déborde à gauche du corps.
func render(ls []avatar.Sprite) *image.NRGBA {
	h := ls[0].Image.Rect.Dy()
	img := image.NewNRGBA(image.Rect(-8, -16, 48, h+4))
	for _, l := range ls {
		draw.Draw(img, l.Image.Bounds().Sub(l.Image.Rect.Min).Add(l.At), l.Image, l.Image.Rect.Min, draw.Over)
	}
	return img
}

// matrix lit la zone [x0, x0+w) × [y0, y0+len) en lettres ('.' : transparent).
func matrix(t *testing.T, img *image.NRGBA, x0, y0, w, rows int) []string {
	t.Helper()
	var out []string
	for y := y0; y < y0+rows; y++ {
		var b strings.Builder
		for x := x0; x < x0+w; x++ {
			c := img.NRGBAAt(x, y)
			if c.A == 0 {
				b.WriteByte('.')
				continue
			}
			l, ok := letters[color.NRGBA{c.R, c.G, c.B, 255}]
			if !ok {
				l = '?'
			}
			b.WriteByte(l)
		}
		out = append(out, b.String())
	}
	return out
}

func same(t *testing.T, name string, got, want []string) {
	t.Helper()
	for i := range want {
		if i >= len(got) || got[i] != want[i] {
			t.Errorf("%s : différent de l'exemple\nobtenu :\n  %s\nattendu :\n  %s", name, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
			return
		}
	}
}

func dressed(t *testing.T, c *avatar.Character, s *Set, body string, frame int, col team.Color, chief bool) ([]avatar.Sprite, int) {
	t.Helper()
	return wearing(t, c, s, body, frame, Outfit{InTeam: true, Team: col, Chief: chief})
}

// wearing : la pose habillée d'une tenue quelconque (équipe, chapeau).
func wearing(t *testing.T, c *avatar.Character, s *Set, body string, frame int, o Outfit) ([]avatar.Sprite, int) {
	t.Helper()
	return s.Dress(body, frame, layers(t, c, body, frame), o)
}

// layers : les calques nus d'une pose, effets à leur frame 0.
func layers(t *testing.T, c *avatar.Character, body string, frame int) []avatar.Sprite {
	t.Helper()
	p := c.At(body, 0)
	p.Body = frame
	for i := range p.FX {
		p.FX[i] = 0
	}
	emo := "neutral"
	if body == "sleeping" {
		emo = "sleeping"
	}
	ls, err := c.Layers(body, p, emo)
	if err != nil {
		t.Fatal(err)
	}
	return ls
}

// La pioche debout est celle de l'exemple retouché (île du fer, 04/12/2026), avec la
// retouche de pickaxe.png du 06/12/2026.
func TestStandingMatchesExample(t *testing.T) {
	_, s := load(t)
	want := []string{
		".....OH.....",
		".....OK.....",
		".....OH.....",
		".....OH.....",
		".....OK.....",
		".....OH.....",
		".....OH.....",
		"ooo..OK..odd",
		"oloo.OJ.oold",
		"oomooOHoomdd",
		".oommmlmldd.",
		"...ooHKdd...", // retouche de pickaxe.png du 06/12 : un pixel de moins au bout de la tête
		".....OH.....",
	}
	st := s.Kit(team.Fer).Stand
	same(t, "pioche debout", matrix(t, st, 0, 0, st.Rect.Dx(), st.Rect.Dy()), want)
}

// Au repos, il tient la pioche comme sur l'exemple : main devant le manche sauf sa
// rangée du bas, tête de la pioche devant la première jambe. Corps x -2..11, rangées 11..24.
func TestIdleHoldMatchesExample(t *testing.T) {
	c, s := load(t)
	ls, _ := dressed(t, c, s, "normal", 0, team.Fer, false)
	want := []string{
		"....ppprBBkkkB",
		"...pwwwrBBkkkB",
		"...pBBBrBBBBBB",
		"...pBBBrBBBBBB",
		"....qOHrBBBBBB",
		".....OKrBBBBBB",
		".....OHqBBBBBB",
		".....OHqbbbbbb",
		"ooo..OKqboddbb",
		"oloo.OJqooldkk",
		"oomooOHoomdd.k",
		".oommmlmlddk.k",
		"...ooHKddbbk.k", // retouche du 06/12 : la jambe réapparaît là où la tête a perdu un pixel
		".....OH.kkkk.k",
	}
	same(t, "repos", matrix(t, render(ls), -2, 11, 14, 14), want)
}

// Endormi, la pioche est posée à côté de lui comme sur l'exemple, le bout du manche
// sous la ligne des pieds. Corps x -3..10, rangées 20..32.
func TestSleepSetMatchesExample(t *testing.T) {
	c, s := load(t)
	ls, _ := dressed(t, c, s, "sleeping", 0, team.Fer, false)
	want := []string{
		".....OH.rBBBBB",
		".....OK.rBBBBB",
		".....OH.rBBBBB",
		".....OH.rBBBBB",
		".....OK.rBBBBB",
		".....OH.rBBBBB",
		".....OH.rBBBBB",
		"ooo..OKrroddBB",
		"oloorOJbooldBB",
		"oomooOHoomddBB",
		".oommmlmlddBBB",
		"...ooHKddrrrrr", // retouche du 06/12
		".....OH.......",
	}
	same(t, "sommeil", matrix(t, render(ls), -3, 20, 14, 13), want)
}

// La main et la pioche ne bougent pas quand le corps respire (ni quand il s'écrase) :
// dans le repère du sol, leurs pixels sont les mêmes à chaque frame.
func TestHandStaysOnTheHandle(t *testing.T) {
	c, s := load(t)
	for _, body := range []string{"normal", "alert", "compacting"} {
		var first string
		for f := range c.Bodies[body].Frames {
			ls, _ := dressed(t, c, s, body, f, team.Or, false)
			img := render(ls)
			h := ls[0].Image.Rect.Dy()
			// la zone de la main et de la tête de la pioche, depuis le sol
			got := strings.Join(matrix(t, img, -2, h-14, 7, 14), "/")
			if f == 0 {
				first = got
			} else if got != first {
				t.Errorf("%s frame %d : main ou pioche déplacée\n%s\n%s", body, f, first, got)
			}
		}
	}
}

// Les frames du corps qui tient la pioche n'ont plus leur main : seule celle de la frame 0 est dessinée.
func TestBodyLosesItsHand(t *testing.T) {
	c, s := load(t)
	for body := range holdBodies {
		for _, fr := range c.Bodies[body].Frames {
			nh := s.noHand[fr.Image]
			for y := 0; y < nh.Rect.Dy(); y++ {
				for x := 0; x <= handMaxX; x++ {
					if nh.NRGBAAt(nh.Rect.Min.X+x, nh.Rect.Min.Y+y).A != 0 {
						t.Fatalf("%s : pixel de main en (%d,%d) dans le corps", body, x, y)
					}
				}
			}
		}
	}
}

// La pioche par défaut : hors équipe, la pioche de minage prend sa couleur, sans rien
// d'autre (ni pioche tenue au repos, ni casque) ; en équipe, c'est celle de l'équipe qui
// compte. Le diamant rend les calques tels quels.
func TestDefaultPickaxe(t *testing.T) {
	c, s := load(t)
	plain := func(body string) []avatar.Sprite {
		ls, _ := wearing(t, c, s, body, 0, Outfit{})
		return ls
	}
	// pickIn : la pioche de minage parmi les calques (frame 0), telle quelle ou recolorée
	pickIn := func(ls []avatar.Sprite) *image.NRGBA {
		for _, l := range ls {
			if _, ok := s.pickOf[l.Image]; ok {
				return l.Image
			}
			for _, k := range s.kits {
				if slices.Contains(k.Pick, l.Image) {
					return l.Image
				}
			}
		}
		return nil
	}
	if s.Default() != team.Diamant || pickIn(plain("mining")) != c.FX[miningFX].Frames[0].Image {
		t.Fatal("par défaut, la pioche reste en diamant, sprite d'origine")
	}
	s.SetDefault(team.Or)
	t.Cleanup(func() { s.SetDefault(team.Diamant) })
	if got := pickIn(plain("mining")); got != s.Kit(team.Or).Pick[0] {
		t.Fatal("hors équipe, la pioche de minage doit être en or")
	}
	if ls, _ := wearing(t, c, s, "mining", 0, Outfit{InTeam: true, Team: team.Fer}); pickIn(ls) != s.Kit(team.Fer).Pick[0] {
		t.Fatal("en équipe, la pioche reste à la couleur de l'équipe")
	}
	for _, body := range []string{"normal", "sleeping"} {
		if ls := plain(body); len(ls) != len(layers(t, c, body, 0)) {
			t.Errorf("%s : hors équipe, rien d'ajouté au repos (%d calques)", body, len(ls))
		}
	}
	s.SetDefault(team.Color(99))
	if s.Default() != team.Or {
		t.Error("une couleur inconnue doit être ignorée")
	}
}

// Recolor ne touche qu'aux tons de la tête : le manche et la lampe gardent les leurs, et
// le diamant laisse les sprites tels quels.
func TestRecolor(t *testing.T) {
	c, s := load(t)
	orig := c.FX[miningFX].Frames[0].Image
	if d := s.Kit(team.Diamant).Pick[0]; string(d.Pix) != string(orig.Pix) {
		t.Fatal("le diamant doit garder la pioche telle quelle")
	}
	fer := s.Kit(team.Fer).Pick[0]
	for i := 0; i < len(orig.Pix); i += 4 {
		o := color.NRGBA{orig.Pix[i], orig.Pix[i+1], orig.Pix[i+2], orig.Pix[i+3]}
		g := color.NRGBA{fer.Pix[i], fer.Pix[i+1], fer.Pix[i+2], fer.Pix[i+3]}
		isHead := false
		for _, b := range base {
			isHead = isHead || (o.R == b.R && o.G == b.G && o.B == b.B)
		}
		if !isHead && o != g {
			t.Fatalf("pixel hors tête modifié : %v → %v", o, g)
		}
	}
	for col, k := range s.kits {
		if lampPixels(k.Helmet.Head.Image) != 2 || lampPixels(k.Helmet.MiningAt(0).Image) != 2 {
			t.Errorf("%v : la lampe du casque doit garder ses 2 pixels", col)
		}
	}
}

func lampPixels(img *image.NRGBA) int {
	n := 0
	for i := 0; i < len(img.Pix); i += 4 {
		c := color.NRGBA{img.Pix[i], img.Pix[i+1], img.Pix[i+2], 255}
		if c == rgb(0xfffbe6) || c == rgb(0xffe98a) {
			n++
		}
	}
	return n
}

// lampX : colonne moyenne (×2) de la lampe d'un casque placé.
func lampX2(l avatar.Sprite) int {
	sum, n := 0, 0
	for y := 0; y < l.Image.Rect.Dy(); y++ {
		for x := 0; x < l.Image.Rect.Dx(); x++ {
			c := l.Image.NRGBAAt(l.Image.Rect.Min.X+x, l.Image.Rect.Min.Y+y)
			if c == rgb(0xfffbe6) || c == rgb(0xffe98a) {
				sum += 2 * (l.At.X + x)
				n++
			}
		}
	}
	return sum / max(n, 1)
}

// Le chef : casque sur la tête (le bord sur la rangée du haut de la tête, centré sur les
// yeux), de 3/4 au minage avec la lampe au-dessus des yeux, posé au sol (3/4) au
// compactage et au sommeil.
func TestChiefHelmet(t *testing.T) {
	c, s := load(t)
	k := s.Kit(team.Netherite)
	helmet, side, ground := k.Helmet.Head.Image, k.Helmet.MiningAt(0).Image, k.Helmet.Ground.Image
	find := func(ls []avatar.Sprite, img *image.NRGBA) (avatar.Sprite, bool) {
		for _, l := range ls {
			if l.Image == img {
				return l, true
			}
		}
		return avatar.Sprite{}, false
	}
	for _, body := range []string{"normal", "alert", "compacting", "sleeping", "bench", "mining"} {
		for f, fr := range c.Bodies[body].Frames {
			ls, fx := dressed(t, c, s, body, f, team.Netherite, true)
			h := fr.Image.Rect.Dy()
			switch body {
			case "compacting", "sleeping", "bench":
				g, ok := find(ls, ground)
				if !ok || ls[len(ls)-1].Image != ground {
					t.Fatalf("%s : casque au sol absent ou pas devant", body)
				}
				if bottom := g.At.Y + g.Image.Rect.Dy() - 1; bottom != h {
					t.Errorf("%s : bas du casque au sol en %d, attendu la rangée sous les pieds %d", body, bottom, h)
				}
				if want := groundHat[body] - ground.Rect.Dx()/2; g.At.X != want {
					t.Errorf("%s : casque au sol en x %d, attendu %d (validé le 05/12)", body, g.At.X, want)
				}
				if _, on := find(ls, helmet); on {
					t.Errorf("%s : casque à la fois sur la tête et au sol", body)
				}
			case "mining":
				l, ok := find(ls[:fx], side)
				if !ok {
					t.Fatalf("mining %d : pas de casque de 3/4", f)
				}
				if eyes := 2*fr.Eyes.X - 1; abs(lampX2(l)-eyes) > 1 {
					t.Errorf("mining %d : lampe en %d/2, yeux centrés en %d/2", f, lampX2(l), eyes)
				}
				if bottom := l.At.Y + l.Image.Rect.Dy() - 1; bottom != s.headTop(fr.Image) {
					t.Errorf("mining %d : bord du casque en %d, haut de la tête en %d", f, bottom, s.headTop(fr.Image))
				}
			default:
				l, ok := find(ls[:fx], helmet)
				if !ok {
					t.Fatalf("%s %d : pas de casque", body, f)
				}
				if bottom := l.At.Y + l.Image.Rect.Dy() - 1; bottom != s.headTop(fr.Image) {
					t.Errorf("%s %d : bord du casque en %d, haut de la tête en %d", body, f, bottom, s.headTop(fr.Image))
				}
				// x 10..21 au repos comme en alerte (le décalage d'1 px en alerte est retiré le 14/12)
				if l.At.X != 10 {
					t.Errorf("%s %d : casque en x %d, attendu 10 (centré sur les yeux)", body, f, l.At.X)
				}
			}
		}
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// Un ouvrier n'a pas de casque ; hors couleur connue, rien ne change.
func TestWorkerHasNoHelmetAndUnknownColorIsPlain(t *testing.T) {
	c, s := load(t)
	ls, _ := dressed(t, c, s, "normal", 0, team.Cuivre, false)
	k := s.Kit(team.Cuivre)
	for _, l := range ls {
		if l.Image == k.Helmet.Head.Image || l.Image == k.Helmet.MiningAt(0).Image || l.Image == k.Helmet.Ground.Image {
			t.Fatal("un ouvrier ne porte pas de casque")
		}
	}
	p := c.At("mining", 0)
	plain, _ := c.Layers("mining", p, "neutral")
	got, fx := s.Dress("mining", 0, plain, Outfit{InTeam: true, Team: team.Color(99), Chief: true})
	if fmt.Sprint(got) != fmt.Sprint(plain) || fx != len(plain)-len(c.Bodies["mining"].FX) {
		t.Fatal("une couleur inconnue doit laisser les calques tels quels")
	}
}

// En équipe, l'équipement ne touche jamais le voisin, sauf les éclats et la chute de sa
// roche (un instant) : l'écart reste au plus près, au-dessus de celui sans équipe.
func TestSpacingWithEquipment(t *testing.T) {
	c, s := load(t)
	plain := c.Spacing()
	extras := s.Extras(true, false)
	with := s.Spacing(true)
	strict := avatar.Gap(append(c.Drawn(false), extras...), append(c.Drawn(false), extras...))
	if with < plain || with > strict {
		t.Fatalf("écart %d, hors de [%d sans équipement, %d sans aucun contact]", with, plain, strict)
	}
	// sans contact avec ce qui dure (corps, roche posée, bulle, panneau…)
	steady := append(c.Drawn(true), extras...)
	if g := avatar.Gap(steady, steady); g > with {
		t.Fatalf("à %d, l'équipement touche ce qui dure (il faudrait %d)", with, g)
	}
	t.Logf("écart %d en équipe (%d sans équipement, %d sans aucun contact)", with, plain, strict)
	if r := c.ReachWith(extras); r.Min.X > -3 {
		t.Errorf("la pioche posée dépasse à x = -3 : reach %v", r)
	}
	// casque et chapeaux ne montent pas au-dessus de ce que la fenêtre garde (piston, bulle…)
	for _, cfg := range [][2]bool{{true, false}, {false, true}, {true, true}} {
		if r := c.ReachWith(s.Extras(cfg[0], cfg[1])); -r.Min.Y > c.Height() {
			t.Errorf("%v : l'équipement monte à %d px, la fenêtre en garde %d", cfg, -r.Min.Y, c.Height())
		}
	}
}

// Les chapeaux n'écartent pas les clawd (15/12/2026) : un chapeau large peut frôler la
// bulle de sommeil ou le panneau du voisin, qui passent devant lui ; avec ou sans
// équipe, l'écart ne dépend que des équipes.
func TestHatsDoNotWidenSpacing(t *testing.T) {
	c, s := load(t)
	if s.Spacing(false) != c.Spacing() {
		t.Errorf("sans équipe : %d, attendu l'écart classique %d", s.Spacing(false), c.Spacing())
	}
	wide := avatar.Gap(append(c.Drawn(true), s.Extras(false, true)...), s.Extras(false, true))
	t.Logf("écart qu'il faudrait pour que les chapeaux ne frôlent rien : %d (retenu : %d)", wide, c.Spacing())
}
