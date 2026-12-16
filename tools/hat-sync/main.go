// hat-sync répercute les retouches faites à la main sur une planche de référence du
// minage dans les sprites et les calages des chapeaux. La planche est à l'échelle 1 :
// 3×3 cases de 48 pixels de large, un clawd qui mine par case, la frame 0 dans un
// fichier, la frame 1 dans un autre (art/hats_wave2_mining_f0.png et _f1.png : les
// frames de art/hats_wave2_mining.gif, divisées par 6).
//
// Pour chaque chapeau demandé, il rend le clawd du minage à la frame (corps, yeux, roche,
// pioche, bras), le retrouve dans sa case, et prend pour chapeau tout ce qui en diffère
// au-dessus de la tête : le sprite recadré (<id>_mining.png, <id>_mining_1.png) et son
// ancre, le pixel posé sur les yeux et le haut de la tête de la frame (« mining » dans
// <id>.json, une ancre pour les deux frames, ou une par frame si elles diffèrent). Ce que
// la pioche cache en frame 1 n'est pas dans le sprite : elle passe devant au rendu.
//
//	go run ./tools/hat-sync -only viking,propeller_cap,jester
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"peons/assets"
	"peons/internal/avatar"
)

var (
	bg     = color.NRGBA{0x7d, 0x87, 0x99, 0xff} // le fond des cases
	border = color.NRGBA{0x2b, 0x2e, 0x36, 0xff} // les bords des cases et le bandeau des noms
)

var debug = os.Getenv("HAT_SYNC_DEBUG") != ""

const (
	cellW = 48 // largeur d'une case, en pixels de la planche (échelle 1)
	cellH = 50 // hauteur, à peu près (298 pixels de GIF / 6) : la recherche du clawd déborde
)

func main() {
	ref0 := flag.String("f0", "art/hats_wave2_mining_f0.png", "planche de la frame 0")
	ref1 := flag.String("f1", "art/hats_wave2_mining_f1.png", "planche de la frame 1")
	grid := flag.String("grid", "toque,fez,cowboy,viking,party_hat,propeller_cap,santa_hat,jester,tricorne", "les chapeaux des 9 cases, ligne par ligne")
	only := flag.String("only", "", "les chapeaux à répercuter (virgules), obligatoire : une case non retouchée peut être en retard sur son sprite (retouché à part) ou cachée en partie par la pioche")
	dir := flag.String("hats", "assets/hats", "le dossier des chapeaux")
	dry := flag.Bool("n", false, "n'écrit rien, montre seulement")
	flag.Parse()

	char, err := avatar.Load(assets.FS, "characters/clawd")
	check(err)
	ids := strings.Split(*grid, ",")
	want := map[string]bool{}
	for _, id := range strings.Split(*only, ",") {
		if id != "" {
			want[id] = true
		}
	}
	if len(want) == 0 && !*dry {
		check(fmt.Errorf("-only est obligatoire (ou -n pour tout montrer sans rien écrire)"))
	}
	refs := []*image.NRGBA{load(*ref0), load(*ref1)}
	for ci, id := range ids {
		if len(want) > 0 && !want[id] {
			continue
		}
		var anchors [2]image.Point
		for f, ref := range refs {
			sprite, anchor, at := extract(char, ref, ci, f)
			anchors[f] = anchor
			name := id + "_mining.png"
			if f > 0 {
				name = fmt.Sprintf("%s_mining_%d.png", id, f)
			}
			fmt.Printf("%-14s frame %d : %v, en %v du corps, ancre %v -> %s\n", id, f, sprite.Rect.Size(), at, anchor, name)
			if !*dry {
				save(filepath.Join(*dir, name), sprite)
			}
		}
		if !*dry {
			setMining(filepath.Join(*dir, id+".json"), anchors)
		}
	}
}

// extract : le chapeau de la case ci, frame f : son sprite, son ancre, et son coin
// haut-gauche dans le repère du corps.
func extract(c *avatar.Character, ref *image.NRGBA, ci, f int) (*image.NRGBA, image.Point, image.Point) {
	fr := c.Bodies["mining"].Frames[f]
	ls, err := c.Layers("mining", avatar.Pose{Body: f, FX: []int{0, f, f}}, "neutral") // roche intacte, pioche et bras de la frame
	check(err)
	clawd := image.NewNRGBA(image.Rect(-24, -40, 64, 48)) // le repère du corps
	for _, l := range ls {
		draw.Draw(clawd, l.Image.Bounds().Sub(l.Image.Rect.Min).Add(l.At), l.Image, l.Image.Rect.Min, draw.Over)
	}
	// le clawd dans sa case : là où ses pixels collent le mieux
	cx, cy := (ci%3)*cellW, (ci/3)*cellH
	best, org := -1<<30, image.Point{}
	for oy := cy - 4; oy < cy+cellH; oy++ {
		for ox := cx - 4; ox < cx+cellW; ox++ {
			score := 0
			for y := -2; y < fr.Image.Rect.Dy()+4; y++ {
				for x := 0; x < 40; x++ {
					k := clawd.NRGBAAt(x, y)
					if k.A == 0 {
						continue
					}
					p := image.Pt(ox+x, oy+y)
					if !p.In(ref.Rect) {
						score -= 3
						continue
					}
					switch r := ref.NRGBAAt(p.X, p.Y); {
					case r == k:
						score++
					case r == bg:
						score -= 3
					}
				}
			}
			if score > best {
				best, org = score, image.Pt(ox, oy)
			}
		}
	}
	// l'intérieur de la case : son bord haut, en remontant le long du fond depuis le clawd
	inner := image.Rect(cx, org.Y, cx+cellW, org.Y+1)
	for y := org.Y; y >= 0 && ref.NRGBAAt(cx+3, y) != border; y-- {
		inner.Min.Y = y
	}
	// le chapeau : ce qui diffère du clawd, au-dessus de la tête et un peu dedans
	top := headTop(fr.Image)
	var box image.Rectangle
	hat := map[image.Point]color.NRGBA{}
	for y := -30; y < top+6; y++ {
		for x := -12; x < 40; x++ {
			p := org.Add(image.Pt(x, y))
			if !p.In(ref.Rect) || p.X < inner.Min.X || p.X >= inner.Max.X || p.Y < inner.Min.Y {
				continue
			}
			r := ref.NRGBAAt(p.X, p.Y)
			if r == bg || r == border || r.A == 0 || clawd.NRGBAAt(x, y) == r {
				continue
			}
			hat[image.Pt(x, y)] = r
			box = box.Union(image.Rect(x, y, x+1, y+1))
		}
	}
	if len(hat) == 0 {
		check(fmt.Errorf("case %d, frame %d : aucun chapeau trouvé", ci, f))
	}
	if debug {
		cols := map[color.NRGBA]int{}
		for _, c := range hat {
			cols[c]++
		}
		fmt.Printf("  case %d frame %d : clawd en %v (score %d), %d pixels de chapeau, couleurs %v\n", ci, f, org, best, len(hat), cols)
	}
	sprite := image.NewNRGBA(image.Rect(0, 0, box.Dx(), box.Dy()))
	for p, col := range hat {
		sprite.SetNRGBA(p.X-box.Min.X, p.Y-box.Min.Y, col)
	}
	return sprite, image.Pt(fr.Eyes.X, top).Sub(box.Min), box.Min
}

// headTop : la rangée du haut de la tête, comme internal/equip (premier pixel opaque entre x 7 et 24).
func headTop(img *image.NRGBA) int {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := 7; x <= 24 && b.Min.X+x < b.Max.X; x++ {
			if img.NRGBAAt(b.Min.X+x, y).A > 0 {
				return y - b.Min.Y
			}
		}
	}
	return 0
}

// setMining réécrit l'ancre de minage du calage : une seule si les deux frames
// s'accordent, sinon une par frame. Le reste du fichier ne change pas.
func setMining(path string, anchors [2]image.Point) {
	data, err := os.ReadFile(path)
	check(err)
	var doc map[string]json.RawMessage
	check(json.Unmarshal(data, &doc))
	var mining any = [2]int{anchors[0].X, anchors[0].Y}
	if anchors[0] != anchors[1] {
		mining = [][2]int{{anchors[0].X, anchors[0].Y}, {anchors[1].X, anchors[1].Y}}
	}
	raw, _ := json.Marshal(mining)
	doc["mining"] = raw
	// l'ordre habituel des clés, une par ligne
	var b strings.Builder
	b.WriteString("{\n")
	keys := []string{"name", "manual", "team", "anchor", "mining"}
	n := 0
	for _, k := range keys {
		if v, ok := doc[k]; ok {
			if n > 0 {
				b.WriteString(",\n")
			}
			fmt.Fprintf(&b, "  %q: %s", k, strings.ReplaceAll(strings.ReplaceAll(string(v), ",", ", "), ",  ", ", "))
			n++
		}
	}
	b.WriteString("\n}\n")
	check(os.WriteFile(path, []byte(b.String()), 0o644))
}

func load(path string) *image.NRGBA {
	f, err := os.Open(path)
	check(err)
	defer f.Close()
	img, err := png.Decode(f)
	check(err)
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Rect, img, b.Min, draw.Src)
	return out
}

func save(path string, img image.Image) {
	f, err := os.Create(path)
	check(err)
	check(png.Encode(f, img))
	check(f.Close())
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "hat-sync :", err)
		os.Exit(1)
	}
}
