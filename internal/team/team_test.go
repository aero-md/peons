package team

import (
	"fmt"
	"slices"
	"testing"
)

// first : tirage déterministe, toujours la première couleur libre.
func first(int) int { return 0 }

func TestNoTeamByDefault(t *testing.T) {
	r := New(first)
	if _, _, ok := r.Of("a"); ok {
		t.Fatal("une session hors équipe ne doit pas avoir d'équipe")
	}
	if got := r.Order([]string{"a", "b"}); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("ordre sans équipe changé : %v", got)
	}
}

func TestCreateAndJoin(t *testing.T) {
	r := New(first)
	tm := r.Create("t1", "chef")
	if tm == nil || !r.Join("t1", "w1") || !r.Join("t1", "w2") {
		t.Fatal("création ou ajout refusé")
	}
	if got, role, ok := r.Of("chef"); !ok || got != tm || role != Chef {
		t.Fatalf("chef : %v %v %v", got, role, ok)
	}
	if got, role, ok := r.Of("w2"); !ok || got != tm || role != Ouvrier {
		t.Fatalf("ouvrier : %v %v %v", got, role, ok)
	}
	if r.Join("inconnue", "x") {
		t.Fatal("rejoindre une équipe inexistante doit échouer")
	}
	if r.Create("t1", "autre") != nil {
		t.Fatal("un id d'équipe déjà pris doit être refusé")
	}
}

// Le diamant n'est donné que quand les cinq autres couleurs sont prises.
func TestDiamondLast(t *testing.T) {
	for trial := 0; trial < 200; trial++ {
		r := New(nil) // vrai tirage
		seen := map[Color]bool{}
		for i := 0; i < 5; i++ {
			c := r.Create(fmt.Sprint("t", i), fmt.Sprint("c", i)).Color
			if c == Diamant {
				t.Fatalf("diamant donné alors que %d couleurs seulement étaient prises", i)
			}
			if seen[c] {
				t.Fatalf("couleur %v donnée deux fois alors qu'il en restait de libres", c)
			}
			seen[c] = true
		}
		if c := r.Create("t5", "c5").Color; c != Diamant {
			t.Fatalf("6e équipe : %v, diamant attendu", c)
		}
	}
}

// Une autre pioche par défaut : c'est elle qui est donnée en dernier, et le diamant
// devient une couleur comme les autres.
func TestDefaultPickaxeLast(t *testing.T) {
	for trial := 0; trial < 200; trial++ {
		r := New(nil)
		r.SetDefault(Or)
		seen := map[Color]bool{}
		for i := 0; i < 5; i++ {
			c := r.Create(fmt.Sprint("t", i), fmt.Sprint("c", i)).Color
			if c == Or || seen[c] {
				t.Fatalf("équipe %d : %v (déjà données : %v)", i+1, c, seen)
			}
			seen[c] = true
		}
		if !seen[Diamant] {
			t.Fatalf("le diamant doit être donné avant l'or : %v", seen)
		}
		if c := r.Create("t5", "c5").Color; c != Or {
			t.Fatalf("6e équipe : %v, or attendu", c)
		}
	}
	r := New(first)
	r.SetDefault(Color(99)) // ignorée : le diamant reste la pioche par défaut
	for i := 0; i < 5; i++ {
		if c := r.Create(fmt.Sprint("t", i), fmt.Sprint("c", i)).Color; c == Diamant {
			t.Fatalf("couleur invalide acceptée : diamant donné à l'équipe %d", i+1)
		}
	}
}

// Le tirage se fait parmi les couleurs libres hors diamant.
func TestRandomAmongFree(t *testing.T) {
	var asked []int
	r := New(func(n int) int { asked = append(asked, n); return n - 1 })
	if c := r.Create("t0", "c0").Color; c != Netherite {
		t.Fatalf("dernière des 5 libres : %v, netherite attendu", c)
	}
	r.Create("t1", "c1")
	if !slices.Equal(asked, []int{5, 4}) {
		t.Fatalf("tirages parmi %v couleurs, attendu [5 4]", asked)
	}
}

// Toutes prises : on reprend le cycle dans l'ordre de création des équipes.
func TestCycleWhenAllTaken(t *testing.T) {
	r := New(func(n int) int { return n / 2 }) // ordre de création ≠ ordre des couleurs
	var created []Color
	for i := 0; i < 6; i++ {
		created = append(created, r.Create(fmt.Sprint("t", i), fmt.Sprint("c", i)).Color)
	}
	for i := 0; i < 8; i++ {
		got := r.Create(fmt.Sprint("x", i), fmt.Sprint("d", i)).Color
		if want := created[i%6]; got != want {
			t.Fatalf("équipe %d en trop : %v, attendu %v (ordre de création %v)", i+7, got, want, created)
		}
	}
}

// Une couleur libérée est reprise avant de recommencer le cycle.
func TestFreedColorIsReused(t *testing.T) {
	r := New(first)
	for i := 0; i < 6; i++ {
		r.Create(fmt.Sprint("t", i), fmt.Sprint("c", i))
	}
	freed := r.byID("t2").Color
	r.Leave("c2")
	if c := r.Create("n", "cn").Color; c != freed {
		t.Fatalf("couleur %v, attendu la couleur libérée %v", c, freed)
	}
}

// L'équipe vit jusqu'à son dernier membre, chef compris.
func TestTeamLivesUntilLastMember(t *testing.T) {
	r := New(first)
	r.Create("t", "chef")
	r.Join("t", "w1")
	r.Join("t", "w2")
	r.Leave("chef")
	if tm, role, ok := r.Of("w1"); !ok || role != Ouvrier || tm.Chief != "" {
		t.Fatal("les ouvriers doivent rester en équipe après le départ du chef")
	}
	r.Leave("w1")
	if len(r.Teams()) != 1 {
		t.Fatal("l'équipe doit vivre tant qu'il reste un ouvrier")
	}
	r.Leave("w2")
	if len(r.Teams()) != 0 {
		t.Fatal("l'équipe doit disparaître avec son dernier membre")
	}
}

// /resume ou /clear : la nouvelle session garde la place et le rôle de l'ancienne.
func TestRelayKeepsPlace(t *testing.T) {
	r := New(first)
	r.Create("t", "chef")
	r.Join("t", "w1")
	r.Join("t", "w2")
	r.Relay("w1", "w1b")
	r.Relay("chef", "chef2")
	tm := r.Teams()[0]
	if tm.Chief != "chef2" || !slices.Equal(tm.Members, []string{"w1b", "w2"}) {
		t.Fatalf("après relais : chef %q, ouvriers %v", tm.Chief, tm.Members)
	}
	r.Relay("hors", "x") // hors équipe : rien
	if _, _, ok := r.Of("x"); ok {
		t.Fatal("le relais d'une session hors équipe ne doit pas créer de membre")
	}
}

// Sur l'île : chaque équipe est un bloc, le chef puis ses ouvriers à sa droite, à la
// place de son premier membre ; les autres gardent leur ordre.
func TestOrder(t *testing.T) {
	r := New(first)
	r.Create("t1", "chef1")
	r.Join("t1", "w1")
	r.Join("t1", "w2")
	r.Create("t2", "chef2")
	r.Join("t2", "v1")
	in := []string{"a", "chef1", "b", "chef2", "w1", "c", "v1", "w2"}
	want := []string{"a", "chef1", "w1", "w2", "b", "chef2", "v1", "c"}
	if got := r.Order(in); !slices.Equal(got, want) {
		t.Fatalf("ordre %v, attendu %v", got, want)
	}
	// chef parti : le bloc se pose à la place du premier ouvrier affiché
	r.Leave("chef1")
	in = []string{"a", "b", "w1", "c", "w2"}
	want = []string{"a", "b", "w1", "w2", "c"}
	if got := r.Order(in); !slices.Equal(got, want) {
		t.Fatalf("sans chef : %v, attendu %v", got, want)
	}
	// membre caché (pas dans la liste affichée) : ignoré
	if got := r.Order([]string{"w2", "a"}); !slices.Equal(got, []string{"w2", "a"}) {
		t.Fatalf("membre caché : %v", got)
	}
}

// L'état sauvé redonne les mêmes équipes, couleurs et cycle ; un état abîmé est assaini.
func TestStateRoundTrip(t *testing.T) {
	r := New(first)
	for i := 0; i < 7; i++ { // 7 : le cycle a commencé
		r.Create(fmt.Sprint("t", i), fmt.Sprint("c", i))
	}
	r.Join("t0", "w")
	s := r.State()
	s.Teams[0].Members[0] = "w" // la copie ne doit pas partager ses tranches
	back := New(first)
	back.Restore(s)
	if fmt.Sprint(back.State()) != fmt.Sprint(r.State()) {
		t.Fatalf("après restauration :\n%v\nattendu :\n%v", back.State(), r.State())
	}
	if a, b := back.Create("n", "cn").Color, r.Create("n", "cn").Color; a != b {
		t.Fatalf("le cycle ne reprend pas au même endroit : %v, attendu %v", a, b)
	}
	bad := State{Teams: []Team{
		{ID: "", Color: Or, Chief: "x"},                                // sans id
		{ID: "a", Color: 42, Chief: "y"},                               // couleur inconnue
		{ID: "b", Color: Fer},                                          // vide
		{ID: "c", Color: Fer, Chief: "z", Members: []string{"z", "m"}}, // z en double
		{ID: "c", Color: Or, Chief: "q"},                               // id en double
		{ID: "d", Color: Or, Members: []string{"m"}},                   // m déjà dans c
	}}
	r2 := New(first)
	r2.Restore(bad)
	got := r2.State().Teams
	if len(got) != 1 || got[0].ID != "c" || got[0].Chief != "z" || !slices.Equal(got[0].Members, []string{"m"}) {
		t.Fatalf("état abîmé mal assaini : %+v", got)
	}
}

// Les numéros d'ouvriers ne reviennent jamais, même après un départ, ni après une reprise.
func TestHireNumbersNeverRepeat(t *testing.T) {
	r := New(first)
	r.Create("t", "c")
	if a, b := r.Hire("t"), r.Hire("t"); a != 1 || b != 2 {
		t.Fatalf("numéros %d, %d", a, b)
	}
	r.Join("t", "w1")
	r.Leave("w1")
	back := New(first)
	back.Restore(r.State())
	if n := back.Hire("t"); n != 3 {
		t.Fatalf("après reprise : %d, attendu 3", n)
	}
	if r.Hire("inconnue") != 0 {
		t.Fatal("équipe inconnue : 0")
	}
}

// Une session ne peut être que dans une équipe à la fois.
func TestOneTeamPerSession(t *testing.T) {
	r := New(first)
	r.Create("t1", "c1")
	r.Create("t2", "c2")
	r.Join("t1", "w")
	r.Join("t2", "w")
	if tm, _, _ := r.Of("w"); tm.ID != "t2" || len(r.byID("t1").Members) != 0 {
		t.Fatal("rejoindre une autre équipe doit quitter la première")
	}
	// un ouvrier qui devient chef quitte son équipe
	r.Create("t3", "w")
	if tm, role, _ := r.Of("w"); tm.ID != "t3" || role != Chef {
		t.Fatal("le nouveau chef doit quitter son ancienne équipe")
	}
}
