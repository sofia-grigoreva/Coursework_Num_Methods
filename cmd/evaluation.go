package main

import (
	"math"
	"sort"

	"yorkvp/cmd/algorithms"
)

type variant struct {
	ID, Name                                             string
	Scale, SkipWeak, DotProduct, EarlyExit, FilterLength bool
}

var variants = []variant{
	{ID: "baseline", Name: "Без оптимизации"},
	{ID: "halfScale", Name: "Уменьшение изображения вдвое", Scale: true},
	{ID: "skipWeakGradients", Name: "Пропуск слабых градиентов", SkipWeak: true},
	{ID: "dotProduct", Name: "Проверка углового допуска без вычисления угла", DotProduct: true},
	{ID: "earlyRejection", Name: "Досрочное прекращение проверки гипотезы", EarlyExit: true},
	{ID: "lengthFilter", Name: "Отбор сегментов по длине", FilterLength: true},
	{ID: "combined", Name: "Все оптимизации", Scale: true, SkipWeak: true, DotProduct: true, EarlyExit: true, FilterLength: true},
}

type timesMs struct {
	Total       float64 `json:"total"`
	Preparation float64 `json:"preparation"`
	LSD         float64 `json:"lsd"`
	RANSAC      float64 `json:"ransac"`
	Refinement  float64 `json:"refinement"`
	Orientation float64 `json:"orientation"`
}

func (t timesMs) values() [6]float64 {
	return [6]float64{t.Total, t.Preparation, t.LSD, t.RANSAC, t.Refinement, t.Orientation}
}

type vanishingPoints struct {
	Preliminary []algorithms.Vec3 `json:"preliminary"`
	Refined     []algorithms.Vec3 `json:"refined"`
}

type metrics struct {
	Status          string          `json:"status"`
	TimesMs         timesMs         `json:"timesMs"`
	VanishingPoints vanishingPoints `json:"vanishingPoints"`
	RHat            algorithms.Mat3 `json:"rHat"`
	RStar           algorithms.Mat3 `json:"rStar"`
	DeltaD          [3]float64      `json:"deltaD"`
	EpsilonD        [3]float64      `json:"epsilonD"`
	DeltaR          float64         `json:"deltaR"`
	EpsilonR        float64         `json:"epsilonR"`
}

type unavailable struct {
	Status          string   `json:"status"`
	Reason          string   `json:"reason"`
	AvailableImages []string `json:"availableImages"`
}

type summaryRow struct {
	Name   string   `json:"name"`
	Unit   string   `json:"unit"`
	Mean   *float64 `json:"mean"`
	Median *float64 `json:"median"`
	Min    *float64 `json:"min"`
	Max    *float64 `json:"max"`
}

type summaryVariant struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Rows [14]summaryRow `json:"rows"`
}

type summary struct {
	Settings settings         `json:"settings"`
	ImageIDs []string         `json:"imageIds"`
	Variants []summaryVariant `json:"variants"`
}

var rowLabels = [14][2]string{
	{"Полное время обработки изображения", "мс"},
	{"Время подготовки изображения", "мс"},
	{"Время выделения СЛ методом LSD", "мс"},
	{"Время группировки методом RANSAC", "мс"},
	{"Время уточнения ТСП", "мс"},
	{"Время построения матрицы поворота", "мс"},
	{"Относительная погрешность направления 1", "%"},
	{"Относительная погрешность направления 2", "%"},
	{"Относительная погрешность направления 3", "%"},
	{"Относительная погрешность по всем направлениям", "%"},
	{"Абсолютная погрешность направления 1", "°"},
	{"Абсолютная погрешность направления 2", "°"},
	{"Абсолютная погрешность направления 3", "°"},
	{"Абсолютная погрешность по всем направлениям", "°"},
}

func compareOrientation(RHat, RStar algorithms.Mat3) (perm [3]int, deltaD [3]float64, deltaR float64) {
	S := RStar.Transpose().Mul(RHat)
	bestSum, bestTrace := math.Inf(1), math.Inf(-1)
	for _, candidate := range algorithms.AxisPermutations() {
		var angles [3]float64
		var sum float64
		var G algorithms.Mat3
		for j, i := range candidate {
			angles[j] = math.Acos(min(1, math.Abs(S[j][i]))) * 180 / math.Pi
			sum += angles[j]
			G[i][j] = 1
		}
		if sum < bestSum {
			bestSum, perm, deltaD = sum, candidate, angles
		}
		for _, first := range [2]float64{-1, 1} {
			for _, second := range [2]float64{-1, 1} {
				third := G.Det() * first * second
				trace := first*S[0][candidate[0]] + second*S[1][candidate[1]] + third*S[2][candidate[2]]
				bestTrace = max(bestTrace, trace)
			}
		}
	}
	deltaR = math.Acos(max(-1, min(1, (bestTrace-1)/2))) * 180 / math.Pi
	return perm, deltaD, deltaR
}

func describeRow(label [2]string, values []float64) summaryRow {
	row := summaryRow{Name: label[0], Unit: label[1]}
	n := len(values)
	if n == 0 {
		return row
	}
	sort.Float64s(values)
	var sum float64
	for _, value := range values {
		sum += value
	}
	mean, median := sum/float64(n), (values[(n-1)/2]+values[n/2])/2
	row.Mean, row.Median, row.Min, row.Max = &mean, &median, &values[0], &values[n-1]
	return row
}

func summarize(config settings, ids []string, measured [][]*metrics) summary {
	report := summary{Settings: config, ImageIDs: ids}
	for j, variant := range variants {
		entry := summaryVariant{ID: variant.ID, Name: variant.Name}
		var values [14][]float64
		for _, imageMetrics := range measured {
			m := imageMetrics[j]
			if m == nil {
				continue
			}
			times := m.TimesMs.values()
			for i, t := range times {
				values[i] = append(values[i], t)
			}
			for i := range m.DeltaD {
				values[6+i] = append(values[6+i], m.EpsilonD[i])
				values[9] = append(values[9], m.EpsilonD[i])
				values[10+i] = append(values[10+i], m.DeltaD[i])
				values[13] = append(values[13], m.DeltaD[i])
			}
		}
		for i, label := range rowLabels {
			entry.Rows[i] = describeRow(label, values[i])
		}
		report.Variants = append(report.Variants, entry)
	}
	return report
}
