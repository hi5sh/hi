package cli

// Office files and CAD for the knowledge's reader (hi_knowledge.md,
// release 4), read in Go:
//
//	slides (PPTX)   a page each slide: its text in order, tables, the
//	                chart data from the slide's own XML, speaker notes,
//	                each picture through the page model
//	Word (DOCX)     parts of about 3,000 characters, split at headings:
//	                headings, paragraphs, lists, tables, pictures
//	sheets (XLSX)   each sheet in parts of up to 2,000 rows, as Markdown
//	                tables
//	CAD (STEP, IGES)  the header and the names of the parts and assemblies
//	other CAD       the file's name, kind and size
//
// Zips are unpacked into documents where they are uploaded
// (knowledge_docs.go).

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // DecodeConfig: a picture's size
	_ "image/jpeg" // DecodeConfig: a picture's size
	_ "image/png"  // DecodeConfig: a picture's size
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

const (
	// knowledgeSheetRows is the most rows of a sheet in one page.
	knowledgeSheetRows = 2000
	// knowledgeOfficePart is the largest part of an Office file hi reads.
	knowledgeOfficePart = 200 << 20
	// knowledgeSmallPicture is the side under which a picture is an icon
	// or a bullet, not read.
	knowledgeSmallPicture = 48
	// knowledgeMaxCAD is the largest CAD file hi reads.
	knowledgeMaxCAD = 2 << 30
)

// The kinds the reader reads in Go, with their reader's version: a page
// with no picture is theirs; a page with pictures is the page model's.
var knowledgeOwnReaders = map[string]string{
	"text":   knowledgeTextReader,
	"html":   knowledgeHTMLReader,
	"slides": "slides-1",
	"word":   "word-1",
	"sheet":  "sheet-1",
	"cad":    "cad-1",
}

// knowledgeCADKinds are CAD files, by extension, with their name for
// people. STEP and IGES are text, and read; the others are named.
var knowledgeCADKinds = map[string]string{
	".step": "STEP model", ".stp": "STEP model", ".iges": "IGES model", ".igs": "IGES model",
	".3dm": "Rhino model", ".f3d": "Fusion 360 design", ".f3z": "Fusion 360 archive",
	".sldprt": "SolidWorks part", ".sldasm": "SolidWorks assembly", ".slddrw": "SolidWorks drawing",
	".stl": "STL mesh", ".obj": "OBJ mesh", ".3mf": "3MF model", ".dwg": "AutoCAD drawing", ".dxf": "DXF drawing",
	".ipt": "Inventor part", ".iam": "Inventor assembly", ".x_t": "Parasolid model", ".x_b": "Parasolid model",
	".catpart": "CATIA part", ".catproduct": "CATIA product", ".prt": "CAD part", ".asm": "CAD assembly",
	".skp": "SketchUp model", ".fcstd": "FreeCAD model", ".blend": "Blender scene", ".glb": "glTF model", ".gltf": "glTF model",
}

// knowledgeOfficeKinds are the Office kinds, by extension.
var knowledgeOfficeKinds = map[string]string{".pptx": "slides", ".docx": "word", ".xlsx": "sheet", ".xlsm": "sheet"}

// knowledgePictureFunc reads one picture of a file: what the page model
// wrote out, or "".
type knowledgePictureFunc func(image []byte, mime, alt string) string

// knowledgePictureBlock is a picture as a page has it.
func knowledgePictureBlock(text, alt string) string {
	alt = strings.TrimSpace(alt)
	if text == "" {
		if alt != "" {
			return "(Picture: " + alt + ")"
		}
		return ""
	}
	label := knowledgePictureMark + "]"
	if alt != "" {
		label = knowledgePictureMark + ": " + alt + "]"
	}
	return "\n\n" + label + "\n\n" + text + "\n\n"
}

// knowledgePictureWorth says whether a picture is worth the page model:
// a kind it reads, not an icon.
func knowledgePictureWorth(data []byte) (string, bool) {
	if len(data) < 512 || len(data) > knowledgeMaxPicture {
		return "", false
	}
	mime := knowledgeMime("", "", data)
	switch mime {
	case "image/png", "image/jpeg", "image/gif":
		config, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || config.Width < knowledgeSmallPicture || config.Height < knowledgeSmallPicture {
			return "", false
		}
		return mime, true
	case "image/webp":
		return mime, true
	}
	return "", false // EMF, WMF, SVG, TIFF: not for the page model
}

// ---------------------------------------------------------------------------
// XML, as a small tree

// kxml is an XML element: its local name, attributes by local name
// ("r:id" for the relationships' namespace), children and text.
type kxml struct {
	Name string
	Attr map[string]string
	Kids []*kxml
	Text string
}

const kxmlRelationships = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"

func parseKXML(data []byte) (*kxml, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = false
	root := &kxml{}
	stack := []*kxml{root}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			node := &kxml{Name: t.Name.Local, Attr: map[string]string{}}
			for _, attr := range t.Attr {
				key := attr.Name.Local
				if attr.Name.Space == kxmlRelationships || attr.Name.Space == "r" {
					key = "r:" + key
				}
				node.Attr[key] = attr.Value
			}
			parent := stack[len(stack)-1]
			parent.Kids = append(parent.Kids, node)
			stack = append(stack, node)
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if top := stack[len(stack)-1]; top.Name == "t" || top.Name == "v" || top.Name == "instrText" {
				top.Text += string(t)
			}
		}
	}
	return root, nil
}

// child is the first child named so, or nil.
func (n *kxml) child(name string) *kxml {
	if n == nil {
		return nil
	}
	for _, kid := range n.Kids {
		if kid.Name == name {
			return kid
		}
	}
	return nil
}

// find is the first element named so, at any depth.
func (n *kxml) find(name string) *kxml {
	if n == nil {
		return nil
	}
	for _, kid := range n.Kids {
		if kid.Name == name {
			return kid
		}
		if found := kid.find(name); found != nil {
			return found
		}
	}
	return nil
}

// all are the elements named so, at any depth, in order.
func (n *kxml) all(name string) []*kxml {
	var found []*kxml
	var walk func(*kxml)
	walk = func(node *kxml) {
		for _, kid := range node.Kids {
			if kid.Name == name {
				found = append(found, kid)
			}
			walk(kid)
		}
	}
	if n != nil {
		walk(n)
	}
	return found
}

// texts is the text of every <t> under it.
func (n *kxml) texts() string {
	var b strings.Builder
	for _, t := range n.all("t") {
		b.WriteString(t.Text)
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// the zip an Office file is

type kzip struct {
	files map[string]*zip.File
}

func openKZip(path string) (*zip.ReadCloser, kzip, error) {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return nil, kzip{}, knowledgeSkipError{"the file can't be opened: " + err.Error()}
	}
	z := kzip{files: map[string]*zip.File{}}
	for _, file := range reader.File {
		z.files[strings.TrimPrefix(file.Name, "/")] = file
	}
	return reader, z, nil
}

func (z kzip) read(name string) ([]byte, error) {
	file := z.files[name]
	if file == nil {
		return nil, os.ErrNotExist
	}
	if file.UncompressedSize64 > knowledgeOfficePart {
		return nil, fmt.Errorf("%s is larger than %s", name, formatAppSize(knowledgeOfficePart))
	}
	r, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(io.LimitReader(r, knowledgeOfficePart+1))
}

func (z kzip) xml(name string) (*kxml, error) {
	data, err := z.read(name)
	if err != nil {
		return nil, err
	}
	return parseKXML(data)
}

type krel struct{ Type, Target string }

// rels are a part's relationships, by id, with their targets as paths
// in the zip.
func (z kzip) rels(part string) map[string]krel {
	rels := map[string]krel{}
	root, err := z.xml(path.Join(path.Dir(part), "_rels", path.Base(part)+".rels"))
	if err != nil {
		return rels
	}
	for _, rel := range root.all("Relationship") {
		if rel.Attr["TargetMode"] == "External" {
			continue
		}
		target := rel.Attr["Target"]
		if strings.HasPrefix(target, "/") {
			target = strings.TrimPrefix(target, "/")
		} else {
			target = path.Clean(path.Join(path.Dir(part), target))
		}
		kind := rel.Attr["Type"]
		rels[rel.Attr["Id"]] = krel{Type: kind[strings.LastIndex(kind, "/")+1:], Target: target}
	}
	return rels
}

// picture reads a picture part through the page model.
func (z kzip) picture(target, alt string, readPicture knowledgePictureFunc) string {
	data, err := z.read(target)
	if err != nil {
		return knowledgePictureBlock("", alt)
	}
	mime, ok := knowledgePictureWorth(data)
	if !ok || readPicture == nil {
		return knowledgePictureBlock("", alt)
	}
	return knowledgePictureBlock(readPicture(data, mime, alt), alt)
}

// knowledgeMarkdownTable writes rows as a Markdown table, the first as its
// header.
func knowledgeMarkdownTable(rows [][]string) string {
	width := 0
	for _, row := range rows {
		width = max(width, len(row))
	}
	if width == 0 {
		return ""
	}
	cell := func(text string) string {
		text = strings.TrimSpace(knowledgeSpaces.ReplaceAllString(text, " "))
		return strings.ReplaceAll(text, "|", "\\|")
	}
	var b strings.Builder
	for i, row := range rows {
		b.WriteString("|")
		for c := 0; c < width; c++ {
			text := ""
			if c < len(row) {
				text = row[c]
			}
			b.WriteString(" " + cell(text) + " |")
		}
		b.WriteString("\n")
		if i == 0 {
			b.WriteString("|" + strings.Repeat(" --- |", width) + "\n")
		}
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// slides

// knowledgePPTXPages are a deck's slides, a page each.
func knowledgePPTXPages(path string, readPicture knowledgePictureFunc) ([]string, error) {
	reader, z, err := openKZip(path)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	presentation, err := z.xml("ppt/presentation.xml")
	if err != nil {
		return nil, knowledgeSkipError{"not a PowerPoint file: it has no ppt/presentation.xml"}
	}
	rels := z.rels("ppt/presentation.xml")
	var slides []string
	for _, id := range presentation.all("sldId") {
		if rel, ok := rels[id.Attr["r:id"]]; ok {
			slides = append(slides, rel.Target)
		}
	}
	var pages []string
	for n, slide := range slides {
		root, err := z.xml(slide)
		if err != nil {
			pages = append(pages, fmt.Sprintf("## Slide %d\n\n(The slide can't be read.)\n", n+1))
			continue
		}
		slideRels := z.rels(slide)
		var b strings.Builder
		title := ""
		var body []string
		var walk func(tree *kxml)
		walk = func(tree *kxml) {
			for _, shape := range tree.Kids {
				switch shape.Name {
				case "sp":
					text := knowledgePPTXText(shape.child("txBody"))
					if text == "" {
						continue
					}
					if ph := shape.find("ph"); ph != nil && (ph.Attr["type"] == "title" || ph.Attr["type"] == "ctrTitle") && title == "" {
						title = strings.Join(strings.Fields(text), " ")
						continue
					}
					if ph := shape.find("ph"); ph != nil && (ph.Attr["type"] == "sldNum" || ph.Attr["type"] == "dt" || ph.Attr["type"] == "ftr") {
						continue
					}
					body = append(body, text)
				case "graphicFrame":
					if table := shape.find("tbl"); table != nil {
						var rows [][]string
						for _, tr := range table.all("tr") {
							var row []string
							for _, tc := range tr.Kids {
								if tc.Name == "tc" {
									row = append(row, knowledgePPTXText(tc.child("txBody")))
								}
							}
							rows = append(rows, row)
						}
						body = append(body, knowledgeMarkdownTable(rows))
					} else if chart := shape.find("chart"); chart != nil {
						if rel, ok := slideRels[chart.Attr["r:id"]]; ok {
							body = append(body, knowledgeChart(z, rel.Target))
						}
					}
				case "pic":
					alt := ""
					if props := shape.find("cNvPr"); props != nil {
						alt = firstNonEmpty(props.Attr["descr"], props.Attr["title"])
					}
					if blip := shape.find("blip"); blip != nil {
						if rel, ok := slideRels[blip.Attr["r:embed"]]; ok {
							if block := z.picture(rel.Target, alt, readPicture); block != "" {
								body = append(body, block)
							}
						}
					}
				case "grpSp":
					walk(shape)
				}
			}
		}
		if tree := root.find("spTree"); tree != nil {
			walk(tree)
		}
		heading := fmt.Sprintf("## Slide %d", n+1)
		if title != "" {
			heading += ": " + title
		}
		// A hidden slide is still the deck's: read, and said so.
		if sld := root.child("sld"); sld != nil && sld.Attr["show"] == "0" {
			heading += " (hidden)"
		}
		b.WriteString(heading + "\n\n")
		for _, part := range body {
			b.WriteString(strings.TrimSpace(part) + "\n\n")
		}
		// Speaker notes.
		for _, rel := range slideRels {
			if rel.Type != "notesSlide" {
				continue
			}
			notes, err := z.xml(rel.Target)
			if err != nil {
				continue
			}
			var said []string
			for _, shape := range notes.all("sp") {
				if ph := shape.find("ph"); ph != nil && ph.Attr["type"] != "body" {
					continue
				}
				if text := knowledgePPTXText(shape.child("txBody")); text != "" {
					said = append(said, text)
				}
			}
			if len(said) > 0 {
				b.WriteString("### Speaker notes\n\n" + strings.Join(said, "\n\n") + "\n")
			}
		}
		pages = append(pages, strings.TrimSpace(b.String())+"\n")
	}
	if len(pages) == 0 {
		return nil, knowledgeSkipError{"the deck has no slides"}
	}
	return pages, nil
}

// knowledgePPTXText is a text body's paragraphs, a bulleted one as a list
// item.
func knowledgePPTXText(body *kxml) string {
	if body == nil {
		return ""
	}
	var lines []string
	for _, p := range body.Kids {
		if p.Name != "p" {
			continue
		}
		var b strings.Builder
		for _, run := range p.Kids {
			switch run.Name {
			case "r", "fld":
				b.WriteString(run.texts())
			case "br":
				b.WriteString("\n")
			}
		}
		line := strings.TrimSpace(b.String())
		if line == "" {
			continue
		}
		if props := p.child("pPr"); props != nil && (props.Attr["lvl"] != "" || props.child("buChar") != nil || props.child("buAutoNum") != nil) {
			level, _ := strconv.Atoi(props.Attr["lvl"])
			line = strings.Repeat("  ", level) + "- " + line
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// knowledgeChart is a chart's data as a table: its title, then a row for
// each category with a column for each series.
func knowledgeChart(z kzip, target string) string {
	root, err := z.xml(target)
	if err != nil {
		return ""
	}
	title := ""
	if t := root.find("title"); t != nil {
		title = strings.TrimSpace(t.texts())
	}
	points := func(node *kxml) map[int]string {
		values := map[int]string{}
		if node == nil {
			return values
		}
		for _, pt := range node.all("pt") {
			i, _ := strconv.Atoi(pt.Attr["idx"])
			if v := pt.child("v"); v != nil {
				values[i] = strings.TrimSpace(v.Text)
			}
		}
		return values
	}
	var names []string
	var series []map[int]string
	categories := map[int]string{}
	count := 0
	for _, ser := range root.all("ser") {
		name := fmt.Sprintf("Series %d", len(names)+1)
		if tx := ser.child("tx"); tx != nil {
			if v := tx.find("v"); v != nil && strings.TrimSpace(v.Text) != "" {
				name = strings.TrimSpace(v.Text)
			}
		}
		values := points(firstKXML(ser.child("val"), ser.child("yVal")))
		for i, category := range points(firstKXML(ser.child("cat"), ser.child("xVal"))) {
			if categories[i] == "" {
				categories[i] = category
			}
		}
		for i := range values {
			count = max(count, i+1)
		}
		names = append(names, name)
		series = append(series, values)
	}
	if len(series) == 0 {
		return ""
	}
	for i := range categories {
		count = max(count, i+1)
	}
	rows := [][]string{append([]string{""}, names...)}
	for i := 0; i < count; i++ {
		row := []string{firstNonEmpty(categories[i], strconv.Itoa(i+1))}
		for _, values := range series {
			row = append(row, values[i])
		}
		rows = append(rows, row)
	}
	label := "Chart"
	if title != "" {
		label = "Chart: " + title
	}
	return "[" + label + "]\n\n" + knowledgeMarkdownTable(rows)
}

func firstKXML(nodes ...*kxml) *kxml {
	for _, node := range nodes {
		if node != nil {
			return node
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Word

var knowledgeWordHeading = regexp.MustCompile(`(?i)^(?:heading|rubrik|überschrift|titre|otsikko|overskrift)\s*([1-6])$`)

// knowledgeDOCXText is a Word file as Markdown.
func knowledgeDOCXText(path string, readPicture knowledgePictureFunc) (string, error) {
	reader, z, err := openKZip(path)
	if err != nil {
		return "", err
	}
	defer reader.Close()
	document, err := z.xml("word/document.xml")
	if err != nil {
		return "", knowledgeSkipError{"not a Word file: it has no word/document.xml"}
	}
	rels := z.rels("word/document.xml")
	// Style ids to their names: "Heading 1" whatever the id.
	headings := map[string]int{}
	lists := map[string]bool{} // "List Bullet", "List Number": a list by its style
	if styles, err := z.xml("word/styles.xml"); err == nil {
		for _, style := range styles.all("style") {
			id := style.Attr["styleId"]
			name := ""
			if n := style.child("name"); n != nil {
				name = n.Attr["val"]
			}
			if match := knowledgeWordHeading.FindStringSubmatch(name); match != nil {
				headings[id], _ = strconv.Atoi(match[1])
			} else if strings.EqualFold(name, "Title") {
				headings[id] = 1
			} else if lower := strings.ToLower(name); strings.HasPrefix(lower, "list bullet") || strings.HasPrefix(lower, "list number") || style.find("numPr") != nil {
				lists[id] = true
			}
		}
	}
	level := func(p *kxml) int {
		props := p.child("pPr")
		if props == nil {
			return 0
		}
		if style := props.child("pStyle"); style != nil {
			id := style.Attr["val"]
			if n, ok := headings[id]; ok {
				return n
			}
			if match := knowledgeWordHeading.FindStringSubmatch(id); match != nil {
				n, _ := strconv.Atoi(match[1])
				return n
			}
		}
		return 0
	}
	paragraph := func(p *kxml) string {
		var b strings.Builder
		var walk func(node *kxml)
		walk = func(node *kxml) {
			for _, kid := range node.Kids {
				switch kid.Name {
				case "t":
					b.WriteString(kid.Text)
				case "tab":
					b.WriteString(" ")
				case "br", "cr":
					b.WriteString("\n")
				case "drawing", "pict", "object":
					alt := ""
					if props := kid.find("docPr"); props != nil {
						alt = firstNonEmpty(props.Attr["descr"], props.Attr["title"])
					}
					id := ""
					if blip := kid.find("blip"); blip != nil {
						id = blip.Attr["r:embed"]
					} else if data := kid.find("imagedata"); data != nil {
						id = data.Attr["r:id"]
					}
					if rel, ok := rels[id]; ok {
						b.WriteString(z.picture(rel.Target, alt, readPicture))
					}
				case "instrText", "delText", "pPr", "rPr":
				default:
					walk(kid)
				}
			}
		}
		walk(p)
		return b.String()
	}
	var out strings.Builder
	var body func(node *kxml)
	body = func(node *kxml) {
		for _, kid := range node.Kids {
			switch kid.Name {
			case "p":
				text := strings.TrimSpace(paragraph(kid))
				if text == "" {
					continue
				}
				if n := level(kid); n > 0 {
					text = strings.Repeat("#", n) + " " + strings.Join(strings.Fields(text), " ")
				} else if props := kid.child("pPr"); props != nil && (props.child("numPr") != nil || props.child("pStyle") != nil && lists[props.child("pStyle").Attr["val"]]) {
					depth := 0
					if ilvl := props.child("numPr").child("ilvl"); ilvl != nil {
						depth, _ = strconv.Atoi(ilvl.Attr["val"])
					}
					text = strings.Repeat("  ", depth) + "- " + text
				}
				out.WriteString(text + "\n\n")
			case "tbl":
				var rows [][]string
				for _, tr := range kid.Kids {
					if tr.Name != "tr" {
						continue
					}
					var row []string
					for _, tc := range tr.Kids {
						if tc.Name != "tc" {
							continue
						}
						var cell []string
						for _, p := range tc.all("p") {
							if text := strings.TrimSpace(paragraph(p)); text != "" {
								cell = append(cell, text)
							}
						}
						row = append(row, strings.Join(cell, " "))
					}
					rows = append(rows, row)
				}
				out.WriteString(knowledgeMarkdownTable(rows) + "\n")
			case "document", "sdt", "sdtContent", "customXml", "body":
				body(kid)
			}
		}
	}
	body(document)
	return out.String(), nil
}

// ---------------------------------------------------------------------------
// sheets

const (
	knowledgeSheetColumns = 16384 // Excel's own most
	knowledgeSheetCells   = 5_000_000
)

// knowledgeXLSXPages are a workbook's sheets as Markdown tables, in parts
// of up to 2,000 rows, each with the sheet's first row as its header.
func knowledgeXLSXPages(path string) ([]string, error) {
	reader, z, err := openKZip(path)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	workbook, err := z.xml("xl/workbook.xml")
	if err != nil {
		return nil, knowledgeSkipError{"not an Excel file: it has no xl/workbook.xml"}
	}
	rels := z.rels("xl/workbook.xml")
	var shared []string
	if sst, err := z.xml("xl/sharedStrings.xml"); err == nil {
		for _, si := range sst.all("si") {
			shared = append(shared, si.texts())
		}
	}
	formats := knowledgeXLSXFormats(z)
	date1904 := false
	if props := workbook.find("workbookPr"); props != nil {
		date1904 = props.Attr["date1904"] == "1" || props.Attr["date1904"] == "true"
	}
	var pages []string
	total, shown := 0, 0
	for _, sheet := range workbook.all("sheet") {
		rel, ok := rels[sheet.Attr["r:id"]]
		if !ok {
			continue
		}
		root, err := z.xml(rel.Target)
		if err != nil {
			continue
		}
		var rows [][]string
		for _, row := range root.all("row") {
			var cells []string
			next := 0
			for _, c := range row.Kids {
				if c.Name != "c" {
					continue
				}
				col := knowledgeColumn(c.Attr["r"])
				if col < 0 {
					col = next
				}
				// A cell far to the right brings all those before it, so a
				// tiny file could fill the machine's memory.
				if width := max(col+1, len(cells)); col >= knowledgeSheetColumns {
					return nil, knowledgeSkipError{"a cell is further right than Excel has columns"}
				} else if total += width - len(cells); total > knowledgeSheetCells {
					return nil, knowledgeSkipError{"the workbook has too many cells to read as text"}
				}
				for len(cells) < col {
					cells = append(cells, "")
				}
				value := ""
				switch c.Attr["t"] {
				case "s":
					if v := c.child("v"); v != nil {
						if i, err := strconv.Atoi(strings.TrimSpace(v.Text)); err == nil && i >= 0 && i < len(shared) {
							value = shared[i]
						}
					}
				case "inlineStr":
					value = c.texts()
				case "b":
					if v := c.child("v"); v != nil {
						value = map[string]string{"1": "TRUE", "0": "FALSE"}[strings.TrimSpace(v.Text)]
					}
				case "str", "e":
					if v := c.child("v"); v != nil {
						value = strings.TrimSpace(v.Text)
					}
				default:
					if v := c.child("v"); v != nil {
						value = knowledgeXLSXNumber(strings.TrimSpace(v.Text), formats[c.Attr["s"]], date1904)
					}
				}
				if col < len(cells) {
					cells[col] = value
				} else {
					cells = append(cells, value)
				}
				next = col + 1
			}
			rows = append(rows, cells)
		}
		// No empty rows or columns at the end.
		for len(rows) > 0 && strings.TrimSpace(strings.Join(rows[len(rows)-1], "")) == "" {
			rows = rows[:len(rows)-1]
		}
		var kept [][]string
		for _, row := range rows {
			if strings.TrimSpace(strings.Join(row, "")) != "" {
				kept = append(kept, row)
			}
		}
		name := sheet.Attr["name"]
		if len(kept) == 0 {
			continue
		}
		// A table is as wide as its widest row.
		width := 0
		for _, row := range kept {
			width = max(width, len(row))
		}
		if shown += width * len(kept); shown > knowledgeSheetCells {
			return nil, knowledgeSkipError{"the workbook has too many cells to read as text"}
		}
		header, data := kept[0], kept[1:]
		if len(data) == 0 {
			pages = append(pages, fmt.Sprintf("## Sheet: %s\n\n%s", name, knowledgeMarkdownTable(kept)))
			continue
		}
		for start := 0; start < len(data); start += knowledgeSheetRows {
			end := min(start+knowledgeSheetRows, len(data))
			heading := "## Sheet: " + name
			if len(data) > knowledgeSheetRows {
				heading += fmt.Sprintf(" (rows %d to %d of %d)", start+2, end+1, len(data)+1)
			}
			pages = append(pages, heading+"\n\n"+knowledgeMarkdownTable(append([][]string{header}, data[start:end]...)))
		}
	}
	if len(pages) == 0 {
		return nil, knowledgeSkipError{"the workbook's sheets are empty"}
	}
	return pages, nil
}

// knowledgeXLSXFormats are the workbook's cell styles that show a number
// as something else: "date", "time", "datetime" or "percent", by the
// style's index (a cell's s).
func knowledgeXLSXFormats(z kzip) map[string]string {
	formats := map[string]string{}
	styles, err := z.xml("xl/styles.xml")
	if err != nil {
		return formats
	}
	custom := map[string]string{}
	for _, f := range styles.all("numFmt") {
		custom[f.Attr["numFmtId"]] = f.Attr["formatCode"]
	}
	builtin := map[int]string{9: "percent", 10: "percent", 14: "date", 15: "date", 16: "date", 17: "date",
		18: "time", 19: "time", 20: "time", 21: "time", 22: "datetime", 45: "time", 46: "time", 47: "time"}
	quoted := regexp.MustCompile(`"[^"]*"|\[[^\]]*\]|\\.`)
	if xfs := styles.find("cellXfs"); xfs != nil {
		n := 0
		for _, xf := range xfs.Kids {
			if xf.Name != "xf" {
				continue
			}
			id, _ := strconv.Atoi(xf.Attr["numFmtId"])
			kind := builtin[id]
			if code, ok := custom[xf.Attr["numFmtId"]]; ok {
				bare := strings.ToLower(quoted.ReplaceAllString(code, ""))
				hasDate := strings.ContainsAny(bare, "yd") || strings.Contains(bare, "mmm")
				hasTime := strings.Contains(bare, "h") || strings.Contains(bare, "s")
				switch {
				case strings.Contains(bare, "%"):
					kind = "percent"
				case hasDate && hasTime:
					kind = "datetime"
				case hasDate || strings.Contains(bare, "m") && !hasTime:
					kind = "date"
				case hasTime:
					kind = "time"
				default:
					kind = ""
				}
			}
			if kind != "" {
				formats[strconv.Itoa(n)] = kind
			}
			n++
		}
	}
	return formats
}

// knowledgeXLSXNumber is a number cell as its style shows it: a date as
// 2026-04-01, a time as 14:30, a percent as 35%.
func knowledgeXLSXNumber(value, format string, date1904 bool) string {
	n, err := strconv.ParseFloat(value, 64)
	if err != nil || format == "" {
		return value
	}
	if format == "percent" {
		return strconv.FormatFloat(math.Round(n*100*1e6)/1e6, 'f', -1, 64) + "%"
	}
	epoch := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	if date1904 {
		epoch = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if n < 0 || n > 2958465 {
		return value
	}
	at := epoch.Add(time.Duration(n * 24 * float64(time.Hour))).Round(time.Second)
	switch format {
	case "date":
		return at.Format("2006-01-02")
	case "time":
		return at.Format("15:04")
	}
	return at.Format("2006-01-02 15:04")
}

// knowledgeColumn is a cell reference's column from 0 ("C7" is 2), or -1.
func knowledgeColumn(ref string) int {
	col := 0
	letters := 0
	for _, r := range ref {
		if r < 'A' || r > 'Z' {
			break
		}
		col = col*26 + int(r-'A'+1)
		letters++
	}
	if letters == 0 {
		return -1
	}
	return col - 1
}

// ---------------------------------------------------------------------------
// CAD

// knowledgeCADText is what hi reads of a CAD file: a STEP or IGES file's
// header and parts; of the others, its name, kind and size.
func knowledgeCADText(path, name string) (string, error) {
	ext := strings.ToLower(filepath.Ext(name))
	kind := knowledgeCADKinds[ext]
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	about := fmt.Sprintf("# %s\n\nA %s (%s), %s.", name, kind, strings.ToUpper(strings.TrimPrefix(ext, ".")), formatAppSize(int(info.Size())))
	switch ext {
	case ".step", ".stp":
		text, err := knowledgeSTEPText(path)
		if err != nil {
			return about + "\n\nThe file can't be read: " + err.Error() + "\n", nil
		}
		return about + "\n\n" + text, nil
	case ".iges", ".igs":
		text, err := knowledgeIGESText(path)
		if err != nil {
			return about + "\n\nThe file can't be read: " + err.Error() + "\n", nil
		}
		return about + "\n\n" + text, nil
	}
	return about + " hi doesn't read inside this kind of CAD file yet.\n", nil
}

var knowledgeSTEPEntity = regexp.MustCompile(`^#(\d+)\s*=\s*([A-Z0-9_]+)\s*\((.*)\)\s*$`)

// knowledgeSTEPStatements calls each for every statement of a STEP file:
// up to ";" outside a string.
func knowledgeSTEPStatements(path string, each func(statement string) bool) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	reader := bufio.NewReaderSize(file, 1<<20)
	var b strings.Builder
	quoted := false
	for {
		r, _, err := reader.ReadRune()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch {
		case r == '\'':
			quoted = !quoted
		case (r == '\n' || r == '\r') && !quoted:
			continue
		case r == ';' && !quoted:
			if !each(strings.TrimSpace(b.String())) {
				return nil
			}
			b.Reset()
			continue
		}
		if b.Len() < 1<<20 {
			b.WriteRune(r)
		}
	}
}

// knowledgeSTEPArgs splits a STEP entity's arguments at the top level.
func knowledgeSTEPArgs(text string) []string {
	var args []string
	depth, quoted, start := 0, false, 0
	for i, r := range text {
		switch {
		case r == '\'':
			quoted = !quoted
		case quoted:
		case r == '(':
			depth++
		case r == ')':
			depth--
		case r == ',' && depth == 0:
			args = append(args, strings.TrimSpace(text[start:i]))
			start = i + 1
		}
	}
	return append(args, strings.TrimSpace(text[start:]))
}

// knowledgeSTEPString is a STEP string's text: quotes off, ” as ', and
// \X2\...\X0\ and \X\hh as the characters they are.
func knowledgeSTEPString(value string) string {
	value = strings.TrimSpace(value)
	if len(value) < 2 || value[0] != '\'' || value[len(value)-1] != '\'' {
		if value == "$" || value == "*" {
			return ""
		}
		return value
	}
	value = strings.ReplaceAll(value[1:len(value)-1], "''", "'")
	var b strings.Builder
	for i := 0; i < len(value); i++ {
		switch {
		case strings.HasPrefix(value[i:], `\X2\`):
			end := strings.Index(value[i+4:], `\X0\`)
			if end < 0 {
				b.WriteString(value[i:])
				return b.String()
			}
			hexes := value[i+4 : i+4+end]
			var units []uint16
			for j := 0; j+4 <= len(hexes); j += 4 {
				n, err := strconv.ParseUint(hexes[j:j+4], 16, 16)
				if err == nil {
					units = append(units, uint16(n))
				}
			}
			b.WriteString(string(utf16.Decode(units)))
			i += 4 + end + 3
		case strings.HasPrefix(value[i:], `\X\`) && i+5 <= len(value):
			if n, err := strconv.ParseUint(value[i+3:i+5], 16, 8); err == nil {
				b.WriteRune(rune(n))
				i += 4
				continue
			}
			b.WriteByte(value[i])
		case strings.HasPrefix(value[i:], `\S\`) && i+3 < len(value):
			b.WriteRune(rune(value[i+3]) + 128)
			i += 3
		default:
			b.WriteByte(value[i])
		}
	}
	return b.String()
}

// knowledgeSTEPText is a STEP file's header, its parts, and which
// assemblies hold which parts.
func knowledgeSTEPText(path string) (string, error) {
	header := map[string][]string{}
	products := map[string]string{}    // #id → name
	formations := map[string]string{}  // formation #id → product #id
	definitions := map[string]string{} // definition #id → formation #id
	type usage struct{ parent, child string }
	var usages []usage
	statements := 0
	err := knowledgeSTEPStatements(path, func(statement string) bool {
		statements++
		if statements == 1 && !strings.HasPrefix(statement, "ISO-10303-21") {
			return false
		}
		for _, name := range []string{"FILE_DESCRIPTION", "FILE_NAME", "FILE_SCHEMA"} {
			if strings.HasPrefix(statement, name+"(") || strings.HasPrefix(statement, name+" (") {
				inner := statement[strings.Index(statement, "(")+1 : strings.LastIndex(statement, ")")]
				header[name] = knowledgeSTEPArgs(inner)
			}
		}
		match := knowledgeSTEPEntity.FindStringSubmatch(statement)
		if match == nil {
			return true
		}
		id, kind, args := "#"+match[1], match[2], knowledgeSTEPArgs(match[3])
		switch {
		case kind == "PRODUCT" && len(args) >= 2:
			products[id] = firstNonEmpty(knowledgeSTEPString(args[1]), knowledgeSTEPString(args[0]))
		case strings.HasPrefix(kind, "PRODUCT_DEFINITION_FORMATION") && len(args) >= 3:
			formations[id] = args[2]
		case kind == "PRODUCT_DEFINITION" && len(args) >= 3:
			definitions[id] = args[2]
		case kind == "NEXT_ASSEMBLY_USAGE_OCCURRENCE" && len(args) >= 5:
			usages = append(usages, usage{args[3], args[4]})
		}
		return true
	})
	if err != nil {
		return "", err
	}
	if statements == 0 || len(header) == 0 && len(products) == 0 {
		return "", errors.New("it isn't a STEP file (ISO-10303-21)")
	}
	var b strings.Builder
	list := func(values []string) string {
		var kept []string
		for _, value := range values {
			value = strings.Trim(value, "()")
			for _, each := range knowledgeSTEPArgs(value) {
				if text := knowledgeSTEPString(each); text != "" {
					kept = append(kept, text)
				}
			}
		}
		return strings.Join(kept, "; ")
	}
	if args := header["FILE_DESCRIPTION"]; len(args) > 0 {
		if text := list(args[:1]); text != "" {
			fmt.Fprintf(&b, "- Description: %s\n", text)
		}
	}
	if args := header["FILE_NAME"]; len(args) >= 7 {
		for i, label := range []string{"Name", "Written", "Author", "Organization", "Preprocessor", "Program", "Authorized by"} {
			if text := list(args[i : i+1]); text != "" {
				fmt.Fprintf(&b, "- %s: %s\n", label, text)
			}
		}
	}
	if args := header["FILE_SCHEMA"]; len(args) > 0 {
		if text := list(args[:1]); text != "" {
			fmt.Fprintf(&b, "- Schema: %s\n", text)
		}
	}
	productOf := func(definition string) string { return products[formations[definitions[definition]]] }
	children := map[string]map[string]int{}
	used := map[string]bool{}
	for _, u := range usages {
		parent, child := productOf(u.parent), productOf(u.child)
		if parent == "" || child == "" {
			continue
		}
		if children[parent] == nil {
			children[parent] = map[string]int{}
		}
		children[parent][child]++
		used[child] = true
	}
	var names []string
	seen := map[string]bool{}
	for _, name := range products {
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) > 0 {
		fmt.Fprintf(&b, "\n## Parts and assemblies (%d)\n\n", len(names))
		for i, name := range names {
			if i == 2000 {
				fmt.Fprintf(&b, "- … and %d more\n", len(names)-i)
				break
			}
			fmt.Fprintf(&b, "- %s\n", name)
		}
	}
	if len(children) > 0 {
		var parents []string
		for parent := range children {
			parents = append(parents, parent)
		}
		sort.Strings(parents)
		b.WriteString("\n## What each assembly holds\n\n")
		for _, parent := range parents {
			var parts []string
			for child, n := range children[parent] {
				if n > 1 {
					parts = append(parts, fmt.Sprintf("%s ×%d", child, n))
				} else {
					parts = append(parts, child)
				}
			}
			sort.Strings(parts)
			top := ""
			if !used[parent] {
				top = " (top)"
			}
			fmt.Fprintf(&b, "- %s%s: %s\n", parent, top, strings.Join(parts, ", "))
		}
	}
	return b.String(), nil
}

// knowledgeIGESText is an IGES file's start section and the global
// section's names: the product, file, program, author and organization.
func knowledgeIGESText(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1<<16), 1<<16)
	var start, global strings.Builder
	lines := 0
	for scanner.Scan() {
		line := scanner.Text()
		if len(line) < 73 {
			continue
		}
		lines++
		switch line[72] {
		case 'S':
			start.WriteString(strings.TrimRight(line[:72], " ") + "\n")
		case 'G':
			global.WriteString(line[:72])
		case 'D', 'P', 'T':
			goto done
		}
		if lines > 10000 {
			break
		}
	}
done:
	if start.Len() == 0 && global.Len() == 0 {
		return "", errors.New("it isn't an IGES file")
	}
	var b strings.Builder
	if text := strings.TrimSpace(start.String()); text != "" {
		b.WriteString(text + "\n\n")
	}
	fields := knowledgeIGESGlobal(global.String())
	for _, field := range []struct {
		n     int
		label string
	}{{3, "Product"}, {4, "File name"}, {5, "Program"}, {6, "Preprocessor"}, {18, "Written"}, {21, "Author"}, {22, "Organization"}} {
		if field.n <= len(fields) && strings.TrimSpace(fields[field.n-1]) != "" {
			fmt.Fprintf(&b, "- %s: %s\n", field.label, strings.TrimSpace(fields[field.n-1]))
		}
	}
	return b.String(), nil
}

// knowledgeIGESGlobal splits the global section into its fields, its
// Hollerith strings (5HHELLO) as their text.
func knowledgeIGESGlobal(text string) []string {
	text = strings.TrimSpace(text)
	delimiter, end := byte(','), byte(';')
	// The first two fields may name other delimiters: 1H, and 1H;
	if strings.HasPrefix(text, "1H") && len(text) >= 3 {
		delimiter = text[2]
		text = text[3:]
		if strings.HasPrefix(text, string(delimiter)) {
			text = text[1:]
		}
		if strings.HasPrefix(text, "1H") && len(text) >= 3 {
			end = text[2]
			text = text[3:]
			if strings.HasPrefix(text, string(delimiter)) {
				text = text[1:]
			}
		}
	} else if strings.HasPrefix(text, ",,") {
		text = text[2:]
	}
	fields := []string{string(delimiter), string(end)}
	for len(text) > 0 && text[0] != end {
		// A field may start after a line's padding.
		if trimmed := strings.TrimLeft(text, " "); trimmed != text && len(trimmed) > 0 && trimmed[0] >= '0' && trimmed[0] <= '9' {
			text = trimmed
		}
		i := 0
		for i < len(text) && text[i] >= '0' && text[i] <= '9' {
			i++
		}
		if i > 0 && i < len(text) && text[i] == 'H' {
			n, _ := strconv.Atoi(text[:i])
			stop := min(i+1+n, len(text))
			fields = append(fields, text[i+1:stop])
			text = text[stop:]
		} else {
			cut := strings.IndexAny(text, string([]byte{delimiter, end}))
			if cut < 0 {
				fields = append(fields, text)
				break
			}
			fields = append(fields, text[:cut])
			text = text[cut:]
		}
		if len(text) > 0 && text[0] == delimiter {
			text = text[1:]
		}
	}
	return fields
}
