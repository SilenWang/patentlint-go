package parser

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"github.com/SilenWang/patentlint-go/internal/docx"
)

func inputCode(err error) string {
	if ie, ok := err.(*docx.InputError); ok {
		return ie.Code
	}
	return ""
}

const minimalCNXML = `<?xml version="1.0" encoding="UTF-8"?>
<cn-application-body>
  <description>
    <invention-title>一种测试系统</invention-title>
    <technical-field><p num="1">本发明涉及一种测试系统。</p></technical-field>
  </description>
  <cn-claims>
    <claim num="1"><claim-text>1. 一种测试系统，其特征在于，包括：处理器。</claim-text></claim>
  </cn-claims>
  <cn-abstract><p>本发明公开一种测试系统。</p></cn-abstract>
</cn-application-body>`

func TestParseCNIPAXMLBasic(t *testing.T) {
	doc, err := ParseCNIPAXML([]byte(minimalCNXML))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if doc.Title != "一种测试系统" {
		t.Errorf("title = %q", doc.Title)
	}
	if len(doc.Claims) != 1 || doc.Claims[0].ID != 1 {
		t.Errorf("claims = %#v", doc.Claims)
	}
	if doc.InputFormat != "xml" || len(doc.SectionOrder) != 1 || doc.SectionOrder[0] != "technical_field" {
		t.Errorf("format/order = %q %v", doc.InputFormat, doc.SectionOrder)
	}
}

func TestParseCNIPAXMLErrors(t *testing.T) {
	cases := []struct {
		name string
		data string
		code string
	}{
		{"empty", "   ", docx.CodeEmptyFile},
		{"not patent", `<foo><bar/></foo>`, docx.CodeXMLNotPatent},
		{"malformed", `<cn-application-body><description>`, docx.CodeXMLMalformed},
		{"external entity", `<?xml version="1.0"?>
<!DOCTYPE cn-application-body SYSTEM "http://evil.example/xxe.dtd">
<cn-application-body><description/></cn-application-body>`, docx.CodeXMLMalformed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseCNIPAXML([]byte(tc.data))
			if got := inputCode(err); got != tc.code {
				t.Fatalf("code = %q, want %q (err %v)", got, tc.code, err)
			}
		})
	}
}

func TestParseCNIPAXMLInternalEntity(t *testing.T) {
	data := `<?xml version="1.0"?>
<!DOCTYPE cn-application-body [<!ENTITY mark "标记值">]>
<cn-application-body><description><invention-title>&mark;</invention-title>
<technical-field><p num="1">本发明涉及一种测试系统。</p></technical-field>
</description></cn-application-body>`
	doc, err := ParseCNIPAXML([]byte(data))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if doc.Title != "标记值" {
		t.Fatalf("title = %q, want the expanded entity", doc.Title)
	}
}

func TestParseCNIPAXMLEntityAmplification(t *testing.T) {
	// Ten nested doubling entities expand to 2^10 a's, then the tenth
	// reference multiplies past the 1 MiB budget.
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><!DOCTYPE cn-application-body [`)
	b.WriteString(`<!ENTITY e0 "aaaa">`)
	for i := 1; i <= 9; i++ {
		b.WriteString(`<!ENTITY e`)
		b.WriteString(string(rune('0' + i)))
		b.WriteString(` "`)
		prev := "e" + string(rune('0'+i-1))
		for rep := 0; rep < 10; rep++ {
			b.WriteString("&" + prev + ";")
		}
		b.WriteString(`">`)
	}
	b.WriteString(`]><cn-application-body><description><invention-title>&e9;</invention-title></description></cn-application-body>`)
	_, err := ParseCNIPAXML([]byte(b.String()))
	if got := inputCode(err); got != docx.CodeXMLMalformed {
		t.Fatalf("code = %q, want xml_malformed", got)
	}
}

func TestParseCNIPAXMLDepthLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<cn-application-body><description>`)
	for i := 0; i < 300; i++ {
		b.WriteString("<p>")
	}
	for i := 0; i < 300; i++ {
		b.WriteString("</p>")
	}
	b.WriteString(`</description></cn-application-body>`)
	_, err := ParseCNIPAXML([]byte(b.String()))
	if got := inputCode(err); got != docx.CodeXMLMalformed {
		t.Fatalf("code = %q, want xml_malformed", got)
	}
}

func makeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create: %v", err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write: %v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestExtractCNXMLFromZIP(t *testing.T) {
	data := makeZip(t, map[string]string{"patent.xml": minimalCNXML, "readme.txt": "x"})
	xmlData, name, err := ExtractCNXMLFromZIP(data, docx.Limits{})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if name != "patent.xml" || !bytes.Contains(xmlData, []byte("cn-application-body")) {
		t.Fatalf("name=%q data=%q", name, xmlData[:20])
	}
}

func TestExtractCNXMLFromZIPErrors(t *testing.T) {
	if _, _, err := ExtractCNXMLFromZIP([]byte("not a zip"), docx.Limits{}); inputCode(err) != docx.CodeZipCorrupt {
		t.Fatalf("corrupt zip code = %q", inputCode(err))
	}
	noXML := makeZip(t, map[string]string{"readme.txt": "x"})
	if _, _, err := ExtractCNXMLFromZIP(noXML, docx.Limits{}); inputCode(err) != docx.CodeZipNoXML {
		t.Fatalf("no-xml code = %q", inputCode(err))
	}
}

func TestExtractCNXMLFromZIPLimits(t *testing.T) {
	// More entries than the limit allows.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i < 8; i++ {
		w, _ := zw.Create("f" + string(rune('0'+i)) + ".xml")
		w.Write([]byte(minimalCNXML))
	}
	zw.Close()
	_, _, err := ExtractCNXMLFromZIP(buf.Bytes(), docx.Limits{MaxEntries: 4})
	if got := inputCode(err); got != docx.CodeZipLimit {
		t.Fatalf("entry limit code = %q", got)
	}
}
