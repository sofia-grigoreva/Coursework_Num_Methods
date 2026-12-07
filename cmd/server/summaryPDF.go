package main

import (
	_ "embed"
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
	"unicode/utf16"
)

//go:embed LiberationSans-Regular.ttf
var summaryFontData string

const (
	pdfPageWidth  = 595
	pdfPageHeight = 842
	pdfMargin     = 36
	pdfBodyWidth  = pdfPageWidth - 2*pdfMargin
)

func summaryPDF(report summary) []byte {
	font := newPDFFont(summaryFontData)
	var pages pdfPages
	title := pdfBlock{font: font}
	title.heading("Оценка производительности численных методов в задаче ориентации монокулярной камеры", 19)
	pages.add(&title)

	methodHeaders := []string{"Показатель", "Среднее арифметическое", "Медиана", "Минимум", "Максимум"}
	methodWidths := []int{247, 96, 60, 60, 60}
	addMethods := func(heading string, primary bool) {
		for i, method := range report.Variants {
			block := pdfBlock{font: font}
			if i == 0 {
				block.heading(heading, 15)
			}
			block.heading(method.Name, 12)
			var stats []row
			if primary {
				primaryRows := method.PrimaryRows()
				stats = primaryRows[:]
			} else {
				stats = method.DetailRows()
			}
			block.tableRow(methodHeaders, methodWidths)
			for _, r := range stats {
				block.tableRow([]string{r.Label(), number(r.Mean), number(r.Median), number(r.Min), number(r.Max)}, methodWidths)
			}
			pages.add(&block)
		}
	}
	addMethods("Основные результаты", true)

	comparison := pdfBlock{font: font}
	comparison.heading("Сравнение методов", 15)
	comparisonWidths := []int{170, 111, 121, 121}
	headers := []string{"Метод"}
	for _, r := range report.Variants[0].PrimaryRows() {
		headers = append(headers, r.Name+" (среднее), "+r.Unit)
	}
	comparison.tableRow(headers, comparisonWidths)
	for _, method := range report.Variants {
		cells := []string{method.Name}
		for _, r := range method.PrimaryRows() {
			cells = append(cells, number(r.Mean))
		}
		comparison.tableRow(cells, comparisonWidths)
	}
	pages.add(&comparison)

	addMethods("Подробные результаты", false)
	return pages.document(font)
}

type pdfBlock struct {
	content strings.Builder
	font    *pdfFont
	height  int
}

func (block *pdfBlock) heading(label string, size int) {
	for _, line := range block.font.wrap(label, size, pdfBodyWidth) {
		block.height += size + 3
		block.text(line, pdfMargin, -block.height+3, size)
	}
	block.height += 7
}

func (block *pdfBlock) tableRow(cells []string, widths []int) {
	const size, leading, padding = 10, 12, 5
	lines := make([][]string, len(cells))
	height := 2 * padding
	for i, cell := range cells {
		lines[i] = block.font.wrap(cell, size, widths[i]-2*padding)
		height = max(height, 2*padding+len(lines[i])*leading)
	}
	x := pdfMargin
	for i, cell := range lines {
		fmt.Fprintf(&block.content, "0.5 G 0.4 w %d %d %d %d re S\n", x, -block.height-height, widths[i], height)
		for j, line := range cell {
			textX := float64(x + padding)
			if i > 0 {
				textX = float64(x+widths[i]-padding) - block.font.width(line, size)
			}
			block.text(line, textX, -block.height-padding-size-j*leading, size)
		}
		x += widths[i]
	}
	block.height += height
}

func (block *pdfBlock) text(label string, x float64, y, size int) {
	fmt.Fprintf(&block.content, "BT /F1 %d Tf %.2f %d Td <", size, x, y)
	for _, char := range label {
		fmt.Fprintf(&block.content, "%04X", block.font.character(char).cid)
	}
	block.content.WriteString("> Tj ET\n")
}

type pdfPages struct {
	pages []*strings.Builder
	y     int
}

func (p *pdfPages) add(block *pdfBlock) {
	if len(p.pages) == 0 || p.y-block.height < pdfMargin {
		p.pages = append(p.pages, new(strings.Builder))
		p.y = pdfPageHeight - pdfMargin
	}
	page := p.pages[len(p.pages)-1]
	fmt.Fprintf(page, "q 1 0 0 1 0 %d cm\n", p.y)
	page.WriteString(block.content.String())
	page.WriteString("Q\n")
	p.y -= block.height + 14
}

func (p *pdfPages) document(font *pdfFont) []byte {
	objects := pdfObjects{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"",
	}
	fontID := font.addTo(&objects)
	var kids strings.Builder
	for _, page := range p.pages {
		contentID := objects.stream("", page.String())
		pageID := objects.add(fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Resources << /Font << /F1 %d 0 R >> >> /Contents %d 0 R >>",
			pdfPageWidth, pdfPageHeight, fontID, contentID,
		))
		fmt.Fprintf(&kids, "%d 0 R ", pageID)
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids.String(), len(p.pages))
	return objects.encode()
}

type pdfObjects []string

func (objects *pdfObjects) add(object string) int {
	*objects = append(*objects, object)
	return len(*objects)
}

func (objects *pdfObjects) stream(attributes, data string) int {
	return objects.add(fmt.Sprintf("<< /Length %d %s >>\nstream\n%s\nendstream", len(data), attributes, data))
}

func (objects pdfObjects) encode() []byte {
	var output strings.Builder
	output.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	offsets := make([]int, 0, len(objects))
	for i, body := range objects {
		offsets = append(offsets, output.Len())
		fmt.Fprintf(&output, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xref := output.Len()
	fmt.Fprintf(&output, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&output, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&output, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return []byte(output.String())
}

type pdfCharacter struct {
	char       rune
	cid, glyph uint16
	advance    int
}

type pdfFont struct {
	data                   string
	cmap, head, hhea, hmtx []byte
	capHeight              int
	characters             []pdfCharacter
	characterIDs           map[rune]uint16
}

func newPDFFont(data string) *pdfFont {
	raw := []byte(data)
	tables := make(map[string][]byte)
	for i := 12; i < 12+16*int(pdfUint16(raw, 4)); i += 16 {
		offset := binary.BigEndian.Uint32(raw[i+8:])
		length := binary.BigEndian.Uint32(raw[i+12:])
		tables[string(raw[i:i+4])] = raw[offset : offset+length]
	}
	cmap := tables["cmap"]
	for i := 4; i < 4+8*int(pdfUint16(cmap, 2)); i += 8 {
		if pdfUint16(cmap, i) == 3 && pdfUint16(cmap, i+2) == 1 {
			cmap = cmap[binary.BigEndian.Uint32(cmap[i+4:]):]
			break
		}
	}
	return &pdfFont{
		data: data, cmap: cmap, head: tables["head"], hhea: tables["hhea"], hmtx: tables["hmtx"],
		capHeight:  int(int16(pdfUint16(tables["OS/2"], 88))),
		characters: []pdfCharacter{{}}, characterIDs: make(map[rune]uint16),
	}
}

func pdfUint16(data []byte, offset int) uint16 {
	return binary.BigEndian.Uint16(data[offset:])
}

func (font *pdfFont) glyph(char rune) uint16 {
	cmap := font.cmap
	count := int(pdfUint16(cmap, 6)) / 2
	endCodes := 14
	startCodes := endCodes + 2*count + 2
	deltas := startCodes + 2*count
	rangeOffsets := deltas + 2*count
	segment := 2 * sort.Search(count, func(i int) bool { return rune(pdfUint16(cmap, endCodes+2*i)) >= char })
	if segment == 2*count || char < rune(pdfUint16(cmap, startCodes+segment)) {
		return 0
	}
	delta := pdfUint16(cmap, deltas+segment)
	offset := int(pdfUint16(cmap, rangeOffsets+segment))
	if offset == 0 {
		return uint16(char) + delta
	}
	firstCode := int(pdfUint16(cmap, startCodes+segment))
	glyph := pdfUint16(cmap, rangeOffsets+segment+offset+2*(int(char)-firstCode))
	if glyph != 0 {
		glyph += delta
	}
	return glyph
}

func (font *pdfFont) scale(value int) int {
	return value * 1000 / int(pdfUint16(font.head, 18))
}

func (font *pdfFont) character(char rune) pdfCharacter {
	if cid, ok := font.characterIDs[char]; ok {
		return font.characters[cid]
	}
	glyph := font.glyph(char)
	if glyph == 0 {
		glyph = font.glyph('?')
	}
	lastMetric := pdfUint16(font.hhea, 34) - 1
	advance := pdfUint16(font.hmtx, 4*int(min(glyph, lastMetric)))
	cid := uint16(len(font.characters))
	character := pdfCharacter{char: char, cid: cid, glyph: glyph, advance: font.scale(int(advance))}
	font.characters = append(font.characters, character)
	font.characterIDs[char] = cid
	return character
}

func (font *pdfFont) width(label string, size int) float64 {
	var units int
	for _, char := range label {
		units += font.character(char).advance
	}
	return float64(units*size) / 1000
}

func (font *pdfFont) wrap(label string, size, limit int) []string {
	var lines []string
	var line string
	for _, word := range strings.Fields(label) {
		if line == "" {
			line = word
		} else if next := line + " " + word; font.width(next, size) <= float64(limit) {
			line = next
		} else {
			lines = append(lines, line)
			line = word
		}
	}
	return append(lines, line)
}

func (font *pdfFont) addTo(objects *pdfObjects) int {
	const name = "/LiberationSans"
	file := objects.stream(fmt.Sprintf("/Length1 %d", len(font.data)), font.data)
	scaleMetric := func(table []byte, offset int) int { return font.scale(int(int16(pdfUint16(table, offset)))) }
	descriptor := objects.add(fmt.Sprintf(
		"<< /Type /FontDescriptor /FontName %s /Flags 32 /FontBBox [%d %d %d %d] /Ascent %d /Descent %d /CapHeight %d /ItalicAngle 0 /StemV 80 /FontFile2 %d 0 R >>",
		name, scaleMetric(font.head, 36), scaleMetric(font.head, 38), scaleMetric(font.head, 40), scaleMetric(font.head, 42),
		scaleMetric(font.hhea, 4), scaleMetric(font.hhea, 6), font.scale(font.capHeight), file,
	))

	var glyphs, widths, unicodeMap strings.Builder
	glyphs.WriteString("\x00\x00")
	unicodeMap.WriteString("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n" +
		"/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n" +
		"/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")
	for start := 1; start < len(font.characters); start += 100 {
		end := min(start+100, len(font.characters))
		fmt.Fprintf(&unicodeMap, "%d beginbfchar\n", end-start)
		for _, c := range font.characters[start:end] {
			glyphs.WriteByte(byte(c.glyph >> 8))
			glyphs.WriteByte(byte(c.glyph))
			fmt.Fprintf(&widths, "%d ", c.advance)
			fmt.Fprintf(&unicodeMap, "<%04X> <", c.cid)
			for _, unit := range utf16.Encode([]rune{c.char}) {
				fmt.Fprintf(&unicodeMap, "%04X", unit)
			}
			unicodeMap.WriteString(">\n")
		}
		unicodeMap.WriteString("endbfchar\n")
	}
	unicodeMap.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n")
	glyphMapID := objects.stream("", glyphs.String())
	unicodeMapID := objects.stream("", unicodeMap.String())
	cidFontID := objects.add(fmt.Sprintf(
		"<< /Type /Font /Subtype /CIDFontType2 /BaseFont %s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %d 0 R /CIDToGIDMap %d 0 R /W [1 [%s]] >>",
		name, descriptor, glyphMapID, widths.String(),
	))
	return objects.add(fmt.Sprintf(
		"<< /Type /Font /Subtype /Type0 /BaseFont %s /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>",
		name, cidFontID, unicodeMapID,
	))
}
