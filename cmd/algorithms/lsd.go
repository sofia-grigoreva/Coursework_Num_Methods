package algorithms

import (
	"math"
	"slices"
)

type Vec2 [2]float64

type Segment struct {
	A, B Vec2
}

func (s Segment) Length() float64 {
	return math.Hypot(s.B[0]-s.A[0], s.B[1]-s.A[1])
}

type gradient struct {
	w, phi float64
	used   bool
}

func LSD(I []float64, width, height int, q, tau float64, skipWeak bool) []Segment {
	const gradientBins = 1024
	rho := q / math.Sin(tau)
	gradients := make([]gradient, width*height)
	bins := make([][]float64, gradientBins)
	pixelsByWeight := make(map[float64][]int)
	maxW := 255 * math.Sqrt2
	for v := 0; v < height-1; v++ {
		for u := 0; u < width-1; u++ {
			i := v*width + u
			I00, I10, I01, I11 := I[i], I[i+1], I[i+width], I[i+width+1]
			gx := (I10 - I00 + I11 - I01) / 2
			gy := (I01 - I00 + I11 - I10) / 2
			w2 := gx*gx + gy*gy
			if skipWeak && w2 <= rho*rho {
				continue
			}
			w, phi := math.Sqrt(w2), math.Atan2(gx, -gy)
			if w <= rho {
				continue
			}
			gradients[i] = gradient{w: w, phi: phi}
			bin := min(gradientBins-1, int(w/maxW*float64(gradientBins)))
			if _, seen := pixelsByWeight[w]; !seen {
				bins[bin] = append(bins[bin], w)
			}
			pixelsByWeight[w] = append(pixelsByWeight[w], i)
		}
	}

	var S []Segment
	var B []int
	for bin := gradientBins - 1; bin >= 0; bin-- {
		weights := bins[bin]
		slices.Sort(weights)
		for rank := len(weights) - 1; rank >= 0; rank-- {
			for _, seed := range pixelsByWeight[weights[rank]] {
				if gradients[seed].used {
					continue
				}
				var phiB float64
				B, phiB = growRegion(B[:0], gradients, seed, width, height, tau)
				if len(B) > 1 {
					S = append(S, fitSegment(B, gradients, width, phiB))
				}
			}
		}
	}
	return S
}

func growRegion(B []int, gradients []gradient, seed, width, height int, tau float64) ([]int, float64) {
	B = append(B, seed)
	gradients[seed].used = true
	phiB := gradients[seed].phi
	sinSum, cosSum := math.Sincos(phiB)
	for {
		size := len(B)
		for next := 0; next < len(B); next++ {
			u, v := B[next]%width, B[next]/width
			for y := max(0, v-1); y <= min(height-2, v+1); y++ {
				for x := max(0, u-1); x <= min(width-2, u+1); x++ {
					i := y*width + x
					g := &gradients[i]
					if g.used || g.w == 0 {
						continue
					}
					delta := math.Abs(g.phi - phiB)
					if min(delta, 2*math.Pi-delta) > tau {
						continue
					}
					g.used = true
					B = append(B, i)
					sinPhi, cosPhi := math.Sincos(g.phi)
					sinSum += sinPhi
					cosSum += cosPhi
					phiB = math.Atan2(sinSum, cosSum)
				}
			}
		}
		if len(B) == size {
			return B, phiB
		}
	}
}

func fitSegment(B []int, gradients []gradient, width int, phiB float64) Segment {
	var mu Vec2
	var weight float64
	for _, i := range B {
		w := gradients[i].w
		mu[0] += w * float64(i%width)
		mu[1] += w * float64(i/width)
		weight += w
	}
	mu[0] /= weight
	mu[1] /= weight
	var a00, a01, a11 float64
	for _, i := range B {
		x, y := float64(i%width)-mu[0], float64(i/width)-mu[1]
		w := gradients[i].w
		a00 += w * x * x
		a01 += w * x * y
		a11 += w * y * y
	}
	phi := phiB
	if a00 != a11 || a01 != 0 {
		phi = math.Atan2(2*a01, a00-a11) / 2
	}
	if math.Cos(phi-phiB) < 0 {
		phi += math.Pi
	}
	s, c := math.Sincos(phi)
	uMin, uMax := math.Inf(1), math.Inf(-1)
	vMin, vMax := uMin, uMax
	for _, i := range B {
		x, y := float64(i%width)-mu[0], float64(i/width)-mu[1]
		u, v := c*x+s*y, -s*x+c*y
		uMin, uMax = min(uMin, u), max(uMax, u)
		vMin, vMax = min(vMin, v), max(vMax, v)
	}
	v := (vMin + vMax) / 2
	return Segment{
		A: Vec2{mu[0] + uMin*c - v*s, mu[1] + uMin*s + v*c},
		B: Vec2{mu[0] + uMax*c - v*s, mu[1] + uMax*s + v*c},
	}
}
