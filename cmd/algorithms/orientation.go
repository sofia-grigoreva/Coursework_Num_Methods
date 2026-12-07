package algorithms

import (
	"errors"
	"math"
)

func AxisPermutations() [6][3]int {
	return [6][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
}

type Orientation struct {
	RHat       Mat3
	AxisGroups [3]int
}

func EstimateOrientation(directions []Direction, eta float64) (Orientation, error) {
	bestA, bestB := -1, -1
	bestAngle, bestSupport := math.Inf(1), 0
	pairs := 0
	for a, da := range directions {
		for b := a + 1; b < len(directions); b++ {
			db := directions[b]
			deltaAB := math.Asin(min(1, math.Abs(Dot(da.D, db.D))))
			if deltaAB > eta {
				continue
			}
			pairs++
			support := da.Support + db.Support
			if deltaAB < bestAngle || (deltaAB == bestAngle && support > bestSupport) {
				bestA, bestB, bestAngle, bestSupport = a, b, deltaAB, support
			}
		}
	}
	if pairs == 0 {
		return Orientation{}, errors.New("ни одна пара направлений не прошла проверку ортогональности")
	}

	var D Mat3
	var axisGroups [3]int
	if pairs == 3 {
		for j, direction := range directions {
			D.SetColumn(j, direction.D)
			axisGroups[j] = direction.GroupIndex
		}
	} else {
		d1, d2 := directions[bestA], directions[bestB]
		D.SetColumn(0, d1.D)
		D.SetColumn(1, d2.D)
		D.SetColumn(2, unit(cross(d1.D, d2.D)))
		axisGroups = [3]int{d1.GroupIndex, d2.GroupIndex, -1}
	}
	return Orientation{ProjectRotation(D), axisGroups}, nil
}

func ProjectRotation(D Mat3) Mat3 {
	if D.Det() < 0 {
		D.SetColumn(2, Scale(D.Column(2), -1))
	}
	U, V := svd(D[:])
	left := Mat3(U)
	if left.Det() == 0 {
		left.SetColumn(2, Scale(unit(cross(left.Column(0), left.Column(1))), V.Det()))
	}
	RHat := left.Mul(V.Transpose())
	if RHat.Det() < 0 {
		left.SetColumn(2, Scale(left.Column(2), -1))
		RHat = left.Mul(V.Transpose())
	}
	return RHat
}
