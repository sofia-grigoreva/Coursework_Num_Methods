package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"regexp"
	"slices"
	"sync"
	"time"
)

//go:embed summary.html image.html style.css
var assets embed.FS

const address = "127.0.0.1:8080"
const summaryPDFName = "results.pdf"

type row struct {
	Name, Unit             string
	Mean, Median, Min, Max *float64
}

func (r row) Label() string {
	return r.Name + ", " + r.Unit
}

type variant struct {
	ID, Name string
	Rows     []row
}

const (
	totalTimeRow            = 0
	overallRelativeErrorRow = 9
	overallAbsoluteErrorRow = 13
)

func (v variant) PrimaryRows() [3]row {
	return [3]row{v.Rows[totalTimeRow], v.Rows[overallRelativeErrorRow], v.Rows[overallAbsoluteErrorRow]}
}

func (v variant) DetailRows() []row {
	rows := make([]row, 0, len(v.Rows)-3)
	for i, r := range v.Rows {
		switch i {
		case totalTimeRow, overallRelativeErrorRow, overallAbsoluteErrorRow:
			continue
		}
		rows = append(rows, r)
	}
	return rows
}

type summary struct {
	Settings map[string]json.RawMessage
	ImageIDs []string
	Variants []variant
}

type times struct {
	Total, Preparation, LSD, RANSAC, Refinement, Orientation *float64
}

type points struct {
	Preliminary, Refined [][3]float64
}

type metrics struct {
	Status, Reason   string
	AvailableImages  []string
	TimesMs          *times
	VanishingPoints  *points
	RHat, RStar      *[3][3]float64
	DeltaD, EpsilonD *[3]float64
	DeltaR, EpsilonR *float64
}

type picture struct {
	URL, Label, Problem string
}

type displayRow struct {
	Label string
	Value *float64
}

type imageVariant struct {
	Name, Status string
	Metrics      metrics
	Timing       []displayRow
	Errors       []displayRow
	Pictures     []picture
}

type imagePage struct {
	ID       string
	Variants []imageVariant
}

var pictures = [...]struct{ File, Label string }{
	{"segments.png", "Линии LSD"},
	{"groups.png", "Направления RANSAC"},
	{"vanishingPoints.png", "Точки схода"},
}
var variantIDs = [...]string{"baseline", "halfScale", "skipWeakGradients", "dotProduct", "earlyRejection", "lengthFilter", "combined"}

func readJSON[T any](root *os.Root, name string) (T, error) {
	var value T
	file, err := openResultFile(root, name)
	if err != nil {
		return value, err
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	err = decoder.Decode(&value)
	if err == nil {
		if next := decoder.Decode(new(json.RawMessage)); next != io.EOF {
			err = errors.New("ожидается один объект JSON")
		}
	}
	return value, err
}

func readSummary(root *os.Root) (summary, error) {
	report, err := readJSON[summary](root, "summary.json")
	if err != nil {
		return report, fmt.Errorf("results/summary.json: %w", err)
	}
	settingsCount := len(report.Settings)
	if _, legacy := report.Settings["gradientBins"]; legacy {
		settingsCount--
	}
	if len(report.ImageIDs) != 102 || len(report.Variants) != len(variantIDs) || settingsCount != 9 {
		return report, errors.New("results/summary.json: ожидаются настройки запуска, 102 кадра и семь вариантов")
	}
	pattern := regexp.MustCompile(`^P[0-9]{7}$`)
	seen := make(map[string]bool)
	for _, id := range report.ImageIDs {
		if !pattern.MatchString(id) || seen[id] {
			return report, fmt.Errorf("results/summary.json: некорректный идентификатор кадра %q", id)
		}
		seen[id] = true
	}
	for i, v := range report.Variants {
		if v.ID != variantIDs[i] || v.Name == "" || len(v.Rows) != 14 {
			return report, fmt.Errorf("results/summary.json: неверная сводка варианта %q", v.ID)
		}
		switch v.ID {
		case "baseline":
			report.Variants[i].Name = "Без оптимизации"
		case "combined":
			report.Variants[i].Name = "Все оптимизации"
		}
		for index, r := range v.Rows {
			first := report.Variants[0].Rows[index]
			empty := r.Mean == nil && r.Median == nil && r.Min == nil && r.Max == nil
			full := r.Mean != nil && r.Median != nil && r.Min != nil && r.Max != nil
			if r.Name == "" || r.Unit == "" || r.Name != first.Name || r.Unit != first.Unit || (!empty && !full) {
				return report, fmt.Errorf("results/summary.json: неверная строка %d для %q", index+1, v.ID)
			}
		}
	}
	return report, nil
}

func readMetrics(root *os.Root, name string) (metrics, error) {
	m, err := readJSON[metrics](root, name)
	if err != nil {
		return m, err
	}
	switch m.Status {
	case "orientationUnavailable":
		if m.Reason == "" {
			return m, errors.New("отсутствует причина сбоя")
		}
		return m, nil
	case "ok":
		if m.TimesMs != nil && m.VanishingPoints != nil && m.RHat != nil && m.RStar != nil &&
			m.DeltaD != nil && m.EpsilonD != nil && m.DeltaR != nil && m.EpsilonR != nil {
			t := m.TimesMs
			if t.Total != nil && t.Preparation != nil && t.LSD != nil && t.RANSAC != nil && t.Refinement != nil && t.Orientation != nil {
				return m, nil
			}
		}
	}
	return m, errors.New("неполные или неверные результаты")
}

func resultProblem(file string) string {
	return fmt.Sprintf("Не удалось прочитать результат: %s", file)
}

func openResultFile(root *os.Root, name string) (*os.File, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, errors.New("ожидается обычный файл результата")
	}
	return f, nil
}

func checkPicture(root *os.Root, name, label string) picture {
	p := picture{URL: "/results/" + name, Label: label}
	f, err := openResultFile(root, name)
	if err == nil {
		defer f.Close()
		_, _, err = image.Decode(f)
	}
	if err != nil {
		p.Problem = resultProblem(name)
	}
	return p
}

func framePage(root *os.Root, report summary, id string) imagePage {
	page := imagePage{ID: id}
	original := checkPicture(root, path.Join(id, "original.jpg"), "Исходное изображение")
	for _, v := range report.Variants {
		if v.ID != "baseline" && v.ID != "combined" {
			continue
		}
		block := imageVariant{Name: v.Name, Pictures: []picture{original}}
		prefix := path.Join(id, v.ID)
		file := path.Join(prefix, "metrics.json")
		m, err := readMetrics(root, file)
		switch {
		case err != nil:
			block.Status = resultProblem(file)
		case m.Status == "orientationUnavailable":
			block.Status = "Ориентация не определена"
		case m.Status == "ok":
			block.Metrics = m
			t := m.TimesMs
			block.Timing = []displayRow{
				{"Полное время, мс", t.Total}, {"Подготовка изображения, мс", t.Preparation},
				{"Выделение СЛ методом LSD, мс", t.LSD}, {"Группировка методом RANSAC, мс", t.RANSAC},
				{"Уточнение ТСП, мс", t.Refinement}, {"Построение матрицы поворота, мс", t.Orientation},
			}
			block.Errors = []displayRow{
				{"Абсолютная погрешность направления 1, °", &m.DeltaD[0]},
				{"Абсолютная погрешность направления 2, °", &m.DeltaD[1]},
				{"Абсолютная погрешность направления 3, °", &m.DeltaD[2]},
				{"Относительная погрешность направления 1, %", &m.EpsilonD[0]},
				{"Относительная погрешность направления 2, %", &m.EpsilonD[1]},
				{"Относительная погрешность направления 3, %", &m.EpsilonD[2]},
				{"Абсолютная погрешность ориентации, °", m.DeltaR},
				{"Относительная погрешность ориентации, %", m.EpsilonR},
			}
		}
		for _, p := range pictures {
			if err == nil && (m.Status == "ok" || slices.Contains(m.AvailableImages, p.File)) {
				block.Pictures = append(block.Pictures, checkPicture(root, path.Join(prefix, p.File), p.Label))
			}
		}
		page.Variants = append(page.Variants, block)
	}
	return page
}

func number(value *float64) string {
	if value == nil {
		return "—"
	}
	return fmt.Sprintf("%.3f", *value)
}

func render(w http.ResponseWriter, views *template.Template, page string, data any) {
	var buffer bytes.Buffer
	if err := views.ExecuteTemplate(&buffer, page, data); err != nil {
		log.Print(err)
		http.Error(w, "Не удалось сформировать страницу", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	io.Copy(w, &buffer)
}

func servePicture(w http.ResponseWriter, r *http.Request, root *os.Root, name, mime string) {
	f, err := openResultFile(root, name)
	if err != nil {
		http.Error(w, resultProblem(name), http.StatusNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err == nil {
		var format string
		_, format, err = image.Decode(f)
		if err == nil && "image/"+format != mime {
			err = errors.New("формат изображения не совпадает с именем файла")
		}
	}
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		http.Error(w, resultProblem(name), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", mime)
	http.ServeContent(w, r, path.Base(name), info.ModTime(), f)
}

func routes(root *os.Root, report summary, views *template.Template, css []byte) *http.ServeMux {
	mux := http.NewServeMux()
	pdf := sync.OnceValue(func() []byte { return summaryPDF(report) })
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		render(w, views, "summary.html", report)
	})
	mux.HandleFunc("GET /summary.pdf", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="`+summaryPDFName+`"`)
		http.ServeContent(w, r, summaryPDFName, time.Time{}, bytes.NewReader(pdf()))
	})
	mux.HandleFunc("GET /images/{imageId}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("imageId")
		if !slices.Contains(report.ImageIDs, id) {
			http.NotFound(w, r)
			return
		}
		render(w, views, "image.html", framePage(root, report, id))
	})
	mux.HandleFunc("GET /results/{imageId}/original.jpg", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("imageId")
		if !slices.Contains(report.ImageIDs, id) {
			http.NotFound(w, r)
			return
		}
		servePicture(w, r, root, path.Join(id, "original.jpg"), "image/jpeg")
	})
	mux.HandleFunc("GET /results/{imageId}/{variantId}/{fileName}", func(w http.ResponseWriter, r *http.Request) {
		id, variantID, name := r.PathValue("imageId"), r.PathValue("variantId"), r.PathValue("fileName")
		knownFile := slices.ContainsFunc(pictures[:], func(p struct{ File, Label string }) bool { return p.File == name })
		knownVariant := slices.ContainsFunc(report.Variants, func(v variant) bool { return v.ID == variantID })
		if !slices.Contains(report.ImageIDs, id) || !knownVariant || !knownFile {
			http.NotFound(w, r)
			return
		}
		servePicture(w, r, root, path.Join(id, variantID, name), "image/png")
	})
	mux.HandleFunc("GET /style.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Write(css)
	})
	return mux
}

func serve() error {
	root, err := os.OpenRoot("results")
	if err != nil {
		return err
	}
	defer root.Close()
	report, err := readSummary(root)
	if err != nil {
		return err
	}
	funcs := template.FuncMap{"number": number, "scalar": func(x float64) string { return fmt.Sprintf("%.5f", x) }}
	views, err := template.New("").Funcs(funcs).ParseFS(assets, "summary.html", "image.html")
	if err != nil {
		return err
	}
	css, err := assets.ReadFile("style.css")
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	log.Printf("http://%s/", address)
	return http.Serve(listener, routes(root, report, views, css))
}

func main() {
	if len(os.Args) != 1 {
		log.Fatal("Запуск из корня проекта: go run ./cmd/server")
	}
	if err := serve(); err != nil {
		log.Fatal(err)
	}
}
