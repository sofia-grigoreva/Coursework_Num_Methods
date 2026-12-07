package main

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"path/filepath"

	"yorkvp/cmd/algorithms"
)

var axisColors = [3]color.RGBA{{255, 25, 30, 255}, {30, 94, 255, 255}, {0, 224, 53, 255}}
var overlayNames = [3]string{"segments.png", "groups.png", "vanishingPoints.png"}

func originalVP(v algorithms.Vec3, scale float64) algorithms.Vec3 {
	offset := (scale - 1) / 2
	return algorithms.Vec3{(v[0] - offset*v[2]) / scale, (v[1] - offset*v[2]) / scale, v[2]}
}

func originalPixel(p algorithms.Vec2, scale float64) algorithms.Vec2 {
	return algorithms.Vec2{(p[0]+0.5)/scale - 0.5, (p[1]+0.5)/scale - 0.5}
}

func overlay(frame image.Image) *image.RGBA {
	bounds := image.Rect(0, 0, frame.Bounds().Dx(), frame.Bounds().Dy())
	dst := image.NewRGBA(bounds)
	draw.Draw(dst, bounds, frame, frame.Bounds().Min, draw.Src)
	return dst
}

func groupColors(output processing, RStar algorithms.Mat3, perm [3]int) [3]color.RGBA {
	var assigned [3]int
	for groupIndex := range assigned {
		assigned[groupIndex] = -1
	}
	for ref, axis := range perm {
		if output.reason == nil {
			if groupIndex := output.orientation.AxisGroups[axis]; groupIndex >= 0 {
				assigned[groupIndex] = ref
			}
		}
	}

	bestScore := -1.0
	var result [3]color.RGBA
	for _, candidate := range algorithms.AxisPermutations() {
		valid, score := true, 0.0
		for _, direction := range output.directions {
			group, ref := direction.GroupIndex, candidate[direction.GroupIndex]
			if assigned[group] >= 0 && assigned[group] != ref {
				valid = false
				break
			}
			score += math.Abs(algorithms.Dot(direction.D, RStar.Column(ref)))
		}
		if valid && score > bestScore {
			bestScore = score
			for group, ref := range candidate {
				result[group] = axisColors[ref]
			}
		}
	}
	return result
}

func saveVisualizations(dir string, frame image.Image, RStar algorithms.Mat3, output processing, perm [3]int) ([]string, error) {
	var available []string
	save := func(index int, img *image.RGBA) error {
		name := overlayNames[index]
		if err := writePNG(filepath.Join(dir, name), img); err != nil {
			return err
		}
		available = append(available, name)
		return nil
	}

	lines := overlay(frame)
	for _, s := range output.S {
		if s.A != s.B {
			line(lines, originalPixel(s.A, output.scale), originalPixel(s.B, output.scale), color.RGBA{255, 255, 255, 255}, 0)
		}
	}
	if err := save(0, lines); err != nil {
		return nil, err
	}
	if len(output.groups) > 0 {
		palette := groupColors(output, RStar, perm)
		grouped := overlay(frame)
		for j, group := range output.groups {
			for _, i := range group.Indices {
				s := output.S[i]
				line(grouped, originalPixel(s.A, output.scale), originalPixel(s.B, output.scale), palette[j], 1)
			}
		}
		if err := save(1, grouped); err != nil {
			return nil, err
		}

		points := overlay(frame)
		for _, direction := range output.directions {
			markVanishingPoint(points, originalVP(direction.V, output.scale), palette[direction.GroupIndex])
		}
		if err := save(2, points); err != nil {
			return nil, err
		}
	}
	return available, nil
}

func pixelDisk(img *image.RGBA, x, y, radius int, fill color.RGBA) {
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			if dx*dx+dy*dy <= radius*radius {
				img.SetRGBA(x+dx, y+dy, fill)
			}
		}
	}
}

func clipLine(a, b algorithms.Vec2, width, height float64) (algorithms.Vec2, algorithms.Vec2, bool) {
	dx, dy := b[0]-a[0], b[1]-a[1]
	p := [4]float64{-dx, dx, -dy, dy}
	q := [4]float64{a[0], width - a[0], a[1], height - a[1]}
	start, end := 0.0, 1.0
	for i := range p {
		if p[i] == 0 {
			if q[i] < 0 {
				return a, b, false
			}
			continue
		}
		t := q[i] / p[i]
		if p[i] < 0 {
			start = max(start, t)
		} else {
			end = min(end, t)
		}
	}
	return algorithms.Vec2{a[0] + start*dx, a[1] + start*dy},
		algorithms.Vec2{a[0] + end*dx, a[1] + end*dy}, start <= end
}

func line(img *image.RGBA, a, b algorithms.Vec2, fill color.RGBA, radius int) {
	bounds := img.Bounds()
	a, b, visible := clipLine(a, b, float64(bounds.Dx()-1), float64(bounds.Dy()-1))
	if !visible {
		return
	}
	x0, y0 := int(math.Round(a[0])), int(math.Round(a[1]))
	x1, y1 := int(math.Round(b[0])), int(math.Round(b[1]))
	dx, dy := abs(x1-x0), -abs(y1-y0)
	sx, sy := -1, -1
	if x0 < x1 {
		sx = 1
	}
	if y0 < y1 {
		sy = 1
	}
	err := dx + dy
	for {
		pixelDisk(img, x0, y0, radius, fill)
		if x0 == x1 && y0 == y1 {
			return
		}
		doubled := 2 * err
		if doubled >= dy {
			err += dy
			x0 += sx
		}
		if doubled <= dx {
			err += dx
			y0 += sy
		}
	}
}

func abs(n int) int {
	return max(n, -n)
}

func drawPoint(img *image.RGBA, point algorithms.Vec2, fill color.RGBA) {
	x, y := int(math.Round(point[0])), int(math.Round(point[1]))
	pixelDisk(img, x, y, 15, color.RGBA{0, 0, 0, 255})
	pixelDisk(img, x, y, 12, fill)
}

func markVanishingPoint(img *image.RGBA, v algorithms.Vec3, fill color.RGBA) {
	width, height := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
	center := algorithms.Vec2{width / 2, height / 2}
	infinite := v[2] == 0
	dx, dy := v[0], v[1]
	if !infinite {
		point := algorithms.Vec2{v[0] / v[2], v[1] / v[2]}
		if point[0] >= 0 && point[0] < width && point[1] >= 0 && point[1] < height {
			drawPoint(img, point, fill)
			return
		}
		sign := math.Copysign(1, v[2])
		dx = sign * (v[0] - center[0]*v[2])
		dy = sign * (v[1] - center[1]*v[2])
	} else if dx < 0 || (dx == 0 && dy < 0) {
		dx, dy = -dx, -dy
	}
	length := math.Hypot(dx, dy)
	if length == 0 {
		return
	}
	dx, dy = dx/length, dy/length
	distance := min((center[0]-16)/math.Abs(dx), (center[1]-16)/math.Abs(dy))
	point := algorithms.Vec2{center[0] + distance*dx, center[1] + distance*dy}
	drawPoint(img, point, fill)
	if infinite {
		drawInfinity(img, algorithms.Vec2{point[0] - 30*dx, point[1] - 30*dy}, fill)
	}
}

func drawInfinity(img *image.RGBA, center algorithms.Vec2, fill color.RGBA) {
	previous := center
	for step := 1; step <= 36; step++ {
		s, c := math.Sincos(float64(step) * 2 * math.Pi / 36)
		next := algorithms.Vec2{center[0] + 9*s, center[1] + 9*s*c}
		line(img, previous, next, fill, 1)
		previous = next
	}
}
