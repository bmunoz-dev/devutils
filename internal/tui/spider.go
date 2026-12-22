package tui

import "math"

// spider is the mascot of dvu. It is not a fixed picture: it is computed from
// these values, so the same code draws it walking, turning or hanging.
type spider struct {
	at      point   // centre of the head, in dots
	scale   float64 // 1 is about 40 dots wide and 50 tall
	heading float64 // radians; 0 looks up, math.Pi looks down
	phase   float64 // moment of the walk cycle
	swing   float64 // how far the legs swing, in radians
}

// spiderLegs has the four legs of the right side: hip, knee, ankle and foot,
// with the head at (0, 0) looking towards negative y. The left side mirrors
// them.
var spiderLegs = [4][4]point{
	{{2, -3}, {6.5, -11}, {7, -17}, {5, -25}},
	{{3, -2}, {9, -8}, {14, -12}, {20, -13}},
	{{3, 0}, {10, -2}, {15, 1}, {19, 7}},
	{{2.5, 2}, {9, 5}, {12, 13}, {15, 24}},
}

func (s spider) draw(d *dots) {
	sin, cos := math.Sincos(s.heading)
	// place scales, turns and moves a point of the model to the canvas.
	place := func(x, y float64) point {
		return point{s.at.x + s.scale*(x*cos-y*sin), s.at.y + s.scale*(x*sin+y*cos)}
	}

	// Erase what is behind the body so it does not mix with the web.
	for y := -6.0; y <= 18; y += 0.4 {
		for x := -7.0; x <= 7; x += 0.4 {
			if inEllipse(x, y-6, 7, 12) {
				p := place(x, y)
				d.erase(p.x, p.y)
			}
		}
	}

	for i, leg := range spiderLegs {
		for _, side := range []float64{1, -1} {
			// Neighbouring and opposite legs move in turns, as in a real walk.
			turn := float64(i) * math.Pi
			if side > 0 {
				turn += math.Pi
			}
			angle := math.Sin(s.phase+turn) * s.swing
			var prev point
			for j, joint := range leg {
				// The hip is fixed; the foot swings the most.
				js, jc := math.Sincos(angle * float64(j) / 3)
				p := place(side*(joint.x*jc-joint.y*js), joint.x*js+joint.y*jc)
				if j > 0 {
					d.line(prev, p, inkBold)
				}
				if j == 1 { // the thigh is two dots thick
					d.line(point{prev.x + 1, prev.y}, point{p.x + 1, p.y}, inkBold)
				}
				prev = p
			}
		}
	}

	for y := -5.0; y <= 17; y += 0.35 {
		for x := -6.0; x <= 6; x += 0.35 {
			head := inEllipse(x, y, 3.2, 4)
			abdomen := inEllipse(x, y-10, 5.2, 6.8)
			// The hourglass on the back is left unpainted.
			hourglass := math.Abs(y-10) < 3.6 && math.Abs(x) < 0.5+math.Abs(y-10)*0.45
			if head || (abdomen && !hourglass) {
				p := place(x, y)
				d.dot(p.x, p.y, inkBold)
			}
		}
	}
	for _, side := range []float64{1, -1} { // fangs
		d.line(place(side*1.2, -4), place(side*1.8, -7), inkBold)
	}
}

// inEllipse tells whether (x, y) is inside an ellipse centred on the origin
// with radii rx and ry.
func inEllipse(x, y, rx, ry float64) bool {
	return x*x/(rx*rx)+y*y/(ry*ry) <= 1
}
