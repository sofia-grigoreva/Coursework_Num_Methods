package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"yorkvp/cmd/algorithms"
)

const settingsPath = "cmd/settings.config"
const resultsDir = "results"

type settings struct {
	Q          float64 `json:"q"`
	Tau        float64 `json:"tau"`
	ThetaT     float64 `json:"thetaT"`
	P          float64 `json:"p"`
	KMax       int     `json:"kMax"`
	Eta        float64 `json:"eta"`
	ImageScale float64 `json:"imageScale"`
	EllMin     float64 `json:"ellMin"`
	Seed       int64   `json:"seed"`
}

func stripSettingsComments(data []byte) {
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		quoted := false
		for i := 0; i < len(line); i++ {
			if quoted && line[i] == '\\' {
				i++
				continue
			}
			if line[i] == '"' {
				quoted = !quoted
				continue
			}
			if !quoted && line[i] == '/' && i+1 < len(line) && line[i+1] == '/' {
				for j := i; j < len(line); j++ {
					line[j] = ' '
				}
				break
			}
		}
	}
}

func readSettings() (settings, error) {
	var config settings
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		return config, err
	}
	stripSettingsComments(data)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return config, fmt.Errorf("%s: %w", settingsPath, err)
	}
	for _, key := range [...]string{"q", "tau", "thetaT", "p", "kMax", "eta", "imageScale", "ellMin", "seed"} {
		if value := raw[key]; value == nil || bytes.Equal(value, []byte("null")) {
			return config, fmt.Errorf("%s: отсутствует значение %s", settingsPath, key)
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return config, fmt.Errorf("%s: %w", settingsPath, err)
	}
	for _, check := range []struct {
		valid bool
		key   string
	}{
		{config.Q > 0, "q"}, {config.Tau > 0 && config.Tau < math.Pi, "tau"},
		{config.ThetaT > 0 && config.ThetaT < math.Pi/2, "thetaT"},
		{config.P > 0 && config.P < 1, "p"}, {config.KMax >= 1, "kMax"},
		{config.Eta >= 0 && config.Eta < math.Pi/2, "eta"},
		{config.ImageScale > 0 && config.ImageScale < 1, "imageScale"},
		{config.EllMin > 0, "ellMin"},
	} {
		if !check.valid {
			return config, fmt.Errorf("%s: недопустимое значение %s", settingsPath, check.key)
		}
	}
	return config, nil
}

type processing struct {
	S           []algorithms.Segment
	groups      []algorithms.Group
	directions  []algorithms.Direction
	orientation algorithms.Orientation
	times       timesMs
	scale       float64
	reason      error
}

func grayPixels(frame image.Image) []float64 {
	bounds := frame.Bounds()
	I := make([]float64, bounds.Dx()*bounds.Dy())
	if frame, ok := frame.(*image.YCbCr); ok {
		for v := 0; v < bounds.Dy(); v++ {
			for u, y := range frame.Y[frame.YOffset(bounds.Min.X, bounds.Min.Y+v):][:bounds.Dx()] {
				I[v*bounds.Dx()+u] = float64(y)
			}
		}
		return I
	}
	for v := 0; v < bounds.Dy(); v++ {
		for u := 0; u < bounds.Dx(); u++ {
			r, g, b, _ := frame.At(bounds.Min.X+u, bounds.Min.Y+v).RGBA()
			I[v*bounds.Dx()+u] = (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)) / 257
		}
	}
	return I
}

func resize(I []float64, width, height int, scale float64) ([]float64, int, int) {
	newWidth, newHeight := max(1, int(float64(width)*scale)), max(1, int(float64(height)*scale))
	resized := make([]float64, newWidth*newHeight)
	for v := 0; v < newHeight; v++ {
		v0, v1 := float64(v)/scale, float64(v+1)/scale
		for u := 0; u < newWidth; u++ {
			u0, u1 := float64(u)/scale, float64(u+1)/scale
			var sum, area float64
			for y := int(v0); y < height && float64(y) < v1; y++ {
				dy := min(v1, float64(y+1)) - max(v0, float64(y))
				for x := int(u0); x < width && float64(x) < u1; x++ {
					dx := min(u1, float64(x+1)) - max(u0, float64(x))
					sum += I[y*width+x] * dx * dy
					area += dx * dy
				}
			}
			resized[v*newWidth+u] = sum / area
		}
	}
	return resized, newWidth, newHeight
}

func runVariant(frame image.Image, K algorithms.Mat3, config settings, variant variant) processing {
	start := time.Now()
	I := grayPixels(frame)
	width, height := frame.Bounds().Dx(), frame.Bounds().Dy()
	output := processing{scale: 1}
	if variant.Scale {
		scale := config.ImageScale
		I, width, height = resize(I, width, height, scale)
		offset := (scale - 1) / 2
		H := algorithms.Mat3{{scale, 0, offset}, {0, scale, offset}, {0, 0, 1}}
		output.scale, K = scale, H.Mul(K)
	}
	prepared := time.Now()
	output.S = algorithms.LSD(I, width, height, config.Q, config.Tau, variant.SkipWeak)
	detected := time.Now()
	options := algorithms.RANSACOptions{
		ThetaT: config.ThetaT, P: config.P, KMax: config.KMax, Seed: config.Seed,
		DotProduct: variant.DotProduct, EarlyExit: variant.EarlyExit,
	}
	if variant.FilterLength {
		options.EllMin = config.EllMin * output.scale
	}
	output.groups = algorithms.RANSAC(output.S, options)
	grouped := time.Now()
	output.directions = algorithms.RefineVanishingPoints(output.S, output.groups, K)
	refined := time.Now()
	output.orientation, output.reason = algorithms.EstimateOrientation(output.directions, config.Eta)
	finished := time.Now()
	ms := func(from, to time.Time) float64 { return float64(to.Sub(from)) / float64(time.Millisecond) }
	output.times = timesMs{ms(start, finished), ms(start, prepared), ms(prepared, detected),
		ms(detected, grouped), ms(grouped, refined), ms(refined, finished)}
	return output
}

func computeMetrics(output processing, RStar algorithms.Mat3) (metrics, [3]int) {
	RHat := output.orientation.RHat
	perm, deltaD, deltaR := compareOrientation(RHat, RStar)
	m := metrics{Status: "ok", RHat: RHat, RStar: RStar, TimesMs: output.times,
		DeltaD: deltaD, DeltaR: deltaR, EpsilonR: 100 * deltaR / 180}
	for i, angle := range deltaD {
		m.EpsilonD[i] = 100 * angle / 90
	}
	for _, group := range output.groups {
		m.VanishingPoints.Preliminary = append(m.VanishingPoints.Preliminary, originalVP(group.V, output.scale))
	}
	for _, direction := range output.directions {
		m.VanishingPoints.Refined = append(m.VanishingPoints.Refined, originalVP(direction.V, output.scale))
	}
	return m, perm
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return os.WriteFile(path, append(data, '\n'), 0644)
}

func writePNG(path string, frame image.Image) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	return errors.Join(encoder.Encode(file, frame), file.Close())
}

func processFrame(root, id string, K algorithms.Mat3, config settings) ([]*metrics, error) {
	jpg, err := os.ReadFile(filepath.Join(datasetDir, id, id+".jpg"))
	if err != nil {
		return nil, err
	}
	frame, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		return nil, fmt.Errorf("%s.jpg: %w", id, err)
	}
	RStar, err := readReference(id)
	if err != nil {
		return nil, err
	}
	imageDir := filepath.Join(root, id)
	if err := os.Mkdir(imageDir, 0755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(imageDir, "original.jpg"), jpg, 0644); err != nil {
		return nil, err
	}

	measured := make([]*metrics, len(variants))
	for j, variant := range variants {
		output := runVariant(frame, K, config, variant)
		perm := [3]int{0, 1, 2}
		var result any
		if output.reason == nil {
			var m metrics
			m, perm = computeMetrics(output, RStar)
			measured[j] = &m
			result = m
		} else {
			log.Printf("%s | %s | Ориентация не определена: %v", id, variant.ID, output.reason)
		}

		dir := filepath.Join(imageDir, variant.ID)
		if err := os.Mkdir(dir, 0755); err != nil {
			return nil, err
		}
		available, err := saveVisualizations(dir, frame, RStar, output, perm)
		if err != nil {
			return nil, err
		}
		if output.reason != nil {
			result = unavailable{"orientationUnavailable", output.reason.Error(), available}
		}
		if err := writeJSON(filepath.Join(dir, "metrics.json"), result); err != nil {
			return nil, err
		}
	}
	return measured, nil
}

func publish(stage string) error {
	backup := filepath.Join(stage, "previous")
	if err := os.Rename(resultsDir, backup); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(filepath.Join(stage, resultsDir), resultsDir); err != nil {
		if restoreErr := os.Rename(backup, resultsDir); restoreErr != nil && !os.IsNotExist(restoreErr) {
			return fmt.Errorf("%w. Предыдущие результаты находятся в %s: %v", err, backup, restoreErr)
		}
		return err
	}
	return nil
}

func run() error {
	config, err := readSettings()
	if err != nil {
		return err
	}
	ids, err := listImages()
	if err != nil {
		return err
	}
	K, err := readCalibration()
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(".", ".results-")
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			if err := os.RemoveAll(stage); err != nil {
				log.Print(err)
			}
		}
	}()
	root := filepath.Join(stage, resultsDir)
	if err := os.Mkdir(root, 0755); err != nil {
		return err
	}
	measured := make([][]*metrics, 0, len(ids))
	for i, id := range ids {
		imageMetrics, err := processFrame(root, id, K, config)
		if err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		measured = append(measured, imageMetrics)
		if (i+1)%10 == 0 || i+1 == len(ids) {
			log.Printf("Обработано изображений: %d из %d", i+1, len(ids))
		}
	}
	if err := writeJSON(filepath.Join(root, "summary.json"), summarize(config, ids, measured)); err != nil {
		return err
	}
	if err := publish(stage); err != nil {
		_, backupErr := os.Lstat(filepath.Join(stage, "previous"))
		cleanup = os.IsNotExist(backupErr)
		return err
	}
	log.Printf("Результаты сохранены в %s", resultsDir)
	return nil
}

func main() {
	if len(os.Args) != 1 {
		log.Fatal("Запуск из корня проекта: go run ./cmd")
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
