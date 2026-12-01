package main

import (
	"fmt"
	"image"
	"math/rand"
	"slices"
	"testing"
	"time"

	"peons/internal/avatar"
	"peons/internal/mood"
	"peons/internal/prefs"
	"peons/internal/session"
)

// Les places des particules : le moins de rangées possible, à parts égales (une rangée
// n'en porte jamais plus d'une de plus qu'une autre), en quinconce (deux rangées
// voisines n'ont jamais deux particules à l'aplomb l'une de l'autre), et jamais plus
// que les rangées n'en portent.
func TestAgentSpotsBalanceRowsInQuincunx(t *testing.T) {
	capacity := 0
	for _, r := range agentRows {
		capacity += r.cap
	}
	want := map[int][]int{1: {1}, 3: {3}, 4: {4}, 5: {3, 2}, 6: {3, 3}, 7: {4, 3}, 8: {3, 2, 3}, 9: {3, 3, 3}, 10: {4, 3, 3}, 11: {4, 3, 4}, 30: {4, 3, 4}}
	for n := 1; n <= capacity+3; n++ {
		spots := agentSpots(n)
		var got []int
		byRow := map[int][]int{}
		for _, s := range spots {
			if s.row == len(got) {
				got = append(got, 0)
			}
			got[s.row]++
			byRow[s.row] = append(byRow[s.row], s.x)
		}
		if w, ok := want[n]; ok && !slices.Equal(got, w) {
			t.Errorf("%d agents : rangées %v, attendu %v", n, got, w)
		}
		if len(spots) != min(n, capacity) {
			t.Errorf("%d agents : %d places, attendu %d", n, len(spots), min(n, capacity))
		}
		fewest, room := 0, 0
		for room < min(n, capacity) {
			room += agentRows[fewest].cap
			fewest++
		}
		if len(got) != fewest {
			t.Errorf("%d agents : %d rangées, %d suffisent", n, len(got), fewest)
		}
		if len(got) > 0 && slices.Max(got)-slices.Min(got) > 1 {
			t.Errorf("%d agents : rangées %v, pas à parts égales", n, got)
		}
		for r := 1; r < len(got); r++ {
			for _, x := range byRow[r] {
				for _, y := range byRow[r-1] {
					if (x-y)/(agentStep/2)%2 == 0 {
						t.Errorf("%d agents : rangées %d et %d alignées en x=%d / %d", n, r-1, r, y, x)
					}
				}
			}
		}
	}
}

// De 1 à bien plus d'agents que de places, sur chacun de trois clawd côte à côte, île
// ou pas, et à de nombreux instants (chaque particule flotte à son rythme) : les
// particules restent dans la fenêtre, ne se touchent pas entre elles (même en
// diagonale), ne touchent pas la tête, et le tas ne passe pas au-dessus des voisins.
// Jusqu'à une rangée pleine, rien ne change par rapport à la ligne d'origine ; au-delà
// de ce que portent les rangées, la dernière place est la flèche agent_overflow.
func TestAgentStackFitsAboveTheHead(t *testing.T) {
	capacity := 0
	for _, r := range agentRows {
		capacity += r.cap
	}
	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for _, kinds := range [][]session.AgentKind{
		{session.AgentWorking}, // que des grandes : le cas serré
		{session.AgentWorking, session.AgentWorking, session.AgentIdle, session.AgentThrottle},
	} {
		testAgentStack(t, capacity, kinds, t0)
	}
}

func testAgentStack(t *testing.T, capacity int, kinds []session.AgentKind, t0 time.Time) {
	t.Helper()
	for _, hide := range []bool{false, true} {
		a := agentApp(t, hide, t0)
		u, w, h := a.ui, a.W/a.ui, a.H/a.ui
		owner := make([]int, w*h)
		for i, v := range a.views {
			head := heads(a, i, w, h)
			lo, hi := -1, w // le tas reste entre le corps du voisin de gauche et celui du voisin de droite
			if i > 0 {
				lo = bodyBox(a, i-1).Max.X - 1
			}
			if i < len(a.views)-1 {
				hi = bodyBox(a, i+1).Min.X
			}
			for n := 1; n <= capacity+3; n++ {
				states := make([]session.AgentState, n)
				for k := range states {
					states[k] = session.AgentState{ID: fmt.Sprintf("agent-%d-%d", n, k), Kind: kinds[k%len(kinds)]}
				}
				arrow := map[int]bool{} // les hauteurs prises par la flèche : elle flotte comme les étoiles
				for step := range 300 {
					now := t0.Add(time.Duration(step) * 13 * time.Millisecond)
					a.layoutAgents(i, v, states, now)
					ps := v.particles
					where := fmt.Sprintf("île cachée=%v, clawd %d, %d agents, +%v", hide, i, n, now.Sub(t0))
					if n > capacity && len(ps) > 0 {
						arrow[ps[len(ps)-1].at.Y] = true
					}
					if n <= agentRows[0].cap {
						if want := oneRow(a, i, states, now); !slices.Equal(ps, want) {
							t.Fatalf("%s : une seule rangée doit rester la ligne d'origine\n%v\n%v", where, ps, want)
						}
					}
					if want := min(n, capacity); len(ps) != want {
						t.Fatalf("%s : %d particules, attendu %d", where, len(ps), want)
					}
					for k, p := range ps {
						want, what := a.agentFX[states[k].Kind], "le sprite de son agent"
						if n > capacity && k == len(ps)-1 {
							want, what = a.agentMore, "agent_overflow"
						}
						if p.img != want {
							t.Fatalf("%s : particule %d, attendu %s", where, k, what)
						}
					}
					clear(owner)
					for k, p := range ps {
						eachPixel(p, u, func(q image.Point) {
							if q.X < 0 || q.Y < 0 || q.X >= w || q.Y >= h {
								t.Fatalf("%s : particule %d hors de la fenêtre en %v (%dx%d)", where, k, q, w, h)
							}
							if q.X <= lo || q.X >= hi {
								t.Fatalf("%s : particule %d en x=%d, au-dessus d'un voisin (corps jusqu'à %d et dès %d)", where, k, q.X, lo, hi)
							}
							for dy := -1; dy <= 1; dy++ {
								for dx := -1; dx <= 1; dx++ {
									x, y := q.X+dx, q.Y+dy
									if x < 0 || y < 0 || x >= w || y >= h {
										continue
									}
									if head[y*w+x] {
										t.Fatalf("%s : particule %d touche la tête en %v", where, k, q)
									}
									if o := owner[y*w+x]; o != 0 && o != k+1 {
										t.Fatalf("%s : particules %d et %d se touchent en %v", where, o-1, k, q)
									}
								}
							}
							owner[q.Y*w+q.X] = k + 1
						})
					}
				}
				if n > capacity && len(arrow) != 2 {
					t.Fatalf("île cachée=%v, clawd %d, %d agents : la flèche prend %d hauteurs, attendu 2 (elle flotte comme les étoiles)", hide, i, n, len(arrow))
				}
			}
		}
	}
}

// Le panneau d'attente de l'alerte (comme tout effet du corps) passe devant les
// particules ; le corps reste le premier calque, celui où s'ancre l'étiquette.
func TestBodyFXDrawnOverAgentParticles(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	a := agentApp(t, false, t0)
	v := a.views[1]
	v.look = mood.Look{Body: mood.BodyAlert, Emotion: mood.Neutral}
	v.pose = avatar.Pose{FX: []int{0}}
	states := make([]session.AgentState, 4)
	for k := range states {
		states[k] = session.AgentState{ID: fmt.Sprint(k), Kind: session.AgentWorking}
	}
	a.layoutAgents(1, v, states, t0)
	ls := a.layout(1, v)
	if ls[0].img != a.char.Bodies["alert"].Frames[0].Image {
		t.Fatal("le premier calque doit rester le corps")
	}
	sign := slices.IndexFunc(ls, func(p placed) bool { return p.img == a.char.FX["waiting_sign"].Frames[0].Image })
	last := slices.IndexFunc(ls, func(p placed) bool { return p.img == a.agentFX[session.AgentWorking] }) + len(states) - 1
	if sign < 0 || last < len(states)-1 {
		t.Fatalf("panneau en %d, particules jusqu'à %d : les deux doivent être dessinés", sign, last)
	}
	if sign < last {
		t.Errorf("panneau en %d, sous la dernière particule (%d) : il doit passer devant", sign, last)
	}
}

// agentApp : trois clawd côte à côte, avec les sprites des particules de sous-agents.
func agentApp(t *testing.T, hide bool, t0 time.Time) *app {
	t.Helper()
	a := testApp(t, prefs.Prefs{HideIsland: hide})
	var err error
	if a.agentFX, a.agentMore, err = loadAgentFX(); err != nil {
		t.Fatal(err)
	}
	a.ov, a.rng, a.cfg = &fakeOverlay{}, rand.New(rand.NewSource(1)), mood.DefaultConfig
	for _, id := range []string{"a", "b", "c"} {
		a.store.Apply(session.Event{Session: id, Name: "UserPromptSubmit", Cwd: id}, t0)
	}
	a.update(t0)
	if len(a.views) != 3 {
		t.Fatalf("%d bonhommes, attendu 3", len(a.views))
	}
	return a
}

// oneRow : la ligne d'avant les rangées (centrée, chaque particule à sa hauteur propre).
func oneRow(a *app, i int, states []session.AgentState, now time.Time) []placed {
	u := a.ui
	center := a.slotsX0 + i*a.crowd.slot + spriteW/2
	rowW := (len(states)-1)*agentStep + agentCell
	start := max(1, min(center-rowW/2, a.W/u-1-rowW))
	var out []placed
	for k, s := range states {
		img := a.agentFX[s.Kind]
		pw, ph := img.Bounds().Dx(), img.Bounds().Dy()
		period, phase, stagger := agentHover(s.ID)
		x := start + k*agentStep + (agentCell-pw)/2
		top := agentBase + stagger + hoverUp(now, period, phase) + ph
		out = append(out, placed{img: img, at: image.Pt(x*u, a.ground-top*u), transient: true})
	}
	return out
}

// heads : les pixels d'art que le clawd i peut dessiner, toutes poses confondues, sans
// les effets qui montent exprès dans la zone des particules (bulle de sommeil, panneau
// d'attente, piston du compactage, roche qui retombe du ciel).
func heads(a *app, i, w, h int) []bool {
	skip := map[string]bool{"sleeping_bubble": true, "waiting_sign": true, "compacting_piston": true, "mining_rock": true}
	mask := make([]bool, w*h)
	for _, b := range a.char.Bodies {
		for _, fr := range b.Frames {
			ls := []avatar.Sprite{{Image: fr.Image}}
			for _, name := range b.FX {
				if !skip[name] {
					ls = append(ls, a.char.FX[name].Frames...)
				}
			}
			for _, p := range a.place(i, ls) {
				eachPixel(p, a.ui, func(q image.Point) {
					if q.X >= 0 && q.Y >= 0 && q.X < w && q.Y < h {
						mask[q.Y*w+q.X] = true
					}
				})
			}
		}
	}
	return mask
}

// bodyBox : les pixels d'art qu'occupe le corps au repos du clawd j.
func bodyBox(a *app, j int) image.Rectangle {
	var r image.Rectangle
	for _, fr := range a.char.Bodies["normal"].Frames {
		for _, p := range a.place(j, []avatar.Sprite{{Image: fr.Image}}) {
			eachPixel(p, a.ui, func(q image.Point) { r = r.Union(image.Rectangle{Min: q, Max: q.Add(image.Pt(1, 1))}) })
		}
	}
	return r
}

// eachPixel appelle f pour chaque pixel opaque de p, en pixels d'art de la fenêtre.
func eachPixel(p placed, u int, f func(image.Point)) {
	b := p.img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if p.img.NRGBAAt(x, y).A != 0 {
				f(image.Pt(p.at.X/u+x-b.Min.X, p.at.Y/u+y-b.Min.Y))
			}
		}
	}
}
