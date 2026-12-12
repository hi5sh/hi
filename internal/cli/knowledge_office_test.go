package cli

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// writeTestZip writes a zip (an Office file is one) of these parts.
func writeTestZip(t *testing.T, path string, parts map[string][]byte) {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, data := range parts {
		f, _ := w.Create(name)
		f.Write(data)
	}
	w.Close()
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// knowledgeTestPNG is a picture of side pixels, busy enough not to compress to
// nothing.
func knowledgeTestPNG(side int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	for x := 0; x < side; x++ {
		for y := 0; y < side; y++ {
			img.Set(x, y, color.RGBA{uint8(x * 7 % 256), uint8(y * 13 % 256), uint8((x * y) % 256), 255})
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

const testRels = `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">%s</Relationships>`

func rels(inner string) []byte { return []byte(strings.Replace(testRels, "%s", inner, 1)) }

const testPNS = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"`

func testPPTX(t *testing.T, path string) {
	slide1 := `<p:sld ` + testPNS + `><p:cSld><p:spTree>
<p:sp><p:nvSpPr><p:cNvPr id="2" name="Title"/><p:cNvSpPr/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>Lamp test results</a:t></a:r></a:p></p:txBody></p:sp>
<p:sp><p:nvSpPr><p:cNvPr id="3" name="Body"/><p:cNvSpPr/><p:nvPr><p:ph idx="1"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:pPr lvl="0"><a:buChar char="•"/></a:pPr><a:r><a:t>Dims to 3%</a:t></a:r></a:p><a:p><a:pPr lvl="1"/><a:r><a:t>at 25 °C</a:t></a:r></a:p></p:txBody></p:sp>
<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="4" name="Table"/></p:nvGraphicFramePr><a:graphic><a:graphicData><a:tbl><a:tr><a:tc><a:txBody><a:p><a:r><a:t>Test</a:t></a:r></a:p></a:txBody></a:tc><a:tc><a:txBody><a:p><a:r><a:t>Result</a:t></a:r></a:p></a:txBody></a:tc></a:tr><a:tr><a:tc><a:txBody><a:p><a:r><a:t>Timer</a:t></a:r></a:p></a:txBody></a:tc><a:tc><a:txBody><a:p><a:r><a:t>Fail | 40 °C</a:t></a:r></a:p></a:txBody></a:tc></a:tr></a:tbl></a:graphicData></a:graphic></p:graphicFrame>
<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="5" name="Chart"/></p:nvGraphicFramePr><a:graphic><a:graphicData><c:chart xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" r:id="rId3"/></a:graphicData></a:graphic></p:graphicFrame>
<p:pic><p:nvPicPr><p:cNvPr id="6" name="Picture" descr="the housing"/></p:nvPicPr><p:blipFill><a:blip r:embed="rId4"/></p:blipFill></p:pic>
<p:pic><p:nvPicPr><p:cNvPr id="7" name="Icon"/></p:nvPicPr><p:blipFill><a:blip r:embed="rId5"/></p:blipFill></p:pic>
<p:sp><p:nvSpPr><p:cNvPr id="8" name="Num"/><p:cNvSpPr/><p:nvPr><p:ph type="sldNum"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>1</a:t></a:r></a:p></p:txBody></p:sp>
</p:spTree></p:cSld></p:sld>`
	chart := `<c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><c:chart><c:title><c:tx><c:rich><a:p><a:r><a:t>Light output</a:t></a:r></a:p></c:rich></c:tx></c:title><c:plotArea><c:lineChart>
<c:ser><c:tx><c:strRef><c:strCache><c:pt idx="0"><c:v>Lumen</c:v></c:pt></c:strCache></c:strRef></c:tx>
<c:cat><c:strRef><c:strCache><c:pt idx="0"><c:v>10%</c:v></c:pt><c:pt idx="1"><c:v>100%</c:v></c:pt></c:strCache></c:strRef></c:cat>
<c:val><c:numRef><c:numCache><c:pt idx="0"><c:v>80</c:v></c:pt><c:pt idx="1"><c:v>800</c:v></c:pt></c:numCache></c:numRef></c:val></c:ser>
</c:lineChart></c:plotArea></c:chart></c:chartSpace>`
	slide2 := `<p:sld ` + testPNS + ` show="0"><p:cSld><p:spTree><p:grpSp><p:sp><p:nvSpPr><p:cNvPr id="2" name="Text"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:txBody><a:p><a:r><a:t>Grouped words</a:t></a:r></a:p></p:txBody></p:sp></p:grpSp></p:spTree></p:cSld></p:sld>`
	notes := `<p:notes ` + testPNS + `><p:cSld><p:spTree><p:sp><p:nvSpPr><p:cNvPr id="2" name="Notes"/><p:cNvSpPr/><p:nvPr><p:ph type="body" idx="1"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>Say the retest is in January.</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:notes>`
	writeTestZip(t, path, map[string][]byte{
		"ppt/presentation.xml":            []byte(`<p:presentation ` + testPNS + `><p:sldIdLst><p:sldId id="256" r:id="rId2"/><p:sldId id="257" r:id="rId1"/></p:sldIdLst></p:presentation>`),
		"ppt/_rels/presentation.xml.rels": rels(`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide2.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slides/slide1.xml"/>`),
		"ppt/slides/slide1.xml":           []byte(slide1),
		"ppt/slides/slide2.xml":           []byte(slide2),
		"ppt/slides/_rels/slide1.xml.rels": rels(`<Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/chart" Target="../charts/chart1.xml"/>` +
			`<Relationship Id="rId4" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/image1.png"/>` +
			`<Relationship Id="rId5" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/image2.png"/>` +
			`<Relationship Id="rId6" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/notesSlide" Target="../notesSlides/notesSlide1.xml"/>`),
		"ppt/charts/chart1.xml":           []byte(chart),
		"ppt/media/image1.png":            knowledgeTestPNG(64),
		"ppt/media/image2.png":            knowledgeTestPNG(16),
		"ppt/notesSlides/notesSlide1.xml": []byte(notes),
	})
}

const testWNS = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"`

func testDOCX(t *testing.T, path string) {
	document := `<w:document ` + testWNS + `><w:body>
<w:p><w:pPr><w:pStyle w:val="Rubrik1"/></w:pPr><w:r><w:t>Test plan</w:t></w:r></w:p>
<w:p><w:r><w:t xml:space="preserve">The lamp must dim </w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>to 3%</w:t></w:r><w:r><w:t>.</w:t></w:r></w:p>
<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr></w:pPr><w:r><w:t>Timer at 40 °C</w:t></w:r></w:p>
<w:tbl><w:tr><w:tc><w:p><w:r><w:t>Part</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Number</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>Driver</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>DRV-100</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
<w:p><w:r><w:drawing><wp:inline><wp:docPr id="1" name="Picture 1" descr="wiring"/><a:graphic><a:graphicData><a:blip r:embed="rId9"/></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>
<w:p><w:r><w:delText>gone</w:delText></w:r></w:p>
</w:body></w:document>`
	styles := `<w:styles ` + testWNS + `><w:style w:type="paragraph" w:styleId="Rubrik1"><w:name w:val="heading 1"/></w:style></w:styles>`
	writeTestZip(t, path, map[string][]byte{
		"word/document.xml":            []byte(document),
		"word/styles.xml":              []byte(styles),
		"word/_rels/document.xml.rels": rels(`<Relationship Id="rId9" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/image1.png"/>`),
		"word/media/image1.png":        knowledgeTestPNG(80),
	})
}

const testXNS = `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`

func testXLSX(t *testing.T, path string, rows int) {
	var data strings.Builder
	data.WriteString(`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="C1" t="s"><v>1</v></c></row>`)
	for n := 2; n <= rows+1; n++ {
		data.WriteString(`<row r="` + strconv.Itoa(n) + `"><c r="A` + strconv.Itoa(n) + `" t="inlineStr"><is><t>lamp ` + strconv.Itoa(n-1) + `</t></is></c><c r="C` + strconv.Itoa(n) + `"><v>` + strconv.Itoa(n*10) + `</v></c></row>`)
	}
	writeTestZip(t, path, map[string][]byte{
		"xl/workbook.xml":            []byte(`<workbook ` + testXNS + `><sheets><sheet name="Results" sheetId="1" r:id="rId1"/><sheet name="Empty" sheetId="2" r:id="rId2"/></sheets></workbook>`),
		"xl/_rels/workbook.xml.rels": rels(`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="/xl/worksheets/sheet2.xml"/>`),
		"xl/sharedStrings.xml":       []byte(`<sst ` + testXNS + `><si><t>Unit</t></si><si><r><t>Lu</t></r><r><t>men</t></r></si></sst>`),
		"xl/worksheets/sheet1.xml":   []byte(`<worksheet ` + testXNS + `><sheetData>` + data.String() + `</sheetData></worksheet>`),
		"xl/worksheets/sheet2.xml":   []byte(`<worksheet ` + testXNS + `><sheetData/></worksheet>`),
	})
}

const testSTEP = `ISO-10303-21;
HEADER;
FILE_DESCRIPTION(('Demo lamp housing'),'2;1');
FILE_NAME('housing.step','2026-11-02T10:00:00',('A. Designer'),('Example Corp'),'ST-DEVELOPER','Demo CAD 7','');
FILE_SCHEMA(('AUTOMOTIVE_DESIGN { 1 0 10303 214 1 1 1 1 }'));
ENDSEC;
DATA;
#1=PRODUCT('LAMP-ASM','Lamp assembly','',(#9));
#2=PRODUCT('DIFF-01','Diffuser','',(#9));
#3=PRODUCT('SCR','Screw M3\X2\00D7\X0\8','',(#9));
#11=PRODUCT_DEFINITION_FORMATION('','',#1);
#12=PRODUCT_DEFINITION_FORMATION_WITH_SPECIFIED_SOURCE('','',#2,.MADE.);
#13=PRODUCT_DEFINITION_FORMATION('','',#3);
#21=PRODUCT_DEFINITION('design','',#11,#30);
#22=PRODUCT_DEFINITION('design','',#12,#30);
#23=PRODUCT_DEFINITION('design','',#13,#30);
#31=NEXT_ASSEMBLY_USAGE_OCCURRENCE('1','','',#21,#22,$);
#32=NEXT_ASSEMBLY_USAGE_OCCURRENCE('2','','',#21,#23,$);
#33=NEXT_ASSEMBLY_USAGE_OCCURRENCE('3','','',#21,#23,$);
ENDSEC;
END-ISO-10303-21;
`

func iges() string {
	line := func(text string, section byte, n int) string {
		return text + strings.Repeat(" ", 72-len(text)) + string(section) + strings.Repeat(" ", 7-len(strconv.Itoa(n))) + strconv.Itoa(n) + "\n"
	}
	return line("Demo bracket from a test", 'S', 1) +
		line("1H,,1H;,7HBRACKET,11Hbracket.igs,8HDemoCAD7,3H1.0,32,38,6,308,15,", 'G', 1) +
		line("7HBRACKET,1.,2,2HMM,1,1.,15H20261102.100000,0.001,100.,6HA. Lee,", 'G', 2) +
		line("12HExample Corp,11,0;", 'G', 3) +
		line("     110       1       0       0       0       0       0       000000000", 'D', 1)
}

// Office files and CAD through the reader: slides, Word, sheets, STEP,
// IGES, and a CAD file named only.
func TestKnowledgeOfficeAndCAD(t *testing.T) {
	setupIngestMemory(t)
	reader := fakeKnowledgeReader(t)
	dir := t.TempDir()

	deck := filepath.Join(dir, "results.pptx")
	testPPTX(t, deck)
	read, err := knowledgeReadPages("orders", deck, "results.pptx", knowledgeReadOptions{})
	if err != nil || read.Kind != "slides" || len(read.Pages) != 2 {
		t.Fatalf("pptx %+v %v", read, err)
	}
	first := knowledgePageText(knowledgePagesDir(deck), 1)
	for _, want := range []string{"## Slide 1: Lamp test results", "- Dims to 3%\n  - at 25 °C", "| Test | Result |\n| --- | --- |\n| Timer | Fail \\| 40 °C |",
		"[Chart: Light output]", "|  | Lumen |", "| 10% | 80 |", "| 100% | 800 |", "[Picture: the housing]\n\nRead: page 1", "### Speaker notes\n\nSay the retest is in January."} {
		if !strings.Contains(first, want) {
			t.Errorf("slide 1 lacks %q:\n%s", want, first)
		}
	}
	if strings.Contains(first, "\n1\n") {
		t.Errorf("the slide number is in it:\n%s", first)
	}
	if second := knowledgePageText(knowledgePagesDir(deck), 2); !strings.Contains(second, "## Slide 2 (hidden)") || !strings.Contains(second, "Grouped words") {
		t.Errorf("slide 2:\n%s", second)
	}
	if _, asks := reader.take(); len(asks) != 1 {
		t.Errorf("read %d pictures, not the icon too", len(asks))
	}
	if read.Pages[0].Reader != knowledgeReaderNow().ID() || read.Pages[1].Reader != "slides-1" || read.Cost != 0.0005 {
		t.Errorf("readers %+v cost %v", read.Pages, read.Cost)
	}
	// Read again with the same reader: nothing; counted, nothing read.
	if again, _ := knowledgeReadPages("orders", deck, "results.pptx", knowledgeReadOptions{Again: true}); again.Cost != 0.0005 {
		t.Errorf("read again %v", again.Cost)
	}
	other := filepath.Join(dir, "copy.pptx")
	testPPTX(t, other)
	counted, err := knowledgeReadPages("orders", other, "copy.pptx", knowledgeReadOptions{Count: true, Dir: filepath.Join(dir, "count")})
	if err != nil || counted.Unread != 1 || len(knowledgeCountedPages(counted)) != 2 {
		t.Errorf("counted %+v %v", counted, err)
	}
	if _, asks := reader.take(); len(asks) != 0 {
		t.Error("counting read pictures")
	}

	word := filepath.Join(dir, "plan.docx")
	testDOCX(t, word)
	if _, err := knowledgeReadPages("orders", word, "plan.docx", knowledgeReadOptions{}); err != nil {
		t.Fatal(err)
	}
	text := knowledgePageText(knowledgePagesDir(word), 1)
	for _, want := range []string{"# Test plan", "The lamp must dim to 3%.", "- Timer at 40 °C", "| Part | Number |", "| Driver | DRV-100 |", "[Picture: wiring]\n\nRead: page 1"} {
		if !strings.Contains(text, want) {
			t.Errorf("docx lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "gone") {
		t.Error("deleted text is in it")
	}

	sheet := filepath.Join(dir, "results.xlsx")
	testXLSX(t, sheet, 2500)
	read, err = knowledgeReadPages("orders", sheet, "results.xlsx", knowledgeReadOptions{})
	if err != nil || read.Kind != "sheet" || len(read.Pages) != 2 || read.Pages[0].Reader != "sheet-1" {
		t.Fatalf("xlsx %+v %v", read, err)
	}
	if first := knowledgePageText(knowledgePagesDir(sheet), 1); !strings.HasPrefix(first, "## Sheet: Results (rows 2 to 2001 of 2501)\n\n| Unit |  | Lumen |\n| --- | --- | --- |\n| lamp 1 |  | 20 |") {
		t.Errorf("sheet page 1:\n%.200s", first)
	}
	if second := knowledgePageText(knowledgePagesDir(sheet), 2); !strings.HasPrefix(second, "## Sheet: Results (rows 2002 to 2501 of 2501)\n\n| Unit |  | Lumen |") {
		t.Errorf("sheet page 2:\n%.200s", second)
	}

	step := filepath.Join(dir, "housing.step")
	os.WriteFile(step, []byte(testSTEP), 0o600)
	if _, err := knowledgeReadPages("orders", step, "housing.step", knowledgeReadOptions{}); err != nil {
		t.Fatal(err)
	}
	text = knowledgePageText(knowledgePagesDir(step), 1)
	for _, want := range []string{"A STEP model (STEP)", "- Description: Demo lamp housing", "- Author: A. Designer", "- Organization: Example Corp", "- Program: Demo CAD 7",
		"## Parts and assemblies (3)", "- Screw M3×8", "- Lamp assembly (top): Diffuser, Screw M3×8 ×2"} {
		if !strings.Contains(text, want) {
			t.Errorf("step lacks %q:\n%s", want, text)
		}
	}

	igs := filepath.Join(dir, "bracket.igs")
	os.WriteFile(igs, []byte(iges()), 0o600)
	if _, err := knowledgeReadPages("orders", igs, "bracket.igs", knowledgeReadOptions{}); err != nil {
		t.Fatal(err)
	}
	text = knowledgePageText(knowledgePagesDir(igs), 1)
	for _, want := range []string{"Demo bracket from a test", "- Product: BRACKET", "- File name: bracket.igs", "- Program: DemoCAD7", "- Author: A. Lee", "- Organization: Example Corp"} {
		if !strings.Contains(text, want) {
			t.Errorf("iges lacks %q:\n%s", want, text)
		}
	}

	rhino := filepath.Join(dir, "lamp.3dm")
	os.WriteFile(rhino, []byte("3D Geometry File Format\x00\x01\x02"), 0o600)
	if _, err := knowledgeReadPages("orders", rhino, "lamp.3dm", knowledgeReadOptions{}); err != nil {
		t.Fatal(err)
	}
	if text := knowledgePageText(knowledgePagesDir(rhino), 1); !strings.Contains(text, "A Rhino model (3DM)") || !strings.Contains(text, "doesn't read inside") {
		t.Errorf("3dm:\n%s", text)
	}
	if _, asks := reader.take(); len(asks) != 1 {
		t.Errorf("asks %d: only the Word file's picture", len(asks))
	}
}

// A zip uploaded is each of its files a document, a zip inside it too;
// deleted, they go with it; a new version replaces its files.
func TestKnowledgeZip(t *testing.T) {
	fake := setupIngestMemory(t)
	fakeKnowledgeReader(t)
	dir := t.TempDir()
	var inner bytes.Buffer
	w := zip.NewWriter(&inner)
	f, _ := w.Create("deep/notes.md")
	f.Write([]byte("# Notes\n\nInside the inner zip."))
	w.Close()
	archive := filepath.Join(dir, "tests.zip")
	writeTestZip(t, archive, map[string][]byte{
		"report.pdf":            []byte("%PDF-fake pages=2 scanned=0"),
		"data/readme.txt":       []byte("The lamp passed."),
		"__MACOSX/._report.pdf": []byte("junk"),
		"data/.DS_Store":        []byte("junk"),
		"inner.zip":             inner.Bytes(),
		"data/talk.mp3":         []byte("ID3 not really"),
	})
	data, _ := os.ReadFile(archive)
	body, contentType := knowledgeUploadForm(t, "", "tests.zip", "", data)
	if _, answer := knowledgeDocsCall(t, knowledgeFromProduction, "POST", "/estimate", body, contentType); !strings.Contains(answer["words"].(string), "tests.zip holds 6 files") {
		t.Fatalf("estimate %v", answer)
	}
	status, answer := knowledgeUpload(t, knowledgeFromProduction, "lamp", "tests.zip", data)
	zipID, _ := answer["id"].(string)
	if status != 200 || answer["state"] != knowledgeUnpacking || answer["kind"] != "zip" {
		t.Fatalf("upload %d %v", status, answer)
	}
	for i := 0; i < 3; i++ {
		if err := appKnowledgeWork("orders", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	index := loadKnowledgeIndex("orders")
	names := map[string]string{}
	for _, doc := range index.Documents {
		for _, place := range doc.Places {
			names[place.Name] = doc.State
		}
	}
	want := map[string]string{"tests.zip": knowledgeDone, "tests.zip/report.pdf": knowledgeDone, "tests.zip/data/readme.txt": knowledgeDone,
		"tests.zip/inner.zip/deep/notes.md": knowledgeDone, "tests.zip/data/talk.mp3": knowledgeWaiting}
	for name, state := range want {
		if names[name] != state {
			t.Errorf("%s is %q, not %q (all %v)", name, names[name], state, names)
		}
	}
	if len(names) != len(want) {
		t.Errorf("places %v", names)
	}
	if index.Documents[zipID].Inside != 4 {
		t.Errorf("inside %d", index.Documents[zipID].Inside)
	}
	stored := 0
	for _, call := range fake.take() {
		if strings.HasSuffix(call.Path, "/memories") {
			stored++
		}
	}
	if stored != 3 {
		t.Errorf("stored %d files", stored)
	}

	// A new version: readme.txt changed, notes.md gone.
	writeTestZip(t, archive, map[string][]byte{
		"report.pdf":      []byte("%PDF-fake pages=2 scanned=0"),
		"data/readme.txt": []byte("The lamp passed, again."),
	})
	data, _ = os.ReadFile(archive)
	knowledgeUpload(t, knowledgeFromProduction, "lamp", "tests.zip", data)
	for i := 0; i < 3; i++ {
		if err := appKnowledgeWork("orders", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	index = loadKnowledgeIndex("orders")
	names = map[string]string{}
	for _, doc := range index.Documents {
		for _, place := range doc.Places {
			names[place.Name] = doc.State
		}
	}
	if len(names) != 3 || names["tests.zip/data/readme.txt"] != knowledgeDone || names["tests.zip/report.pdf"] != knowledgeDone {
		t.Fatalf("new version %v", names)
	}
	if _, ok := index.Documents[zipID]; ok {
		t.Error("the old zip stayed")
	}

	// Deleted: its files go with it.
	for id, doc := range index.Documents {
		if doc.Kind == "zip" {
			if _, err := appKnowledgeRemove("orders", id, "", knowledgeFromProduction, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := 0; i < 2; i++ {
		appKnowledgeWork("orders", time.Now())
	}
	if index := loadKnowledgeIndex("orders"); len(index.Documents) != 0 {
		t.Fatalf("left %+v", index.Documents)
	}
}

// A document a hi before this one kept waiting is read now.
func TestKnowledgeWaitingRead(t *testing.T) {
	setupIngestMemory(t)
	fakeKnowledgeReader(t)
	dir := t.TempDir()
	plan := filepath.Join(dir, "plan.docx")
	testDOCX(t, plan)
	data, _ := os.ReadFile(plan)
	_, answer := knowledgeUpload(t, knowledgeFromProduction, "specs", "plan.docx", data)
	id := answer["id"].(string)
	// As hi 2.6.445 kept it.
	knowledgeUpdate("orders", func(index *knowledgeIndex) error {
		doc := index.Documents[id]
		doc.Kind, doc.State, doc.Pending = "", knowledgeWaiting, ""
		return nil
	})
	if err := appKnowledgeWork("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	if doc := loadKnowledgeIndex("orders").Documents[id]; doc.State != knowledgeDone || doc.Kind != "word" || doc.Stored == 0 {
		t.Fatalf("after %+v", doc)
	}
}

func TestKnowledgeXLSXNumber(t *testing.T) {
	for _, c := range []struct{ value, format, want string }{
		{"46174", "date", "2026-06-01"}, {"0.07", "percent", "7%"}, {"0.675", "percent", "67.5%"},
		{"46174.5", "datetime", "2026-06-01 12:00"}, {"0.25", "time", "06:00"}, {"12.5", "", "12.5"}, {"abc", "date", "abc"},
	} {
		if got := knowledgeXLSXNumber(c.value, c.format, false); got != c.want {
			t.Errorf("%s as %s: %q, not %q", c.value, c.format, got, c.want)
		}
	}
	if got := knowledgeXLSXNumber("0", "date", true); got != "1904-01-01" {
		t.Errorf("1904: %s", got)
	}
}
