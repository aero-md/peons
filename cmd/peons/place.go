package main

import "image"

// workArea est la zone utilisable de l'écran qui porte le plus de r (ou le plus proche
// si r est hors de tout écran) : l'écran moins la barre des tâches, où qu'elle soit
// et quelle que soit sa taille. ok est faux si l'OS ne répond pas.
func workArea(r image.Rectangle) (area image.Rectangle, ok bool) {
	if uiWnd.Load() == 0 { // interface pas montée (les tests) : pas d'écran à consulter
		return image.Rectangle{}, false
	}
	_, work, ok := monitorBounds(monitorFromRect(r, monitorNearest))
	if !ok || work.Empty() {
		return image.Rectangle{}, false
	}
	return work, true
}

// clampTo ramène le rectangle r dans area, sans le redimensionner. Si r est plus
// grand que area, son coin haut-gauche reste visible.
func clampTo(r, area image.Rectangle) image.Point {
	x := max(min(r.Min.X, area.Max.X-r.Dx()), area.Min.X)
	y := max(min(r.Min.Y, area.Max.Y-r.Dy()), area.Min.Y)
	return image.Pt(x, y)
}

// scaleFor : la plus grande échelle, au plus want, à laquelle une fenêtre large de w
// pixels d'art tient dans room pixels d'écran ; minScale si même celle-là déborde.
func scaleFor(want, w, room int) int {
	if w <= 0 {
		return want
	}
	return max(minScale, min(want, room/w))
}

// fitScale : l'échelle des clawd pour une fenêtre de n emplacements. C'est celle
// voulue (scale), sauf si la fenêtre déborderait en largeur de l'écran où elle est
// ancrée (centerX, top) : alors la plus grande qui y tient. Elle remonte d'elle-même
// quand la place revient. Sans écran à consulter (les tests) : celle voulue.
func (a *app) fitScale(n int) int {
	area, ok := workArea(image.Rect(a.centerX, a.top, a.centerX+1, a.top+1))
	if !ok {
		return a.scale
	}
	return scaleFor(a.scale, a.frameFor(n).g.w, area.Dx())
}

// fit donne la position (coin haut-gauche) la plus proche de (x, y) où toute la
// fenêtre est visible : ni sous la barre des tâches ni hors de l'écran.
func (a *app) fit(x, y int) (int, int) {
	r := image.Rect(x, y, x+a.W, y+a.H)
	area, ok := workArea(r)
	if !ok {
		return x, y
	}
	p := clampTo(r, area)
	return p.X, p.Y
}
