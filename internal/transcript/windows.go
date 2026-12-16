package transcript

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
)

// KnownWindow : la fenêtre de contexte d'un modèle, d'après la documentation
// d'Anthropic (platform.claude.com/docs/en/models/overview, décembre 2026).
// Retired : retiré de l'API ; reconnu, mais pas proposé dans les réglages.
type KnownWindow struct {
	Model   string
	Window  int
	Retired bool
}

// Known : les modèles connus, du plus récent au plus ancien. Un modèle absent
// retombe sur DefaultWindow (et passe à LargeWindow dès que l'usage la dépasse).
var Known = []KnownWindow{
	{"claude-fable-5-2", LargeWindow, false},
	{"claude-opus-5-5", LargeWindow, false},
	{"claude-sonnet-5-5", LargeWindow, false},
	{"claude-haiku-5-5", LargeWindow, false},
	{"claude-mythos-5-2", LargeWindow, false},
	{"claude-fable-5-1", LargeWindow, false},
	{"claude-mythos-5-1", LargeWindow, false},
	{"claude-fable-5", LargeWindow, false},
	{"claude-mythos-5", LargeWindow, false},
	{"claude-opus-5", LargeWindow, false},
	{"claude-sonnet-5", LargeWindow, false},
	{"claude-opus-4-8", LargeWindow, false},
	{"claude-opus-4-7", LargeWindow, false},
	{"claude-opus-4-6", LargeWindow, false},
	{"claude-sonnet-4-6", LargeWindow, false},
	{"claude-opus-4-5", DefaultWindow, false},
	{"claude-haiku-4-5", DefaultWindow, false},
	{"claude-sonnet-4-5", DefaultWindow, true},
	{"claude-opus-4-1", DefaultWindow, true},
	{"claude-opus-4", DefaultWindow, true},
	{"claude-sonnet-4", DefaultWindow, true},
}

// overrides : les fenêtres réglées à la main (prefs.json), par modèle canonique.
var overrides atomic.Pointer[map[string]int]

// SetOverrides remplace les fenêtres réglées à la main. Les clés sont des modèles,
// ramenés à leur forme canonique ; une valeur ≤ 0 est ignorée. Sûr depuis n'importe
// quel fil.
func SetOverrides(m map[string]int) {
	clean := make(map[string]int, len(m))
	for k, v := range m {
		if k = Canonical(k); k != "" && v > 0 {
			clean[k] = v
		}
	}
	overrides.Store(&clean)
}

// hidden : les modèles retirés de la liste par l'utilisateur, en forme canonique.
var hidden atomic.Pointer[[]string]

// SetHidden remplace les modèles retirés de la liste. Un modèle retiré n'est plus
// proposé (Listed), même vu dans une session, et le tableau des modèles connus
// l'ignore : il est traité comme un modèle inconnu. Sûr depuis n'importe quel fil.
func SetHidden(models []string) {
	var clean []string
	for _, m := range models {
		if m = Canonical(m); m != "" && !slices.Contains(clean, m) {
			clean = append(clean, m)
		}
	}
	hidden.Store(&clean)
}

// Hidden dit si un modèle (canonique) a été retiré de la liste.
func Hidden(model string) bool {
	p := hidden.Load()
	return p != nil && slices.Contains(*p, model)
}

// Overrides : une copie des fenêtres réglées à la main.
func Overrides() map[string]int {
	if p := overrides.Load(); p != nil {
		return maps.Clone(*p)
	}
	return map[string]int{}
}

// dated : le suffixe de date des anciens identifiants (claude-haiku-4-5-20251001).
var dated = regexp.MustCompile(`-\d{8}$`)

// Canonical ramène un identifiant de modèle à la forme du tableau : en minuscules,
// sans préfixe de plateforme (global.anthropic.…), sans « [1m] », sans date
// (-20251001 ou @20251001).
func Canonical(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	m = strings.ReplaceAll(m, "[1m]", "")
	if i := strings.Index(m, "claude-"); i > 0 {
		m = m[i:]
	}
	if i := strings.IndexByte(m, '@'); i >= 0 {
		m = m[:i]
	}
	m = strings.TrimSuffix(m, "-v1:0") // Bedrock
	return dated.ReplaceAllString(m, "")
}

// KnownFor : la fenêtre connue d'un modèle canonique, sans réglage manuel.
func KnownFor(model string) (int, bool) {
	for _, k := range Known {
		if k.Model == model {
			return k.Window, true
		}
	}
	return 0, false
}

// baseWindow : la fenêtre d'un modèle avant de regarder l'usage. Le réglage manuel
// passe en premier, puis « [1m] », puis le tableau des modèles connus.
func baseWindow(model string) int {
	c := Canonical(model)
	if p := overrides.Load(); p != nil {
		if w, ok := (*p)[c]; ok {
			return w
		}
	}
	if strings.Contains(strings.ToLower(model), "[1m]") {
		return LargeWindow
	}
	if w, ok := KnownFor(c); ok && !Hidden(c) {
		return w
	}
	return DefaultWindow
}

// Listed : les modèles à proposer dans les réglages, dans l'ordre : les modèles
// connus encore servis, puis ceux qu'on a vus (seen) ou réglés à la main, hors du
// tableau, triés. Les modèles retirés (SetHidden) n'y sont pas.
func Listed(seen []string) []string {
	var out []string
	for _, k := range Known {
		if !k.Retired && !Hidden(k.Model) {
			out = append(out, k.Model)
		}
	}
	var extra []string
	add := func(m string) {
		if m = Canonical(m); m != "" && m != "<synthetic>" && !Hidden(m) && !slices.Contains(out, m) && !slices.Contains(extra, m) {
			extra = append(extra, m)
		}
	}
	for _, m := range seen {
		add(m)
	}
	for m := range Overrides() {
		add(m)
	}
	slices.Sort(extra)
	return append(out, extra...)
}
