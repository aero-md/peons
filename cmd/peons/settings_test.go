package main

import (
	"strings"
	"testing"
	"time"

	"peons/assets"
	"peons/internal/avatar"
	"peons/internal/mood"
	"peons/internal/session"
)

// Les glissières « … pendant » : 0 min, de minute en minute jusqu'à 10, de cinq en cinq
// jusqu'à 120, puis « toujours ».
func TestSpanSteps(t *testing.T) {
	if len(spanSteps) != 32 || spanSteps[0] != 1 || spanSteps[9] != 10 || spanSteps[10] != 15 || spanSteps[31] != 120 {
		t.Fatalf("spanSteps = %v", spanSteps)
	}
	for d, want := range map[time.Duration]int{
		0:                 0, // tout à gauche : la phase est sautée
		time.Minute:       1,
		10 * time.Minute:  10,
		15 * time.Minute:  11,
		120 * time.Minute: 32,
		500 * time.Minute: 32, // au-delà : la dernière durée, pas « toujours »
		mood.Forever:      33, // tout à droite
		20 * time.Second:  1,  // valeur venue d'un drapeau : la plus proche
		12 * time.Minute:  10, // entre 10 et 15 : 10 est plus près
		13 * time.Minute:  11,
	} {
		if got := spanIndex(d); got != want {
			t.Errorf("spanIndex(%v) = %d, attendu %d", d, got, want)
		}
	}
	for i, want := range map[int]string{0: "0 min", 1: "1 min", 32: "120 min", 33: "toujours"} {
		if got := fmtSpan(spanDur(i)); got != want {
			t.Errorf("cran %d : %q, attendu %q", i, got, want)
		}
	}
	for i := range len(spanSteps) + 2 { // chaque cran ramène à lui-même
		if got := spanIndex(spanDur(i)); got != i {
			t.Errorf("cran %d → %v → cran %d", i, spanDur(i), got)
		}
	}
}

// La glissière « Part après » : 2 h (le défaut) tombe sur un cran, l'affichage reste lisible.
func TestExpireSteps(t *testing.T) {
	if i := stepIndex(expireSteps, session.ExpireAfter); expireSteps[i] != 120 {
		t.Errorf("défaut sur %d min, attendu 120", expireSteps[i])
	}
	if i := stepIndex(expireSteps, 100*time.Hour); i != len(expireSteps)-1 {
		t.Errorf("au-delà de 24 h : cran %d, attendu le dernier", i)
	}
	// le cran du bout : « jamais » (et « toujours » pour les humeurs)
	if i := stepIndex(expireSteps, mood.Forever); i != len(expireSteps) || stepDur(expireSteps, i) != mood.Forever {
		t.Errorf("jamais : cran %d", i)
	}
	// prefs.json : 0 y veut dire « défaut », une vraie durée nulle a sa propre valeur
	for _, d := range []time.Duration{mood.Forever, 45 * time.Minute, 0} {
		if m := toPref(d); m == 0 || fromPref(m) != d {
			t.Errorf("prefs.json : %v ne revient pas pareil (%d)", d, m)
		}
	}
	for d, want := range map[time.Duration]string{
		mood.Forever:     "jamais",
		45 * time.Minute: "45 min",
		time.Hour:        "1 h",
		90 * time.Minute: "1 h 30 min",
		24 * time.Hour:   "24 h",
	} {
		if got := fmtExpire(d); got != want {
			t.Errorf("fmtExpire(%v) = %q, attendu %q", d, got, want)
		}
	}
}

// L'état dit ce que fait la session, jamais son humeur (elle a sa ligne à elle).
func TestStateLabelIsActivityOnly(t *testing.T) {
	for _, c := range []struct {
		snap mood.Snapshot
		want string
	}{
		{mood.Snapshot{Activity: mood.Working}, "travaille"},
		{mood.Snapshot{Activity: mood.Awaiting}, "attend une réponse"},
		{mood.Snapshot{Activity: mood.Compacting}, "compacte son contexte"},
		{mood.Snapshot{Activity: mood.Idle, Waiting: true}, "attend ses sous-agents"},
		{mood.Snapshot{Activity: mood.Idle}, "inactif"},
		{mood.Snapshot{Activity: mood.Idle, Answered: true}, "inactif"}, // content, mais l'état n'en dit rien
	} {
		if got := stateLabel(c.snap); got != c.want {
			t.Errorf("stateLabel(%+v) = %q, attendu %q", c.snap, got, c.want)
		}
	}
}

// Le détail compte les sous-agents vivants et dit ce qu'ils font.
func TestFmtAgents(t *testing.T) {
	work, wait, idle := session.AgentWorking, session.AgentThrottle, session.AgentIdle
	states := func(kinds ...session.AgentKind) (out []session.AgentState) {
		for j, k := range kinds {
			out = append(out, session.AgentState{ID: string(rune('a' + j)), Kind: k})
		}
		return out
	}
	for _, c := range []struct {
		in   []session.AgentState
		want string
	}{
		{nil, "aucun"},
		{states(work), "1 (au travail)"},
		{states(work, work), "2 (au travail)"},
		{states(idle, idle), "2 (inactifs)"},
		{states(wait), "1 (attendu)"},
		{states(work, idle, work), "3 (2 au travail, 1 inactif)"},
		{states(idle, wait, wait, work), "4 (1 au travail, 2 attendus, 1 inactif)"},
	} {
		if got := fmtAgents(c.in); got != c.want {
			t.Errorf("fmtAgents(%v) = %q, attendu %q", c.in, got, c.want)
		}
	}
}

// La poignée tombe sur la position la plus proche, bornée aux extrémités.
func TestSliderPos(t *testing.T) {
	sl := sliderHit{lo: 100, hi: 400, n: 4} // positions en 100, 200, 300, 400
	for x, want := range map[int]int{100: 0, 149: 0, 151: 1, 200: 1, 340: 2, 400: 3, -50: 0, 900: 3} {
		if got := sl.pos(x); got != want {
			t.Errorf("pos(%d) = %d, attendu %d", x, got, want)
		}
	}
	if got := (sliderHit{lo: 100, hi: 400, n: 1}).pos(300); got != 0 {
		t.Errorf("une seule position : %d", got)
	}
}

// Les mesures des réglages sont des multiples entiers de l'échelle de l'écran arrondie :
// la police pixel et le clawd restent nets.
func TestPixelUnit(t *testing.T) {
	for in, want := range map[float64]int{0.5: 1, 1: 1, 1.25: 1, 1.5: 2, 1.75: 2, 2: 2, 2.5: 3, 3: 3} {
		if got := pixelUnit(in); got != want {
			t.Errorf("pixelUnit(%g) = %d, attendu %d", in, got, want)
		}
	}
}

// La poignée est le clawd rogné à ses pixels : bras compris, un peu plus large que
// haut, agrandi d'un nombre entier de fois.
func TestHandleIsTheCroppedClawd(t *testing.T) {
	char, err := avatar.Load(assets.FS, "characters/clawd")
	if err != nil {
		t.Fatal(err)
	}
	clawd, err := char.Compose("normal", 0, "neutral")
	if err != nil {
		t.Fatal(err)
	}
	b := opaqueBounds(clawd)
	if b.Dx() <= b.Dy() || b.Dx() > 2*b.Dy() {
		t.Fatalf("clawd rogné %v : attendu un peu plus large que haut", b.Size())
	}
	for k := 1; k <= 3; k++ {
		on, off := handlePics(clawd, k)
		if on.Rect.Size() != b.Size().Mul(k) || off.Rect.Size() != on.Rect.Size() {
			t.Errorf("k=%d : poignée %v / %v, attendu %v", k, on.Rect.Size(), off.Rect.Size(), b.Size().Mul(k))
		}
	}
}

func TestClampScale(t *testing.T) {
	for in, want := range map[int]int{-3: minScale, 0: minScale, 1: 1, 3: 3, 8: 8, 9: maxScale, 100: maxScale} {
		if got := clampScale(in); got != want {
			t.Errorf("clampScale(%d) = %d, attendu %d", in, got, want)
		}
	}
	if minScale != 1 {
		t.Error("1× doit rester possible : un pixel d'écran par pixel du sprite")
	}
}

func TestFormatting(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Second:                          "0 s",
		12 * time.Second:                      "12 s",
		185 * time.Second:                     "3 min 05 s",
		time.Hour + 2*time.Minute:             "1 h 02 min",
		26*time.Hour + 30*time.Minute:         "26 h 30 min",
		59*time.Second + 600*time.Millisecond: "1 min 00 s",
	} {
		if got := fmtDur(d); got != want {
			t.Errorf("fmtDur(%v) = %q, attendu %q", d, got, want)
		}
	}
	if got := fmtSpan(2 * time.Minute); got != "2 min" {
		t.Errorf("fmtSpan = %q", got)
	}
	if got := fmtSpan(20 * time.Second); got != "20 s" {
		t.Errorf("fmtSpan = %q", got)
	}
	lines := wrap("un deux trois quatre cinq", func(l string) bool { return len([]rune(l)) <= 9 })
	if len(lines) != 4 || lines[0] != "un deux" || lines[1] != "trois" || lines[3] != "cinq" {
		t.Errorf("wrap = %q", lines)
	}
}

// fit coupe à la largeur, en pixels de la police pixel (8 par caractère, gras : un de plus).
func TestFit(t *testing.T) {
	s := &settings{k: 1}
	if err := s.loadFaces(); err != nil {
		t.Fatal(err)
	}
	defer s.closeFaces()
	for _, c := range []struct {
		in   string
		st   textStyle
		w    int
		want string
	}{
		{"abcdef", styleBody, 48, "abcdef"},
		{"abcdef", styleBody, 47, "abcd…"},
		{"éé", styleBody, 16, "éé"},
		{"abcdef", styleBold, 48, "abcd…"}, // le gras prend un pixel de plus
		{"abcdef", styleTitle, 48, "ab…"},  // le titre est au double
	} {
		if got := s.fit(c.in, c.st, c.w); got != c.want {
			t.Errorf("fit(%q, %d, %d) = %q, attendu %q", c.in, c.st, c.w, got, c.want)
		}
	}
}

func TestTruncate(t *testing.T) {
	long := strings.Repeat("é", 60)
	for in, want := range map[string]string{"court": "court", strings.Repeat("a", 50): strings.Repeat("a", 50), strings.Repeat("a", 51): strings.Repeat("a", 50) + "…", long: strings.Repeat("é", 50) + "…"} {
		if got := truncate(in, maxNameLen); got != want {
			t.Errorf("truncate(%.12q…) = %.12q…, attendu %.12q…", in, got, want)
		}
	}
}
