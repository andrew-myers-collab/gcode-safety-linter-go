package lint

import (
	"errors"
	"fmt"
	"math"
)

// Point is an XY point (G17 plane).
type Point struct{ X, Y float64 }

// Dist gives the distance between two XY points.
func Dist(a, b Point) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

// wrap gives an angle in [0, 2*pi), the same as a Euclidean remainder.
func wrap(a float64) float64 {
	r := math.Mod(a, 2*math.Pi)
	if r < 0 {
		r += 2 * math.Pi
	}
	return r
}

// CenterFromR finds the arc center from the R word. Negative R gives the arc
// that is more than 180 degrees. The error text is the GC062 message.
func CenterFromR(start, end Point, r float64, cw bool, tol float64) (Point, error) {
	d := Dist(start, end)
	if d < 1e-9 {
		return Point{}, errors.New("R arc with the same start and end point (use I/J for a full circle)")
	}
	twoR := 2 * math.Abs(r)
	if d > twoR+tol {
		return Point{}, fmt.Errorf("R arc chord %s is longer than 2|R| = %s", fix3(d), fix3(twoR))
	}
	half := d / 2
	h := math.Sqrt(math.Max(r*r-half*half, 0))
	mid := Point{(start.X + end.X) / 2, (start.Y + end.Y) / 2}
	// Unit normal on the right side of the travel direction.
	nx := (end.Y - start.Y) / d
	ny := (start.X - end.X) / d
	// CW with positive R puts the center on the right side. Negative R flips the side.
	side := -1.0
	if cw {
		side = 1
	}
	if r < 0 {
		side = -side
	}
	return Point{mid.X + side*h*nx, mid.Y + side*h*ny}, nil
}

// Extremes gives the axis-extreme points (center +/- r on X and Y) that lie on
// the swept angle. Start equal to end is a full circle.
func Extremes(start, end, center Point, cw bool) []Point {
	r := Dist(start, center)
	a0 := math.Atan2(start.Y-center.Y, start.X-center.X)
	a1 := math.Atan2(end.Y-center.Y, end.X-center.X)
	sweep := wrap(a1 - a0)
	if cw {
		sweep = wrap(a0 - a1)
	}
	if sweep < 1e-9 {
		sweep = 2 * math.Pi
	}
	var out []Point
	for _, theta := range []float64{0, math.Pi / 2, math.Pi, 3 * (math.Pi / 2)} {
		// Angle from the start, in the direction of travel.
		t := wrap(theta - a0)
		if cw {
			t = wrap(a0 - theta)
		}
		if t <= sweep+1e-9 {
			out = append(out, Point{center.X + r*math.Cos(theta), center.Y + r*math.Sin(theta)})
		}
	}
	return out
}
