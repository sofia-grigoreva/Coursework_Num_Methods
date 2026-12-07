package algorithms

import "math"

type Vec3 [3]float64
type Mat3 [3]Vec3

func Identity() Mat3 {
	return Mat3{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}
}

func Dot(a, b Vec3) float64 {
	return a[0]*b[0] + a[1]*b[1] + a[2]*b[2]
}

func cross(a, b Vec3) Vec3 {
	return Vec3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

func Scale(v Vec3, factor float64) Vec3 {
	return Vec3{v[0] * factor, v[1] * factor, v[2] * factor}
}

func unit(v Vec3) Vec3 {
	length := math.Sqrt(Dot(v, v))
	if length == 0 {
		return v
	}
	return Scale(v, 1/length)
}

func (m Mat3) Column(j int) Vec3 {
	return Vec3{m[0][j], m[1][j], m[2][j]}
}

func (m *Mat3) SetColumn(j int, v Vec3) {
	for i := range v {
		m[i][j] = v[i]
	}
}

func (m Mat3) Transpose() Mat3 {
	return Mat3{m.Column(0), m.Column(1), m.Column(2)}
}

func (m Mat3) MulVec(v Vec3) Vec3 {
	return Vec3{Dot(m[0], v), Dot(m[1], v), Dot(m[2], v)}
}

func (m Mat3) Mul(n Mat3) (product Mat3) {
	for j := range n {
		product.SetColumn(j, m.MulVec(n.Column(j)))
	}
	return product
}

func (m Mat3) Det() float64 {
	return Dot(m[0], cross(m[1], m[2]))
}

type Direction struct {
	D, V       Vec3
	GroupIndex int
	Support    int
}

func RefineVanishingPoints(S []Segment, groups []Group, K Mat3) []Direction {
	directions := make([]Direction, 0, len(groups))
	KT := K.Transpose()
	for groupIndex, group := range groups {
		L := make([]Vec3, max(3, len(group.Indices)))
		for i, index := range group.Indices {
			L[i] = unit(KT.MulVec(segmentLine(S[index])))
		}
		_, V := svd(L)
		d := V.Column(2)
		directions = append(directions, Direction{d, K.MulVec(d), groupIndex, len(group.Indices)})
	}
	return directions
}

func svd(A []Vec3) ([]Vec3, Mat3) {
	V := Identity()
	for sweep := 0; sweep < 40; sweep++ {
		changed := false
		for p := 0; p < 2; p++ {
			for q := p + 1; q < 3; q++ {
				var alpha, beta, gamma float64
				for _, a := range A {
					alpha += a[p] * a[p]
					beta += a[q] * a[q]
					gamma += a[p] * a[q]
				}
				if math.Abs(gamma) <= 2e-15*math.Sqrt(alpha)*math.Sqrt(beta) {
					continue
				}
				zeta := (beta - alpha) / (2 * gamma)
				t := math.Copysign(1, zeta) / (math.Abs(zeta) + math.Hypot(1, zeta))
				c := 1 / math.Hypot(1, t)
				s := c * t
				for i := range A {
					A[i][p], A[i][q] = c*A[i][p]-s*A[i][q], s*A[i][p]+c*A[i][q]
				}
				for i := range V {
					V[i][p], V[i][q] = c*V[i][p]-s*V[i][q], s*V[i][p]+c*V[i][q]
				}
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	var sigma Vec3
	for _, a := range A {
		for j := range a {
			sigma[j] += a[j] * a[j]
		}
	}
	for p := 0; p < 2; p++ {
		for q := p + 1; q < 3; q++ {
			if sigma[q] <= sigma[p] {
				continue
			}
			sigma[p], sigma[q] = sigma[q], sigma[p]
			for i := range V {
				V[i][p], V[i][q] = V[i][q], V[i][p]
			}
			for i := range A {
				A[i][p], A[i][q] = A[i][q], A[i][p]
			}
		}
	}
	for j, squared := range sigma {
		if squared > 0 {
			length := math.Sqrt(squared)
			for i := range A {
				A[i][j] /= length
			}
		}
	}
	return A, V
}
