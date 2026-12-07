package algorithms

import (
	"math"
	"math/rand"
)

type RANSACOptions struct {
	ThetaT, P, EllMin     float64
	KMax                  int
	Seed                  int64
	DotProduct, EarlyExit bool
}

type Group struct {
	Indices []int
	V       Vec3
}

type segmentGeometry struct {
	m, h Vec2
	h2   float64
}

func segmentLine(s Segment) Vec3 {
	return cross(Vec3{s.A[0], s.A[1], 1}, Vec3{s.B[0], s.B[1], 1})
}

func geometry(s Segment) segmentGeometry {
	h := Vec2{s.B[0] - s.A[0], s.B[1] - s.A[1]}
	return segmentGeometry{
		h:  h,
		m:  Vec2{(s.A[0] + s.B[0]) / 2, (s.A[1] + s.B[1]) / 2},
		h2: h[0]*h[0] + h[1]*h[1],
	}
}

func angleTerms(g segmentGeometry, v Vec3) (dotHT, crossHT, t2 float64, valid bool) {
	tx, ty := v[0]-v[2]*g.m[0], v[1]-v[2]*g.m[1]
	if g.h2 == 0 || (tx == 0 && ty == 0) {
		return 0, 0, 0, false
	}
	return g.h[0]*tx + g.h[1]*ty, g.h[0]*ty - g.h[1]*tx, tx*tx + ty*ty, true
}

func SegmentAngle(s Segment, v Vec3) (float64, bool) {
	dotHT, crossHT, _, valid := angleTerms(geometry(s), v)
	return math.Atan2(math.Abs(crossHT), math.Abs(dotHT)), valid
}

func RANSAC(S []Segment, options RANSACOptions) []Group {
	remaining := make([]int, 0, len(S))
	lines := make([]Vec3, len(S))
	var prepared []segmentGeometry
	if options.DotProduct {
		prepared = make([]segmentGeometry, len(S))
	}
	for i, s := range S {
		if s.A == s.B || (options.EllMin > 0 && s.Length() < options.EllMin) {
			continue
		}
		remaining = append(remaining, i)
		lines[i] = segmentLine(s)
		if options.DotProduct {
			prepared[i] = geometry(s)
		}
	}

	cos2 := math.Cos(options.ThetaT)
	cos2 *= cos2
	sample := make([]int, 0, len(remaining))
	var groups []Group
	for len(groups) < 3 && len(remaining) >= 2 {
		rng := rand.New(rand.NewSource(options.Seed + int64(len(groups))))
		Mj := len(remaining)
		kReq := options.KMax
		best := Group{Indices: make([]int, 0, Mj)}
		for k := 0; k < kReq; k++ {
			i, j := rng.Intn(Mj), rng.Intn(Mj-1)
			if j >= i {
				j++
			}
			v := cross(lines[remaining[i]], lines[remaining[j]])
			if v == (Vec3{}) {
				continue
			}
			v = unit(v)
			sample = sample[:0]
			for q, index := range remaining {
				var agrees bool
				if options.DotProduct {
					g := prepared[index]
					tx, ty := v[0]-v[2]*g.m[0], v[1]-v[2]*g.m[1]
					t2 := tx*tx + ty*ty
					dotHT := g.h[0]*tx + g.h[1]*ty
					agrees = t2 != 0 && dotHT*dotHT >= cos2*g.h2*t2
				} else {
					theta, valid := SegmentAngle(S[index], v)
					agrees = valid && theta <= options.ThetaT
				}
				if agrees {
					sample = append(sample, index)
				}
				if options.EarlyExit && len(sample)+Mj-q-1 < len(best.Indices) {
					break
				}
			}
			if len(sample) > len(best.Indices) {
				best.V = v
				best.Indices = append(best.Indices[:0], sample...)
				kReq = requiredTrials(options.P, len(best.Indices), Mj, options.KMax)
			}
		}
		if !distinctLines(best.Indices, lines) {
			break
		}
		groups = append(groups, best)
		next := remaining[:0]
		groupIndex := 0
		for _, index := range remaining {
			if groupIndex < len(best.Indices) && best.Indices[groupIndex] == index {
				groupIndex++
			} else {
				next = append(next, index)
			}
		}
		remaining = next
	}
	return groups
}

func requiredTrials(p float64, b, Mj, kMax int) int {
	if b == Mj {
		return 1
	}
	r := float64(b) / float64(Mj)
	kReq := math.Ceil(math.Log1p(-p) / math.Log1p(-r*r))
	if kReq >= float64(kMax) || b == 0 {
		return kMax
	}
	return max(1, int(kReq))
}

func distinctLines(indices []int, lines []Vec3) bool {
	if len(indices) < 2 {
		return false
	}
	for _, index := range indices[1:] {
		if cross(lines[indices[0]], lines[index]) != (Vec3{}) {
			return true
		}
	}
	return false
}
